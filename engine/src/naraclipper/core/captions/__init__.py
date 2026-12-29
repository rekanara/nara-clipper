# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Word-by-word captions (PRD 4.5, 6.4): line breaking, safe areas, 3 styles, PNG frames, SRT.

Captions are drawn with Pillow into transparent images of one fixed band size (decision M2 A1) and
blended into each frame by the renderer, so no FFmpeg text support (libass/freetype) is needed.
The layout math is plain numbers so a TypeScript preview can reproduce it later.
"""

import math
import re
from dataclasses import dataclass
from functools import cache
from pathlib import Path
from typing import Any

from PIL import Image, ImageDraw, ImageFont

FONTS = Path(__file__).parent / "fonts"
FALLBACK = "NotoSans-Bold.ttf"
PAUSE_MS = 250
MAX_LINES = 2
BREAK_AFTER = re.compile(r"[.,!?;:…]$")


@dataclass(frozen=True)
class Style:
    font: str
    fill: str
    active: str | None  # colour of the word being spoken; None = no highlight
    stroke: str | None = None
    box: str | None = None  # background box per line
    case: str = ""  # "upper" | "lower" | ""


# Colours from docs/design-html (caption presets).
STYLES = {
    "karaoke-tebal": Style("Montserrat-ExtraBold.ttf", "#F4F4F2", "#42F5C8", stroke="#0B0B0C", case="upper"),
    "bersih": Style("Inter-SemiBold.ttf", "#F4F4F2", None, stroke="#0B0B0C", case="lower"),
    "kotak": Style("Inter-Bold.ttf", "#0B0B0C", None, box="#F4F4F2"),
}
DEFAULT_STYLE = "karaoke-tebal"


@dataclass(frozen=True)
class Word:
    t0_ms: int
    t1_ms: int
    text: str
    emphasis: bool = False


@dataclass(frozen=True)
class Page:
    """Up to MAX_LINES lines shown together; each line is a list of indices into the word list."""

    lines: tuple[tuple[int, ...], ...]
    t0_ms: int
    t1_ms: int


def max_chars(width: int, height: int) -> int:
    r = width / height
    return 16 if 0.9 <= r <= 1.1 else 32 if r > 1.1 else 22


def paginate(words: list[Word], limit: int, hook_ms: int = 0) -> list[Page]:
    """Lines fill up to `limit` chars; a pause > PAUSE_MS or phrase punctuation starts a new page, and so
    does the end of the opening hook: the clip's first words are not the end of that sentence."""
    pages: list[Page] = []
    lines: list[list[int]] = []

    def flush() -> None:
        if lines:
            idx = [i for ln in lines for i in ln]
            pages.append(Page(tuple(tuple(ln) for ln in lines), words[idx[0]].t0_ms, words[idx[-1]].t1_ms))
            lines.clear()

    for i, w in enumerate(words):
        if not w.text.strip():
            continue
        if lines:
            prev = words[lines[-1][-1]]
            if w.t0_ms - prev.t1_ms > PAUSE_MS or BREAK_AFTER.search(prev.text) or prev.t0_ms < hook_ms <= w.t0_ms:
                flush()
        if lines and len(" ".join(words[j].text for j in [*lines[-1], i])) <= limit:
            lines[-1].append(i)
            continue
        if len(lines) == MAX_LINES:
            flush()
        lines.append([i])
    flush()
    return pages


def srt(words: list[Word], pages: list[Page]) -> str:
    def ts(ms: int) -> str:
        return f"{ms // 3_600_000:02}:{ms // 60_000 % 60:02}:{ms // 1000 % 60:02},{ms % 1000:03}"

    blocks = []
    for n, p in enumerate(pages, 1):
        text = "\n".join(" ".join(words[i].text for i in ln) for ln in p.lines)
        blocks.append(f"{n}\n{ts(p.t0_ms)} --> {ts(p.t1_ms)}\n{text}\n")
    return "\n".join(blocks)


# --- drawing ------------------------------------------------------------------------------------


@cache
def _font(name: str, size: int) -> ImageFont.FreeTypeFont:
    return ImageFont.truetype(str(FONTS / name), size)


@cache
def _has_glyphs(name: str, text: str) -> bool:
    f = _font(name, 32)

    def glyph(ch: str) -> bytes:
        im = Image.new("L", (64, 64))
        ImageDraw.Draw(im).text((8, 8), ch, font=f, fill=255)
        return im.tobytes()

    notdef = glyph("\U000f0000")  # private-use codepoint: always drawn as the .notdef glyph
    return all(ch.isspace() or glyph(ch) != notdef for ch in text)


@dataclass(frozen=True)
class Band:
    """Where captions go: a full-width strip of the output frame."""

    x: int
    y: int
    width: int
    height: int
    size: int  # font px
    inner_w: int  # usable text width (side safe areas removed)
    chars: int  # line length limit


def band(width: int, height: int, position: str, safe_top: float, safe_bottom: float, safe_side: float) -> Band:
    inner = round(width * (1 - 2 * safe_side))
    chars = max_chars(width, height)
    size = round(inner / (chars * 0.62))
    h = round(size * 1.3 * MAX_LINES + size * 0.6)
    y = {
        "lower_safe": height - math.ceil(height * safe_bottom) - h,
        "upper_safe": math.ceil(height * safe_top),
        "middle": (height - h) // 2,
    }[position]
    return Band(0, y, width, h, size, inner, chars)


