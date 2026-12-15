# SPDX-License-Identifier: AGPL-3.0-only
# Copyright (c) 2026 Rekanara Digital Labs

import json
from pathlib import Path

import pytest

from naraclipper.core.recipe import validate
from naraclipper.core.recipe.generated import ClipRecipe

EXAMPLES = Path(__file__).resolve().parents[2] / "schema" / "recipe" / "examples"
VALID = sorted((EXAMPLES / "valid").glob("*.json"))
INVALID = sorted((EXAMPLES / "invalid").glob("*.json"))


def test_examples_exist() -> None:
    assert VALID and INVALID


@pytest.mark.parametrize("path", VALID, ids=lambda p: p.stem)
def test_valid_examples_pass(path: Path) -> None:
    recipe = json.loads(path.read_text())
    assert validate(recipe) == []
    ClipRecipe.model_validate(recipe)


@pytest.mark.parametrize("path", INVALID, ids=lambda p: p.stem)
def test_invalid_examples_fail_with_field_path(path: Path) -> None:
    errors = validate(json.loads(path.read_text()))
    assert errors
    assert all(e.path.startswith("/") or e.path == "" for e in errors)


def test_error_points_at_field() -> None:
    errors = validate(json.loads((EXAMPLES / "invalid" / "negative-ms.json").read_text()))
    assert [e.path for e in errors] == ["/segments/0/start_ms"]


# --- invariants, migrator, builder (M2) ---------------------------------------------------------

from naraclipper.core.recipe import RecipeInvalid, load  # noqa: E402
from naraclipper.core.recipe.build import new  # noqa: E402
from naraclipper.core.recipe.migrate import migrate  # noqa: E402


def _prd() -> dict:  # type: ignore[type-arg]
    return json.loads((EXAMPLES / "valid" / "prd-5.2.json").read_text())


@pytest.mark.parametrize(
    ("mutate", "path"),
    [
        (lambda r: r["segments"].reverse(), "/segments/1/start_ms"),
        (lambda r: r["segments"][0].update(end_ms=r["segments"][0]["start_ms"]), "/segments/0"),
        (lambda r: r["segments"][1].update(end_ms=r["source"]["duration_ms"] + 1), "/segments/1/end_ms"),
        (
            lambda r: r["captions"]["words"].append({"t0_ms": 999_999, "t1_ms": 999_999, "text": "x"}),
            "/captions/words/2",
        ),
        (lambda r: r["camera"]["9:16"]["keyframes"][1].update(t_ms=0), "/camera/9:16/keyframes/1/t_ms"),
        (lambda r: r["outputs"][0].update(width=1000), "/outputs/0"),
        (lambda r: r["layout"].append({"from_ms": 0, "to_ms": 10, "type": "screen_facecam"}), "/layout/1"),
    ],
)
def test_invariants_point_at_field(mutate, path: str) -> None:  # type: ignore[no-untyped-def]
    r = _prd()
    mutate(r)
    assert path in [e.path for e in validate(r)]


def test_clip_longer_than_preset_is_rejected_not_cut() -> None:
    r = _prd()
    r["outputs"][0]["preset"] = "shorts"  # 3 min max
    r["segments"] = [{"start_ms": 0, "end_ms": 181_000}]
    r["layout"], r["camera"]["9:16"]["keyframes"] = [], []
    with pytest.raises(RecipeInvalid) as e:
        load(r)
    assert e.value.errors[0].path == "/outputs/0/preset"


def test_migrate_keeps_v1_and_rejects_unknown() -> None:
    assert migrate(_prd()) == _prd()
    for v in (0, 2, "1", None):
        with pytest.raises(ValueError, match="schema_version"):
            migrate({**_prd(), "schema_version": v})


def test_builder_makes_valid_recipe(tmp_path: Path) -> None:
    work = {"duration_ms": 60_000, "width": 1920, "height": 1080, "fps": 30}
    (tmp_path / "media.json").write_text(json.dumps({"sha256": "ab" * 32, "work": work}))
    words = [{"t0_ms": t, "t1_ms": t + 300, "text": f"w{t}", "prob": 1, "aligned": True} for t in range(0, 60_000, 500)]
    seg = {"start_ms": 0, "end_ms": 60_000, "text": "", "language": "id", "words": words}
    (tmp_path / "transcript.json").write_text(json.dumps({"languages": {"id": 1.0}, "segments": [seg]}))
    r = load(new(tmp_path, 10_000, 20_000, "1:1", "kotak"))
    assert r["segments"] == [{"start_ms": 10_000, "end_ms": 20_000}]
    assert r["captions"]["words"][0] == {"t0_ms": 0, "t1_ms": 300, "text": "w10000"}
    assert r["outputs"][0]["width"] == r["outputs"][0]["height"] == 1080
    # Every aspect the schema (and so the dashboard) offers has an output size and preset.
    from naraclipper.core.recipe.generated import Aspect

    for a in Aspect:
        out = load(new(tmp_path, 10_000, 20_000, a.value))["outputs"][0]
        w, h = (int(x) for x in a.value.split(":"))
        assert abs(out["width"] / out["height"] - w / h) < 0.01, a
