#include <android/log.h>
#include <jni.h>

#include <algorithm>
#include <atomic>
#include <cmath>
#include <iomanip>
#include <mutex>
#include <sstream>
#include <string>
#include <unistd.h>
#include <vector>

#include "chat.h"
#include "common.h"
#include "llama.h"
#include "sampling.h"

#define LOG_TAG "LlamaJNI"
#define LOGi(...) __android_log_print(ANDROID_LOG_INFO, LOG_TAG, __VA_ARGS__)
#define LOGw(...) __android_log_print(ANDROID_LOG_WARN, LOG_TAG, __VA_ARGS__)
#define LOGe(...) __android_log_print(ANDROID_LOG_ERROR, LOG_TAG, __VA_ARGS__)
#define LOGd(...) __android_log_print(ANDROID_LOG_DEBUG, LOG_TAG, __VA_ARGS__)

static void android_log_callback(ggml_log_level level, const char *fmt, void *data) {
    (void) data;
    int prio = ANDROID_LOG_INFO;
    if (level == GGML_LOG_LEVEL_ERROR) prio = ANDROID_LOG_ERROR;
    else if (level == GGML_LOG_LEVEL_WARN) prio = ANDROID_LOG_WARN;
    else if (level == GGML_LOG_LEVEL_DEBUG) prio = ANDROID_LOG_DEBUG;
    __android_log_print(prio, LOG_TAG, "%s", fmt);
}

constexpr int N_THREADS_MIN = 2;
constexpr int N_THREADS_MAX = 4;
constexpr int N_THREADS_HEADROOM = 2;
constexpr int OVERFLOW_HEADROOM = 4;
constexpr int BATCH_SIZE = 512;

static std::mutex g_mutex;
static llama_model *g_model = nullptr;
static llama_context *g_context = nullptr;
static common_batch g_batch;
static common_chat_templates_ptr g_chat_templates;
static common_sampler *g_sampler = nullptr;
static int g_ctx_size = 4096;
static std::atomic<bool> g_cancel_requested{false};

constexpr const char *ROLE_SYSTEM = "system";
constexpr const char *ROLE_USER = "user";
constexpr const char *ROLE_ASSISTANT = "assistant";

static std::vector<common_chat_msg> chat_msgs;
static llama_pos system_prompt_position = 0;
static llama_pos current_position = 0;
static llama_pos stop_generation_position = 0;
static std::string cached_token_chars;
static std::ostringstream assistant_ss;

static void reset_long_term_states(bool clear_kv_cache = true) {
    chat_msgs.clear();
    system_prompt_position = 0;
    current_position = 0;
    if (clear_kv_cache && g_context) {
        llama_memory_clear(llama_get_memory(g_context), false);
    }
}

static void reset_short_term_states() {
    stop_generation_position = 0;
    cached_token_chars.clear();
    assistant_ss.str("");
    assistant_ss.clear();
}

static void shift_context() {
    const int n_discard = std::max(1, (current_position - system_prompt_position) / 2);
    LOGi("%s: Discarding %d tokens", __func__, n_discard);
    llama_memory_seq_rm(llama_get_memory(g_context), 0, system_prompt_position, system_prompt_position + n_discard);
    llama_memory_seq_add(llama_get_memory(g_context), 0, system_prompt_position + n_discard, current_position, -n_discard);
    current_position -= n_discard;
}

static std::string chat_add_and_format(const std::string &role, const std::string &content) {
    common_chat_msg new_msg;
    new_msg.role = role;
    new_msg.content = content;
    auto formatted = common_chat_format_single(
            g_chat_templates.get(), chat_msgs, new_msg, role == ROLE_USER, false);
    chat_msgs.push_back(new_msg);
    return formatted;
}

static int decode_tokens_in_batches(
        llama_context *context,
        common_batch &batch,
        const llama_tokens &tokens,
        const llama_pos start_pos,
        const bool compute_last_logit = false) {
    for (int i = 0; i < (int) tokens.size(); i += BATCH_SIZE) {
        const int cur_batch_size = std::min((int) tokens.size() - i, BATCH_SIZE);
        batch.clear();

        if (start_pos + i + cur_batch_size >= g_ctx_size - OVERFLOW_HEADROOM) {
            shift_context();
        }

        for (int j = 0; j < cur_batch_size; j++) {
            const llama_token token_id = tokens[i + j];
            const llama_pos position = current_position + j;
            const bool want_logit = compute_last_logit && (i + j == (int) tokens.size() - 1);
            batch.add(token_id, position, 0, want_logit);
        }

        const int decode_result = llama_process(context, LLAMA_PROCESS_TYPE_DECODE, batch.get());
        if (decode_result != 0) {
            LOGe("%s: llama_process failed w/ %d", __func__, decode_result);
            return 1;
        }
        current_position += cur_batch_size;
    }
    return 0;
}