def _cased(text: str, style: Style) -> str:
    return text.upper() if style.case == "upper" else text.lower() if style.case == "lower" else text


def draw(words: list[Word], page: Page, active: int | None, style: Style, b: Band) -> Image.Image:
    """One frame of a page; `active` is the word index being spoken (highlighted when the style has it)."""
    img = Image.new("RGBA", (b.width, b.height), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    size = b.size
    texts = [[_cased(words[i].text, style) for i in ln] for ln in page.lines]
    while size > 12:  # shrink until the widest line fits (long words)
        space = _font(style.font, size).getlength(" ")
        widths = [[_font(_pick(style, t), size).getlength(t) for t in ln] for ln in texts]
        if max(sum(w) + space * (len(w) - 1) for w in widths) <= b.inner_w:
            break
        size -= 2
    line_h = round(size * 1.3)
    stroke = max(2, size // 12) if style.stroke else 0
    pad = size // 4
    top = (b.height - line_h * len(texts)) // 2
    for row, (ln, tx, ws) in enumerate(zip(page.lines, texts, widths, strict=True)):
        total = sum(ws) + space * (len(ws) - 1)
        x = (b.width - total) / 2
        y = top + row * line_h
        if style.box:
            d.rounded_rectangle((x - pad, y - pad // 2, x + total + pad, y + line_h + pad // 2), pad, fill=style.box)
        for i, t, w in zip(ln, tx, ws, strict=True):
            hot = style.active and (i == active or words[i].emphasis)
            d.text(
                (x, y + line_h - size * 0.25),
                t,
                font=_font(_pick(style, t), size),
                fill=style.active if hot else style.fill,
                anchor="ls",
                stroke_width=stroke,
                stroke_fill=style.stroke,
            )
            x += w + space
    return img


def _pick(style: Style, text: str) -> str:
    return style.font if _has_glyphs(style.font, text) else FALLBACK


def timeline(words: list[Word], style_name: str, b: Band, hook_ms: int = 0) -> list[tuple[int, Image.Image | None]]:
    """(start_ms, image) events, each shown until the next one; None = no caption on screen."""
    style = STYLES.get(style_name, STYLES[DEFAULT_STYLE])
    events: list[tuple[int, Image.Image | None]] = [(0, None)]
    for p in paginate(words, b.chars, hook_ms):
        idx = [i for ln in p.lines for i in ln]
        steps: list[tuple[int, int | None]] = [(words[i].t0_ms, i) for i in idx] if style.active else [(p.t0_ms, None)]
        events += [(t, draw(words, p, active, style, b)) for t, active in steps]
        events.append((p.t1_ms, None))
    return events


# --- title overlay (plan M11 A2b) -----------------------------------------------------------------

TITLE_FONT = "Montserrat-ExtraBold.ttf"
TITLE_INK, TITLE_BOX = "#0B0B0C", "#F4F4F2"
TITLE_LINES = 3


def _wrap(text: str, font: str, size: int, width: float) -> list[str]:
    lines: list[str] = []
    for word in text.split():
        line = f"{lines[-1]} {word}" if lines else word
        if lines and _font(font, size).getlength(line) <= width:
            lines[-1] = line
        else:
            lines.append(word)
    return lines


def title(
    text: str, width: int, height: int, anchor: str, safe_top: float, safe_side: float
) -> tuple[Image.Image, int]:
    """A title card: dark text on a light box, centred, at most TITLE_LINES lines; (full-width image, y).

    anchor "center" puts it mid-frame; any other anchor puts it under the top safe area.
    """
    inner = width * (1 - 2 * safe_side)
    text = " ".join(text.split())
    size = round(width / 14)
    while True:
        font = TITLE_FONT if _has_glyphs(TITLE_FONT, text) else FALLBACK
        pad = size // 3
        lines = _wrap(text, font, size, inner - 2 * pad)
        if (
            len(lines) <= TITLE_LINES and max(_font(font, size).getlength(ln) for ln in lines) <= inner - 2 * pad
        ) or size <= 24:
            break
        size -= 4
    lines = lines[:TITLE_LINES]
    line_h = round(size * 1.2)
    h = line_h * len(lines) + 2 * pad
    img = Image.new("RGBA", (width, h), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    box_w = max(_font(font, size).getlength(ln) for ln in lines) + 2 * pad
    x0 = (width - box_w) / 2
    d.rounded_rectangle((x0, 0, x0 + box_w, h - 1), pad, fill=TITLE_BOX)
    for row, ln in enumerate(lines):
        d.text(
            (width / 2, pad + row * line_h + line_h - size * 0.25),
            ln,
            font=_font(font, size),
            fill=TITLE_INK,
            anchor="ms",
        )
    y = (height - h) // 2 if anchor == "center" else math.ceil(height * safe_top)
    return img, y


def words_from(recipe: dict[str, Any]) -> list[Word]:
    return [Word(w["t0_ms"], w["t1_ms"], w["text"], w.get("emphasis", False)) for w in recipe["captions"]["words"]]
