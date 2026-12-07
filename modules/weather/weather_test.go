package weather

import (
	"testing"
	"time"
)

func TestSummarize_SplitsMorningAndAfternoon(t *testing.T) {
	// sunrise 06:00, sunset 18:00 -> solar noon 12:00
	const sr, ss = int64(6 * 3600), int64(18 * 3600)
	h := func(hour int64, clouds int, uvi float64, id int) OneCallHourly {
		return OneCallHourly{Dt: hour * 3600, Clouds: clouds, Uvi: uvi, Visibility: 10000, Weather: []OneCallCond{{ID: id}}}
	}
	resp := OneCallResponse{
		Daily: []OneCallDaily{{Dt: 12 * 3600, Sunrise: sr, Sunset: ss, Clouds: 50}},
		Hourly: []OneCallHourly{
			h(5, 100, 0, 804),                  // before sunrise: ignored
			h(8, 0, 1, 800), h(10, 20, 2, 801), // morning
			h(12, 80, 3, 500), h(16, 100, 0, 500), // afternoon
			h(20, 100, 0, 804), // after sunset: ignored
		},
	}
	w := summarize(resp)
	if w.CloudinessMorning != 10 || w.CloudinessAfternoon != 90 || w.Cloudiness != 50 {
		t.Fatalf("clouds m/a/all = %d/%d/%d, want 10/90/50", w.CloudinessMorning, w.CloudinessAfternoon, w.Cloudiness)
	}
	if w.UVIAvg != 1.5 {
		t.Fatalf("uvi avg = %v, want 1.5", w.UVIAvg)
	}
	if w.PoorWeatherPct != 50 {
		t.Fatalf("poor weather = %d, want 50", w.PoorWeatherPct)
	}
	if w.DayTimeMinutes != 720 || w.VisibilityAvg != 10000 {
		t.Fatalf("daytime/visibility = %d/%d", w.DayTimeMinutes, w.VisibilityAvg)
	}
}

func TestSummarize_NoHourlyFallsBackToDaily(t *testing.T) {
	w := summarize(OneCallResponse{Daily: []OneCallDaily{{Dt: 1, Sunrise: 0, Sunset: 3600, Clouds: 42}}})
	if w.Cloudiness != 42 || w.CloudinessMorning != 42 || w.CloudinessAfternoon != 42 {
		t.Fatalf("got %+v", w)
	}
}

func TestCombineSamples(t *testing.T) {
	day := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	e := func(clouds, vis int, uvi float64, id int) TimemachineEntry {
		return TimemachineEntry{Clouds: clouds, Visibility: vis, Uvi: uvi, Weather: []OneCallCond{{ID: id}}, Sunrise: 3600, Sunset: 3600 + 720*60}
	}
	morning, noon, afternoon := e(10, 10000, 1, 800), e(40, 8000, 3, 500), e(100, 6000, 2, 804)
	w := combineSamples(day, noon, morning, afternoon, true)
	if w.CloudinessMorning != 10 || w.CloudinessAfternoon != 100 || w.Cloudiness != 50 {
		t.Fatalf("clouds %d/%d/%d", w.CloudinessMorning, w.CloudinessAfternoon, w.Cloudiness)
	}
	if !w.HasUVI || w.UVIAvg != 2 || w.VisibilityAvg != 8000 || w.PoorWeatherPct != 33 || w.DayTimeMinutes != 720 {
		t.Fatalf("got %+v", w)
	}
	if combineSamples(day, noon, morning, afternoon, false).HasUVI {
		t.Fatal("UVI must be unknown for old days")
	}
}
