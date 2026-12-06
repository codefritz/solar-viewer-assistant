package analytics

import (
	"database/sql"
	"github.com/go-sql-driver/mysql"
	_ "github.com/go-sql-driver/mysql"
	"log"
	"os"
	"solar-viewer.de/modules/domain"
	"time"
)

var db *sql.DB

func UpdateHistory(dayReports []domain.DayReport, weather domain.Weather) {
	connect()
	for _, report := range dayReports {
		updateEnergy(report)
	}

	updateWeather(weather)
}

// BackfillWeather stores historical weather rows. Existing dates are left untouched.
func BackfillWeather(weathers []domain.Weather) {
	connect()
	for _, w := range weathers {
		log.Printf("Backfill weather data for date: %s ...", w.ReportDate.Format("2006-01-02"))
		_, err := db.Exec("INSERT IGNORE INTO `weather_history` (`reporting_date`, `cloudiness`, `day_minutes`) VALUES (?, ?, ?);",
			w.ReportDate, w.Cloudiness, w.DayTimeMinutes)
		if err != nil {
			log.Fatal(err)
		}
	}
}

// MissingWeatherDates returns the dates in [from, to] that have no row in weather_history.
func MissingWeatherDates(from, to time.Time) []time.Time {
	connect()
	rows, err := db.Query("SELECT reporting_date FROM weather_history WHERE reporting_date BETWEEN ? AND ?",
		from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err != nil {
		log.Fatal(err)
	}
	defer rows.Close()

	existing := map[string]bool{}
	for rows.Next() {
		var d []byte
		if err := rows.Scan(&d); err != nil {
			log.Fatal(err)
		}
		existing[string(d)[:10]] = true
	}
	if err := rows.Err(); err != nil {
		log.Fatal(err)
	}

	var missing []time.Time
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		if !existing[d.Format("2006-01-02")] {
			missing = append(missing, d)
		}
	}
	return missing
}

func updateWeather(weather domain.Weather) {
	log.Printf("Store weather data for date: %s ...", weather.ReportDate.String())

	query := "INSERT INTO `weather_history` (`reporting_date`, `cloudiness`, `day_minutes`) VALUES (?, ?, ?) " +
		"ON DUPLICATE KEY UPDATE `cloudiness` = VALUES(`cloudiness`), `day_minutes` = VALUES(`day_minutes`);"
	insert, err := db.Prepare(query)
	if err != nil {
		log.Fatalf("Impossible to insert weather data: %s", err)
	}
	resp, err := insert.Exec(weather.ReportDate, weather.Cloudiness, weather.DayTimeMinutes)
	insert.Close()

	if err != nil {
		log.Fatal(err)
	}

	log.Println("Inserted row: ", resp)
}

func PredictEnergy(weather domain.Weather) float64 {
	connect()
	var avgEnergy sql.NullFloat64
	query := `
		SELECT AVG(e.energy_kw)
		FROM energy_history e
		JOIN weather_history w ON e.reporting_date = w.reporting_date
		WHERE ABS(w.cloudiness - ?) <= 30 AND ABS(w.day_minutes - ?) <= 90
	`
	err := db.QueryRow(query, weather.Cloudiness, weather.DayTimeMinutes).Scan(&avgEnergy)
	if err != nil || !avgEnergy.Valid {
		hours := float64(weather.DayTimeMinutes) / 60.0
		clearFactor := 1.0 - (float64(weather.Cloudiness) / 100.0)
		return hours * clearFactor * 1.2
	}
	return avgEnergy.Float64
}

func updateEnergy(entry domain.DayReport) {
	log.Printf("Store analytics data for date: %s ...", entry.ReportDate.String())

	query := `INSERT IGNORE INTO energy_history (reporting_date, energy_kw) 
       			VALUES (?, ?)
       			ON DUPLICATE KEY UPDATE energy_kw = VALUES(energy_kw);`
	insert, err := db.Prepare(query)
	if err != nil {
		log.Fatalf("Impossible to insert energy data: %s", err)
	}
	resp, err := insert.Exec(entry.ReportDate, entry.Energy)
	insert.Close()

	if err != nil {
		log.Fatal(err)
	}

	log.Println("Inserted row: ", resp)
}
func connect() {
	// Capture connection properties.
	cfg := mysql.Config{
		User:                 os.Getenv("DB_USER"),
		Passwd:               os.Getenv("DB_PASS"),
		Net:                  "tcp",
		Addr:                 os.Getenv("DB_URL"),
		DBName:               "defaultdb",
		AllowNativePasswords: true,
	}
	// Get a database handle.
	var err error
	db, err = sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		log.Fatal(err)
	}

	pingErr := db.Ping()
	if pingErr != nil {
		log.Fatal(pingErr)
	}

	// For testing the connection we can query the database.
	if err := db.QueryRow("SELECT reporting_date FROM energy_history limit 1"); err.Err() != nil {
		log.Fatalf("Error while testing connection %s", err.Err())
	}

	log.Println("Connected!")
}
