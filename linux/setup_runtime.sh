#!/usr/bin/env bash
set -euo pipefail

DATA_DIR="${XDG_DATA_HOME:-$HOME/.local/share}/pypulse-analytics-ai"
VENV_DIR="$DATA_DIR/venv"

if ! command -v python3 >/dev/null 2>&1; then
  echo "Error: python3 is not installed. Install Python 3.10+ first (e.g. sudo apt install python3 python3-venv python3-pip)." >&2
  exit 1
fi

echo "Creating PyPulse Python analytics environment at: $VENV_DIR"
mkdir -p "$DATA_DIR"

if ! python3 -m venv "$VENV_DIR"; then
  echo "" >&2
  echo "Failed to create virtual environment." >&2
  echo "On Ubuntu/Debian run: sudo apt install python3-venv python3-pip" >&2
  echo "On Fedora run:        sudo dnf install python3-pip" >&2
  echo "On Arch run:          sudo pacman -S python python-pip" >&2
  exit 1
fi

"$VENV_DIR/bin/python3" -m pip install --upgrade pip
"$VENV_DIR/bin/pip" install numpy pandas matplotlib scipy scikit-learn openpyxl

echo ""
echo "Done! PyPulse Analytics AI will automatically detect $VENV_DIR/bin/python3."
echo "You can now launch: pypulse-analytics-ai"
