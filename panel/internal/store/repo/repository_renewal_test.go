package repo

import (
	"database/sql"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

func TestRenewalDatesKeepTheirDay(t *testing.T) {
	r, err := Open(t.TempDir() + "/renewal.db")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	day := func(s string) int64 {
		at, err := time.Parse("2006-01-02", s)
		if err != nil {
			t.Fatal(err)
		}
		return at.UnixMilli()
	}
	want := map[string]string{}
	for _, tc := range []struct{ name, cycle, paid, due string }{
		{"month", "month", "2026-01-31", "2026-12-31"},
		{"short month", "month", "2026-10-31", "2026-12-31"},
		{"quarter", "quarter", "2026-11-30", "2027-02-28"},
		{"leap year", "year", "2024-02-29", "2027-02-28"},
		{"to come", "month", "2026-12-25", "2026-12-25"},
	} {
		n := model.Node{Name: tc.name, Secret: tc.name, ExpiryTime: sql.NullInt64{Int64: day(tc.paid), Valid: true}, RenewalCycle: sql.NullString{String: tc.cycle, Valid: true}}
		if err := r.DB().Create(&n).Error; err != nil {
			t.Fatal(err)
		}
		want[tc.name] = tc.due
	}
	if _, err := r.AdvanceNodeRenewalCycles(day("2026-12-24")); err != nil {
		t.Fatal(err)
	}
	var nodes []model.Node
	if err := r.DB().Find(&nodes).Error; err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		if got := time.UnixMilli(n.ExpiryTime.Int64).UTC().Format("2006-01-02"); got != want[n.Name] {
			t.Errorf("%s: %s, want %s", n.Name, got, want[n.Name])
		}
	}
}
