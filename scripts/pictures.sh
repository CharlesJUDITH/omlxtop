#!/bin/sh
# Makes the pictures in docs/ from sample data. Needs Python with Pillow and the
# DejaVu fonts.
set -eu
cd "$(dirname "$0")/.."
mkdir -p docs
shot() { go run ./internal/shots "$@"; }
shot -warm 163s | python3 scripts/pictures.py docs/live.png 2
shot -view 3 -h 24 -warm 163s | python3 scripts/pictures.py docs/history.png 1.5
shot -warm 190s -w 180 -h 50 -theme reef | python3 scripts/pictures.py docs/large.png 1.2
shot -w 110 -h 36 -warm 160s -frames 180 -fps 15 | python3 scripts/pictures.py docs/live.gif 1 dark 15
