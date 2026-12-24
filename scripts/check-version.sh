#!/usr/bin/env bash
# 校验 App 版本号唯一来源 VERSION 与 Go 内核、Xcode 工程一致。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION_FILE="$ROOT/VERSION"
if [[ ! -f "$VERSION_FILE" ]]; then
  echo "缺少版本文件：$VERSION_FILE" >&2
  exit 1
fi
VERSION="$(tr -d '[:space:]' < "$VERSION_FILE")"
if [[ ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "VERSION 不是 x.y.z 格式：$VERSION" >&2
  exit 1
fi

GO_VERSION="$(sed -n 's/^const Version = "\([^"]*\)"$/\1/p' "$ROOT/core/mobile/mobile.go")"
if [[ "$GO_VERSION" != "$VERSION" ]]; then
  echo "core/mobile/mobile.go Version=$GO_VERSION，与 VERSION=$VERSION 不一致" >&2
  exit 1
fi

PBX="$ROOT/ios/ASDesk.xcodeproj/project.pbxproj"
COUNT=0
while IFS= read -r line; do
  COUNT=$((COUNT + 1))
  VALUE="${line#*MARKETING_VERSION = }"
  VALUE="${VALUE%;*}"
  if [[ "$VALUE" != "$VERSION" ]]; then
    echo "project.pbxproj MARKETING_VERSION=$VALUE，与 VERSION=$VERSION 不一致" >&2
    exit 1
  fi
done < <(grep 'MARKETING_VERSION = ' "$PBX")
if [[ "$COUNT" -eq 0 ]]; then
  echo "project.pbxproj 缺少 MARKETING_VERSION" >&2
  exit 1
fi

if ! grep -q 'CFBundleShortVersionString' "$ROOT/ios/ASDesk/SettingsView.swift"; then
  echo "SettingsView.swift 必须从 Bundle 读取版本号，不能硬编码" >&2
  exit 1
fi

echo "版本一致性检查通过：$VERSION"
