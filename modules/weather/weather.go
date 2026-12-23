package weather

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"math"
	"net/http"
	"os"
	"solar-viewer.de/modules/domain"
	"time"
)

const onecallUrl = "https://api.openweathermap.org/data/3.0/onecall"

func FetchWeather() domain.Weather {
	log.Printf("Fetching weather jsonData from the server %s...", onecallUrl)

	// set the openWeatherKey from the environment variable
	openWeatherKey := os.Getenv("OW_API_KEY")

	url := fmt.Sprintf("%s?lat=%s&lon=%s&exclude=minutely,alerts&units=metric&appid=%s", onecallUrl, "52.57", "13.40", openWeatherKey)
	jsonData := fetchData(url)

	log.Printf("jsonData length: %d\n", len(jsonData))

	var resp OneCallResponse
	err := json.Unmarshal([]byte(jsonData), &resp)
	if err != nil {
		log.Fatal(err)
	}

	return summarize(resp)
}

// summarize reduces a One Call response to the daytime figures of today.
func summarize(resp OneCallResponse) domain.Weather {
	var sunrise, sunset, dt int64
	if len(resp.Daily) > 0 {
		sunrise = resp.Daily[0].Sunrise
		sunset = resp.Daily[0].Sunset
		dt = resp.Daily[0].Dt
	} else {
		sunrise = resp.Current.Sunrise
		sunset = resp.Current.Sunset
		dt = resp.Current.Dt
	}
	solarNoon := sunrise + (sunset-sunrise)/2

	var all, morning, afternoon []OneCallHourly
	for _, h := range resp.Hourly {
		if h.Dt < sunrise || h.Dt > sunset {
			continue
		}
		all = append(all, h)
		if h.Dt < solarNoon {
			morning = append(morning, h)
		} else {
			afternoon = append(afternoon, h)
		}
	}

	clouds := avgClouds(all, -1)
	if clouds < 0 {
		if len(resp.Daily) > 0 {
			clouds = resp.Daily[0].Clouds
		} else {
			clouds = resp.Current.Clouds
		}
	}
	// A half without hourly points falls back to the whole-day value.
	cloudsMorning := avgClouds(morning, clouds)
	cloudsAfternoon := avgClouds(afternoon, clouds)

	var uviSum, tempSum, rainSum, snowSum float64
	var visSum, visCount, poor, rainHours, snowHours, fogHours int
	for _, h := range all {
		uviSum += h.Uvi
		tempSum += h.Temp
		if h.Rain != nil {
			rainSum += h.Rain.OneHour
		}
		if h.Snow != nil {
			snowSum += h.Snow.OneHour
		}
		if h.Visibility > 0 {
			visSum += h.Visibility
			visCount++
		}
		if len(h.Weather) > 0 {
			r, s, f, p := classifyCondition(h.Weather[0].ID)
			if r {
				rainHours++
			}
			if s {
				snowHours++
			}
			if f {
				fogHours++
			}
			if p {
				poor++
			}
		}
	}
	w := domain.Weather{
		ReportDate:          time.Unix(dt, 0).UTC(),
		Cloudiness:          clouds,
		DayTimeMinutes:      int((sunset - sunrise) / 60),
		CloudinessMorning:   cloudsMorning,
		CloudinessAfternoon: cloudsAfternoon,
		RainMM:              math.Round(rainSum*100) / 100,
		SnowMM:              math.Round(snowSum*100) / 100,
		HourlyPoints:        len(all),
	}
	if n := len(all); n > 0 {
		nf := float64(n)
		w.HasUVI = true
		w.UVIAvg = math.Round(uviSum/nf*100) / 100
		w.HasTemp = true
		w.TempAvg = math.Round(tempSum/nf*100) / 100
		w.PoorWeatherPct = int(math.Round(float64(poor) * 100 / nf))
		w.RainHoursPct = int(math.Round(float64(rainHours) * 100 / nf))
		w.SnowHoursPct = int(math.Round(float64(snowHours) * 100 / nf))
		w.FogHoursPct = int(math.Round(float64(fogHours) * 100 / nf))
	}
	if visCount > 0 {
		w.VisibilityAvg = visSum / visCount
	}

	log.Printf("Weather %s: clouds %d%% (morning %d%%, afternoon %d%%), temp %.1f°C, uvi avg %.2f, visibility avg %dm, poor %d%% (rain %d%%/%.2fmm, snow %d%%/%.2fmm, fog %d%%), daytime %d min (%d hourly points)",
		w.ReportDate.Format("2006-01-02"), w.Cloudiness, w.CloudinessMorning, w.CloudinessAfternoon,
		w.TempAvg, w.UVIAvg, w.VisibilityAvg, w.PoorWeatherPct,
		w.RainHoursPct, w.RainMM, w.SnowHoursPct, w.SnowMM, w.FogHoursPct,
		w.DayTimeMinutes, len(all))
	return w
}

