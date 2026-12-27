#!/bin/sh
# Makes the pictures in docs/ from sample data. Needs Python with Pillow and the
# DejaVu fonts. Without them, uv can bring both along for one run:
#
#   uv run --no-project --with pillow --with matplotlib scripts/pictures.sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p docs
shot() { go run ./internal/shots "$@"; }
shot -warm 163s | python3 scripts/pictures.py docs/live.png 2
shot -view 3 -h 24 -warm 163s | python3 scripts/pictures.py docs/history.png 1.5
shot -warm 190s -w 180 -h 50 -theme reef | python3 scripts/pictures.py docs/large.png 1.2
shot -w 110 -h 36 -warm 160s -frames 180 -fps 15 | python3 scripts/pictures.py docs/live.gif 1 dark 15
shot -view 3 -open -w 104 -h 26 -warm 163s | python3 scripts/pictures.py docs/request.png 1.5
shot -view 4 -w 104 -h 14 -warm 163s | python3 scripts/pictures.py docs/compare.png 1.5
shot -view 5 -w 124 -h 16 -warm 400s | python3 scripts/pictures.py docs/problems.png 1.5
shot -view 6 -w 124 -h 24 -warm 400s | python3 scripts/pictures.py docs/events.png 1.5
shot -view 8 -w 124 -h 22 -warm 400s | python3 scripts/pictures.py docs/usage.png 1.5
