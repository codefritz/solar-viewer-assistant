package analytics

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"solar-viewer.de/modules/domain"
)

const (
	maxImportEntries = 366
	maxDailyEnergy   = 20.0 // plausibility limit in kWh for a balcony plant
)

// ParseEnergyImport parses "2026-12-05=1.410;2026-12-06=2.270" (entries separated by ';' or
// newlines, decimal point or comma) into day reports. Anything unexpected is an error, so a
// bad input never partially reaches the database. Today and future days are rejected because
// they are not complete yet.
func ParseEnergyImport(text string, now time.Time) ([]domain.DayReport, error) {
	entries := strings.FieldsFunc(text, func(r rune) bool { return r == ';' || r == '\n' || r == '\r' })
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	var reports []domain.DayReport
	seen := map[string]bool{}
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.Split(entry, "=")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid entry %q, expected YYYY-MM-DD=value", entry)
		}
		dateStr := strings.TrimSpace(parts[0])
		day, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			return nil, fmt.Errorf("invalid date %q: %w", dateStr, err)
		}
		if !day.Before(today) {
			return nil, fmt.Errorf("date %s is not a completed day", dateStr)
		}
		if seen[dateStr] {
			return nil, fmt.Errorf("duplicate date %s", dateStr)
		}
		seen[dateStr] = true

		valStr := strings.ReplaceAll(strings.TrimSpace(parts[1]), ",", ".")
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid value %q for %s: %w", parts[1], dateStr, err)
		}
		if val < 0 || val > maxDailyEnergy {
			return nil, fmt.Errorf("value %v for %s is outside 0..%v kWh", val, dateStr, maxDailyEnergy)
		}
		reports = append(reports, domain.DayReport{ReportDate: day, Energy: val})
		if len(reports) > maxImportEntries {
			return nil, fmt.Errorf("too many entries (max %d)", maxImportEntries)
		}
	}
	if len(reports) == 0 {
		return nil, fmt.Errorf("no entries found")
	}
	return reports, nil
}

// ImportEnergy upserts manually supplied daily energy values.
func ImportEnergy(reports []domain.DayReport) {
	connect()
	for _, report := range reports {
		updateEnergy(report)
	}
	log.Printf("Imported %d energy days.", len(reports))
}
