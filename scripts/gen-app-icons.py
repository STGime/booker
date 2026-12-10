#!/usr/bin/env python3
"""App icons for the admin (installable app): the brand's two overlapping
rounded squares (as in the favicon) in the colours from brand.json, on a
light background. Run after changing the brand colours:

    python3 scripts/gen-app-icons.py
"""
import json
import os

from PIL import Image, ImageDraw

root = os.path.join(os.path.dirname(__file__), "..")
brand = json.load(open(os.path.join(root, "packages", "brand", "brand.json")))
out = os.path.join(root, "apps", "admin", "public", "icons")
os.makedirs(out, exist_ok=True)


def icon(size, art, bg="#f8f7f4"):
    s = 4  # draw large, scale down (smooth edges)
    im = Image.new("RGB", (size * s, size * s), bg)
    d = ImageDraw.Draw(im)
    a = art * size * s  # the art's width
    o = (size * s - a) / 2
    sq, r = a * 23 / 32, a * 4 / 32
    d.rounded_rectangle([o + a * 9 / 32, o + a * 9 / 32, o + a * 9 / 32 + sq, o + a * 9 / 32 + sq], r, fill=brand["colors"]["accent"])
    d.rounded_rectangle([o, o, o + sq, o + sq], r, fill=brand["colors"]["primary"])
    return im.resize((size, size), Image.LANCZOS)


icon(192, 0.72).save(os.path.join(out, "icon-192.png"))
icon(512, 0.72).save(os.path.join(out, "icon-512.png"))
icon(512, 0.56).save(os.path.join(out, "maskable-512.png"))  # Android crops to a circle: art inside the safe zone
icon(180, 0.7).save(os.path.join(out, "apple-touch-icon.png"))
# Android's status-bar badge: a white shape on transparent (only the
# alpha counts)
b = Image.new("RGBA", (96 * 4, 96 * 4), (0, 0, 0, 0))
d = ImageDraw.Draw(b)
a, o = 0.8 * 96 * 4, 0.1 * 96 * 4
sq, r = a * 23 / 32, a * 4 / 32
d.rounded_rectangle([o + a * 9 / 32, o + a * 9 / 32, o + a * 9 / 32 + sq, o + a * 9 / 32 + sq], r, fill=(255, 255, 255, 140))
d.rounded_rectangle([o, o, o + sq, o + sq], r, fill=(255, 255, 255, 255))
b.resize((96, 96), Image.LANCZOS).save(os.path.join(out, "badge-96.png"))
print("icons written to", out)
