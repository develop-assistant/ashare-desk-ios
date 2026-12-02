SHELL := /bin/bash
ROOT := $(abspath $(dir $(lastword $(MAKEFILE_LIST))))

.PHONY: help host test cli xcframework ipa-unsigned ios-sim open clean smoke

help:
	@echo "make host        验证 Go 内核（gofmt / vet / test / build / CLI smoke）"
	@echo "make test        go test ./..."
	@echo "make cli         构建 bin/deskcli"
	@echo "make xcframework 生成 ios/Frameworks/Mobile.xcframework（需要 Xcode + gomobile）"
	@echo "make ipa-unsigned 编译无签名 IPA，给 Sideloadly 用（需要完整 Xcode）"
	@echo "make ios-sim     编译 iOS 模拟器 App（需要 Xcode）"
	@echo "make open        用 Xcode 打开工程（缺 Mobile.xcframework 时先生成）"
	@echo "make smoke       用临时目录跑一遍离线状态"
	@echo "make clean       清理构建产物"

host:
	@bash "$(ROOT)/scripts/build-core.sh"

test:
	cd "$(ROOT)/core" && go test ./...

cli:
	cd "$(ROOT)/core" && mkdir -p "$(ROOT)/bin" && go build -trimpath -o "$(ROOT)/bin/deskcli" ./cmd/deskcli
	@echo "已生成 $(ROOT)/bin/deskcli"

xcframework:
	@bash "$(ROOT)/scripts/build-xcframework.sh"

ipa-unsigned:
	@BUNDLE_ID="$${BUNDLE_ID:-com.example.asharedesk}" \
	 CONFIGURATION="$${CONFIGURATION:-Release}" \
	 bash "$(ROOT)/scripts/build-unsigned-ipa.sh"

ios-sim: xcframework
	cd "$(ROOT)/ios" && xcodebuild \
		-project ASDesk.xcodeproj \
		-scheme ASDesk \
		-configuration Debug \
		-sdk iphonesimulator \
		-destination "generic/platform=iOS Simulator" \
		CODE_SIGNING_ALLOWED=NO \
		build

open:
	@if [[ ! -d "$(ROOT)/ios/Frameworks/Mobile.xcframework" ]]; then \
		echo "Mobile.xcframework 不存在，先执行 scripts/build-xcframework.sh"; \
		bash "$(ROOT)/scripts/build-xcframework.sh"; \
	fi
	@open "$(ROOT)/ios/ASDesk.xcodeproj"

smoke:
	@TMPD="$$(mktemp -d)"; trap 'rm -rf "$$TMPD"' EXIT; \
	cd "$(ROOT)/core" && go run ./cmd/deskcli -data "$$TMPD" status

clean:
	rm -rf "$(ROOT)/bin"
	rm -rf "$(ROOT)/dist"
	rm -rf "$(ROOT)/build/ios-unsigned"
	rm -rf "$(ROOT)/ios/Frameworks/Mobile.xcframework"
	rm -rf "$(ROOT)/ios/Frameworks/.build"
	cd "$(ROOT)/core" && go clean ./...