static bool is_valid_utf8(const char *string) {
    if (!string) return true;
    const auto *bytes = (const unsigned char *) string;
    int num = 0;
    while (*bytes != 0x00) {
        if ((*bytes & 0x80) == 0x00) num = 1;
        else if ((*bytes & 0xE0) == 0xC0) num = 2;
        else if ((*bytes & 0xF0) == 0xE0) num = 3;
        else if ((*bytes & 0xF8) == 0xF0) num = 4;
        else return false;
        bytes++;
        for (int i = 1; i < num; ++i) {
            if ((*bytes & 0xC0) != 0x80) return false;
            bytes++;
        }
    }
    return true;
}

static void unload_locked() {
    reset_long_term_states(true);
    reset_short_term_states();
    if (g_sampler) {
        common_sampler_free(g_sampler);
        g_sampler = nullptr;
    }
    g_chat_templates.reset();
    g_batch = common_batch();
    if (g_context) {
        llama_free(g_context);
        g_context = nullptr;
    }
    if (g_model) {
        llama_model_free(g_model);
        g_model = nullptr;
    }
}

extern "C" JNIEXPORT void JNICALL
Java_com_pypulse_analytics_llm_LlamaBridge_nativeInit(JNIEnv *env, jobject, jstring nativeLibDir) {
    std::lock_guard<std::mutex> lock(g_mutex);
    llama_log_set(android_log_callback, nullptr);
    const char *path = env->GetStringUTFChars(nativeLibDir, nullptr);
    LOGi("Loading ggml backends from %s", path);
    ggml_backend_load_all_from_path(path);
    env->ReleaseStringUTFChars(nativeLibDir, path);
    llama_backend_init();
}

extern "C" JNIEXPORT jint JNICALL
Java_com_pypulse_analytics_llm_LlamaBridge_nativeLoadModel(
        JNIEnv *env, jobject, jstring jmodelPath, jint nCtx, jfloat temp) {
    std::lock_guard<std::mutex> lock(g_mutex);
    unload_locked();

    const char *model_path = env->GetStringUTFChars(jmodelPath, nullptr);
    llama_model_params model_params = llama_model_default_params();
    g_model = llama_model_load_from_file(model_path, model_params);
    env->ReleaseStringUTFChars(jmodelPath, model_path);
    if (!g_model) {
        return 1;
    }

    g_ctx_size = std::max(1024, (int) nCtx);
    const int n_threads = std::max(N_THREADS_MIN, std::min(N_THREADS_MAX,
            (int) sysconf(_SC_NPROCESSORS_ONLN) - N_THREADS_HEADROOM));

    llama_context_params ctx_params = llama_context_default_params();
    ctx_params.n_ctx = g_ctx_size;
    ctx_params.n_batch = BATCH_SIZE;
    ctx_params.n_ubatch = BATCH_SIZE;
    ctx_params.n_threads = n_threads;
    ctx_params.n_threads_batch = n_threads;

    g_context = llama_init_from_model(g_model, ctx_params);
    if (!g_context) {
        unload_locked();
        return 2;
    }

    g_batch = common_batch(g_context);
    g_chat_templates = common_chat_templates_init(g_model, "");
    common_params_sampling sparams;
    sparams.temp = temp;
    g_sampler = common_sampler_init(g_model, sparams);
    if (!g_sampler) {
        unload_locked();
        return 3;
    }
    return 0;
}

