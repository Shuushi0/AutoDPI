#!/bin/bash
# Build ciadpi (byedpi) from its pinned source, with AutoDPI's changes.
#
#   scripts/build-byedpi.sh darwin|windows <output file>
#
# The source is byedpi's release tarball, checked against BY_SHA256. The files
# in tools/byedpi/patches are applied on top of it, each explained at its top;
# a patch that no longer applies stops the build. It is compiled the way
# byedpi's Makefile does it, without make (Git Bash on Windows has none):
#   darwin:  clang, arm64, macOS 13 and later
#   windows: x86_64-w64-mingw32-gcc (brew install mingw-w64), or gcc on a
#            Windows machine with MinGW; amd64, with no DLLs but Windows' own
set -euo pipefail
cd "$(dirname "$0")/.."

TARGET=${1:?usage: build-byedpi.sh darwin|windows <output>}
OUT=${2:?usage: build-byedpi.sh darwin|windows <output>}
case $OUT in /*) ;; *) OUT=$PWD/$OUT ;; esac

BY_VERSION=0.17.3
BY_SHA256=0a9cb8585554c68c3e2be88c33c9bf6f99f8e8c7f54b362285adab99e262566c # source tarball

sha256() {
    if command -v shasum >/dev/null; then shasum -a 256 "$1"; else sha256sum "$1"; fi | cut -d' ' -f1
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL --retry 3 --connect-timeout 15 --max-time 300 -o "$tmp/byedpi.tar.gz" \
    "https://github.com/hufrea/byedpi/archive/refs/tags/v$BY_VERSION.tar.gz"
[ "$(sha256 "$tmp/byedpi.tar.gz")" = "$BY_SHA256" ] || { echo "byedpi checksum mismatch" >&2; exit 1; }
tar -xzf "$tmp/byedpi.tar.gz" -C "$tmp"
src=$tmp/byedpi-$BY_VERSION

patched=""
for p in "$PWD"/tools/byedpi/patches/*.patch; do
    [ -e "$p" ] || continue
    (cd "$src" && git apply --whitespace=nowarn "$p") || { echo "${p##*/} does not apply to byedpi $BY_VERSION" >&2; exit 1; }
    patched+="${patched:+,}$(basename "$p" .patch)"
done

# byedpi's Makefile: CPPFLAGS, CFLAGS, SRC and, for Windows, WIN_SRC and WIN_LDFLAGS.
flags=(-D_DEFAULT_SOURCE -I. -std=c99 -O2 -Wall -Wno-unused -Wextra -Wno-unused-parameter)
files=(packets.c main.c conev.c proxy.c desync.c mpool.c extend.c)
case $TARGET in
darwin)
    command -v clang >/dev/null || { echo "clang not found; install the Command Line Tools: xcode-select --install" >&2; exit 1; }
    (cd "$src" && clang "${flags[@]}" -arch arm64 -mmacosx-version-min=13.0 -o ciadpi "${files[@]}") >"$tmp/build.log" 2>&1 ||
        { cat "$tmp/build.log" >&2; exit 1; }
    strip "$src/ciadpi"
    install -m 755 "$src/ciadpi" "$OUT"
    ;;
windows)
    if command -v x86_64-w64-mingw32-gcc >/dev/null; then
        cc=x86_64-w64-mingw32-gcc
    elif [[ $(uname -s) == MINGW* || $(uname -s) == MSYS* ]] && command -v gcc >/dev/null; then
        cc=gcc
    else
        echo "no compiler for Windows: brew install mingw-w64 (or run this on Windows with MinGW)" >&2; exit 1
    fi
    # -s strips it; no timestamp, so that the same source gives the same file.
    # The C runtime is the Universal CRT, part of Windows since Windows 10.
    (cd "$src" && $cc "${flags[@]}" -s -Wl,--no-insert-timestamp -o ciadpi.exe "${files[@]}" win_service.c -lws2_32 -lmswsock) \
        >"$tmp/build.log" 2>&1 || { cat "$tmp/build.log" >&2; exit 1; }
    install -m 755 "$src/ciadpi.exe" "$OUT"
    ;;
*) echo "usage: build-byedpi.sh darwin|windows <output>" >&2; exit 2 ;;
esac
echo "built ciadpi $BY_VERSION ($TARGET, patches: ${patched:-none}) -> $OUT" >&2
