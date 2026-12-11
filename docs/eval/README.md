# Evaluation results

Metrics from PRD §6.4 ("Kerangka evaluasi"): WER per language, word timestamp delta (median, p90), Precision@10 of moments, clips cut mid-sentence (must be 0), processing time.

- Metric code: `engine/src/naraclipper/eval/`.
- Golden set manifest: `eval/manifest.json` (sources pending).
- Run on the sample: `cd engine && uv run python -m naraclipper.eval ../eval/sample.json ../docs/eval/sample.json`.

`sample.json` here only proves the pipeline runs. The real Indonesian WER baseline is recorded in M1.
