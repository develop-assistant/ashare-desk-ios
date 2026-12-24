#!/usr/bin/env bash
# 在 macOS/Linux 上验证纯 Go 内核，不需要 Xcode 或 iOS SDK。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT/core"
bash "$ROOT/scripts/check-version.sh"

UNFORMATTED="$(gofmt -l .)"
if [[ -n "$UNFORMATTED" ]]; then
  echo "以下 Go 文件未格式化："
  echo "$UNFORMATTED"
  echo "运行：gofmt -w ."
  exit 1
fi

echo "==> go vet ./..."
go vet ./...
echo "==> go test ./..."
go test ./...
echo "==> go build ./..."
go build ./...
echo "==> CLI smoke"
go run ./cmd/deskcli -data "${TMPDIR:-/tmp}/asdesk-smoke-$$" status
echo "Go 内核验证通过。"
