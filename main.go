package main

import (
	"log"
	"os"
	"solar-viewer.de/modules/analytics"
	"solar-viewer.de/modules/domain"
	"solar-viewer.de/modules/nepviewer"
	"solar-viewer.de/modules/telegram"
	"solar-viewer.de/modules/weather"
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
	log.Printf("Backfilling %d missing weather days (%s to %s)", len(missing), from.Format("2006-01-02"), to.Format("2006-01-02"))

	var reports []domain.Weather
	for _, day := range missing {
		w, err := weather.FetchWeatherForDate(day)
		if err != nil {
			log.Fatal(err)
		}
		reports = append(reports, w)
	}
	analytics.BackfillWeather(reports)
	log.Println("Backfill is done.")
}

func main() {
	if from := os.Getenv("BACKFILL_FROM"); from != "" {
		backfillWeather(from)
		return
	}

	log.Println("Hello, Solar Viewer! Start updating the data...")
	dayReports := nepviewer.FetchLatestData()
	weatherReport := weather.FetchWeather()
	analytics.UpdateHistory(dayReports, weatherReport)
	predictedEnergy := analytics.PredictEnergy(weatherReport)
	telegram.SendWeatherOutlook(weatherReport, predictedEnergy)

	log.Println(weatherReport)
	log.Println("Update is done.")
}
