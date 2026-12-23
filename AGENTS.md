# AGENTS.md

This file provides guidance to AI coding agents when working with this repository.

## Overview

Go (1.20) job that fetches daily solar energy yield (NEP Viewer API) plus Berlin weather (`52.57, 13.40`, Pankow, OpenWeather One Call 3.0), stores both in a MySQL database (`defaultdb`, visualized in Grafana via `grafana_board.json`), predicts daily energy yield, saves predictions in `prediction_history`, and sends a daily outlook via Telegram. There is no lint config.

## Commands

- Run: `go run main.go` (requires the env vars below and a reachable MySQL DB)
- Test: `go test ./...` (unit tests in `modules/analytics` and `modules/weather`)
- Build/vet: `go build ./...`, `go vet ./...`
- Commit helper: `./commit-and-push.sh` (interactive Conventional Commit + push script)
- Schema: `db_init.sql` (tables `energy_history`, `weather_history`, `weather_forecast`, `prediction_history`, all keyed by `reporting_date`, in DB `defaultdb`); migration for step-2 weather columns is `migrate_weather_precip_temp.sql`

## Environment variables

- `DB_URL` (`host:port`), `DB_USER`, `DB_PASS`, optional `DB_NAME` (default `defaultdb`) — MySQL (`modules/analytics`)
- `NEP_USER`, `AUTH_TOKEN`, `SIGN` — NEP Viewer request auth (`modules/nepviewer`)
- `OW_API_KEY` — OpenWeather One Call 3.0 (`modules/weather`)
- `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` — optional Telegram outlook notification (`modules/telegram`; skipped if unset)

The GitHub Action (`.github/workflows/go.yml`) runs `go run main.go` daily on a cron schedule (currently `'10 9 * * *'` with a `TEMP test` comment; intended schedule is `'17 6 * * *'`, i.e. 07:17 Berlin in winter / 08:17 in summer, no `timezone` key since scheduled runs were unreliable with it; off-peak minute because GitHub delays/drops top-of-hour schedules), on manual `workflow_dispatch`, and on every push to `main`. It passes `DB_*` (incl. `DB_NAME`), `NEP_USER`, `OW_API_KEY`, `TELEGRAM_*` as secrets and `BACKFILL_*` as variables (it does not pass `AUTH_TOKEN` or `SIGN`).

### Alternate run modes

- `BACKFILL_FROM` (`YYYY-MM-DD`), optional `BACKFILL_TO` (default yesterday), optional `BACKFILL_MAX_DAYS` (cap per run, most recent days first) — when `BACKFILL_FROM` is set, `main.go` only backfills `weather_history` rows that are missing or incomplete (`cloudiness_morning IS NULL OR temp_avg IS NULL`), via OpenWeather One Call 3.0 `timemachine` (needs that subscription on `OW_API_KEY`; **3 calls per day**: midday sample plus one in the middle of the morning and of the afternoon daylight; free tier is 1,000 calls/day), and exits. Historical `uvi` is only served for ~5 days back, so `uvi_avg` stays `NULL` for older days. If the daily quota runs out it stops and keeps what it fetched.
- `ENERGY_IMPORT` (e.g. `2026-12-05=1.410;2026-12-06=2.270`) — when set, `main.go` only upserts these daily kWh values into `energy_history` and exits (parser/validation in `modules/analytics/energy_import.go`: completed days only, 0–20 kWh, max 366 entries). Used by the manual workflow `.github/workflows/energy-import.yml` (`workflow_dispatch` with an `energy` input; only repo writers can start it).

## Architecture

`main.go` is a linear pipeline: `nepviewer.FetchLatestData()` → `weather.FetchWeather()` → `analytics.UpdateHistory(...)` → `analytics.SaveWeatherForecast(...)` → `analytics.ForecastDailyEnergy(...)` → `analytics.SavePrediction(...)` → `telegram.SendWeatherOutlook(...)`. Module path is `solar-viewer.de`; packages live in `modules/`:

