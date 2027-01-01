# PyPulse Analytics AI

Offline, local open-weights **Data Analytics & Scientific Computing AI Agent** built for **Windows (x64)**, **Linux (x64)**, and **Android (ARM64)**.

> **Scope & Model Note**: These apps do not train a frontier model from scratch (which requires multi-GPU/TPU clusters). Instead, they run **pre-trained open-weights coding models** locally via **`llama.cpp`** (with optional Ollama / LAN server support) paired with a local **Python 3 Data Analytics Sandbox** (`numpy`, `pandas`, `matplotlib`, and `scipy`/`scikit-learn` on desktop).

---

## Downloads (Direct GitHub Links)

- **Windows Installer (`DataAnalyticsAI-Windows-Setup.exe`, 75 MB)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/DataAnalyticsAI-Windows-Setup.exe
- **Linux Debian/Ubuntu Package (`pypulse-analytics-ai_1.1.0_amd64.deb`)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/pypulse-analytics-ai_1.1.0_amd64.deb
- **Linux Portable Archive (`PyPulseAnalyticsAI-Linux-x64.tar.gz`)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/PyPulseAnalyticsAI-Linux-x64.tar.gz
- **Android APK (`PyPulseAnalyticsAI-android.apk` — ARM64, Android 8.0+)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/PyPulseAnalyticsAI-android.apk
- **OTA Manifest (`ota/manifest.json`)**:
  https://raw.githubusercontent.com/eeonmnagod/pypulse-analytics-ai/releases/ota/manifest.json

*(Local builds in `dist/` also include the portable `DataAnalyticsAI-Windows-x64.zip`, or run `./windows/build_windows.sh` to regenerate it.)*

---

## GitHub OTA Auto-Updates (Windows, Linux & Android)

All three platforms check the GitHub-hosted manifest at `releases/ota/manifest.json` (with automatic fallback to the GitHub REST Contents API) on startup and via the **Updates / OTA** button:

- **Windows (`DataAnalyticsAI-Windows-Setup.exe`)**: Downloads the update, verifies **SHA-256**, and launches a silent NSIS upgrade (`/S /D=<installDir>`) that preserves user `models/`, `workspace/`, and `outputs/` before restarting `DataAnalyticsAI.exe`.
- **Linux Portable (`.tar.gz`)**: Verifies **SHA-256**, replaces `pypulse-analytics-ai`, `engine/llama/llama-server`, and `runtime/python_runner.py` in place (preserving `models/`, `workspace/`, `outputs/`, and `venv/`), and restarts.
- **Linux Debian/Ubuntu (`.deb`)**: Verifies **SHA-256** and launches `pkexec dpkg -i <deb>` on desktop sessions (or displays the exact `sudo dpkg -i` command in headless terminals).
- **Android (`.apk`)**: Verifies **SHA-256** and launches the native Android `FileProvider` package installer (prompting for **Install unknown apps** permission if not yet granted).

> **Note**: Already-installed `v1.0.0` apps must be upgraded to **`v1.1.0` once** to gain the built-in OTA client. After that, every new build published via `./scripts/publish_ota.sh` is delivered Over-The-Air automatically (users can also toggle **Auto-download updates** in the Updates settings dialog).

---

## Windows Application (`windows/`)

### Included Components
- `DataAnalyticsAI.exe` — Native Windows x64 Go server & desktop launcher (opens Microsoft Edge `--app` window or default browser).
- `engine/llama/llama-server.exe` — Prebuilt `llama.cpp` (`b13791`) local GGUF inference server managed automatically.
- `runtime/python/` — Self-contained Windows Embeddable Python 3.12 with pre-installed `numpy`, `pandas`, `matplotlib`, `scipy`, `scikit-learn`, and `openpyxl`.
- `workspace/` — Pre-seeded sample datasets (`retail_sales.csv`, `sensor_telemetry.csv`, `startup_metrics.csv`).

