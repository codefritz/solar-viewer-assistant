package analytics

import (
	"testing"
	"time"
)

func TestParseEnergyImport(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)

	got, err := ParseEnergyImport("2026-12-05=1.410; 2026-12-06=2,270\n2026-12-09=0.920;", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[1].Energy != 2.27 || got[2].ReportDate.Day() != 9 {
		t.Fatalf("unexpected result: %+v", got)
	}

	bad := []string{
		"", "2026-12-05", "2026-12-05=abc", "2026-12-10=0.08", "2026-12-11=1",
		"2026-12-05=1;2026-12-05=2", "2026-12-05=-1", "2026-12-05=99", "05.12.2026=1",
		"2026-12-05=1=2", "'; DROP TABLE energy_history;--",
	}
	for _, in := range bad {
		if _, err := ParseEnergyImport(in, now); err == nil {
			t.Errorf("expected error for %q", in)
		}
	}
}
