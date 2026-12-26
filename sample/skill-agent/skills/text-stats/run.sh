#!/usr/bin/env bash
# 從 stdin 讀文字，輸出 bytes / words / sha256 前 12 碼。
set -euo pipefail

text="$(cat)"
echo "bytes=$(printf '%s' "${text}" | wc -c | tr -d ' ')"
echo "words=$(printf '%s' "${text}" | wc -w | tr -d ' ')"
echo "sha256=$(printf '%s' "${text}" | shasum -a 256 | cut -c1-12)"
