#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
out=${1:-build}
mkdir -p "$out" .mygo
out=$(cd "$out" && pwd)
stage=$(mktemp -d "$out/.android.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT

# MyGo beta.19 uses name for both the Android label and desktop filenames.
# Keep the desktop update paths intact and reuse the desktop display name.
jq -e '.name = .windows.displayName | select(.name != "" and .name == .macos.infoPlist.CFBundleDisplayName)' \
    mygo.json > "$stage/mygo.json"
cp -R go.mod go.sum cmd internal locales assets resources "$stage/"
# SQLite's generated linux/amd64 libc also runs on Android x86_64.
# Use its *at wrappers there. Keep the module cache and desktop builds intact.
libc_dir=$(go mod download -json modernc.org/libc | jq -er .Dir)
cp -R "$libc_dir" "$stage/libc"
chmod -R u+w "$stage/libc"
patch -s -F 0 -d "$stage/libc" -p1 < scripts/libc-android-amd64.patch
go mod edit -C "$stage" -replace=modernc.org/libc=./libc
if [ "${CHECK_ANDROID_SQLITE:-}" = 1 ]; then
    sh tests/android_sqlite.sh "$stage"
fi

# beta.19 hard-codes the floating Android refresh disc. Reuse its
# spring in the isolated build only, leaving the shared module untouched.
mygo_dir=$(go mod download -json github.com/egoist/mygo | jq -er .Dir)
cp -R "$mygo_dir" "$stage/mygo"
chmod -R u+w "$stage/mygo"
patch -s -F 0 -d "$stage/mygo" -p1 < scripts/mygo-android-refresh.patch
# The CLI embeds the Kotlin host. Build it from the same isolated copy.
patch -s -F 0 -d "$stage/mygo" -p1 < scripts/mygo-android-navigation.patch
patch -s -F 0 -d "$stage/mygo" -p1 < scripts/mygo-android-press.patch
# The app's tests use the unmodified module. Exercise the patched UI here.
if [ "${CHECK_MYGO_PATCHES:-}" = 1 ]; then
    go test -C "$stage/mygo" ./ui -count=1 -run '^Test(InlineRefreshInSheet|AndroidQuickTapPaint|AndroidDialogBackCancel|RouterBeforeNavigateAllSources|AndroidRetapOpensKeyboard|AndroidFieldAboveKeyboard)$'
fi
go build -C "$stage/mygo" -o "$stage/mygo-android" ./cmd/mygo
(cd "$stage" && go mod edit -replace=github.com/egoist/mygo=./mygo)
printf '\nfunc init() { ui.PullIndicator = drawRefresh }\n' >> "$stage/cmd/desktop/refresh_android.go"
ln -s "$PWD/.mygo" "$stage/.mygo"
if [ -n "${REGISTRY_SNAPSHOT_DIR:-}" ]; then
    cp "$REGISTRY_SNAPSHOT_DIR/registry-snapshot.zip" "$stage/cmd/desktop/"
fi
"$stage/mygo-android" build -platform android -o "$out" "$stage"
