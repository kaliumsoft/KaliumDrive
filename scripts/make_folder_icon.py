#!/usr/bin/env python3
"""Build a Windows folder icon with kaliumdrive badge overlay (bottom right).

The .ico contains a Windows-style yellow folder with the kaliumdrive badge
composited in the corner, mimicking a shell icon overlay. Sizes: 16, 32, 48, 256.

Usage:
    python3 scripts/make_folder_icon.py

Reads client/tray_icon.png and writes client/folder_icon.ico.
"""
from PIL import Image, ImageDraw


SRC = "client/tray_icon.png"
OUT = "client/folder_icon.ico"


def draw_folder(size: int) -> Image.Image:
    """Draw a Windows-style folder icon on transparent canvas.

    Matches the Windows 10/11 folder look: yellow folder body, darker tab at
    top-left, subtle edge definition for depth.
    """
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)

    # Proportions tuned to look like the Windows folder icon.
    pad = max(1, size // 10)
    tab_h = max(2, int(size * 0.24))
    tab_w = max(4, int(size * 0.30))
    body_top = pad + tab_h
    body_bottom = size - pad

    # Colors matching Windows yellow folder.
    body_color = (255, 199, 74, 255)        # folder body yellow
    tab_color = (255, 213, 116, 255)        # tab slightly lighter
    tab_edge = (217, 157, 50, 255)          # tab edge
    body_edge = (201, 147, 43, 255)         # body edge
    bottom_shadow = (178, 128, 30, 255)     # bottom edge shadow for depth

    # Tab (protrudes at top-left).
    d.rectangle(
        [pad, pad, pad + tab_w, body_top - 1],
        fill=tab_color,
        outline=tab_edge,
        width=max(1, size // 64),
    )
    # Left side of body below tab.
    d.rectangle(
        [pad, body_top, pad + tab_w - 1, body_bottom - 1],
        fill=body_color,
        outline=body_edge,
        width=max(1, size // 64),
    )
    # Main body rectangle.
    d.rectangle(
        [pad + tab_w, body_top, size - pad - 1, body_bottom - 1],
        fill=body_color,
        outline=body_edge,
        width=max(1, size // 64),
    )
    # Bottom shadow line for depth.
    d.line(
        [pad, body_bottom - 1, size - pad - 1, body_bottom - 1],
        fill=bottom_shadow,
        width=max(1, size // 48),
    )
    # Right edge.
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
    # Badge size: about 38% of icon size for good visibility at small sizes.
    badge_w = max(2, int(fw * 0.38))
    badge_h = max(2, int(fh * 0.38))
    badge = badge.resize((badge_w, badge_h), Image.LANCZOS)

    margin = max(1, fw // 20)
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
