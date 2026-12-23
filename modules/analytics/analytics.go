package analytics

import (
	"database/sql"
	"github.com/go-sql-driver/mysql"
	_ "github.com/go-sql-driver/mysql"
	"log"
	"math"
	"os"
	"solar-viewer.de/modules/domain"
	"sort"
	"strings"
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

// BackfillWeather stores historical weather rows. Rows that already carry detail values keep
// them; a missing UV index never overwrites an existing one.
func BackfillWeather(weathers []domain.Weather) {
	connect()
	detail := ensureWeatherColumns()
	for _, w := range weathers {
		log.Printf("Backfill weather data for date: %s ...", w.ReportDate.Format("2006-01-02"))
		var err error
		if detail {
			err = upsertWeatherDetails(w)
		} else {
			_, err = db.Exec("INSERT IGNORE INTO `weather_history` (`reporting_date`, `cloudiness`, `day_minutes`) VALUES (?, ?, ?);",
				w.ReportDate, w.Cloudiness, w.DayTimeMinutes)
		}
		if err != nil {
			log.Fatal(err)
		}
	}
}

// MissingWeatherDates returns the dates in [from, to] that have no row in weather_history,
// or (when the detail columns exist) a row without the morning/afternoon split.
func MissingWeatherDates(from, to time.Time) []time.Time {
	connect()
	detail := ensureWeatherColumns()
	query := "SELECT reporting_date, 1 FROM weather_history WHERE reporting_date BETWEEN ? AND ?"
	if detail {
		query = "SELECT reporting_date, cloudiness_morning IS NOT NULL AND temp_avg IS NOT NULL FROM weather_history WHERE reporting_date BETWEEN ? AND ?"
	}
	rows, err := db.Query(query, from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err != nil {
		log.Fatal(err)
	}
	defer rows.Close()

	complete := map[string]bool{}
	for rows.Next() {
		var d []byte
		var hasDetail bool
		if err := rows.Scan(&d, &hasDetail); err != nil {
			log.Fatal(err)
		}
		complete[string(d)[:10]] = hasDetail
	}
	if err := rows.Err(); err != nil {
		log.Fatal(err)
	}

	var missing []time.Time
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		if !complete[d.Format("2006-01-02")] {
			missing = append(missing, d)
		}
	}
	return missing
}

// weatherDetailColumns are added to weather_history after the initial schema.
var weatherDetailColumns = []struct{ name, ddl string }{
	{"cloudiness_morning", "int NULL"},
	{"cloudiness_afternoon", "int NULL"},
	{"uvi_avg", "float NULL"},
	{"visibility_avg", "int NULL"},
	{"poor_weather_pct", "int NULL"},
	{"rain_mm", "float NULL"},
	{"snow_mm", "float NULL"},
	{"rain_hours_pct", "int NULL"},
	{"snow_hours_pct", "int NULL"},
	{"fog_hours_pct", "int NULL"},
	{"temp_avg", "float NULL"},
}

// ensureWeatherColumns adds the detail columns if missing. It reports whether
// all of them are available, so older databases without ALTER rights keep working.
func ensureWeatherColumns() bool {
	ok := true
	for _, c := range weatherDetailColumns {
		var n int
		err := db.QueryRow("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'weather_history' AND column_name = ?", c.name).Scan(&n)
		if err != nil {
			log.Printf("Cannot inspect weather_history columns: %s", err)
			return false
		}
		if n > 0 {
			continue
		}
		if _, err := db.Exec("ALTER TABLE `weather_history` ADD COLUMN `" + c.name + "` " + c.ddl); err != nil {
			log.Printf("Cannot add column %s (apply db_init.sql changes manually): %s", c.name, err)
			ok = false
		} else {
			log.Printf("Added column weather_history.%s", c.name)
		}
	}
	return ok
}

func updateWeather(weather domain.Weather) {
	log.Printf("Store weather data for date: %s ...", weather.ReportDate.String())

	if ensureWeatherColumns() {
		if err := upsertWeatherDetails(weather); err != nil {
			log.Fatalf("Impossible to insert weather data: %s", err)
		}
		return
	}
	resp, err := db.Exec("INSERT INTO `weather_history` (`reporting_date`, `cloudiness`, `day_minutes`) VALUES (?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE `cloudiness` = VALUES(`cloudiness`), `day_minutes` = VALUES(`day_minutes`);",
		weather.ReportDate, weather.Cloudiness, weather.DayTimeMinutes)
	if err != nil {
		log.Fatalf("Impossible to insert weather data: %s", err)
	}
	log.Println("Inserted row: ", resp)
}

// upsertWeatherDetails writes a weather row including the detail columns. Without a known UV
// index or temperature, the stored value is left untouched (NULL for new rows).
func upsertWeatherDetails(weather domain.Weather) error {
	uvi := sql.NullFloat64{Float64: weather.UVIAvg, Valid: weather.HasUVI}
	temp := sql.NullFloat64{Float64: weather.TempAvg, Valid: weather.HasTemp}
	_, err := db.Exec("INSERT INTO `weather_history` (`reporting_date`, `cloudiness`, `day_minutes`, "+
		"`cloudiness_morning`, `cloudiness_afternoon`, `uvi_avg`, `visibility_avg`, `poor_weather_pct`, "+
		"`rain_mm`, `snow_mm`, `rain_hours_pct`, `snow_hours_pct`, `fog_hours_pct`, `temp_avg`) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE `cloudiness` = VALUES(`cloudiness`), `day_minutes` = VALUES(`day_minutes`), "+
		"`cloudiness_morning` = VALUES(`cloudiness_morning`), `cloudiness_afternoon` = VALUES(`cloudiness_afternoon`), "+
		"`uvi_avg` = COALESCE(VALUES(`uvi_avg`), `uvi_avg`), `visibility_avg` = VALUES(`visibility_avg`), `poor_weather_pct` = VALUES(`poor_weather_pct`), "+
		"`rain_mm` = VALUES(`rain_mm`), `snow_mm` = VALUES(`snow_mm`), "+
		"`rain_hours_pct` = VALUES(`rain_hours_pct`), `snow_hours_pct` = VALUES(`snow_hours_pct`), `fog_hours_pct` = VALUES(`fog_hours_pct`), "+
		"`temp_avg` = COALESCE(VALUES(`temp_avg`), `temp_avg`);",
		weather.ReportDate, weather.Cloudiness, weather.DayTimeMinutes,
		weather.CloudinessMorning, weather.CloudinessAfternoon, uvi, weather.VisibilityAvg, weather.PoorWeatherPct,
		weather.RainMM, weather.SnowMM, weather.RainHoursPct, weather.SnowHoursPct, weather.FogHoursPct, temp)
	return err
}

// forecastColumns are the weather columns archived in weather_forecast (same names as weather_history).
var forecastColumns = []string{
	"cloudiness", "day_minutes", "cloudiness_morning", "cloudiness_afternoon", "uvi_avg",
	"visibility_avg", "poor_weather_pct", "rain_mm", "snow_mm", "rain_hours_pct",
	"snow_hours_pct", "fog_hours_pct", "temp_avg",
}

const createForecastTableSQL = "CREATE TABLE IF NOT EXISTS `weather_forecast` (" +
	"`reporting_date` date NOT NULL, " +
	"`issued_at` datetime NOT NULL, " +
	"`hourly_points` int NOT NULL, " +
	"`cloudiness` int NULL, `day_minutes` int NULL, " +
	"`cloudiness_morning` int NULL, `cloudiness_afternoon` int NULL, " +
	"`uvi_avg` float NULL, `visibility_avg` int NULL, `poor_weather_pct` int NULL, " +
	"`rain_mm` float NULL, `snow_mm` float NULL, " +
	"`rain_hours_pct` int NULL, `snow_hours_pct` int NULL, `fog_hours_pct` int NULL, " +
	"`temp_avg` float NULL, " +
	"PRIMARY KEY (`reporting_date`));"

// forecastUpsertSQL inserts a forecast row, but on a repeated run for the same day only
// replaces it when the new forecast has at least as many daytime hourly points (i.e. it was
// fetched earlier). A late rerun therefore cannot overwrite the morning forecast.
// MySQL evaluates the assignments left to right, so hourly_points must be assigned last.
func forecastUpsertSQL() string {
	keep := "VALUES(`hourly_points`) >= `hourly_points`"
	cols := append([]string{"reporting_date", "issued_at", "hourly_points"}, forecastColumns...)
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
	var quoted []string
	for _, c := range cols {
		quoted = append(quoted, "`"+c+"`")
	}
	var updates []string
	for _, c := range append(append([]string{}, forecastColumns...), "issued_at") {
		updates = append(updates, "`"+c+"` = IF("+keep+", VALUES(`"+c+"`), `"+c+"`)")
	}
	updates = append(updates, "`hourly_points` = IF("+keep+", VALUES(`hourly_points`), `hourly_points`)")
	return "INSERT INTO `weather_forecast` (" + strings.Join(quoted, ", ") + ") VALUES (" + placeholders + ") " +
		"ON DUPLICATE KEY UPDATE " + strings.Join(updates, ", ") + ";"
}

// SaveWeatherForecast archives the weather as forecast at run time, so models can later be
// trained on what the job actually saw instead of on the observed weather. A failure only
// logs: the archive must never stop the daily pipeline.
func SaveWeatherForecast(weather domain.Weather) {
	if db == nil {
		connect()
	}
	if weather.HourlyPoints == 0 {
		log.Printf("Skip weather forecast archive for %s: no daytime hourly points", weather.ReportDate.Format("2006-01-02"))
		return
	}
	if _, err := db.Exec(createForecastTableSQL); err != nil {
		log.Printf("Cannot ensure weather_forecast table (apply db_init.sql changes manually): %s", err)
		return
	}
	uvi := sql.NullFloat64{Float64: weather.UVIAvg, Valid: weather.HasUVI}
	temp := sql.NullFloat64{Float64: weather.TempAvg, Valid: weather.HasTemp}
	_, err := db.Exec(forecastUpsertSQL(),
		weather.ReportDate.UTC().Format("2006-01-02"), time.Now().UTC(), weather.HourlyPoints,
		weather.Cloudiness, weather.DayTimeMinutes, weather.CloudinessMorning, weather.CloudinessAfternoon, uvi,
		weather.VisibilityAvg, weather.PoorWeatherPct, weather.RainMM, weather.SnowMM,
		weather.RainHoursPct, weather.SnowHoursPct, weather.FogHoursPct, temp)
	if err != nil {
		log.Printf("Cannot store weather forecast: %s", err)
		return
	}
	log.Printf("Stored weather forecast for %s (%d hourly points)", weather.ReportDate.Format("2006-01-02"), weather.HourlyPoints)
}

type DailyForecast struct {
	ExpectedKWh float64
	LowKWh      float64
	HighKWh     float64
	SampleCount int
}

const createPredictionTableSQL = "CREATE TABLE IF NOT EXISTS `prediction_history` (" +
	"`reporting_date` date NOT NULL, " +
	"`predicted_energy_kw` float NOT NULL, " +
	"`predicted_low_kw` float NULL, " +
	"`predicted_high_kw` float NULL, " +
	"`sample_count` int NULL, " +
	"PRIMARY KEY (`reporting_date`));"

// ensurePredictionTable creates prediction_history if it does not exist yet.
// It reports whether the table is available, so databases without CREATE rights keep working.
func ensurePredictionTable() bool {
	if _, err := db.Exec(createPredictionTableSQL); err != nil {
		log.Printf("Cannot ensure prediction_history table (apply db_init.sql changes manually): %s", err)
		return false
	}
	return true
}

// SavePrediction upserts a daily energy forecast into prediction_history so it
// can later be compared against actual yields in energy_history.
func SavePrediction(date time.Time, forecast DailyForecast) {
	if db == nil {
		connect()
	}
	if !ensurePredictionTable() {
		return
	}
	day := date.UTC().Format("2006-01-02")
	log.Printf("Store prediction data for date: %s (expected %.2f kWh, range %.2f-%.2f, samples %d) ...",
		day, forecast.ExpectedKWh, forecast.LowKWh, forecast.HighKWh, forecast.SampleCount)
	query := "INSERT INTO `prediction_history` (`reporting_date`, `predicted_energy_kw`, `predicted_low_kw`, `predicted_high_kw`, `sample_count`) " +
		"VALUES (?, ?, ?, ?, ?) " +
		"ON DUPLICATE KEY UPDATE `predicted_energy_kw` = VALUES(`predicted_energy_kw`), " +
		"`predicted_low_kw` = VALUES(`predicted_low_kw`), `predicted_high_kw` = VALUES(`predicted_high_kw`), " +
		"`sample_count` = VALUES(`sample_count`);"
	if _, err := db.Exec(query, day, forecast.ExpectedKWh, forecast.LowKWh, forecast.HighKWh, forecast.SampleCount); err != nil {
		log.Fatalf("Impossible to insert prediction data: %s", err)
	}
}

type weatherEnergySample struct {
	Cloudiness          int
	DayTimeMinutes      int
	CloudinessMorning   *int
	CloudinessAfternoon *int
	VisibilityAvg       *int
	PoorWeatherPct      *int
	EnergyKW            float64
}

const (
	predictionCloudScale     = 15.0   // 15% cloudiness difference = 1 sigma
	predictionDayMinScale    = 45.0   // 45 min daylight difference = 1 sigma
	predictionHalfCloudScale = 20.0   // 20% morning/afternoon cloudiness diff = 1 sigma
	predictionPoorScale      = 25.0   // 25% poor-weather hours diff = 1 sigma
	predictionVisScale       = 2500.0 // 2500 m visibility diff = 1 sigma
	predictionTopK           = 15

	predictionWeightCloud     = 1.0
	predictionWeightDayMin    = 1.0
	predictionWeightHalfCloud = 0.5 // morning + afternoon together equal overall cloudiness
	predictionWeightPoor      = 0.75
	predictionWeightVis       = 0.5
)

func nullIntPtr(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

// PredictEnergy estimates daily PV yield (kWh) for the given weather using a
// distance-weighted average of the closest historical days.
func PredictEnergy(weather domain.Weather) float64 {
	return ForecastDailyEnergy(weather).ExpectedKWh
}

// ForecastDailyEnergy predicts daily PV yield (kWh) along with a p25-p75 range
// and matched sample count based on historical weather/energy pairs.
func ForecastDailyEnergy(weather domain.Weather) DailyForecast {
	connect()
	detailQuery := `
		SELECT w.cloudiness, w.day_minutes,
		       w.cloudiness_morning, w.cloudiness_afternoon,
		       w.visibility_avg, w.poor_weather_pct,
		       e.energy_kw
		FROM energy_history e
		JOIN weather_history w ON e.reporting_date = w.reporting_date
		WHERE e.energy_kw > 0
		  AND ABS(w.cloudiness - ?) <= 40
		  AND ABS(w.day_minutes - ?) <= 75
	`
	rows, err := db.Query(detailQuery, weather.Cloudiness, weather.DayTimeMinutes)
	withDetails := true
	if err != nil {
		// Fall back to the legacy schema if detail columns are not present yet.
		log.Printf("ForecastDailyEnergy detail query failed, falling back to legacy columns: %s", err)
		legacyQuery := `
			SELECT w.cloudiness, w.day_minutes, e.energy_kw
			FROM energy_history e
			JOIN weather_history w ON e.reporting_date = w.reporting_date
			WHERE e.energy_kw > 0
			  AND ABS(w.cloudiness - ?) <= 40
			  AND ABS(w.day_minutes - ?) <= 75
		`
		rows, err = db.Query(legacyQuery, weather.Cloudiness, weather.DayTimeMinutes)
		withDetails = false
		if err != nil {
			log.Printf("ForecastDailyEnergy query error, using heuristic fallback: %s", err)
			est := fallbackPredictEnergy(weather)
			return DailyForecast{ExpectedKWh: est, LowKWh: est, HighKWh: est}
		}
	}
	defer rows.Close()

	var samples []weatherEnergySample
	for rows.Next() {
		var s weatherEnergySample
		if withDetails {
			var morning, afternoon, vis, poor sql.NullInt64
			if err := rows.Scan(&s.Cloudiness, &s.DayTimeMinutes, &morning, &afternoon, &vis, &poor, &s.EnergyKW); err != nil {
				log.Printf("ForecastDailyEnergy scan error, using heuristic fallback: %s", err)
				est := fallbackPredictEnergy(weather)
				return DailyForecast{ExpectedKWh: est, LowKWh: est, HighKWh: est}
			}
			s.CloudinessMorning = nullIntPtr(morning)
			s.CloudinessAfternoon = nullIntPtr(afternoon)
			s.VisibilityAvg = nullIntPtr(vis)
			s.PoorWeatherPct = nullIntPtr(poor)
		} else {
			if err := rows.Scan(&s.Cloudiness, &s.DayTimeMinutes, &s.EnergyKW); err != nil {
				log.Printf("ForecastDailyEnergy scan error, using heuristic fallback: %s", err)
				est := fallbackPredictEnergy(weather)
				return DailyForecast{ExpectedKWh: est, LowKWh: est, HighKWh: est}
			}
		}
		samples = append(samples, s)
	}
	if err := rows.Err(); err != nil {
		log.Printf("ForecastDailyEnergy rows error, using heuristic fallback: %s", err)
		est := fallbackPredictEnergy(weather)
		return DailyForecast{ExpectedKWh: est, LowKWh: est, HighKWh: est}
	}

	return forecastFromSamples(samples, weather)
}

func forecastFromSamples(samples []weatherEnergySample, target domain.Weather) DailyForecast {
	if len(samples) == 0 {
		est := fallbackPredictEnergy(target)
		return DailyForecast{ExpectedKWh: est, LowKWh: est, HighKWh: est}
	}

	// Only compare optional detail fields when the target actually carries them,
	// so callers supplying only {Cloudiness, DayTimeMinutes} don't match on zero defaults.
	targetHasDetails := target.HasUVI || target.VisibilityAvg > 0 ||
		target.CloudinessMorning > 0 || target.CloudinessAfternoon > 0 || target.PoorWeatherPct > 0

	type weightedSample struct {
		dist2  float64
		weight float64
		energy float64
	}

	scored := make([]weightedSample, 0, len(samples))
	for _, s := range samples {
		dc := float64(s.Cloudiness-target.Cloudiness) / predictionCloudScale
		dd := float64(s.DayTimeMinutes-target.DayTimeMinutes) / predictionDayMinScale
		weightedDistSum := predictionWeightCloud*dc*dc + predictionWeightDayMin*dd*dd
		featureWeight := predictionWeightCloud + predictionWeightDayMin

		if targetHasDetails {
			if s.CloudinessMorning != nil {
				d := float64(*s.CloudinessMorning-target.CloudinessMorning) / predictionHalfCloudScale
				weightedDistSum += predictionWeightHalfCloud * d * d
				featureWeight += predictionWeightHalfCloud
			}
			if s.CloudinessAfternoon != nil {
				d := float64(*s.CloudinessAfternoon-target.CloudinessAfternoon) / predictionHalfCloudScale
				weightedDistSum += predictionWeightHalfCloud * d * d
				featureWeight += predictionWeightHalfCloud
			}
			if s.PoorWeatherPct != nil {
				d := float64(*s.PoorWeatherPct-target.PoorWeatherPct) / predictionPoorScale
				weightedDistSum += predictionWeightPoor * d * d
				featureWeight += predictionWeightPoor
			}
			if target.VisibilityAvg > 0 && s.VisibilityAvg != nil {
				d := float64(*s.VisibilityAvg-target.VisibilityAvg) / predictionVisScale
				weightedDistSum += predictionWeightVis * d * d
				featureWeight += predictionWeightVis
			}
		}

		// Normalize by active feature weight so legacy rows with NULL detail columns
		// are neither unfairly penalized nor favored. Scaled by 2.0 so the two-feature
		// baseline equals dc*dc + dd*dd.
		dist2 := 2.0 * weightedDistSum / featureWeight
		scored = append(scored, weightedSample{
			dist2:  dist2,
			weight: math.Exp(-0.5 * dist2),
			energy: s.EnergyKW,
		})
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].dist2 < scored[j].dist2
	})
	if len(scored) > predictionTopK {
		scored = scored[:predictionTopK]
	}

	var weightedSum, totalWeight float64
	energies := make([]float64, 0, len(scored))
	for _, s := range scored {
		weightedSum += s.weight * s.energy
		totalWeight += s.weight
		energies = append(energies, s.energy)
	}
	if totalWeight == 0 {
		est := fallbackPredictEnergy(target)
		return DailyForecast{ExpectedKWh: est, LowKWh: est, HighKWh: est}
	}

	sort.Float64s(energies)
	return DailyForecast{
		ExpectedKWh: weightedSum / totalWeight,
		LowKWh:      energies[(len(energies)-1)/4],
		HighKWh:     energies[(3*(len(energies)-1))/4],
		SampleCount: len(scored),
	}
}

