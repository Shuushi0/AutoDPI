#!/bin/bash
# Draws the QR codes of the donation addresses in internal/donate/donate.go
# into internal/ui/web (qr-btc.svg, qr-usdt.svg). Run it after changing an address: internal/donate's test
# fails while a code and its address disagree.
set -euo pipefail
cd "$(dirname "$0")/.."

WORK=$(mktemp -d "${TMPDIR:-/tmp}/autodpi-qr.XXXXXX")
trap 'rm -rf "$WORK"' EXIT
swiftc -O -module-cache-path "$WORK/modcache" macos-app/tools/make-qr.swift -o "$WORK/make-qr"

for coin in BTC USDT; do
    addr=$(sed -n "s/^[[:space:]]*$coin = \"\(.*\)\"$/\1/p" internal/donate/donate.go)
    file=internal/ui/web/qr-$(echo "$coin" | tr '[:upper:]' '[:lower:]').svg
    if [ -z "$addr" ]; then rm -f "$file"; else "$WORK/make-qr" "$addr" "$file"; fi
done
