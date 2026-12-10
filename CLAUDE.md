# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

Go (1.20) job that fetches daily energy yield of a balcony solar plant (NEP Viewer API) plus weather (OpenWeather) and stores both in a MySQL database, which is visualized in Grafana (`grafana_board.json`). There are no tests and no lint config.

## Commands

- Run: `go run main.go` (requires the env vars below and a reachable MySQL DB)
- Build/vet: `go build ./...`, `go vet ./...`
- Schema: `db_init.sql` (tables `energy_history`, `weather_history`, both keyed by `reporting_date`, in DB `defaultdb`)

## Environment variables

- `DB_URL`, `DB_USER`, `DB_PASS` — MySQL (`modules/analytics`)
- `NEP_USER`, `AUTH_TOKEN`, `SIGN` — NEP Viewer request auth (`modules/nepviewer`)
- `OW_API_KEY` — OpenWeather (`modules/weather`)

The GitHub Action (`.github/workflows/go.yml`) runs `go run main.go` daily at 06:17 UTC, i.e. 07:17 Berlin in winter / 08:17 in summer (cron `17 6 * * *`, no `timezone` key since scheduled runs were unreliable with it; off-peak minute because GitHub delays/drops top-of-hour schedules), on manual `workflow_dispatch`, and on every push to `main`, but only passes `DB_*`, `NEP_USER` and `OW_API_KEY` as secrets.

- `BACKFILL_FROM` (YYYY-MM-DD), optional `BACKFILL_TO` (default yesterday), optional `BACKFILL_MAX_DAYS` (cap per run, most recent days first) — when `BACKFILL_FROM` is set, `main.go` only backfills `weather_history` rows that are missing or lack the morning/afternoon detail, via OpenWeather One Call 3.0 `timemachine` (needs that subscription on `OW_API_KEY`; **3 calls per day**: midday sample plus one in the middle of the morning and of the afternoon daylight; free tier is 1,000 calls/day), and exits. Historical `uvi` is only served for ~5 days back, so `uvi_avg` stays NULL for older days. If the daily quota runs out it stops and keeps what it fetched.

- `ENERGY_IMPORT` (e.g. `2026-12-05=1.410;2026-12-06=2.270`) — when set, `main.go` only upserts these daily kWh values into `energy_history` and exits (parser/validation in `modules/analytics/energy_import.go`: completed days only, 0–20 kWh, max 366 entries). Used by the manual workflow `.github/workflows/energy-import.yml` (`workflow_dispatch` with an `energy` input; only repo writers can start it).

## Architecture

`main.go` is a linear pipeline: `nepviewer.FetchLatestData()` → `weather.FetchWeather()` → `analytics.UpdateHistory(...)`. Module path is `solar-viewer.de`; packages live in `modules/`:

- `domain` — shared structs `DayReport` and `Weather`.
- `nepviewer` — POSTs to the NEP echarts endpoint with a date-range payload and maps `xAxisData` (day/month strings, current year assumed) and `series[0]` to `DayReport`s. On fetch or parse errors it deliberately falls back to a single zero-energy report for yesterday instead of failing.
- `weather` — fetches One Call 3.0 and reduces today's daytime `hourly[]` (sunrise→sunset) to `domain.Weather`: average clouds plus morning (sunrise→solar noon, East) / afternoon (solar noon→sunset, West) clouds, average `uvi`, average visibility and the share of hours with `weather[0].id < 800`. `analytics` adds the matching `weather_history` columns on first run if missing (falls back to the legacy columns if `ALTER` is not permitted). These extra fields are stored and shown in Telegram but not yet used by `PredictEnergy`.
- `analytics` — opens a package-level `db` handle (`connect()`, which pings and test-queries) and inserts rows. Failures use `log.Fatal`, so any DB error aborts the run.
