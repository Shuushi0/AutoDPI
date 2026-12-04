#!/bin/bash
# The disk image people install AutoDPI from on macOS: the app on the left,
# the Applications folder on the right, an arrow between them and one line
# in each language saying what to do. The app carries the service program
# and installs it from its own Install button, so nobody opens a Terminal.
#   scripts/build-dmg.sh [out.dmg]     default: dist/AutoDPI.dmg
# Needs dist/AutoDPI.app (scripts/build.sh, then scripts/build-app.sh).
#
# The window's look is set by Finder itself (an AppleScript run here), which
# stores it on the image. That needs a logged-in Mac where this script may
# control Finder (System Settings > Privacy & Security > Automation asks the
# first time). DMG_PLAIN=1 builds the image without the look instead; a
# release is not made from such an image.
set -euo pipefail
cd "$(dirname "$0")/.."

OUT=${1:-dist/AutoDPI.dmg}
APP=dist/AutoDPI.app
[ -d "$APP" ] || { echo "no $APP: run scripts/build.sh and scripts/build-app.sh first" >&2; exit 1; }
[ -x "$APP/Contents/Resources/autodpi" ] || { echo "$APP does not carry the service program (scripts/build.sh, then scripts/build-app.sh)" >&2; exit 1; }
codesign --verify --strict "$APP"

WORK=$(mktemp -d)
MNT=""
cleanup() {
    if [ -n "$MNT" ] && [ -d "$MNT" ]; then hdiutil detach -quiet "$MNT" 2>/dev/null || hdiutil detach -quiet -force "$MNT" 2>/dev/null || true; fi
    rm -rf "$WORK"
}
trap cleanup EXIT

mkdir -p "$(dirname "$OUT")"
rm -f "$OUT"

if [ "${DMG_PLAIN:-}" = 1 ]; then
    mkdir "$WORK/stage"
    cp -R "$APP" "$WORK/stage/"
    ln -s /Applications "$WORK/stage/Applications"
    hdiutil create -quiet -volname "AutoDPI" -srcfolder "$WORK/stage" -fs HFS+ -format UDZO -imagekey zlib-level=9 "$OUT"
    hdiutil verify -quiet "$OUT"
    echo "built $OUT without the window layout (DMG_PLAIN=1) ($(du -h "$OUT" | cut -f1 | tr -d ' '))"
    exit 0
fi

# The background: one TIFF with the normal and the Retina picture in it.
echo "• background"
swiftc -O -module-cache-path "$WORK/modcache" macos-app/tools/dmg-background.swift -o "$WORK/dmg-background" 2>"$WORK/swiftc.err" \
    || { echo "the background did not build:" >&2; cat "$WORK/swiftc.err" >&2; exit 1; }
"$WORK/dmg-background" "$WORK/bg"
# tiffutil reports "2 images written" on stderr when all is well.
tiffutil -cathidpicheck "$WORK/bg/background.png" "$WORK/bg/background@2x.png" -out "$WORK/bg/background.tiff" >"$WORK/tiff.log" 2>&1 \
    || { echo "the background did not join:" >&2; cat "$WORK/tiff.log" >&2; exit 1; }

# A writable image first: Finder writes the window's look (.DS_Store) into it.
# Not while another disk called AutoDPI is mounted: this one would become
# "AutoDPI 1", and the background's place recorded in the window's look
# would name that path.
if [ -e /Volumes/AutoDPI ]; then
    echo "a disk called AutoDPI is mounted (/Volumes/AutoDPI): eject it first" >&2
    exit 1
fi
# Opening the disk in Finder also leaves the usual traces of any opened disk
# on this Mac (its desktop position, the recent folders list): harmless.
echo "• layout"
hdiutil create -quiet -size 96m -fs HFS+ -volname "AutoDPI" "$WORK/rw.dmg"
# The mount point is read back: Finder knows the disk by its name.
MNT=$(hdiutil attach -readwrite -noverify -noautoopen "$WORK/rw.dmg" 2>"$WORK/attach.err" | awk -F'\t' '/\/Volumes\//{print $NF; exit}') || MNT=""
if [ -z "$MNT" ] || [ ! -d "$MNT" ]; then
    echo "the writable image did not mount:" >&2
    cat "$WORK/attach.err" >&2
    # Half mounted all the same: the exit trap detaches it (the name is free,
    # see above, so it can only be this image).
    [ -d /Volumes/AutoDPI ] && MNT=/Volumes/AutoDPI
    exit 1
fi
ditto "$APP" "$MNT/AutoDPI.app"
ln -s /Applications "$MNT/Applications"
mkdir "$MNT/.background"
cp "$WORK/bg/background.tiff" "$MNT/.background/background.tiff"

# Only settings stored with this window are touched: the status and path
# bars are Finder-wide preferences, and setting them here changed the
# builder's own Finder.
# Positions are the icons' centers from the window's top left; keep them in
# step with macos-app/tools/dmg-background.swift. The window's bounds are its
# frame: 600 wide, 380 of content under a 28-point title bar.
if ! osascript - "$(basename "$MNT")" <<'APPLESCRIPT'
on run argv
    set diskName to item 1 of argv
    tell application "Finder"
        tell disk diskName
            open
            set w to container window
            set current view of w to icon view
            set toolbar visible of w to false
            set bounds of w to {200, 120, 800, 528}
            set o to icon view options of w
            set arrangement of o to not arranged
            set icon size of o to 112
            set text size of o to 13
            set background picture of o to file ".background:background.tiff"
            set position of item "AutoDPI.app" to {150, 170}
            set position of item "Applications" to {450, 170}
            update without registering applications
            delay 1
            close w
        end tell
    end tell
end run
APPLESCRIPT
then
    echo "Finder did not set the window's look (is this script allowed to control Finder? System Settings > Privacy & Security > Automation). DMG_PLAIN=1 builds without it." >&2
    exit 1
fi
# Finder writes .DS_Store a moment after the window closes.
for _ in $(seq 1 20); do [ -s "$MNT/.DS_Store" ] && break; sleep 0.5; done
[ -s "$MNT/.DS_Store" ] || { echo "Finder wrote no .DS_Store: the window would open without its look" >&2; exit 1; }
chmod -Rf go-w "$MNT" || true
sync
hdiutil detach -quiet "$MNT" || hdiutil detach -quiet -force "$MNT"
MNT=""

# UDZO: compressed, read-only, opens everywhere. The volume's name is what
# the window that opens is called.
hdiutil convert -quiet "$WORK/rw.dmg" -format UDZO -imagekey zlib-level=9 -o "$OUT"
hdiutil verify -quiet "$OUT"
echo "built $OUT ($(du -h "$OUT" | cut -f1 | tr -d ' '))"
