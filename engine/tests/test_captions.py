# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

from naraclipper.core.captions import STYLES, Word, band, draw, max_chars, paginate, srt, timeline


def _words(text: str, gap_after: int = -1) -> list[Word]:
    out, t = [], 0
    for i, w in enumerate(text.split()):
        out.append(Word(t, t + 300, w))
        t += 300 + (600 if i == gap_after else 0)
    return out


def test_the_hook_and_the_clip_never_share_a_page() -> None:
    ws = [Word(0, 200, "satu"), Word(200, 400, "dua"), Word(400, 600, "tiga")]
    assert [p.lines for p in paginate(ws, 40, 400)] == [((0, 1),), ((2,),)]
    assert len(paginate(ws, 40)) == 1


def test_lines_respect_limit_and_two_line_pages() -> None:
    ws = _words("ini adalah kalimat yang cukup panjang untuk dipecah menjadi beberapa baris caption di layar")
    pages = paginate(ws, 22)
    assert all(len(p.lines) <= 2 for p in pages)
    for p in pages:
        for ln in p.lines:
            assert len(" ".join(ws[i].text for i in ln)) <= 22
    assert [i for p in pages for ln in p.lines for i in ln] == list(range(len(ws)))


def test_break_at_pause_and_punctuation() -> None:
    ws = _words("halo semua, apa kabar hari ini", gap_after=3)
    pages = paginate(ws, 40)
    assert [[ws[i].text for ln in p.lines for i in ln] for p in pages] == [
        ["halo", "semua,"],
        ["apa", "kabar"],
        ["hari", "ini"],
    ]


def test_line_limits_per_aspect() -> None:
    assert (max_chars(1080, 1920), max_chars(1080, 1080), max_chars(1920, 1080)) == (22, 16, 32)


def test_band_stays_in_safe_area() -> None:
    b = band(1080, 1920, "lower_safe", 0.12, 0.18, 0.08)
    assert b.y + b.height <= 1920 * (1 - 0.18)
    assert band(1080, 1920, "upper_safe", 0.12, 0.18, 0.08).y >= 1920 * 0.12
    assert b.inner_w <= 1080 * 0.84


def test_drawn_text_fits_inside_side_margins() -> None:
    b = band(1080, 1920, "lower_safe", 0.12, 0.18, 0.08)
    ws = _words("Supercalifragilisticexpialidocious kata")
    for style in STYLES.values():
        img = draw(ws, paginate(ws, b.chars)[0], 0, style, b)
        x0, _, x1, _ = img.getbbox()  # type: ignore[misc]
        assert x0 >= 1080 * 0.08 - 30 and x1 <= 1080 * 0.92 + 30  # box padding/stroke may reach slightly past


def test_fallback_font_for_greek() -> None:
    from naraclipper.core.captions import FALLBACK, _pick

    assert _pick(STYLES["karaoke-tebal"], "Ελλάδα") == FALLBACK
    assert _pick(STYLES["karaoke-tebal"], "gaji") == STYLES["karaoke-tebal"].font


def test_karaoke_one_frame_per_word_others_per_page() -> None:
    ws = _words("satu dua tiga")
    b = band(1080, 1920, "lower_safe", 0.12, 0.18, 0.08)
    assert sum(im is not None for _, im in timeline(ws, "karaoke-tebal", b)) == 3
    assert sum(im is not None for _, im in timeline(ws, "bersih", b)) == 1
    assert timeline(ws, "brandkit:x", b)[1][0] == 0  # unknown style falls back to the default


def test_srt() -> None:
    ws = [Word(0, 500, "Halo"), Word(500, 1_234, "dunia."), Word(3_600_000, 3_600_400, "Lagi")]
    assert srt(ws, paginate(ws, 22)) == (
        "1\n00:00:00,000 --> 00:00:01,234\nHalo dunia.\n\n2\n01:00:00,000 --> 01:00:00,400\nLagi\n"
    )