extern "C" JNIEXPORT jint JNICALL
Java_com_pypulse_analytics_llm_LlamaBridge_nativeProcessSystemPrompt(
        JNIEnv *env, jobject, jstring jsystemPrompt) {
    std::lock_guard<std::mutex> lock(g_mutex);
    if (!g_context || !g_model) return 1;

    reset_long_term_states(true);
    reset_short_term_states();

    const char *system_prompt = env->GetStringUTFChars(jsystemPrompt, nullptr);
    std::string formatted(system_prompt);
    const bool has_chat_template = common_chat_templates_was_explicit(g_chat_templates.get());
    if (has_chat_template) {
        formatted = chat_add_and_format(ROLE_SYSTEM, system_prompt);
    }
    env->ReleaseStringUTFChars(jsystemPrompt, system_prompt);

    auto tokens = common_tokenize(g_context, formatted, has_chat_template, has_chat_template);
    const int max_tokens = g_ctx_size - OVERFLOW_HEADROOM;
    if ((int) tokens.size() > max_tokens) {
        tokens.resize(max_tokens);
    }

    if (decode_tokens_in_batches(g_context, g_batch, tokens, current_position, false) != 0) {
        return 2;
    }
    system_prompt_position = current_position;
    return 0;
}

extern "C" JNIEXPORT jint JNICALL
Java_com_pypulse_analytics_llm_LlamaBridge_nativeProcessUserPrompt(
        JNIEnv *env, jobject, jstring juserPrompt, jint nPredict) {
    std::lock_guard<std::mutex> lock(g_mutex);
    if (!g_context || !g_model) return 1;

    g_cancel_requested.store(false);
    reset_short_term_states();

    const char *user_prompt = env->GetStringUTFChars(juserPrompt, nullptr);
    std::string formatted(user_prompt);
    const bool has_chat_template = common_chat_templates_was_explicit(g_chat_templates.get());
    if (has_chat_template) {
        formatted = chat_add_and_format(ROLE_USER, user_prompt);
    }
    env->ReleaseStringUTFChars(juserPrompt, user_prompt);

    auto tokens = common_tokenize(g_context, formatted, has_chat_template, has_chat_template);
    const int max_tokens = g_ctx_size / 2;
    if ((int) tokens.size() > max_tokens) {
        tokens.resize(max_tokens);
    }

    if (decode_tokens_in_batches(g_context, g_batch, tokens, current_position, true) != 0) {
        return 2;
    }
    stop_generation_position = current_position + std::max(64, (int) nPredict);
    return 0;
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_pypulse_analytics_llm_LlamaBridge_nativeGenerateNextToken(JNIEnv *env, jobject) {
    std::lock_guard<std::mutex> lock(g_mutex);
    if (!g_context || !g_model || !g_sampler) return nullptr;
    if (g_cancel_requested.load()) {
        if (!assistant_ss.str().empty()) {
            chat_add_and_format(ROLE_ASSISTANT, assistant_ss.str());
        }
        return nullptr;
    }
    if (current_position >= g_ctx_size - OVERFLOW_HEADROOM) {
        shift_context();
    }
    if (current_position >= stop_generation_position) {
        if (!assistant_ss.str().empty()) {
            chat_add_and_format(ROLE_ASSISTANT, assistant_ss.str());
        }
        return nullptr;
    }

    const auto new_token_id = common_sampler_sample(g_sampler, g_context, -1);
    common_sampler_accept(g_sampler, new_token_id, true);

    g_batch.clear();
    g_batch.add(new_token_id, current_position, 0, true);
    if (llama_process(g_context, LLAMA_PROCESS_TYPE_DECODE, g_batch.get()) != 0) {
        return nullptr;
    }
    current_position++;

    if (llama_vocab_is_eog(llama_model_get_vocab(g_model), new_token_id)) {
        chat_add_and_format(ROLE_ASSISTANT, assistant_ss.str());
        return nullptr;
    }

    auto piece = common_token_to_piece(g_context, new_token_id);
    cached_token_chars += piece;

    if (is_valid_utf8(cached_token_chars.c_str())) {
        jstring result = env->NewStringUTF(cached_token_chars.c_str());
        assistant_ss << cached_token_chars;
        cached_token_chars.clear();
        return result;
    }
    return env->NewStringUTF("");
}

extern "C" JNIEXPORT void JNICALL
Java_com_pypulse_analytics_llm_LlamaBridge_nativeCancelGeneration(JNIEnv *, jobject) {
    g_cancel_requested.store(true);
}

extern "C" JNIEXPORT void JNICALL
Java_com_pypulse_analytics_llm_LlamaBridge_nativeUnload(JNIEnv *, jobject) {
    std::lock_guard<std::mutex> lock(g_mutex);
    unload_locked();
}

extern "C" JNIEXPORT jstring JNICALL
Java_com_pypulse_analytics_llm_LlamaBridge_nativeSystemInfo(JNIEnv *env, jobject) {
    return env->NewStringUTF(llama_print_system_info());
}
