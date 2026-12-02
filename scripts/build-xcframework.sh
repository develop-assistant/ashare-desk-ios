#!/usr/bin/env bash
# 把 core/mobile 编译成 iOS 设备 + 模拟器通用的 Mobile.xcframework。
# 需要 macOS、Xcode（不是只有 Command Line Tools）和 gomobile。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/ios/Frameworks/Mobile.xcframework"
TMP="$ROOT/ios/Frameworks/.build/Mobile.xcframework"

if [[ "${ASDESK_SKIP_GO:-0}" == "1" ]]; then
  if [[ -d "$OUT" ]]; then
    echo "ASDESK_SKIP_GO=1，使用已有 $OUT"
    exit 0
  fi
  echo "ASDESK_SKIP_GO=1 但 $OUT 不存在" >&2
  exit 1
fi

# make / 非登录 shell 的 PATH 往往不包含 Homebrew 和 Go 的 bin。
for candidate in /opt/homebrew/bin /usr/local/bin /usr/local/go/bin; do
  if [[ -d "$candidate" ]]; then
    export PATH="$candidate:$PATH"
  fi
done
if command -v go >/dev/null 2>&1; then
  export PATH="$(go env GOPATH)/bin:$PATH"
fi

if ! command -v go >/dev/null 2>&1; then
  echo "没有找到 go。先安装 Go：https://go.dev/dl/" >&2
  exit 1
fi
if ! command -v xcrun >/dev/null 2>&1 || ! xcrun --sdk iphoneos --show-sdk-path >/dev/null 2>&1; then
  echo "没有找到完整的 Xcode / iOS SDK。gomobile iOS 绑定必须安装 Xcode，并运行：" >&2
  echo "  sudo xcode-select -s /Applications/Xcode.app/Contents/Developer" >&2
  exit 1
fi

if ! command -v gomobile >/dev/null 2>&1; then
  if [[ -d "$OUT" ]]; then
    echo "警告：没有找到 gomobile，继续使用已有 $OUT。" >&2
    echo "源码改动后要重新绑定，请安装：go install golang.org/x/mobile/cmd/gomobile@latest" >&2
    exit 0
  fi
  echo "没有找到 gomobile。安装命令：" >&2
  echo "  go install golang.org/x/mobile/cmd/gomobile@latest" >&2
  echo "  export PATH=\"\$(go env GOPATH)/bin:\$PATH\"" >&2
  echo "  gomobile init" >&2
  exit 1
fi

echo "==> 绑定 Go 内核到 iOS / iOS Simulator"
echo "    $ROOT/core/mobile -> $OUT"
rm -rf "$TMP"
mkdir -p "$(dirname "$TMP")"
cd "$ROOT/core"

echo "==> 检查 Go 模块（当前 gomobile 需要 golang.org/x/mobile）"
go mod download

# -prefix AS 让 Swift 使用 ASMobileMobile / ASMobileNewMobile，
# 避免与系统 Mobile 名称冲突。Swift 类名 = 前缀 + 包名 + 类型名。
gomobile bind \
  -target=ios,iossimulator \
  -prefix AS \
  -o "$TMP" \
  ./mobile

rm -rf "$OUT"
mv "$TMP" "$OUT"
rmdir "$(dirname "$TMP")" 2>/dev/null || true
echo "==> 完成：$OUT"
