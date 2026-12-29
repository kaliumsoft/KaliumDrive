#!/usr/bin/env python3
"""Build a multi-size .ico that mimics a Windows icon overlay: a folder
silhouette with the kaliumdrive badge composited in the corner.

Usage:
    python3 scripts/make_folder_icon.py

Reads client/tray_icon.png (32x32 RGBA) and writes client/folder_icon.ico
with sizes 16, 32, 48, 256.
"""
from PIL import Image, ImageDraw
import os

SRC = "client/tray_icon.png"
OUT = "client/folder_icon.ico"

# Folder silhouette colors (Windows-style folder, muted so the badge stands out).
FOLDER_BODY = (140, 140, 140, 255)      # grey folder body
FOLDER_TAB  = (160, 160, 160, 255)      # slightly lighter tab
FOLDER_EDGE = (90, 90, 90, 255)         # dark edge for definition


def draw_folder(size: int) -> Image.Image:
    """Draw a simple folder silhouette on a transparent canvas."""
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)

    # Proportions (tuned so the badge corner stays visible).
    pad = max(1, size // 16)
    tab_h = max(2, int(size * 0.22))
    body_top = pad + tab_h
    body_bottom = size - pad
    tab_right = size - pad
    tab_bottom = body_top
    body_left = pad
    body_right = size - pad

    # Tab (the protruding part at top-left).
    d.rectangle(
        [pad, pad, tab_right, tab_bottom],
        fill=FOLDER_TAB,
        outline=FOLDER_EDGE,
        width=max(1, size // 64),
    )
    # Body.
    d.rectangle(
        [body_left, body_top, body_right, body_bottom],
        fill=FOLDER_BODY,
        outline=FOLDER_EDGE,
        width=max(1, size // 64),
    )
    # Bottom edge of the body (the tab covers the top-left part).
    d.line(
        [body_left, body_bottom, body_right, body_bottom],
        fill=FOLDER_EDGE,
        width=max(1, size // 64),
    )
    return img


def composite_badge(folder: Image.Image, badge: Image.Image) -> Image.Image:
    """Paste the kalium badge into the bottom-right corner of the folder."""
    fw, fh = folder.size
    # Badge size: about 40% of the icon size, with a small margin.
    badge_w = max(1, int(fw * 0.42))
    badge_h = max(1, int(fh * 0.42))
    badge = badge.resize((badge_w, badge_h), Image.LANCZOS)

    margin = max(1, fw // 32)
    x = fw - badge_w - margin
    y = fh - badge_h - margin

    folder.paste(badge, (x, y), badge)
    return folder


def main() -> None:
    badge = Image.open(SRC).convert("RGBA")

    images = []
    for size in (16, 32, 48, 256):
        folder = draw_folder(size)
        comp = composite_badge(folder, badge)
        images.append(comp)

    images[0].save(
        OUT,
        format="ICO",
        sizes=[(im.width, im.height) for im in images],
        append_images=images[1:],
    )
    print(f"Wrote {OUT} with sizes {[ (im.width, im.height) for im in images ]}")


if __name__ == "__main__":
    main()
