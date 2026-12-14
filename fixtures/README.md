# Fixtures

Small test inputs that live in the repo so every engine feature can be tested offline (PRD §1 C.8).

| Path | What | License |
|---|---|---|
| `media/*.mp4` | Synthetic videos made by `make.sh` from FFmpeg test sources: scene cuts, 90° rotation, VFR, no audio, and a text file named `.mp4` | Generated, AGPL-3.0-only like the repo |
| `id-testset/normalization.json` | Indonesian number/abbreviation normalization cases ("25rb" → 25000) | Written for this repo, AGPL-3.0-only |
| `id-testset/manifest.json` | Indonesian speech clips with reference transcripts, downloaded into the cache by the eval tooling, never committed | Per entry (`license` field) |

Rules:

- Total committed media stays under 2 MB. Anything larger goes in a manifest with URL, license, and sha256.
- Every non-generated file records its source and license here or in its manifest.
- No ML models and no copyrighted media in the repo (PRD §8.4).

Regenerate synthetic media with `fixtures/make.sh` (needs FFmpeg ≥ 6).
