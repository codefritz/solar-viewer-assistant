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

	url := fmt.Sprintf("%s?lat=%s&lon=%s&exclude=minutely,alerts&units=metric&appid=%s", onecallUrl, "52.5901", "13.3729", openWeatherKey)
	jsonData := fetchData(url)

	log.Printf("jsonData length: %d\n", len(jsonData))

	var resp OneCallResponse
	err := json.Unmarshal([]byte(jsonData), &resp)
	if err != nil {
		log.Fatal(err)
	}

	var sunrise, sunset int64
	var dt int64
	var clouds int

	if len(resp.Daily) > 0 {
		sunrise = resp.Daily[0].Sunrise
		sunset = resp.Daily[0].Sunset
		dt = resp.Daily[0].Dt
	} else {
		sunrise = resp.Current.Sunrise
		sunset = resp.Current.Sunset
		dt = resp.Current.Dt
	}

	// Calculate daytime hourly[] average clouds
	var sumClouds int
	var countClouds int
	for _, h := range resp.Hourly {
		if h.Dt >= sunrise && h.Dt <= sunset {
			sumClouds += h.Clouds
			countClouds++
		}
	}

	if countClouds > 0 {
		clouds = int(math.Round(float64(sumClouds) / float64(countClouds)))
	} else if len(resp.Daily) > 0 {
		clouds = resp.Daily[0].Clouds
	} else {
		clouds = resp.Current.Clouds
	}

	dayTimeMinutes := int((sunset - sunrise) / 60)
	log.Printf("Sunrise: %d, Sunset: %d, DayTimeMinutes: %d, Cloudiness: %d (from %d daytime hourly points)\n", sunrise, sunset, dayTimeMinutes, clouds, countClouds)

	reportDate := time.Unix(dt, 0).UTC()
	log.Printf("OneCallWeather reportDate: %s, Cloudiness: %d\n", reportDate.Format("2006-01-02"), clouds)

	return domain.Weather{
		Cloudiness:     clouds,
		ReportDate:     reportDate,
		DayTimeMinutes: dayTimeMinutes,
	}
}

const timemachineUrl = "https://api.openweathermap.org/data/3.0/onecall/timemachine"

// FetchWeatherForDate fetches historical weather for the given day (One Call 3.0 "timemachine"),
// sampled at noon UTC. Requires a One Call 3.0 subscription on the API key.
func FetchWeatherForDate(date time.Time) (domain.Weather, error) {
	day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	dt := day.Add(12 * time.Hour).Unix()

	url := fmt.Sprintf("%s?lat=%s&lon=%s&dt=%d&appid=%s", timemachineUrl, "52.5901", "13.3729", dt, os.Getenv("OW_API_KEY"))
	resp, err := http.Get(url)
	if err != nil {
		return domain.Weather{}, err
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return domain.Weather{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return domain.Weather{}, fmt.Errorf("openweather timemachine for %s: status %d: %s", day.Format("2006-01-02"), resp.StatusCode, body)
	}

	var data TimemachineData
	if err := json.Unmarshal(body, &data); err != nil {
		return domain.Weather{}, err
	}
	if len(data.Data) == 0 {
		return domain.Weather{}, fmt.Errorf("openweather timemachine for %s: empty data", day.Format("2006-01-02"))
	}

	entry := data.Data[0]
	return domain.Weather{
		ReportDate:     day,
		Cloudiness:     entry.Clouds,
		DayTimeMinutes: (entry.Sunset - entry.Sunrise) / 60,
	}, nil
}

type TimemachineData struct {
	Data []TimemachineEntry `json:"data"`
}

type TimemachineEntry struct {
	Clouds  int `json:"clouds"`
	Sunrise int `json:"sunrise"`
	Sunset  int `json:"sunset"`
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
	Current OneCallCurrent `json:"current"`
	Hourly  []OneCallHourly  `json:"hourly"`
	Daily   []OneCallDaily   `json:"daily"`
}

type OneCallCurrent struct {
	Dt      int64 `json:"dt"`
	Sunrise int64 `json:"sunrise"`
	Sunset  int64 `json:"sunset"`
	Clouds  int   `json:"clouds"`
}

type OneCallHourly struct {
	Dt     int64 `json:"dt"`
	Clouds int   `json:"clouds"`
}

type OneCallDaily struct {
	Dt      int64 `json:"dt"`
	Sunrise int64 `json:"sunrise"`
	Sunset  int64 `json:"sunset"`
	Clouds  int   `json:"clouds"`
}
