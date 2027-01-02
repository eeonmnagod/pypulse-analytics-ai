# PyPulse Analytics AI

Offline, local open-weights **Data Analytics, Utility Load-Survey & Scientific Computing AI Agent** built for **Windows (x64)**, **Linux (x64)**, and **Android (ARM64)**.

> **Scope & Model Note**: These apps do not train a frontier model from scratch (which requires multi-GPU/TPU clusters). Instead, they run **pre-trained open-weights coding models** locally via **`llama.cpp`** (with optional Ollama / LAN server support) paired with a local **Python 3 Data Analytics Sandbox** (`numpy`, `pandas`, `matplotlib`, `openpyxl`, `utility_analytics`, and `scipy`/`scikit-learn` on desktop).

---

## Downloads (Direct GitHub Links)

- **Windows Installer (`DataAnalyticsAI-Windows-Setup.exe`)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/DataAnalyticsAI-Windows-Setup.exe
- **Linux Debian/Ubuntu Package (`pypulse-analytics-ai_1.2.0_amd64.deb`)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/pypulse-analytics-ai_1.2.0_amd64.deb
- **Linux Portable Archive (`PyPulseAnalyticsAI-Linux-x64.tar.gz`)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/PyPulseAnalyticsAI-Linux-x64.tar.gz
- **Android APK (`PyPulseAnalyticsAI-android.apk` — ARM64, Android 8.0+)**:
  https://github.com/eeonmnagod/pypulse-analytics-ai/raw/releases/downloads/PyPulseAnalyticsAI-android.apk
- **Full Binary OTA Manifest (`ota/manifest.json`)**:
  https://raw.githubusercontent.com/eeonmnagod/pypulse-analytics-ai/releases/ota/manifest.json
- **Lightweight Hot-Patch OTA Manifest (`ota/hotpatch.json`)**:
  https://raw.githubusercontent.com/eeonmnagod/pypulse-analytics-ai/releases/ota/hotpatch.json

*(Local builds in `dist/` also include the portable `DataAnalyticsAI-Windows-x64.zip` and hot-patch bundles `hotpatch-desktop.tar.gz` / `hotpatch-android.zip`.)*

---

## What's New in `v1.2.0` (`versionCode = 3`)

- **Utility Load Profile & Indian TOD/TOU Analytics (`utility_analytics.py`)**:
  - Smart header detection for report exports with merged metadata banners (e.g., `Report Download DateTime`).
  - Automatic **reverse-chronological timestamp sorting** (`Meter time` sorted ascending before interval/diff math), `15`/`30`/`60`-min interval detection, and cumulative-vs-interval energy detection.
  - Editable **Indian TOD slot presets** (default: **Peak** `06:00–10:00` & `18:00–22:00`, **Normal** `10:00–18:00`, **Off-Peak** `22:00–06:00`), persisted locally across restarts.
  - Joins **`Feeder Master Information`** (`Feeder code` ↔ `Msn` ↔ `Mf`, `Current(i-mf)`, `Voltage(v-mf)`, Substation, Feeder Name, Voltage Level). Scales values to **primary units by default (`× Mf`)**, with a toggle to include raw secondary meter readings.
  - Exports full feeder reports as multi-sheet **`.xlsx`**, summary **`.json`**, and matplotlib **`.png`** charts (Load Profile with MD marker, 24h TOU profile, Daily kWh/LF & phase currents) with missing-interval and zero-phase current (`Ir=0`) alerts — plus editable Python code loaded right into the Sandbox Editor.
- **Google Drive OAuth 2.0 Sign-In & MSN / Feeder Code Lookup** (Windows, Linux & Android):
  - Standard **OAuth 2.0 PKCE (`S256`) loopback sign-in** using your own Google Cloud Desktop OAuth Client ID (read-only `drive.readonly` scope; **no credentials are hardcoded or committed in this repo**).
  - Pre-filled folder ID (`1Z4ANKI3rslUDfPkbTlgHnLAnjVl8rqoj`), syncs & indexes `Feeder Master Information*.xlsx` locally for instant Feeder Code / MSN / Substation search, then runs targeted Drive `fullText` queries (never downloads all 10,000+ files at once) to fetch only matching `.xlsx` files and generate the full report.
