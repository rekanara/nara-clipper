# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

"""Indonesian number and abbreviation normalization: "25rb" -> 25.000, "1,2jt" -> 1.200.000.

Indonesian writes "." for thousands and "," for decimals. Spelled-out numbers are only converted when
they contain a scale word (puluh, ratus, ribu, ...), so "satu hal" stays as words in captions.
"""

import re
from dataclasses import dataclass
from decimal import Decimal, InvalidOperation

SCALES = {
    "k": 10**3, "rb": 10**3, "ribu": 10**3,
    "jt": 10**6, "juta": 10**6,
    "M": 10**9, "miliar": 10**9, "milyar": 10**9,
    "T": 10**12, "triliun": 10**12,
}  # fmt: skip
UNITS = {"nol": 0, "satu": 1, "dua": 2, "tiga": 3, "empat": 4, "lima": 5, "enam": 6, "tujuh": 7, "delapan": 8,
         "sembilan": 9}  # fmt: skip
SE = {"sepuluh": 10, "sebelas": 11, "seratus": 100, "seribu": 1000, "sejuta": 10**6, "semiliar": 10**9}
BIG = {"ribu": 10**3, "juta": 10**6, "miliar": 10**9, "milyar": 10**9, "triliun": 10**12}

_NUM = re.compile(r"^(?P<int>\d{1,3}(?:\.\d{3})+|\d+)(?:[.,](?P<frac>\d+))?$")
_SPLIT = re.compile(r"^(?P<num>[\d.,]+)\s*(?P<suffix>[A-Za-z]*)$")


@dataclass(frozen=True)
class Number:
    value: int
    unit: str | None = None  # "IDR" or "percent"

    def text(self) -> str:
        s = f"{self.value:,}".replace(",", ".")
        return f"Rp{s}" if self.unit == "IDR" else f"{s}%" if self.unit == "percent" else s


def _digits(num: str) -> Decimal | None:
    m = _NUM.match(num)
    if not m:
        return None
    whole = m["int"].replace(".", "") if "." in m["int"] else m["int"]
    try:
        return Decimal(f"{whole}.{m['frac']}") if m["frac"] else Decimal(whole)
    except InvalidOperation:
        return None


def _words(tokens: list[str]) -> int | None:
    if not any(t in SE or t in ("belas", "puluh", "ratus") or t in BIG for t in tokens):
        return None
    total, cur = 0, 0
    for t in tokens:
        if t in UNITS:
            cur += UNITS[t]
        elif t in SE and SE[t] < 1000:
            cur += SE[t]
        elif t in SE:
            total += SE[t]
        elif t == "belas":
            cur += 10
        elif t == "puluh":
            cur = (cur or 1) * 10
        elif t == "ratus":
            cur = (cur or 1) * 100
        elif t in BIG:
            total += (cur or 1) * BIG[t]
            cur = 0
        else:
            return None
    return total + cur


def parse(text: str) -> Number | None:
    """Parse one phrase (one or more words) as a number, or None."""
    s = text.strip()
    unit = None
    if s.lower().startswith("rp"):
        unit, s = "IDR", s[2:].strip()
    if s.endswith("%"):
        unit, s = "percent", s[:-1].strip()
    elif s.lower().endswith(" persen"):
        unit, s = "percent", s[: -len(" persen")].strip()
    m = _SPLIT.match(s.replace(" ", "", 1) if re.match(r"^[\d.,]+ [A-Za-z]+$", s) else s)
    if m:
        value = _digits(m["num"])
        suffix = m["suffix"]
        scale = SCALES.get(suffix) or SCALES.get(suffix.lower()) if suffix not in ("m", "t") else None
        if value is None or (suffix and scale is None):
            return None
        return Number(int(value * (scale or 1)), unit)
    words = _words(s.lower().split())
    return Number(words, unit) if words is not None else None


@dataclass
class Word:
    t0_ms: int
    t1_ms: int
    text: str
    raw: str | None = None


def normalize_words(words: list[Word], max_span: int = 6) -> list[Word]:
    """Greedy longest-match over word windows; merged numbers keep the first start and last end."""
    out: list[Word] = []
    i = 0
    while i < len(words):
        for j in range(min(len(words), i + max_span), i, -1):
            phrase = " ".join(w.text for w in words[i:j])
            core, tail = re.match(r"^(.*?)([.,!?;:]*)$", phrase).groups()  # type: ignore[union-attr]
            n = parse(core)
            if n is not None and not (j - i == 1 and core.isdigit()):
                out.append(Word(words[i].t0_ms, words[j - 1].t1_ms, n.text() + tail, raw=phrase))
                i = j
                break
        else:
            out.append(words[i])
            i += 1
    return out