func predictFromSamples(samples []weatherEnergySample, target domain.Weather) float64 {
	return forecastFromSamples(samples, target).ExpectedKWh
}

// fallbackPredictEnergy models a 40-module East/West array in Berlin (52.57°N)
// when no historical matches exist: winter low-sun yields are small, summer
// long-daylight yields scale steeply, and overcast days retain diffuse output.
func fallbackPredictEnergy(weather domain.Weather) float64 {
	const (
		berlinWinterMin = 455.0
		berlinSummerMin = 1015.0
	)
	seasonal := (float64(weather.DayTimeMinutes) - berlinWinterMin) / (berlinSummerMin - berlinWinterMin)
	if seasonal < 0 {
		seasonal = 0
	} else if seasonal > 1 {
		seasonal = 1
	}
	clearSkyKWh := 6.0 + 84.0*math.Pow(seasonal, 1.5)
	cloudFactor := 1.0 - 0.75*(float64(weather.Cloudiness)/100.0)
	return clearSkyKWh * cloudFactor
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
	// Database name is configurable (DB_NAME); defaults to the legacy "defaultdb".
	dbName := os.Getenv("DB_NAME")
	if dbName == "" {
		dbName = "defaultdb"
	}
	dbTLS := os.Getenv("DB_TLS")
	if dbTLS == "" {
		dbTLS = "preferred"
	}
	// Capture connection properties.
	cfg := mysql.Config{
		User:                 os.Getenv("DB_USER"),
		Passwd:               os.Getenv("DB_PASS"),
		Net:                  "tcp",
		Addr:                 os.Getenv("DB_URL"),
		DBName:               dbName,
		AllowNativePasswords: true,
		// MySQL 8.4 defaults to caching_sha2_password, which needs TLS (or an RSA key)
		// for a first login. "preferred" uses TLS when the server offers it; override
		// with DB_TLS (true, skip-verify, preferred, false).
		TLSConfig: dbTLS,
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