- **Expanded Preset Model Hub & Qwen3 Auto Mode**:
  - Added preset catalog entries for **`Phi-4-mini`**, **`Gemma 3 1B`**, **`Gemma 3 4B`** (desktop), **`Qwen3 1.7B`**, and **`Qwen3 4B`** (desktop). *(CPU-only builds; preset catalog only.)*
  - **Qwen3 auto mode**: automatically selects **Thinking** mode on `4B+` desktop models and **Fast (`/no_think`)** mode on mobile & `≤1.7B` models, stripping `<think>...</think>` blocks before extracting Python code.
- **`.xlsx` Support on Android & `.csv/.tsv/.json/.xlsx` Standardization**:
  - Bundles pure-Python **`openpyxl 3.1.5`** + **`et_xmlfile 2.0.0`** inside the Android APK.
  - Drops legacy binary `.xls` support cleanly across all platforms (`.csv`, `.tsv`, `.json`, `.xlsx` only).
- **Lightweight Hot-Patch OTA (`releases/ota/hotpatch.json`)**:
  - Silently checks & downloads UI/Python hot-patches on startup, verifies **SHA-256** and runs Python syntax verification (`py_compile`), shows a **"Reload to Apply"** toast/banner, and auto-rolls back on error.
- **Parity Polish**: Added **New Chat** and dataset **Delete** controls on Android and aligned Windows auto-fix prompts with Linux schema hints.

---

## GitHub OTA Auto-Updates (Windows, Linux & Android)

All three platforms check two GitHub-hosted manifests on startup (with GitHub REST Contents API fallback):

1. **Full Binary OTA (`releases/ota/manifest.json`)** — SHA-256 verified upgrades:
   - **Windows (`DataAnalyticsAI-Windows-Setup.exe`)**: Launches silent NSIS upgrade (`/S /D=<installDir>`), preserving user `models/`, `workspace/`, and `outputs/`.
   - **Linux Portable (`.tar.gz`)**: Replaces binaries/runtime in place (preserving `models/`, `workspace/`, `outputs/`, `venv/`) and restarts.
   - **Linux Debian/Ubuntu (`.deb`)**: Launches `pkexec dpkg -i <deb>` on desktop sessions (or prints `sudo dpkg -i`).
   - **Android (`.apk`)**: Launches native Android `FileProvider` package installer.
2. **Hot-Patch OTA (`releases/ota/hotpatch.json`)** — small web/Python updates (`desktop`: `web/*`, `python_runner.py`, `utility_analytics.py`; `android`: `analytics_runner.py`, `utility_analytics.py`) with SHA-256 check, `py_compile` verification, **"Reload to Apply"** prompt, and rollback support.

---

## Setting Up Google Drive OAuth Sign-In

Because this repository is public, **no Google OAuth Client ID/Secret is bundled**:

1. Open Google Cloud Console → create/select a project → enable **Google Drive API**.
2. Go to **APIs & Services → Credentials → Create Credentials → OAuth client ID → Desktop app**.
3. Open **Google Drive** (desktop) or the **Utility** tab (Android) in PyPulse Analytics AI, paste your **Client ID** (and optional Client Secret if issued), leave or set the Drive Folder ID (`1Z4ANKI3rslUDfPkbTlgHnLAnjVl8rqoj`), click **Save**, then **Sign in with Google**.
4. Click **Sync Feeder Master** once to cache the Feeder Code ↔ MSN ↔ MF lookup table locally, then search any Feeder Code or MSN to generate a full report.

---

## Building & Publishing OTA Updates

```bash
# Windows (runs Go tests, cross-compiles .exe, builds portable ZIP and NSIS Setup.exe)
./windows/build_windows.sh

# Linux (runs Go tests, builds llama-server & Go binary, packages .tar.gz and .deb)
./linux/build_linux.sh

# Android (runs JUnit tests and builds signed release APK)
cd android && ANDROID_HOME=/opt/android-sdk gradle --offline testDebugUnitTest assembleRelease

# Publish full binaries + immutable-SHA manifest.json & hotpatch.json
./scripts/publish_ota.sh --version 1.2.0 --version-code 3 --patch-version 1 --notes "v1.2.0 release"

# Publish a lightweight UI/Python hot-patch only (no binary rebuild needed)
./scripts/publish_ota.sh --hotpatch-only --version 1.2.0 --version-code 3 --patch-version 2 --notes "Hotfix"
```
