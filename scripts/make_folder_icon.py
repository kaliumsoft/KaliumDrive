#!/usr/bin/env python3
"""Build a Windows folder icon with kaliumdrive badge overlay (bottom right).

The .ico contains a Windows-style yellow folder with the kaliumdrive badge
composited in the corner, mimicking a shell icon overlay. Sizes: 16, 32, 48, 256.

Usage:
    python3 scripts/make_folder_icon.py

Reads client/tray_icon.png and writes client/folder_icon.ico.
"""
from PIL import Image, ImageDraw
import os

SRC = "client/tray_icon.png"
OUT = "client/folder_icon.ico"


def draw_folder(size: int) -> Image.Image:
    """Draw a Windows-style folder icon on transparent canvas.

    Windows folder: yellow folder body, darker tab at top-left,
    subtle darker bottom edge for depth.
    """
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)

    pad = max(1, size // 12)            # padding around edges
    tab_h = max(2, int(size * 0.26))    # tab height
    tab_w = max(4, int(size * 0.34))    # tab width (the protruding part)
    body_top = pad + tab_h
    body_bottom = size - pad

    # Colors matching Windows 10/11 yellow folder
    body_color = (255, 199, 74, 255)        # folder body yellow
    tab_color = (253, 186, 64, 255)         # tab slightly lighter
    tab_edge = (221, 157, 50, 255)          # tab edge
    body_edge = (208, 156, 43, 255)         # body edge
    shadow = (180, 130, 30, 255)            # bottom edge shadow

    # Tab (protrudes at top-left)
    d.rectangle(
        [pad, pad, pad + tab_w, body_top - 1],
        fill=tab_color,
        outline=tab_edge,
        width=max(1, size // 64),
    )
    # Body (rectangle below tab, extending to right edge)
    d.rectangle(
        [pad + tab_w, body_top, size - pad - 1, body_bottom - 1],
        fill=body_color,
        outline=body_edge,
        width=max(1, size // 64),
    )
    # Left side of body below tab (connects tab to body)
    d.rectangle(
        [pad, body_top, pad + tab_w - 1, body_bottom - 1],
        fill=body_color,
        outline=body_edge,
        width=max(1, size // 64),
    )
    # Bottom edge shadow line
    d.line(
        [pad, body_bottom - 1, size - pad - 1, body_bottom - 1],
        fill=shadow,
        width=max(1, size // 64),
    )
    # Right edge
    d.line(
        [size - pad - 1, body_top, size - pad - 1, body_bottom - 1],
        fill=body_edge,
        width=max(1, size // 64),
    )

    return img


def composite_badge(folder: Image.Image, badge: Image.Image) -> Image.Image:
    """Paste the kalium badge into the bottom-right corner of the folder,
    mimicking a Windows shell icon overlay."""
    fw, fh = folder.size
    # Badge size: about 35% of icon size
    badge_w = max(2, int(fw * 0.35))
    badge_h = max(2, int(fh * 0.35))
    badge = badge.resize((badge_w, badge_h), Image.LANCZOS)

    margin = max(1, fw // 24)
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