// avgClouds returns the rounded mean cloudiness, or def if there are no points.
func avgClouds(hours []OneCallHourly, def int) int {
	if len(hours) == 0 {
		return def
	}
	sum := 0
	for _, h := range hours {
		sum += h.Clouds
	}
	return int(math.Round(float64(sum) / float64(len(hours))))
}

const timemachineUrl = "https://api.openweathermap.org/data/3.0/onecall/timemachine"

// uviHistoryDays is how far back OpenWeather serves a historical UV index
// (docs: "only for 5 days back"); we keep a margin.
const uviHistoryDays = 4

// FetchWeatherForDate fetches historical weather for the given day (One Call 3.0 "timemachine").
// It costs three API calls: a midday sample (which also yields sunrise/sunset), then one sample
// in the middle of the morning half and one in the middle of the afternoon half of the daylight.
// Requires a One Call 3.0 subscription on the API key.
func FetchWeatherForDate(date time.Time) (domain.Weather, error) {
	day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)

	noon, err := fetchTimemachine(day.Add(12 * time.Hour).Unix())
	if err != nil {
		return domain.Weather{}, fmt.Errorf("timemachine %s: %w", day.Format("2006-01-02"), err)
	}

	morningAt, afternoonAt := day.Add(8*time.Hour).Unix(), day.Add(15*time.Hour).Unix()
	if noon.Sunrise > 0 && noon.Sunset > noon.Sunrise {
		quarter := int64(noon.Sunset-noon.Sunrise) / 4
		morningAt, afternoonAt = int64(noon.Sunrise)+quarter, int64(noon.Sunset)-quarter
	}
	morning, err := fetchTimemachine(morningAt)
	if err != nil {
		return domain.Weather{}, fmt.Errorf("timemachine %s morning: %w", day.Format("2006-01-02"), err)
	}
	afternoon, err := fetchTimemachine(afternoonAt)
	if err != nil {
		return domain.Weather{}, fmt.Errorf("timemachine %s afternoon: %w", day.Format("2006-01-02"), err)
	}

	hasUVI := time.Since(day) < uviHistoryDays*24*time.Hour
	return combineSamples(day, noon, morning, afternoon, hasUVI), nil
}

// classifyCondition maps an OpenWeather weather[0].id code to rain (including
// thunderstorm and drizzle: 200-599), snow (600-699), fog/atmosphere (700-799),
// and the combined poor-weather flag (id < 800).
func classifyCondition(id int) (rain, snow, fog, poor bool) {
	if id >= 800 {
		return false, false, false, false
	}
	switch {
	case id >= 200 && id < 600:
		return true, false, false, true
	case id >= 600 && id < 700:
		return false, true, false, true
	case id >= 700 && id < 800:
		return false, false, true, true
	default:
		return false, false, false, true
	}
}

