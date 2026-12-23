package main

import (
	"log"
	"os"
	"solar-viewer.de/modules/analytics"
	"solar-viewer.de/modules/domain"
	"solar-viewer.de/modules/nepviewer"
	"solar-viewer.de/modules/telegram"
	"solar-viewer.de/modules/weather"
	"strconv"
	"time"
)

// backfillWeather fills missing weather_history rows between BACKFILL_FROM and
// BACKFILL_TO (YYYY-MM-DD, TO defaults to yesterday).
func backfillWeather(fromStr string) {
	from, err := time.Parse("2006-01-02", fromStr)
	if err != nil {
		log.Fatalf("invalid BACKFILL_FROM: %s", err)
	}
	to := time.Now().UTC().AddDate(0, 0, -1)
	if toStr := os.Getenv("BACKFILL_TO"); toStr != "" {
		if to, err = time.Parse("2006-01-02", toStr); err != nil {
			log.Fatalf("invalid BACKFILL_TO: %s", err)
		}
	}

	missing := analytics.MissingWeatherDates(from, to)
	// Each day costs 3 OpenWeather calls; BACKFILL_MAX_DAYS caps a run (most recent days first).
	if v := os.Getenv("BACKFILL_MAX_DAYS"); v != "" {
		max, err := strconv.Atoi(v)
		if err != nil || max < 0 {
			log.Fatalf("invalid BACKFILL_MAX_DAYS: %q", v)
		}
		if len(missing) > max {
			missing = missing[len(missing)-max:]
		}
	}
	log.Printf("Backfilling %d weather days to complete (%s to %s), ~%d API calls", len(missing), from.Format("2006-01-02"), to.Format("2006-01-02"), 3*len(missing))

	var reports []domain.Weather
	for _, day := range missing {
		w, err := weather.FetchWeatherForDate(day)
		if err != nil {
			// Keep what was fetched so far (e.g. daily API quota exhausted).
			log.Printf("Stopping backfill early: %s", err)
			break
		}
		reports = append(reports, w)
	}
	analytics.BackfillWeather(reports)
	log.Println("Backfill is done.")
}

// importEnergy stores manually supplied daily energy values (ENERGY_IMPORT, e.g.
// "2026-12-05=1.410;2026-12-06=2.270") and exits without fetching anything else.
func importEnergy(text string) {
	reports, err := analytics.ParseEnergyImport(text, time.Now().UTC())
	if err != nil {
		log.Fatalf("invalid ENERGY_IMPORT: %s", err)
	}
	analytics.ImportEnergy(reports)
	log.Println("Energy import is done.")
}

func main() {
	if text := os.Getenv("ENERGY_IMPORT"); text != "" {
		importEnergy(text)
		return
	}
	if from := os.Getenv("BACKFILL_FROM"); from != "" {
		backfillWeather(from)
		return
	}

	log.Println("Hello, Solar Viewer! Start updating the data...")
	dayReports := nepviewer.FetchLatestData()
	weatherReport := weather.FetchWeather()
	analytics.UpdateHistory(dayReports, weatherReport)
	analytics.SaveWeatherForecast(weatherReport)
	forecast := analytics.ForecastDailyEnergy(weatherReport)
	analytics.SavePrediction(weatherReport.ReportDate, forecast)
	telegram.SendWeatherOutlook(weatherReport, forecast.ExpectedKWh)

	log.Println(weatherReport)
	log.Println("Update is done.")
}
