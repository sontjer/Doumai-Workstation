#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
OUT_DIR="$ROOT_DIR/release"
mkdir -p "$OUT_DIR"

echo "[1/3] Building modern React frontend..."
cd "$ROOT_DIR"
npm install --no-audit --no-fund
npm run build

echo "[2/3] Embedding frontend dist/ into go-backend/web/..."
rm -rf "$ROOT_DIR/go-backend/web"
mkdir -p "$ROOT_DIR/go-backend/web"
cp -R "$ROOT_DIR/dist/." "$ROOT_DIR/go-backend/web/"

echo "[3/3] Compiling standalone Go single-file executable..."
cd "$ROOT_DIR/go-backend"
go mod tidy

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
OUT_BIN="$OUT_DIR/doupulse-${OS}-${ARCH}"
go build -ldflags="-s -w" -o "$OUT_BIN" .

echo ""
echo "Done! Standalone executable created:"
echo "  $OUT_BIN"
echo "Double-click or run '$OUT_BIN' — no Node.js or dist folder required."
