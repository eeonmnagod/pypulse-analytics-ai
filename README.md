# PyPulse Analytics AI

Offline, local open-weights **Data Analytics & Scientific Computing AI Agent** built for **Windows (x64)** and **Android (ARM64)**.

> **Scope & Model Note**: Neither app trains a frontier model from scratch (which requires multi-GPU/TPU clusters). Instead, both apps run **pre-trained open-weights coding models** locally via **`llama.cpp`** (with optional Ollama / LAN server support) paired with an isolated **Python 3.12 Data Analytics Sandbox** (`numpy`, `pandas`, `matplotlib`, and `scipy`/`scikit-learn` on Windows).

---

## Downloads (Direct GitHub Links)

- **Windows Installer (`DataAnalyticsAI-Windows-Setup.exe`, 75 MB)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/DataAnalyticsAI-Windows-Setup.exe
- **Android APK (`PyPulseAnalyticsAI-android.apk`, 71 MB — ARM64, Android 8.0+)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/PyPulseAnalyticsAI-android.apk

*(Local builds in `dist/` also include the portable `DataAnalyticsAI-Windows-x64.zip`, or run `./windows/build_windows.sh` to regenerate it.)*

---

## Windows Application (`windows/`)

### Included Components
- `DataAnalyticsAI.exe` — Native Windows x64 Go server & desktop launcher (opens Microsoft Edge `--app` window or default browser).
- `engine/llama/llama-server.exe` — Prebuilt `llama.cpp` (`b13791`) local GGUF inference server managed automatically.
- `runtime/python/` — Self-contained Windows Embeddable Python 3.12 with pre-installed `numpy`, `pandas`, `matplotlib`, `scipy`, `scikit-learn`, and `openpyxl`.
- `workspace/` — Pre-seeded sample datasets (`retail_sales.csv`, `sensor_telemetry.csv`, `startup_metrics.csv`).

### Features
- **Open-Weights Model Hub**: One-click download of quantized `Qwen2.5-Coder` GGUF models (`0.5B`, `1.5B`, `3B`, `7B`) from Hugging Face with resume support, or load any local `.gguf` file in `models/`, or connect to local **Ollama** (`127.0.0.1:11434`).
- **Dataset Schema Inspector**: Upload CSV, TSV, JSON, or XLSX files and inspect column types, null counts, summary stats, and sample rows.
- **Auto-Run & Self-Healing Sandbox**: Automatically runs generated Python code, captures `matplotlib` charts to PNG, and feeds tracebacks back to the local model for automatic repair.

---

## Android Application (`android/`)

### Included Components
- **Kotlin + Jetpack Compose (Material 3)** UI (`Agent`, `Sandbox`, `Datasets`, and `Models` tabs).
- **Native `llama.cpp` JNI Engine (`libllama_jni.so`)**: Compiled from `third_party/llama.cpp` (`b13791`) for `arm64-v8a` with dynamic ARM CPU variants (`GGML_CPU_ALL_VARIANTS=ON`).
- **Embedded Python 3.12 Runtime (Chaquopy 17.2.0)**: Bundles Android-native `numpy`, `pandas`, and `matplotlib` right inside the APK for on-device analytics execution and chart rendering.

### Model Sizing on Mobile
- `Qwen2.5-Coder 0.5B Instruct (Q4_K_M)` (~398 MB) — recommended for phones with 4 GB+ RAM.
- `Qwen2.5-Coder 1.5B Instruct (Q4_K_M)` (~986 MB) — for 6 GB+ RAM devices.
- `Qwen2.5-Coder 3B Instruct (Q4_K_M)` (~1.93 GB) — for 8 GB+ RAM devices.
- Optionally connect over Wi-Fi to a laptop running Ollama or `DataAnalyticsAI.exe --lan`.

---

## Building from Source

```bash
# Windows (runs Go tests, cross-compiles .exe, builds portable ZIP and NSIS Setup.exe)
./windows/build_windows.sh

# Android (runs JUnit tests and builds signed release APK)
cd android && ANDROID_HOME=/opt/android-sdk gradle testDebugUnitTest assembleRelease
```
