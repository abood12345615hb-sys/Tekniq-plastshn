#!/usr/bin/env bash
# Builds the engine for Android and packs the APK. Needs ANDROID_HOME and ANDROID_NDK_HOME.
# Usage: scripts/build-android.sh <version> <versionCode> [abis]
set -euo pipefail
cd "$(dirname "$0")/.."
version=$1 code=$2 abis=${3:-arm64-v8a,armeabi-v7a}
tools=$ANDROID_NDK_HOME/toolchains/llvm/prebuilt/linux-x86_64/bin
libs=android/app/src/main/jniLibs
rm -rf "$libs"
for abi in ${abis//,/ }; do
  mkdir -p "$libs/$abi"
  case $abi in
    arm64-v8a)   env=(GOARCH=arm64 "CC=$tools/aarch64-linux-android24-clang") ;;
    armeabi-v7a) env=(GOARCH=arm GOARM=7 "CC=$tools/armv7a-linux-androideabi24-clang") ;;
    x86_64)      env=(GOARCH=amd64 "CC=$tools/x86_64-linux-android24-clang") ;;
  esac
  env CGO_ENABLED=1 GOOS=android "${env[@]}" go build -trimpath -ldflags="-s -w -extldflags=-Wl,-z,max-page-size=16384 -X main.version=$version" -o "$libs/$abi/libpsshop.so" .
done
(cd android && ./gradlew --no-daemon -q assembleRelease -PversionName="$version" -PversionCode="$code" -Pabis="$abis")
mkdir -p release
cp android/app/build/outputs/apk/release/app-release.apk "release/TekniqPro-$version.apk"
ls -l "release/TekniqPro-$version.apk"
