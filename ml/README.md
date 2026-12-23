# Prediction model experiment

Offline comparison of ML models against the Go k-NN predictor (`modules/analytics`).
Does not touch the database or the daily job.

## 1. Export the data (once)

```
mkdir -p ml/data
mysql -h wp1058313.server-he.de -u 'db1058313-solar' -p -B 'db1058313-solar' \
  -e "SELECT w.*, e.energy_kw FROM weather_history w JOIN energy_history e USING (reporting_date) ORDER BY w.reporting_date" \
  > ml/data/history.tsv
```

To train on the weather the job *forecast* (what it sees in production) instead of the weather stored in `weather_history`, replace `weather_history w` with `weather_forecast w` in the query
(needs a few weeks of collected forecasts; rows with fewer than `--min-hourly-points` are skipped).

(`-B` writes TSV with `NULL` for empty values; the script handles both.)

## 2. Run

```
python3 -m venv ml/.venv
ml/.venv/bin/pip install -r ml/requirements.txt
ml/.venv/bin/python ml/train_eval.py            # --help for options
```

Reports, for each model: MAE, RMSE, R2, bias and MAE% on days it was not trained on, via
a chronological holdout (newest 20% of days) and a blocked 5-fold CV (whole weeks held out).
It also compares the 50% prediction interval with the Go p25-p75 range and prints feature
importance. Predictions for the holdout go to `ml/out/holdout_predictions.csv`.

Notes:
- Days with NULL weather details are kept (models impute or handle NULL); features with >30% NULL are dropped. Backfill weather to use them.
- Broken NEP zeros are dropped; zero-energy days with snow_hours_pct >= 50 are kept.
- Features are observed weather; production uses the forecast, so real errors are larger.
