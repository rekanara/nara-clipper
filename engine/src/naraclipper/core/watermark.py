# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""A watermark image placed on the frame (decision D60). The editor preview draws the same boxes:
keep `box` in step with `watermarkBox` in fe/apps/admin/src/features/editor/frame.ts."""

from pathlib import Path

from PIL import Image, ImageOps

SIDE = 0.04  # share of the frame width kept free left and right
MAX_H = 0.4  # share of the frame height a tall image may take
WIDTH, OPACITY, ANCHOR = 0.25, 0.85, "top_right"  # for a recipe that leaves them out


def load(path: Path) -> Image.Image:
    """The image as RGBA, turned the way its EXIF says. Raises OSError when it is not a readable image."""
    try:
        with Image.open(path) as im:
            return ImageOps.exif_transpose(im).convert("RGBA")
    except (Image.DecompressionBombError, ValueError, SyntaxError) as e:
        raise OSError(str(e)) from e


def box(iw: int, ih: int, anchor: str, width: float, ow: int, oh: int, safe_top: float, safe_bottom: float
        ) -> tuple[int, int, int, int]:  # fmt: skip
    """x, y, w, h of the image. Top and bottom sit halfway into the preset's safe margins, so a corner mark
    clears the title and the captions as well as the frame edge."""
    w = width * ow
    h = w * ih / iw
    if h > MAX_H * oh:
        w, h = w * MAX_H * oh / h, MAX_H * oh
    side = SIDE * ow
    x = side if anchor.endswith("left") else ow - side - w if anchor.endswith("right") else (ow - w) / 2
    top, bottom = oh * safe_top / 2, oh * safe_bottom / 2
    y = top if anchor.startswith("top") else oh - bottom - h if anchor.startswith("bottom") else (oh - h) / 2
    return round(x), round(y), max(1, round(w)), max(1, round(h))


def card(im: Image.Image, anchor: str, width: float, opacity: float, ow: int, oh: int, safe_top: float,
         safe_bottom: float) -> tuple[Image.Image, int]:  # fmt: skip
    """(full-width transparent strip with the image in place, y), ready for render.blend."""
    x, y, w, h = box(im.width, im.height, anchor, width, ow, oh, safe_top, safe_bottom)
    im = im.resize((w, h), Image.Resampling.LANCZOS)
    im.putalpha(im.getchannel("A").point(lambda a: round(a * opacity)))
    strip = Image.new("RGBA", (ow, h), (0, 0, 0, 0))
    strip.paste(im, (x, 0))
    return strip, y
