#!/usr/bin/env bash
set -euo pipefail

# Publishes built Windows, Linux, and Android deliverables AND lightweight web/Python
# hot-patch bundles to the GitHub `releases` branch with immutable-SHA manifests:
#   - ota/manifest.json (full binaries)
#   - ota/hotpatch.json (lightweight UI + Python patches)
#
# Usage:
#   ./scripts/publish_ota.sh --version 1.2.0 --version-code 3 --patch-version 1 --notes "Release notes"
#   ./scripts/publish_ota.sh --hotpatch-only --version 1.2.0 --version-code 3 --patch-version 2 --notes "Hotfix"

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DIST_DIR="$REPO_ROOT/dist"
OWNER_REPO="${OWNER_REPO:-eeonmnagod/pypulse-analytics-ai}"
VERSION=""
VERSION_CODE=""
PATCH_VERSION="1"
NOTES=""
HOTPATCH_ONLY=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version) VERSION="$2"; shift 2 ;;
    --version-code) VERSION_CODE="$2"; shift 2 ;;
    --patch-version) PATCH_VERSION="$2"; shift 2 ;;
    --notes) NOTES="$2"; shift 2 ;;
    --hotpatch-only) HOTPATCH_ONLY=1; shift 1 ;;
    *) echo "Unknown arg: $1" >&2; exit 2 ;;
  esac
done

if [[ -z "$VERSION" || -z "$VERSION_CODE" ]]; then
  echo "Usage: $0 [--hotpatch-only] --version <X.Y.Z> --version-code <INT> [--patch-version <INT>] [--notes <TEXT>]" >&2
  exit 2
fi
if [[ -z "$NOTES" ]]; then
  NOTES="PyPulse Analytics AI v${VERSION}"
fi

# Always build fresh hot-patch bundles
HP_TMP="$(mktemp -d /tmp/pypulse-hotpatch-XXXXXX)"
cleanup() {
  rm -rf "$HP_TMP" "$WT"
  git -C "$REPO_ROOT" worktree prune >/dev/null 2>&1 || true
}
WT="/tmp/pypulse-ota-releases-wt"
trap cleanup EXIT

mkdir -p "$HP_TMP/desktop/web" "$HP_TMP/android" "$DIST_DIR"
cp -f "$REPO_ROOT/windows/web/"* "$HP_TMP/desktop/web/"
cp -f "$REPO_ROOT/windows/python_runner.py" "$HP_TMP/desktop/python_runner.py"
cp -f "$REPO_ROOT/shared/utility_analytics.py" "$HP_TMP/desktop/utility_analytics.py"
tar -C "$HP_TMP/desktop" -czf "$DIST_DIR/hotpatch-desktop.tar.gz" web python_runner.py utility_analytics.py

cp -f "$REPO_ROOT/android/app/src/main/python/analytics_runner.py" "$HP_TMP/android/analytics_runner.py"
cp -f "$REPO_ROOT/shared/utility_analytics.py" "$HP_TMP/android/utility_analytics.py"
python3 - "$HP_TMP/android" "$DIST_DIR/hotpatch-android.zip" <<'PY'
import os, sys, zipfile
src_dir, out_zip = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(out_zip, "w", compression=zipfile.ZIP_DEFLATED) as z:
    for fn in sorted(os.listdir(src_dir)):
        if fn.endswith(".py"):
            z.write(os.path.join(src_dir, fn), fn)
PY

rm -rf "$WT"
git -C "$REPO_ROOT" worktree add "$WT" releases
mkdir -p "$WT/downloads" "$WT/ota"

cp -f "$DIST_DIR/hotpatch-desktop.tar.gz" "$WT/downloads/hotpatch-desktop.tar.gz"
cp -f "$DIST_DIR/hotpatch-android.zip" "$WT/downloads/hotpatch-android.zip"
git -C "$WT" add -f downloads/hotpatch-desktop.tar.gz downloads/hotpatch-android.zip

if [[ "$HOTPATCH_ONLY" -eq 0 ]]; then
  WIN_EXE="$DIST_DIR/DataAnalyticsAI-Windows-Setup.exe"
  LNX_DEB="$DIST_DIR/pypulse-analytics-ai_${VERSION}_amd64.deb"
  LNX_TAR="$DIST_DIR/PyPulseAnalyticsAI-Linux-x64.tar.gz"
  AND_APK="$DIST_DIR/PyPulseAnalyticsAI-android.apk"

  for f in "$WIN_EXE" "$LNX_DEB" "$LNX_TAR" "$AND_APK"; do
    if [[ ! -f "$f" ]]; then
      echo "Missing deliverable: $f" >&2
      exit 1
    fi
  done

  cp -f "$WIN_EXE" "$WT/downloads/DataAnalyticsAI-Windows-Setup.exe"
  cp -f "$LNX_DEB" "$WT/downloads/$(basename "$LNX_DEB")"
  cp -f "$LNX_TAR" "$WT/downloads/PyPulseAnalyticsAI-Linux-x64.tar.gz"
  cp -f "$AND_APK" "$WT/downloads/PyPulseAnalyticsAI-android.apk"

  git -C "$WT" add -f \
    "downloads/DataAnalyticsAI-Windows-Setup.exe" \
    "downloads/$(basename "$LNX_DEB")" \
    "downloads/PyPulseAnalyticsAI-Linux-x64.tar.gz" \
    "downloads/PyPulseAnalyticsAI-android.apk"
