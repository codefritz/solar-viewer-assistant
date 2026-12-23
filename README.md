# solar-viewer-assistant

Go (1.20) job that fetches daily solar energy yield (NEP Viewer API) and Berlin weather (OpenWeather One Call 3.0), stores both in MySQL (`defaultdb`), predicts daily energy yield, saves predictions for comparison against actuals, and sends a daily outlook via Telegram. Data is visualized in Grafana (`grafana_board.json`).

<img width="679" alt="image" src="https://github.com/codefritz/solar-viewer-assistant/assets/6002770/cd8d9a02-9dbb-4af2-8c87-1159d5f742f0">

## Features

- **Daily data collection:** fetches energy yield from NEP Viewer and daytime weather from OpenWeather One Call 3.0 (overall, morning/East, and afternoon/West cloudiness, UV index, visibility, poor-weather share, rain/snow/fog hour shares and mm volumes, and average temperature in °C).
- **Daily yield prediction:** distance-weighted k-NN forecast (top 15 historical days) using cloudiness, daylight duration, morning/afternoon cloudiness, visibility, and poor-weather share, with a p25–p75 range and seasonal fallback.
- **Prediction tracking:** stores every daily forecast in `prediction_history` to compare against actual outcomes in `energy_history`.
- **Telegram outlook:** sends a daily Markdown weather and energy forecast summary when `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID` are set.
- **Grafana dashboard:** [grafana_board.json](grafana_board.json) includes **Energy**, **Predictions** (predicted vs. actual chart and table), and **Weather [beta]** (clouds, daylight, morning/afternoon split, UVI, poor weather, visibility, rain/snow volume, rain/snow/fog shares, and temperature).

## Usage

```bash
go run main.go        # requires env vars and reachable MySQL DB
go test ./...         # run unit tests (analytics, weather)
go build ./...
go vet ./...
```

### Environment variables

- `DB_URL` (`host:port`), `DB_USER`, `DB_PASS`, optional `DB_NAME` (default `defaultdb`) — MySQL connection
- `NEP_USER`, `AUTH_TOKEN`, `SIGN` — NEP Viewer API auth
- `OW_API_KEY` — OpenWeather One Call 3.0 API key
- `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` — optional Telegram notification

### Alternate run modes

- **Weather backfill:** set `BACKFILL_FROM` (`YYYY-MM-DD`), optional `BACKFILL_TO` (default yesterday), and optional `BACKFILL_MAX_DAYS` (e.g. `300` to stay under the 1,000 calls/day free tier at 3 calls/day). Fills missing or incomplete `weather_history` rows via OpenWeather `timemachine` and exits.
- **Manual energy import:** set `ENERGY_IMPORT` (e.g. `2026-12-05=1.410;2026-12-06=2.270`) to upsert completed daily kWh values into `energy_history` and exit. Also available via the manual GitHub Action `.github/workflows/energy-import.yml`.

### Database

- Initial schema: `db_init.sql` (`energy_history`, `weather_history`, `prediction_history`).
- Existing DB migration for rain/snow/fog and temperature columns: `migrate_weather_precip_temp.sql`.

### Helper scripts

- `./commit-and-push.sh` — interactive Conventional Commit helper (prompts for change type, optional scope, and message, then commits and pushes to the current branch).

Runs automatically via GitHub Actions (`.github/workflows/go.yml`) and can also be run locally.

## Documentation

- [How the daily energy prediction works](doc/prediction-logic.md)
- [ML experiment](ml/README.md)
