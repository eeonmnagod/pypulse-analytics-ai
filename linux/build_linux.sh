#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

echo "[1/5] Running Go unit and integration tests..."
go test -v ./...

echo "[2/5] Compiling native Linux x86_64 binary..."
rm -rf staging deb_staging
mkdir -p staging/engine/llama staging/runtime staging/workspace staging/models staging/outputs ../dist
cp -f embed_data/*.csv staging/workspace/
cp -f python_runner.py staging/runtime/python_runner.py
cp -f utility_analytics.py staging/runtime/utility_analytics.py
cp -f setup_runtime.sh staging/setup_runtime.sh
cp -f icon.svg staging/icon.svg
cp -f pypulse-analytics-ai.desktop staging/pypulse-analytics-ai.desktop
chmod +x staging/setup_runtime.sh

GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o staging/pypulse-analytics-ai .
chmod +x staging/pypulse-analytics-ai
file staging/pypulse-analytics-ai

echo "[3/5] Preparing llama-server binary..."
LLAMA_BUILD_DIR="${LLAMA_BUILD_DIR:-/tmp/llama-linux-build}"
LLAMA_BIN="$LLAMA_BUILD_DIR/bin/llama-server"
if [[ ! -x "$LLAMA_BIN" ]]; then
  echo "Building llama-server from ../third_party/llama.cpp ..."
  cmake -S ../third_party/llama.cpp -B "$LLAMA_BUILD_DIR" -G Ninja \
    -DCMAKE_BUILD_TYPE=Release \
    -DBUILD_SHARED_LIBS=OFF \
    -DLLAMA_OPENSSL=OFF \
    -DLLAMA_BUILD_TESTS=OFF \
    -DLLAMA_BUILD_EXAMPLES=OFF \
    -DLLAMA_BUILD_COMMON=ON \
    -DLLAMA_BUILD_SERVER=ON \
    -DGGML_NATIVE=OFF \
    -DGGML_LLAMAFILE=OFF \
    -DGGML_OPENMP=ON \
    -DCMAKE_EXE_LINKER_FLAGS="-Wl,-rpath,\$ORIGIN"
  cmake --build "$LLAMA_BUILD_DIR" --target llama-server -j"$(nproc)"
fi
cp -f "$LLAMA_BIN" staging/engine/llama/llama-server
chmod +x staging/engine/llama/llama-server
strip --strip-unneeded staging/engine/llama/llama-server || true
ls -lh staging/engine/llama/llama-server

# Bundle any non-system shared libs if dynamic build was used
if ldd staging/engine/llama/llama-server | grep -q "$LLAMA_BUILD_DIR"; then
  ldd staging/engine/llama/llama-server | awk '/=> \// {print $3}' | grep "$LLAMA_BUILD_DIR" | while read -r lib; do
    cp -L "$lib" staging/engine/llama/
  done
fi

echo "[4/5] Creating portable Linux x64 tarball..."
rm -f ../dist/PyPulseAnalyticsAI-Linux-x64.tar.gz
tar -C staging -czf ../dist/PyPulseAnalyticsAI-Linux-x64.tar.gz \
  pypulse-analytics-ai engine runtime workspace models outputs setup_runtime.sh icon.svg pypulse-analytics-ai.desktop
ls -lh ../dist/PyPulseAnalyticsAI-Linux-x64.tar.gz

echo "[5/5] Building Debian/Ubuntu .deb package..."
PKG_VER="1.2.0"
DEB_DIR="deb_staging"
mkdir -p "$DEB_DIR/DEBIAN" \
  "$DEB_DIR/opt/pypulse-analytics-ai" \
  "$DEB_DIR/usr/bin" \
  "$DEB_DIR/usr/share/applications" \
  "$DEB_DIR/usr/share/icons/hicolor/scalable/apps"

cp -a staging/pypulse-analytics-ai staging/engine staging/runtime staging/setup_runtime.sh "$DEB_DIR/opt/pypulse-analytics-ai/"
cp -f icon.svg "$DEB_DIR/usr/share/icons/hicolor/scalable/apps/pypulse-analytics-ai.svg"
cp -f pypulse-analytics-ai.desktop "$DEB_DIR/usr/share/applications/pypulse-analytics-ai.desktop"

cat > "$DEB_DIR/usr/bin/pypulse-analytics-ai" <<'EOF'
#!/usr/bin/env bash
exec /opt/pypulse-analytics-ai/pypulse-analytics-ai "$@"
EOF
chmod 755 "$DEB_DIR/usr/bin/pypulse-analytics-ai"

cat > "$DEB_DIR/usr/bin/pypulse-setup-python" <<'EOF'
#!/usr/bin/env bash
exec /opt/pypulse-analytics-ai/setup_runtime.sh "$@"
EOF
chmod 755 "$DEB_DIR/usr/bin/pypulse-setup-python"

INSTALLED_KB=$(du -sk "$DEB_DIR/opt" "$DEB_DIR/usr" | awk '{s+=$1} END {print s}')
cat > "$DEB_DIR/DEBIAN/control" <<EOF
Package: pypulse-analytics-ai
Version: ${PKG_VER}
Section: science
Priority: optional
Architecture: amd64
Installed-Size: ${INSTALLED_KB}
Depends: libc6, libstdc++6, libgomp1, python3 (>= 3.10)
Recommends: python3-venv, python3-pip, python3-numpy, python3-pandas, python3-matplotlib, python3-scipy, python3-sklearn, python3-openpyxl
Maintainer: PyPulse Analytics AI <https://github.com/eeonmnagod/pypulse-analytics-ai>
Description: Offline open-weights Data Analytics & Computing AI Agent
 PyPulse Analytics AI runs local pre-trained GGUF coding models via llama.cpp
 (with optional Ollama / OpenAI-compatible server support) paired with a local
 Python 3 data analytics sandbox for CSV/JSON/XLSX inspection, analysis, and
 matplotlib chart generation.
 .
 Run 'pypulse-setup-python' after install if Python analytics libraries are not
 already installed on your system.
EOF

cat > "$DEB_DIR/DEBIAN/postinst" <<'EOF'
#!/usr/bin/env bash
set -e
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor || true
fi
echo "PyPulse Analytics AI installed!"
echo "If pandas/numpy/matplotlib are not installed yet, run: pypulse-setup-python"
echo "Launch from your app menu or run: pypulse-analytics-ai"
EOF
chmod 755 "$DEB_DIR/DEBIAN/postinst"

rm -f ../dist/pypulse-analytics-ai_${PKG_VER}_amd64.deb
dpkg-deb --root-owner-group --build "$DEB_DIR" ../dist/pypulse-analytics-ai_${PKG_VER}_amd64.deb
ls -lh ../dist/pypulse-analytics-ai_${PKG_VER}_amd64.deb
dpkg-deb --info ../dist/pypulse-analytics-ai_${PKG_VER}_amd64.deb