fi

if ! git -C "$WT" diff --cached --quiet; then
  if [[ "$HOTPATCH_ONLY" -eq 1 ]]; then
    git -C "$WT" commit -m "Publish hot-patch #${PATCH_VERSION} for v${VERSION}"
  else
    git -C "$WT" commit -m "Publish v${VERSION} (code ${VERSION_CODE}, patch ${PATCH_VERSION}) binaries"
  fi
fi
BIN_SHA="$(git -C "$WT" rev-parse HEAD)"

python3 - "$WT/ota/hotpatch.json" "$OWNER_REPO" "$BIN_SHA" "$VERSION" "$VERSION_CODE" "$PATCH_VERSION" "$NOTES" \
  "$DIST_DIR/hotpatch-desktop.tar.gz" "$DIST_DIR/hotpatch-android.zip" <<'PY'
import datetime, hashlib, json, os, sys
out_path, owner_repo, bin_sha, ver, ver_code, patch_ver, notes, desk_pkg, and_pkg = sys.argv[1:]

def meta(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    fn = os.path.basename(path)
    return {
        "fileName": fn,
        "url": f"https://raw.githubusercontent.com/{owner_repo}/{bin_sha}/downloads/{fn}",
        "sizeBytes": os.path.getsize(path),
        "sha256": h.hexdigest(),
    }

hp = {
    "schemaVersion": 1,
    "appVersion": ver,
    "patchVersion": int(patch_ver),
    "minBinaryVersionCode": int(ver_code),
    "updatedAt": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "notes": notes,
    "platforms": {
        "desktop": meta(desk_pkg),
        "android": meta(and_pkg),
    },
}
with open(out_path, "w", encoding="utf-8") as f:
    json.dump(hp, f, indent=2)
    f.write("\n")
print(json.dumps(hp, indent=2))
PY
git -C "$WT" add -f ota/hotpatch.json

if [[ "$HOTPATCH_ONLY" -eq 0 ]]; then
  python3 - "$WT/ota/manifest.json" "$OWNER_REPO" "$BIN_SHA" "$VERSION" "$VERSION_CODE" "$NOTES" \
    "$WIN_EXE" "$LNX_DEB" "$LNX_TAR" "$AND_APK" <<'PY'
import datetime, hashlib, json, os, sys
out_path, owner_repo, bin_sha, ver, ver_code, notes, win_exe, lnx_deb, lnx_tar, and_apk = sys.argv[1:]

def meta(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    fn = os.path.basename(path)
    return {
        "version": ver,
        "versionCode": int(ver_code),
        "fileName": fn,
        "url": f"https://raw.githubusercontent.com/{owner_repo}/{bin_sha}/downloads/{fn}",
        "sizeBytes": os.path.getsize(path),
        "sha256": h.hexdigest(),
        "notes": notes,
    }

manifest = {
    "schemaVersion": 1,
    "channel": "stable",
    "updatedAt": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "platforms": {
        "windows": meta(win_exe),
        "linux_deb": meta(lnx_deb),
        "linux_tar": meta(lnx_tar),
        "android": meta(and_apk),
    },
}
with open(out_path, "w", encoding="utf-8") as f:
    json.dump(manifest, f, indent=2)
    f.write("\n")
print(json.dumps(manifest, indent=2))
PY
  git -C "$WT" add -f ota/manifest.json
  git -C "$WT" commit -m "Update OTA manifest & hotpatch to v${VERSION} (code ${VERSION_CODE}, patch ${PATCH_VERSION})"
else
  git -C "$WT" commit -m "Update hotpatch manifest to patch #${PATCH_VERSION} (v${VERSION})"
fi

git -C "$WT" push origin releases
echo "Published! Commit SHA: ${BIN_SHA}"
echo "Hot-patch URL: https://raw.githubusercontent.com/${OWNER_REPO}/releases/ota/hotpatch.json"
if [[ "$HOTPATCH_ONLY" -eq 0 ]]; then
  echo "Manifest URL : https://raw.githubusercontent.com/${OWNER_REPO}/releases/ota/manifest.json"
fi
