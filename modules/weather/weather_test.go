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
	if w.HourlyPoints != 4 {
		t.Fatalf("hourly points = %d, want 4", w.HourlyPoints)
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

func TestSummarize_SplitsRainSnowFogAndTemp(t *testing.T) {
	const sr, ss = int64(6 * 3600), int64(18 * 3600)
	resp := OneCallResponse{
		Daily: []OneCallDaily{{Dt: 12 * 3600, Sunrise: sr, Sunset: ss, Clouds: 80}},
		Hourly: []OneCallHourly{
			{Dt: 8 * 3600, Clouds: 90, Temp: 0.0, Visibility: 1000, Weather: []OneCallCond{{ID: 741}}},                         // fog
			{Dt: 10 * 3600, Clouds: 100, Temp: -1.0, Visibility: 3000, Weather: []OneCallCond{{ID: 600}}, Snow: &OneCallPrecip{OneHour: 1.5}}, // snow
			{Dt: 12 * 3600, Clouds: 80, Temp: 3.0, Visibility: 8000, Weather: []OneCallCond{{ID: 500}}, Rain: &OneCallPrecip{OneHour: 0.75}},  // rain
			{Dt: 16 * 3600, Clouds: 50, Temp: 2.0, Visibility: 10000, Weather: []OneCallCond{{ID: 802}}},                        // scattered clouds
		},
	}
	w := summarize(resp)
	if !w.HasTemp || w.TempAvg != 1.0 {
		t.Fatalf("temp = %v (has=%v), want 1.0", w.TempAvg, w.HasTemp)
	}
	if w.RainMM != 0.75 || w.SnowMM != 1.5 {
		t.Fatalf("rain/snow mm = %v/%v, want 0.75/1.5", w.RainMM, w.SnowMM)
	}
	if w.RainHoursPct != 25 || w.SnowHoursPct != 25 || w.FogHoursPct != 25 || w.PoorWeatherPct != 75 {
		t.Fatalf("pcts r/s/f/poor = %d/%d/%d/%d, want 25/25/25/75", w.RainHoursPct, w.SnowHoursPct, w.FogHoursPct, w.PoorWeatherPct)
	}
}

func TestCombineSamples_PrecipAndTemp(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	morning := TimemachineEntry{Clouds: 100, Temp: -2.0, Visibility: 2000, Weather: []OneCallCond{{ID: 601}}, Snow: &OneCallPrecip{OneHour: 1.0}, Sunrise: 7 * 3600, Sunset: 16 * 3600}
	noon := TimemachineEntry{Clouds: 100, Temp: 0.0, Visibility: 4000, Weather: []OneCallCond{{ID: 701}}, Sunrise: 7 * 3600, Sunset: 16 * 3600}
	afternoon := TimemachineEntry{Clouds: 90, Temp: 2.0, Visibility: 6000, Weather: []OneCallCond{{ID: 500}}, Rain: &OneCallPrecip{OneHour: 0.5}, Sunrise: 7 * 3600, Sunset: 16 * 3600}
	w := combineSamples(day, noon, morning, afternoon, false)
	if !w.HasTemp || w.TempAvg != 0.0 {
		t.Fatalf("temp = %v (has=%v), want 0.0", w.TempAvg, w.HasTemp)
	}
	// 9h daylight: mean rate * 9h -> rain 0.5/3*9 = 1.5, snow 1.0/3*9 = 3.0
	if w.RainMM != 1.5 || w.SnowMM != 3.0 {
		t.Fatalf("rain/snow mm = %v/%v, want 1.5/3.0", w.RainMM, w.SnowMM)
	}
	if w.RainHoursPct != 33 || w.SnowHoursPct != 33 || w.FogHoursPct != 33 || w.PoorWeatherPct != 100 {
		t.Fatalf("pcts r/s/f/poor = %d/%d/%d/%d, want 33/33/33/100", w.RainHoursPct, w.SnowHoursPct, w.FogHoursPct, w.PoorWeatherPct)
	}
}
