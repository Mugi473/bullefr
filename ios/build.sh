#!/bin/bash
# usage : ios/build.sh iphoneos|iphonesimulator   ->  out/<sdk>/BulleFR.app
set -euo pipefail; cd "$(dirname "$0")/.."; S=$1; O=out/$S; A=$O/BulleFR.app; rm -rf "$O"; mkdir -p "$A"
T=arm64-apple-ios17.0; [ "$S" = iphonesimulator ] && T=$T-simulator
SDK=$(xcrun -sdk "$S" --show-sdk-path); export CC="$(xcrun -sdk "$S" -find clang)" CGO_ENABLED=1 GOOS=ios GOARCH=arm64
export CGO_CFLAGS="-isysroot $SDK -target $T -O2" CGO_LDFLAGS="-isysroot $SDK -target $T"
go build -trimpath -ldflags "-s -w" -buildmode=c-archive -o "$O/libbullefr.a" .
xcrun -sdk "$S" swiftc -O -swift-version 5 -parse-as-library -module-name BulleFR -target "$T" -sdk "$SDK" -import-objc-header "$O/libbullefr.h" ios/App.swift ios/Reader.swift -L"$O" -lbullefr -lresolv -framework UIKit -framework WebKit -framework Security -framework CoreFoundation -framework UniformTypeIdentifiers -o "$A/BulleFR"
cp ios/Info.plist "$A/Info.plist"
xcrun actool ios/Assets.xcassets --compile "$A" --platform "$S" --minimum-deployment-target 17.0 --target-device iphone --target-device ipad --app-icon AppIcon --output-partial-info-plist "$O/icone.plist" >/dev/null
/usr/libexec/PlistBuddy -c "Merge $O/icone.plist" "$A/Info.plist"; plutil -convert binary1 "$A/Info.plist"; printf 'APPL????' > "$A/PkgInfo"
[ "$S" = iphoneos ] && xcrun strip -x "$A/BulleFR" || true
file "$A/BulleFR"; du -sh "$A"
# en-tête iPhone sur trois lignes
