#!/usr/bin/env python3
"""Build a Windows folder icon with kaliumdrive badge overlay (bottom right).

The .ico contains the real Windows 11 folder icon with the kaliumdrive badge
composited in the corner, mimicking a shell icon overlay. Sizes: 16, 32, 48, 64, 128, 256.

Usage:
    python3 scripts/make_folder_icon.py

Reads client/tray_icon.png (kalium badge) and client/windows_folder.png
(Windows 11 blank folder icon), writes client/folder_icon.ico.
"""
from PIL import Image

SRC_BADGE = "client/tray_icon.png"
SRC_FOLDER = "client/windows_folder.png"   # Windows 11 blank folder icon
OUT = "client/folder_icon.ico"


def main() -> None:
    badge = Image.open(SRC_BADGE).convert("RGBA")
    folder = Image.open(SRC_FOLDER).convert("RGBA")

    images = []
    for size in (16, 32, 48, 64, 128, 256):
        # Scale the Windows folder icon to target size, preserving aspect.
        f = folder.resize((size, size), Image.LANCZOS)

        # Badge size: about 38% of icon size for visibility at small sizes.
        badge_w = max(2, int(size * 0.38))
        badge_h = max(2, int(size * 0.38))
        b = badge.resize((badge_w, badge_h), Image.LANCZOS)

        margin = max(1, size // 20)
        x = size - badge_w - margin
        y = size - badge_h - margin

        f.paste(b, (x, y), b)
        images.append(f)

    images[0].save(
        OUT,
        format="ICO",
        sizes=[(im.width, im.height) for im in images],
        append_images=images[1:],
    )
    print(f"Wrote {OUT} with sizes {[ (im.width, im.height) for im in images ]}")


if __name__ == "__main__":
    main()
