#!/bin/zsh
# Собирает на Mac все версии в папку dist: MetroPult.app (Apple Silicon и Intel), MetroPult.exe (x64), MetroPult-arm64.exe.
set -e
cd ${0:A:h}
export MACOSX_DEPLOYMENT_TARGET=14.0
V=${VERSION:-1.0}; V=${V#v}
A=dist/MetroPult.app/Contents
rm -rf dist/MetroPult.app
mkdir -p $A/MacOS
CGO_ENABLED=1 GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/arm64 .
CGO_ENABLED=1 GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/amd64 .
lipo -create dist/arm64 dist/amd64 -output $A/MacOS/MetroPult
rm dist/arm64 dist/amd64
cat > $A/Info.plist <<P
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>local.metropult</string>
<key>CFBundleName</key><string>MetroPult</string>
<key>CFBundleExecutable</key><string>MetroPult</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>$V</string>
<key>LSMinimumSystemVersion</key><string>14.0</string>
<key>NSHighResolutionCapable</key><true/>
<key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict>
<key>NSLocalNetworkUsageDescription</key><string>Связь с платой ESP32 по Wi-Fi.</string>
</dict></plist>
P
codesign --force --sign - dist/MetroPult.app
export GOOS=windows CGO_ENABLED=0
GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/MetroPult.exe .
GOARCH=arm64 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/MetroPult-arm64.exe .
du -sh dist/*