### Features
- **Open-Weights Model Hub**: One-click download of quantized `Qwen2.5-Coder` GGUF models (`0.5B`, `1.5B`, `3B`, `7B`) from Hugging Face with resume support, or load any local `.gguf` file in `models/`, or connect to local **Ollama** (`127.0.0.1:11434`).
- **Smart Dataset Loader & Schema Inspector**: Upload CSV, TSV, JSON, or XLSX files with automatic encoding, delimiter, multi-sheet Excel, and metadata-header detection plus BOM/whitespace cleanup via `load_dataset('<filename>')`.
- **Auto-Run & Self-Healing Sandbox**: Automatically runs generated Python code, captures `matplotlib` charts to PNG, adds `KeyError` column diagnostics, and feeds tracebacks + exact columns back to the local model for automatic repair.

---

## Linux Application (`linux/`)

### Included Components
- `pypulse-analytics-ai` — Native Linux x86_64 Go server & desktop launcher (opens Chromium/Chrome/Brave/Edge `--app` window or `xdg-open` when `DISPLAY`/`WAYLAND_DISPLAY` is set).
- `engine/llama/llama-server` — Stripped Linux x86_64 `llama.cpp` (`b13791`) binary built with `LLAMA_OPENSSL=OFF` and OpenMP (AVX2-enabled, links only standard system libraries).
- `runtime/python_runner.py` — Smart dataset loader, schema inspector, and sandboxed Python 3 execution runner with automatic `matplotlib` PNG capture and `KeyError` hints.
- `setup_runtime.sh` (`pypulse-setup-python` in `.deb` installs) — Creates a user-local Python virtual environment at `~/.local/share/pypulse-analytics-ai/venv` and installs `numpy`, `pandas`, `matplotlib`, `scipy`, `scikit-learn`, and `openpyxl`.
- Automatic writable data directory selection: uses the portable folder when writable, or `$XDG_DATA_HOME/pypulse-analytics-ai` (`~/.local/share/pypulse-analytics-ai`) when installed system-wide via `.deb` in `/opt/pypulse-analytics-ai`.

### Install on Linux
```bash
# Option A: Debian / Ubuntu (.deb)
sudo dpkg -i pypulse-analytics-ai_1.1.0_amd64.deb
pypulse-setup-python        # optional if numpy/pandas/matplotlib are not installed
pypulse-analytics-ai

# Option B: Portable tarball (any x86_64 Linux distro)
tar -xzf PyPulseAnalyticsAI-Linux-x64.tar.gz -C pypulse-linux
cd pypulse-linux
./setup_runtime.sh          # optional if numpy/pandas/matplotlib are not installed
./pypulse-analytics-ai
```

---

## Android Application (`android/`)

### Included Components
- **Kotlin + Jetpack Compose (Material 3)** UI (`Agent`, `Sandbox`, `Datasets`, `Models`, and top-bar **OTA** updates dialog).
- **Native `llama.cpp` JNI Engine (`libllama_jni.so`)**: Compiled from `third_party/llama.cpp` (`b13791`) for `arm64-v8a` with dynamic ARM CPU variants (`GGML_CPU_ALL_VARIANTS=ON`).
- **Embedded Python 3.12 Runtime (Chaquopy 17.2.0)**: Bundles Android-native `numpy`, `pandas`, and `matplotlib` right inside the APK for on-device analytics execution and chart rendering.

### Model Sizing on Mobile
- `Qwen2.5-Coder 0.5B Instruct (Q4_K_M)` (~398 MB) — recommended for phones with 4 GB+ RAM.
- `Qwen2.5-Coder 1.5B Instruct (Q4_K_M)` (~986 MB) — for 6 GB+ RAM devices.
- `Qwen2.5-Coder 3B Instruct (Q4_K_M)` (~1.93 GB) — for 8 GB+ RAM devices.
- Optionally connect over Wi-Fi to a laptop running Ollama or `DataAnalyticsAI.exe --lan` / `pypulse-analytics-ai --lan`.

---

## Building & Publishing OTA Updates

```bash
# Windows (runs Go tests, cross-compiles .exe, builds portable ZIP and NSIS Setup.exe)
./windows/build_windows.sh

# Linux (runs Go tests, builds llama-server & Go binary, packages .tar.gz and .deb)
./linux/build_linux.sh

# Android (runs JUnit tests and builds signed release APK)
cd android && ANDROID_HOME=/opt/android-sdk gradle testDebugUnitTest assembleRelease

# Publish binaries + immutable-SHA ota/manifest.json to GitHub `releases` branch
./scripts/publish_ota.sh --version 1.1.0 --version-code 2 --notes "Describe changes here"
```
