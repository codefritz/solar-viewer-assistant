package analytics

import (
	"math"
	"solar-viewer.de/modules/domain"
	"strings"
	"testing"
)

func TestPredictFromSamples_EmptyFallsBack(t *testing.T) {
	target := domain.Weather{Cloudiness: 50, DayTimeMinutes: 600}
	got := predictFromSamples(nil, target)
	want := fallbackPredictEnergy(target)
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPredictFromSamples_WeightsCloserMatchesHigher(t *testing.T) {
	target := domain.Weather{Cloudiness: 20, DayTimeMinutes: 500}
	samples := []weatherEnergySample{
		{Cloudiness: 20, DayTimeMinutes: 500, EnergyKW: 8.0}, // exact match
		{Cloudiness: 55, DayTimeMinutes: 590, EnergyKW: 2.0}, // far match
	}
	got := predictFromSamples(samples, target)
	// Exact match should dominate far match (> 7.5 kWh).
	if got <= 7.5 || got > 8.0 {
		t.Fatalf("expected prediction dominated by exact match (>7.5, <=8.0), got %v", got)
	}
}

func TestPredictFromSamples_TopKLimitsDistantOutliers(t *testing.T) {
	target := domain.Weather{Cloudiness: 10, DayTimeMinutes: 800}
	samples := make([]weatherEnergySample, 0, 20)
	for i := 0; i < 15; i++ {
		samples = append(samples, weatherEnergySample{
			Cloudiness:     10,
			DayTimeMinutes: 800,
			EnergyKW:       10.0,
		})
	}
	for i := 0; i < 5; i++ {
		samples = append(samples, weatherEnergySample{
			Cloudiness:     40,
			DayTimeMinutes: 900,
			EnergyKW:       1.0,
		})
	}
	got := predictFromSamples(samples, target)
	if math.Abs(got-10.0) > 1e-9 {
		t.Fatalf("expected top-15 exact matches to yield 10.0, got %v", got)
	}
}

func TestForecastFromSamples_RangeAndSampleCount(t *testing.T) {
	target := domain.Weather{Cloudiness: 25, DayTimeMinutes: 600}
	samples := []weatherEnergySample{
		{Cloudiness: 25, DayTimeMinutes: 600, EnergyKW: 10.0},
		{Cloudiness: 25, DayTimeMinutes: 600, EnergyKW: 20.0},
		{Cloudiness: 25, DayTimeMinutes: 600, EnergyKW: 30.0},
		{Cloudiness: 25, DayTimeMinutes: 600, EnergyKW: 40.0},
		{Cloudiness: 25, DayTimeMinutes: 600, EnergyKW: 50.0},
	}
	f := forecastFromSamples(samples, target)
	if f.SampleCount != 5 {
		t.Fatalf("expected SampleCount 5, got %d", f.SampleCount)
	}
	if math.Abs(f.ExpectedKWh-30.0) > 1e-9 {
		t.Fatalf("expected 30.0, got %v", f.ExpectedKWh)
	}
	if f.LowKWh != 20.0 || f.HighKWh != 40.0 {
		t.Fatalf("expected p25/p75 range [20, 40], got [%v, %v]", f.LowKWh, f.HighKWh)
	}
}

func TestFallbackPredictEnergy_BerlinEastWestSeasonalCurve(t *testing.T) {
	winterClear := fallbackPredictEnergy(domain.Weather{Cloudiness: 0, DayTimeMinutes: 460})
	summerClear := fallbackPredictEnergy(domain.Weather{Cloudiness: 0, DayTimeMinutes: 1010})
	summerCloudy := fallbackPredictEnergy(domain.Weather{Cloudiness: 100, DayTimeMinutes: 1010})

	if winterClear >= 10.0 || winterClear <= 0 {
		t.Fatalf("expected low winter clear-sky estimate (<10 kWh), got %v", winterClear)
	}
	if summerClear <= 80.0 {
		t.Fatalf("expected high summer clear-sky estimate (>80 kWh), got %v", summerClear)
	}
	if summerCloudy <= 15.0 || summerCloudy >= summerClear {
		t.Fatalf("expected diffuse summer overcast estimate (15..%v kWh), got %v", summerClear, summerCloudy)
	}
}

func intPtr(v int) *int { return &v }

func TestPredictFromSamples_UsesDetailFields(t *testing.T) {
	target := domain.Weather{
		Cloudiness:          50,
		DayTimeMinutes:      600,
		CloudinessMorning:   20,
		CloudinessAfternoon: 80,
		VisibilityAvg:       10000,
		PoorWeatherPct:      0,
	}
	samples := []weatherEnergySample{
		{
			Cloudiness:          50,
			DayTimeMinutes:      600,
			CloudinessMorning:   intPtr(20),
			CloudinessAfternoon: intPtr(80),
			VisibilityAvg:       intPtr(10000),
			PoorWeatherPct:      intPtr(0),
			EnergyKW:            4.0,
		},
		{
			Cloudiness:          50,
			DayTimeMinutes:      600,
			CloudinessMorning:   intPtr(80),
			CloudinessAfternoon: intPtr(20),
			VisibilityAvg:       intPtr(2000),
			PoorWeatherPct:      intPtr(90),
			EnergyKW:            0.5,
		},
	}
	got := predictFromSamples(samples, target)
	if got <= 3.5 || got > 4.0 {
		t.Fatalf("expected detail-matched sample (4.0) to dominate, got %v", got)
	}
}

func TestPredictFromSamples_MixedNullDetailFieldsNormalized(t *testing.T) {
	target := domain.Weather{
		Cloudiness:          50,
		DayTimeMinutes:      600,
		CloudinessMorning:   20,
		CloudinessAfternoon: 80,
		VisibilityAvg:       10000,
		PoorWeatherPct:      10,
	}
	// Both have identical overall cloudiness and daylight; the detailed sample matches
	// exactly on every detail column, so normalizing by feature weight must give both
	// equal distance (average = 3.0) rather than penalizing the detailed row.
	samples := []weatherEnergySample{
		{
			Cloudiness:     50,
			DayTimeMinutes: 600,
			EnergyKW:       2.0,
		},
		{
			Cloudiness:          50,
			DayTimeMinutes:      600,
			CloudinessMorning:   intPtr(20),
			CloudinessAfternoon: intPtr(80),
			VisibilityAvg:       intPtr(10000),
			PoorWeatherPct:      intPtr(10),
			EnergyKW:            4.0,
		},
	}
	got := predictFromSamples(samples, target)
	if math.Abs(got-3.0) > 1e-9 {
		t.Fatalf("expected equal weight for exact detailed match and legacy NULL match (3.0), got %v", got)
	}
}

func TestForecastUpsertSQL_KeepsEarlierForecastAndAssignsPointsLast(t *testing.T) {
	q := forecastUpsertSQL()
	for _, c := range forecastColumns {
		if !strings.Contains(q, "`"+c+"` = IF(VALUES(`hourly_points`) >= `hourly_points`") {
			t.Fatalf("column %s is not guarded by the hourly_points check:\n%s", c, q)
		}
	}
	// MySQL assigns left to right: hourly_points must come after every column that reads it.
	if !strings.HasSuffix(q, "`hourly_points` = IF(VALUES(`hourly_points`) >= `hourly_points`, VALUES(`hourly_points`), `hourly_points`);") {
		t.Fatalf("hourly_points must be assigned last:\n%s", q)
	}
	if got, want := strings.Count(q[:strings.Index(q, "VALUES (")], "`,"), 2+len(forecastColumns); got != want {
		t.Fatalf("column list has %d separators, want %d", got, want)
	}
	if got, want := strings.Count(q[strings.Index(q, "VALUES ("):strings.Index(q, "ON DUPLICATE")], "?"), 3+len(forecastColumns); got != want {
		t.Fatalf("%d placeholders, want %d", got, want)
	}
}
