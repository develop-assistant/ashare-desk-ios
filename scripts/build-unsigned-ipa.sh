#!/usr/bin/env bash
# 在带完整 Xcode 的 macOS 上编译真机 App，并打包成未签名 IPA。
# 适合 GitHub Actions；也可以在本机有 Xcode 时手工运行。
#
# 环境变量：
#   BUNDLE_ID                 默认 com.example.asharedesk，免费签名前请改成全局唯一值
#   CONFIGURATION             默认 Release
#   MARKETING_VERSION         默认读取根目录 VERSION；不允许与 VERSION 不一致
#   CURRENT_PROJECT_VERSION   默认 1（构建号）
#   ASDESK_SKIP_GO=1          跳过重新生成 Go XCFramework（要求已经存在）
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BUNDLE_ID="${BUNDLE_ID:-com.example.asharedesk}"
CONFIGURATION="${CONFIGURATION:-Release}"
VERSION="$(tr -d '[:space:]' < "$ROOT/VERSION")"
if [[ -n "${MARKETING_VERSION:-}" && "${MARKETING_VERSION}" != "$VERSION" ]]; then
  echo "MARKETING_VERSION=${MARKETING_VERSION} 与根目录 VERSION=${VERSION} 不一致" >&2
  exit 1
fi
MARKETING_VERSION="$VERSION"
CURRENT_PROJECT_VERSION="${CURRENT_PROJECT_VERSION:-1}"

DERIVED="$ROOT/build/ios-unsigned"
DIST="$ROOT/dist"
APP="$DERIVED/Build/Products/${CONFIGURATION}-iphoneos/ASDesk.app"
OUT="$DIST/ASDesk-unsigned.ipa"

if ! command -v xcodebuild >/dev/null 2>&1; then
  echo "没有找到 xcodebuild。请在安装了完整 Xcode 的 macOS 上运行。" >&2
  exit 1
fi
if ! xcrun --sdk iphoneos --show-sdk-path >/dev/null 2>&1; then
  echo "没有找到 iOS SDK。请安装完整 Xcode，并运行：" >&2
  echo "  sudo xcode-select -s /Applications/Xcode.app/Contents/Developer" >&2
  exit 1
fi

if [[ "${ASDESK_SKIP_GO:-0}" != "1" ]]; then
  echo "==> 生成 Go XCFramework"
  bash "$ROOT/scripts/build-xcframework.sh"
fi
if [[ ! -d "$ROOT/ios/Frameworks/Mobile.xcframework" ]]; then
  echo "缺少 ios/Frameworks/Mobile.xcframework" >&2
  echo "运行：make xcframework" >&2
  exit 1
fi

echo "==> 无签名编译 iOS App"
echo "    Bundle ID: $BUNDLE_ID"
echo "    Configuration: $CONFIGURATION"
rm -rf "$APP"
mkdir -p "$DIST"
xcodebuild \
  -project "$ROOT/ios/ASDesk.xcodeproj" \
  -scheme ASDesk \
  -configuration "$CONFIGURATION" \
  -sdk iphoneos \
  -derivedDataPath "$DERIVED" \
  -destination "generic/platform=iOS" \
  PRODUCT_BUNDLE_IDENTIFIER="$BUNDLE_ID" \
  MARKETING_VERSION="$MARKETING_VERSION" \
  CURRENT_PROJECT_VERSION="$CURRENT_PROJECT_VERSION" \
  CODE_SIGNING_ALLOWED=NO \
  CODE_SIGNING_REQUIRED=NO \
  CODE_SIGN_IDENTITY="" \
  EXPANDED_CODE_SIGN_IDENTITY="" \
  DEVELOPMENT_TEAM="" \
  PROVISIONING_PROFILE_SPECIFIER="" \
  ARCHS=arm64 \
  ONLY_ACTIVE_ARCH=NO \
  build

if [[ ! -d "$APP" ]]; then
  echo "编译结束但没有找到 App：$APP" >&2
  exit 1
fi

echo "==> 注入文件共享开关"
# Xcode 的 INFOPLIST_KEY_UIFileSharingEnabled 不会写入生成的 Info.plist，
# 这里显式补上，保证“文件”App 能看到 Documents/ASDeskData。
PLIST="$APP/Info.plist"
plist_set_bool() {
  local key="$1"
  if /usr/libexec/PlistBuddy -c "Print :${key}" "$PLIST" >/dev/null 2>&1; then
    /usr/libexec/PlistBuddy -c "Set :${key} true" "$PLIST"
  else
    /usr/libexec/PlistBuddy -c "Add :${key} bool true" "$PLIST"
  fi
}
plist_set_bool "UIFileSharingEnabled"
plist_set_bool "LSSupportsOpeningDocumentsInPlace"

if [[ "$(/usr/libexec/PlistBuddy -c 'Print :UIFileSharingEnabled' "$PLIST")" != "true" ]]; then
  echo "Info.plist 注入 UIFileSharingEnabled 失败" >&2
  exit 1
fi

PLIST_VERSION="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$PLIST")"
if [[ "$PLIST_VERSION" != "$MARKETING_VERSION" ]]; then
  echo "Info.plist 版本 ${PLIST_VERSION} 与 VERSION=${MARKETING_VERSION} 不一致" >&2
  exit 1
fi
echo "Info.plist 版本校验通过：${PLIST_VERSION}"

echo "==> 打包未签名 IPA"
bash "$ROOT/scripts/package-unsigned-ipa.sh" "$APP" "$OUT"
