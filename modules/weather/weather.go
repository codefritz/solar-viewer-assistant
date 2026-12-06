package weather

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"solar-viewer.de/modules/domain"
	"time"
)

const baseurl = "https://api.openweathermap.org/data/2.5/weather"

func FetchWeather() domain.Weather {
	log.Printf("Fetching weather jsonData from the server %s...", baseurl)

	// set the openWeatherKey from the environment variable
	openWeatherKey := os.Getenv("OW_API_KEY")

	url := fmt.Sprintf("%s?lat=%s&lon=%s&appid=%s", baseurl, "52.5901", "13.3729", openWeatherKey)
	jsonData := fetchData(url)

	log.Printf("jsonData: %s\n", jsonData)

	var openWeatherData OpenWeatherData
	err := json.Unmarshal([]byte(jsonData), &openWeatherData)
	if err != nil {
		log.Fatal(err)
	}

	clouds := 0
	if openWeatherData.Clouds != nil {
		clouds = openWeatherData.Clouds.All
	}

	dayTimeMinutes := (openWeatherData.Sys.Sunset - openWeatherData.Sys.Sunrise) / 60
	log.Printf("Sunrise: %d, Sunset: %d, DayTimeMinutes: %d\n", openWeatherData.Sys.Sunrise, openWeatherData.Sys.Sunset, dayTimeMinutes)

	dt := time.Unix(openWeatherData.Dt, 0).UTC()
	log.Printf("OpenWeatherData: %+v\n", openWeatherData)

	return domain.Weather{Cloudiness: clouds, ReportDate: dt, DayTimeMinutes: dayTimeMinutes}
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

type OpenWeatherData struct {
	Clouds *Clouds `json:"clouds"`
	Dt     int64   `json:"dt"`
	Sys    Sys     `json:"sys"`
}

type Clouds struct {
	All int `json:"all"`
}

type Sys struct {
	Sunrise int `json:"sunrise"`
	Sunset  int `json:"sunset"`
}
