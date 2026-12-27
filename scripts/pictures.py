#!/usr/bin/env python3
"""Turns the frames from internal/shots into a PNG or a GIF.

    go run ./internal/shots | python3 scripts/pictures.py docs/live.png

Needs Pillow and a monospace font. Blocks and braille are drawn as shapes, the
way modern terminals do it, so the picture doesn't depend on the font for them.
"""
import json
import os
import sys

from PIL import Image, ImageDraw, ImageFont

BACK = {"dark": "#121110", "light": "#FBF9F5"}
FONTS = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono%s.ttf"
if not os.path.exists(FONTS % ""):
    # matplotlib brings the same fonts along.
    import matplotlib

    FONTS = os.path.join(matplotlib.get_data_path(), "fonts", "ttf", "DejaVuSansMono%s.ttf")


def main():
    out = sys.argv[1]
    scale = float(sys.argv[2]) if len(sys.argv) > 2 else 2
    mode = sys.argv[3] if len(sys.argv) > 3 else "dark"
    fps = float(sys.argv[4]) if len(sys.argv) > 4 else 20
    size = round(13 * scale)
    font = ImageFont.truetype(FONTS % "", size)
    bold = ImageFont.truetype(FONTS % "-Bold", size)
    cw = round(font.getlength("M"))
    up, down = font.getmetrics()
    ch = round((up + down) * 1.06)
    base = round((ch - up - down) / 2)
    pad = round(10 * scale)

    def draw(cells):
        im = Image.new("RGB", (cw * len(cells[0]) + 2 * pad, ch * len(cells) + 2 * pad), BACK[mode])
        d = ImageDraw.Draw(im)
        for y, row in enumerate(cells):
            for x, c in enumerate(row):
                l, t = pad + x * cw, pad + y * ch
                r, b = l + cw - 1, t + ch - 1
                if c["BG"]:
                    d.rectangle([l, t, r, b], fill=c["BG"])
                n = c["Rune"]
                fg = c["FG"] or ("#ECE8E1" if mode == "dark" else "#23201C")
                if n in (0, 32):
                    continue
                if 0x2800 <= n <= 0x28FF:
                    bits = n - 0x2800
                    rad = max(1.0, cw * 0.15)
                    for i, (dx, dy) in enumerate([(0, 0), (0, 1), (0, 2), (1, 0), (1, 1), (1, 2), (0, 3), (1, 3)]):
                        if bits >> i & 1:
                            px, py = l + cw * (0.25 + 0.5 * dx), t + ch * (0.125 + 0.25 * dy)
                            d.ellipse([px - rad, py - rad, px + rad, py + rad], fill=fg)
                elif n == 0x2580:
                    d.rectangle([l, t, r, t + ch // 2 - 1], fill=fg)
                elif n == 0x2584:
                    d.rectangle([l, t + ch // 2, r, b], fill=fg)
                elif 0x2581 <= n <= 0x2588:
                    d.rectangle([l, b + 1 - round(ch * (n - 0x2580) / 8), r, b], fill=fg)
                elif 0x2589 <= n <= 0x258F:
                    d.rectangle([l, t, l + round(cw * (0x2590 - n) / 8) - 1, b], fill=fg)
                elif n in (0x2500, 0x2501):
                    w = max(1, round(scale * (0.8 if n == 0x2500 else 2.2)))
                    m = t + ch // 2 - w // 2
                    d.rectangle([l, m, r, m + w - 1], fill=fg)
                elif chr(n) in "│┃╭╮╰╯":
                    w = max(1, round(scale * (2.4 if n == 0x2503 else 0.8)))
                    mx, my = l + cw // 2 - w // 2, t + ch // 2 - w // 2
                    if chr(n) in "│┃╮╭":
                        d.rectangle([mx, t if chr(n) in "│┃" else my, mx + w - 1, b], fill=fg)
                    else:
                        d.rectangle([mx, t, mx + w - 1, my + w - 1], fill=fg)
                    if chr(n) in "╭╰":
                        d.rectangle([mx, my, r, my + w - 1], fill=fg)
                    if chr(n) in "╮╯":
                        d.rectangle([l, my, mx + w - 1, my + w - 1], fill=fg)
                else:
                    d.text((l, t + base), chr(n), font=bold if c["Bold"] else font, fill=fg)
        return im

    frames = [draw(json.loads(line)) for line in sys.stdin]
    if out.endswith(".gif"):
        # One palette for all frames keeps the colors from flickering.
        pal = frames[len(frames) // 2].quantize(255, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.NONE)
        frames = [f.quantize(palette=pal, dither=Image.Dither.NONE) for f in frames]
        frames[0].save(out, save_all=True, append_images=frames[1:], duration=round(1000 / fps), loop=0, optimize=False)
    else:
        frames[-1].save(out, optimize=True)


main()
