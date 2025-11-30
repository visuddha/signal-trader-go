#!/usr/bin/env bash
set -euo pipefail

OUT_DIR="./lambda-asset"
echo "Building lambda bootstrap into ${OUT_DIR} ..."
rm -rf "${OUT_DIR}"
mkdir -p "${OUT_DIR}"

# Build a static linux binary named 'bootstrap' (required for provided runtime)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags='-s -w' -o "${OUT_DIR}/bootstrap" main.go
chmod +x "${OUT_DIR}/bootstrap"
echo "Built ${OUT_DIR}/bootstrap"
