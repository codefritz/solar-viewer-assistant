package domain

import (
	"time"
)

type DayReport struct {
	ReportDate time.Time
	Energy     float64
}

type Weather struct {
	ReportDate     time.Time
	Cloudiness     int
	DayTimeMinutes int

	// Daytime breakdown from One Call hourly[]. Morning = sunrise..solar noon
	// (East modules), afternoon = solar noon..sunset (West modules).
	CloudinessMorning   int
	CloudinessAfternoon int
	// UVIAvg is the mean UV index over daytime hours (proxy for the radiation
	// that actually reaches the ground).
	UVIAvg float64
	// HasUVI is false when no UV index is known (OpenWeather serves historical UVI for ~5 days only).
	HasUVI bool
	// VisibilityAvg is the mean daytime visibility in metres (max 10000).
	VisibilityAvg int
	// PoorWeatherPct is the share (0-100) of daytime hours whose weather[0].id
	// is a thunderstorm, drizzle, rain, snow or atmosphere (fog, mist, ...) code, i.e. id < 800.
	PoorWeatherPct int

	// Step-2 precipitation and temperature breakdown (daytime hours).
	RainMM       float64
	SnowMM       float64
	RainHoursPct int
	SnowHoursPct int
	FogHoursPct  int
	TempAvg      float64
	HasTemp      bool

	// HourlyPoints is the number of daytime hourly data points the values are based on.
	// A forecast fetched late in the day has few (or none) and is less reliable.
	HourlyPoints int
}
