#!/usr/bin/env bash
# 把一个未签名的 .app 打包成 Sideloadly / AltStore 可识别的 .ipa。
# 用法：scripts/package-unsigned-ipa.sh <ASDesk.app> [输出.ipa]
set -euo pipefail

APP="${1:-}"
OUT="${2:-$PWD/ASDesk-unsigned.ipa}"

if [[ -z "$APP" ]]; then
  echo "用法：$0 <ASDesk.app> [输出.ipa]" >&2
  exit 1
fi
if [[ ! -d "$APP" ]]; then
  echo "找不到 App 目录：$APP" >&2
  exit 1
fi

APP="$(cd "$(dirname "$APP")" && pwd)/$(basename "$APP")"
APP_DIR="$(basename "$APP")"
APP_NAME="${APP_DIR%.app}"
if [[ "$APP_DIR" != *.app ]]; then
  echo "App 目录必须以 .app 结尾：$APP" >&2
  exit 1
fi

OUT_DIR="$(cd "$(dirname "$OUT")" 2>/dev/null && pwd || true)"
if [[ -z "$OUT_DIR" ]]; then
  mkdir -p "$(dirname "$OUT")"
  OUT_DIR="$(cd "$(dirname "$OUT")" && pwd)"
fi
OUT="$OUT_DIR/$(basename "$OUT")"

if [[ ! -f "$APP/Info.plist" ]]; then
  echo "App 缺少 Info.plist：$APP" >&2
  exit 1
fi
if [[ ! -f "$APP/$APP_NAME" ]]; then
  echo "App 缺少可执行文件：$APP/$APP_NAME" >&2
  exit 1
fi

WORK="$(mktemp -d "${TMPDIR:-/tmp}/asdesk-ipa.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

mkdir -p "$WORK/Payload"
# 必须保留 .app 后缀。Sideloadly / ideviceinstaller 只认
# Payload/<Name>.app/Info.plist，Payload/<Name> 会报 no_app_root。
cp -R "$APP" "$WORK/Payload/$APP_DIR"
rm -f "$OUT"
(
  cd "$WORK"
  zip -qry "$OUT" Payload
)

if [[ ! -f "$OUT" ]]; then
  echo "IPA 打包失败：$OUT" >&2
  exit 1
fi
IPA_ENTRIES="$(unzip -Z1 "$OUT")"
if ! grep -Fxq "Payload/$APP_DIR/Info.plist" <<< "$IPA_ENTRIES"; then
  echo "IPA 结构不正确，缺少 Payload/$APP_DIR/Info.plist" >&2
  exit 1
fi
echo "已生成无签名 IPA：$OUT"
du -sh "$OUT" | awk '{print "大小：" $1}'