- `domain` — shared structs `DayReport` and `Weather`.
- `nepviewer` — POSTs to the NEP echarts endpoint (`api.nepviewer.net/v2/site/statistics/echarts`) with a date-range payload and maps `xAxisData` (day/month strings, current year assumed) and `series[0]` to `DayReport`s. On fetch or parse errors it deliberately falls back to a single zero-energy report for yesterday instead of failing.
- `weather` — fetches One Call 3.0 and reduces today's daytime `hourly[]` (sunrise→sunset) to `domain.Weather`: average clouds plus morning (sunrise→solar noon, East) / afternoon (solar noon→sunset, West) clouds, average `uvi`, average visibility, poor-weather share (`weather[0].id < 800`), rain/snow/fog hour shares (`200–599`, `600–699`, `700–799`), rain/snow volume (`rain_mm`, `snow_mm`), and average temperature (`temp_avg`, °C). `timemachine` backfill requests `&units=metric` and scales 3-sample mean mm/h rates by daytime duration. `analytics` adds missing `weather_history` columns on first run if permitted (falls back to legacy columns if `ALTER` is denied).
- `analytics` — opens a package-level `db` handle (`connect()`, which pings and test-queries) and upserts rows. Failures use `log.Fatal`, so any DB error aborts the run. `SaveWeatherForecast` archives the run-time weather (the forecast the job saw) in `weather_forecast` (same columns as `weather_history` plus `issued_at` and `hourly_points`; created on first run if permitted; a rerun only replaces the row if it has at least as many `hourly_points`, so a late evening rerun cannot clobber the morning forecast; failures only log). Also provides `PredictEnergy` / `ForecastDailyEnergy` (distance-weighted k-NN average, top 15, over historical days matching `cloudiness`, `day_minutes`, and when available `cloudiness_morning`, `cloudiness_afternoon`, `visibility_avg`, `poor_weather_pct`, normalized by active feature weight, returning a p25–p75 range `DailyForecast`, with a seasonal heuristic fallback when no historical matches exist) and `SavePrediction` (creates `prediction_history` on first run if permitted and upserts the forecast for comparison with `energy_history`). `uvi_avg` is stored and shown in Telegram but not used in k-NN matching (historical UVI is only served ~5 days back). `MissingWeatherDates` treats rows as incomplete if `cloudiness_morning IS NULL OR temp_avg IS NULL`. The rain/snow/fog/temp columns are collected and stored now, ready to be wired into `ForecastDailyEnergy`.
- `telegram` — sends a Markdown weather outlook and predicted energy message to Telegram via the Bot API when `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID` are set.

## Grafana

Live dashboard: `Solar Viewer` (UID `edjm5qzm8treob`, v2 schema `dashboard.grafana.app/v2`, datasource `fdhshjee14ydcf`), mirrored in `grafana_board.json`. Contains three rows: **Energy**, **Predictions** (`panel-15` bar chart, `panel-16` comparison table), and **Weather [beta]** (including `panel-17` rain/snow mm, `panel-18` rain/snow/fog hour shares, `panel-19` avg temperature).

## Known quirks & data findings

- `modules/nepviewer/nepviewer.go` currently sends a hardcoded `RangeDate: "2025-08-01~2025-08-01"`, and `.github/workflows/go.yml` omits `AUTH_TOKEN` and `SIGN` — causing failed fetches to fall back to `0` kWh rows in `energy_history`.
- `ForecastDailyEnergy` filters `WHERE e.energy_kw > 0` to ignore broken NEP fallback zeros, which also excludes genuine `0.00` kWh snow days (e.g. `2026-12-13`, `2026-12-14`).
- OpenWeather `timemachine` often reports `snow.1h = 0` (`snow_mm = 0`) even when `weather[0].id` is snow (`600–699`). When wiring precipitation into `ForecastDailyEnergy`, prefer **`snow_hours_pct` / `rain_hours_pct`** over `snow_mm`.
- `.github/workflows/go.yml` has a temporary cron (`'10 9 * * *'`).
- `fallbackPredictEnergy` in `modules/analytics/analytics.go` is tuned for a 40-module East/West array (`clearSkyKWh` up to 90 kWh), consistent with mid-December yields around 5 kWh.
