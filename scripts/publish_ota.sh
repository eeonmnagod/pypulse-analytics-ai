#!/usr/bin/env bash
set -euo pipefail

# Publishes built Windows, Linux, and Android deliverables to the GitHub `releases`
# branch and writes an immutable-SHA OTA manifest at `ota/manifest.json`.
#
# Usage:
#   ./scripts/publish_ota.sh --version 1.1.0 --version-code 2 --notes "Release notes"

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DIST_DIR="$REPO_ROOT/dist"
OWNER_REPO="${OWNER_REPO:-eeonmnagod/pypulse-analytics-ai}"
VERSION=""
VERSION_CODE=""
NOTES=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version) VERSION="$2"; shift 2 ;;
    --version-code) VERSION_CODE="$2"; shift 2 ;;
    --notes) NOTES="$2"; shift 2 ;;
    *) echo "Unknown arg: $1" >&2; exit 2 ;;
  esac
done

if [[ -z "$VERSION" || -z "$VERSION_CODE" ]]; then
  echo "Usage: $0 --version <X.Y.Z> --version-code <INT> [--notes <TEXT>]" >&2
  exit 2
fi
if [[ -z "$NOTES" ]]; then
  NOTES="PyPulse Analytics AI v${VERSION}"
fi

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

WT="/tmp/pypulse-ota-releases-wt"
rm -rf "$WT"
git -C "$REPO_ROOT" worktree add "$WT" releases
trap 'rm -rf "$WT"; git -C "$REPO_ROOT" worktree prune' EXIT

mkdir -p "$WT/downloads" "$WT/ota"
cp -f "$WIN_EXE" "$WT/downloads/DataAnalyticsAI-Windows-Setup.exe"
cp -f "$LNX_DEB" "$WT/downloads/$(basename "$LNX_DEB")"
cp -f "$LNX_TAR" "$WT/downloads/PyPulseAnalyticsAI-Linux-x64.tar.gz"
cp -f "$AND_APK" "$WT/downloads/PyPulseAnalyticsAI-android.apk"

git -C "$WT" add -f \
  "downloads/DataAnalyticsAI-Windows-Setup.exe" \
  "downloads/$(basename "$LNX_DEB")" \
  "downloads/PyPulseAnalyticsAI-Linux-x64.tar.gz" \
  "downloads/PyPulseAnalyticsAI-android.apk"

if ! git -C "$WT" diff --cached --quiet; then
  git -C "$WT" commit -m "Publish v${VERSION} (code ${VERSION_CODE}) binaries"
fi
BIN_SHA="$(git -C "$WT" rev-parse HEAD)"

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
git -C "$WT" commit -m "Update OTA manifest to v${VERSION} (code ${VERSION_CODE})"
git -C "$WT" push origin releases

echo "OTA published! Manifest URL: https://raw.githubusercontent.com/${OWNER_REPO}/releases/ota/manifest.json"
echo "Binary commit SHA: ${BIN_SHA}"