// combineSamples builds a day's weather from a midday, a morning and an afternoon sample.
// Because timemachine reports rain/snow as hourly rates (mm/h), the mean rate across the
// 3 samples is scaled by daytime duration to stay comparable with summarize()'s hourly sum.
func combineSamples(day time.Time, noon, morning, afternoon TimemachineEntry, hasUVI bool) domain.Weather {
	samples := []TimemachineEntry{morning, noon, afternoon}
	var clouds, vis, visN, poor, rainHours, snowHours, fogHours int
	var uvi, temp, rainRateSum, snowRateSum float64
	for _, e := range samples {
		clouds += e.Clouds
		uvi += e.Uvi
		temp += e.Temp
		if e.Rain != nil {
			rainRateSum += e.Rain.OneHour
		}
		if e.Snow != nil {
			snowRateSum += e.Snow.OneHour
		}
		if e.Visibility > 0 {
			vis += e.Visibility
			visN++
		}
		if len(e.Weather) > 0 {
			r, s, f, p := classifyCondition(e.Weather[0].ID)
			if r {
				rainHours++
			}
			if s {
				snowHours++
			}
			if f {
				fogHours++
			}
			if p {
				poor++
			}
		}
	}
	n := float64(len(samples))
	dayMinutes := (noon.Sunset - noon.Sunrise) / 60
	dayHours := float64(dayMinutes) / 60.0
	w := domain.Weather{
		ReportDate:          day,
		Cloudiness:          int(math.Round(float64(clouds) / n)),
		DayTimeMinutes:      dayMinutes,
		CloudinessMorning:   morning.Clouds,
		CloudinessAfternoon: afternoon.Clouds,
		PoorWeatherPct:      int(math.Round(float64(poor) * 100 / n)),
		RainHoursPct:        int(math.Round(float64(rainHours) * 100 / n)),
		SnowHoursPct:        int(math.Round(float64(snowHours) * 100 / n)),
		FogHoursPct:         int(math.Round(float64(fogHours) * 100 / n)),
		RainMM:              math.Round((rainRateSum/n)*dayHours*100) / 100,
		SnowMM:              math.Round((snowRateSum/n)*dayHours*100) / 100,
		TempAvg:             math.Round(temp/n*100) / 100,
		HasTemp:             true,
	}
	if visN > 0 {
		w.VisibilityAvg = vis / visN
	}
	if hasUVI {
		w.HasUVI = true
		w.UVIAvg = math.Round(uvi/n*100) / 100
	}
	return w
}

func fetchTimemachine(dt int64) (TimemachineEntry, error) {
	url := fmt.Sprintf("%s?lat=%s&lon=%s&dt=%d&units=metric&appid=%s", timemachineUrl, "52.57", "13.40", dt, os.Getenv("OW_API_KEY"))
	resp, err := http.Get(url)
	if err != nil {
		return TimemachineEntry{}, err
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return TimemachineEntry{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return TimemachineEntry{}, fmt.Errorf("status %d: %s", resp.StatusCode, body)
	}

	var data TimemachineData
	if err := json.Unmarshal(body, &data); err != nil {
		return TimemachineEntry{}, err
	}
	if len(data.Data) == 0 {
		return TimemachineEntry{}, fmt.Errorf("empty data")
	}
	return data.Data[0], nil
}

type TimemachineData struct {
	Data []TimemachineEntry `json:"data"`
}

type OneCallPrecip struct {
	OneHour float64 `json:"1h"`
}

type TimemachineEntry struct {
	Clouds     int            `json:"clouds"`
	Sunrise    int            `json:"sunrise"`
	Sunset     int            `json:"sunset"`
	Temp       float64        `json:"temp"`
	Uvi        float64        `json:"uvi"`
	Visibility int            `json:"visibility"`
	Weather    []OneCallCond  `json:"weather"`
	Rain       *OneCallPrecip `json:"rain"`
	Snow       *OneCallPrecip `json:"snow"`
}

// fetch data from the server via HTTP GET
func fetchData(url string) string {
	// Fetch the json from the url
	resp, err := http.Get(url)
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		log.Fatal(err)
	}

	return string(body)
}

type OneCallResponse struct {
	Current OneCallCurrent  `json:"current"`
	Hourly  []OneCallHourly `json:"hourly"`
	Daily   []OneCallDaily  `json:"daily"`
}

type OneCallCurrent struct {
	Dt      int64 `json:"dt"`
	Sunrise int64 `json:"sunrise"`
	Sunset  int64 `json:"sunset"`
	Clouds  int   `json:"clouds"`
}

type OneCallHourly struct {
	Dt         int64          `json:"dt"`
	Clouds     int            `json:"clouds"`
	Temp       float64        `json:"temp"`
	Uvi        float64        `json:"uvi"`
	Visibility int            `json:"visibility"`
	Weather    []OneCallCond  `json:"weather"`
	Rain       *OneCallPrecip `json:"rain"`
	Snow       *OneCallPrecip `json:"snow"`
}

type OneCallCond struct {
	ID int `json:"id"`
}

type OneCallDaily struct {
	Dt      int64 `json:"dt"`
	Sunrise int64 `json:"sunrise"`
	Sunset  int64 `json:"sunset"`
	Clouds  int   `json:"clouds"`
}
