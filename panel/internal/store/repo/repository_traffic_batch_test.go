package repo

import (
	"errors"
	"go-backend/internal/store/model"
	"path/filepath"
	"testing"
)

func TestNodeTrafficBatchAcknowledgementIsIdempotent(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	initial := []*model.NodeMetric{{NodeID: 7, Timestamp: 1000, NetInBytes: 100, Uptime: 10}}
	batch := []*model.NodeMetric{{NodeID: 7, Timestamp: 2000, NetInBytes: 200, Uptime: 11}}
	if err := r.SaveNodeMetricBatch("stream", 1, initial); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := r.SaveNodeMetricBatch("stream", 2, batch); err != nil {
			t.Fatal(err)
		}
	}
	totals, err := r.NodeTrafficSince(0)
	if err != nil {
		t.Fatal(err)
	}
	if totals[7][0] != 100 {
		t.Fatalf("duplicate commit: %v", totals)
	}
	var count int64
	if err := r.DB().Model(&model.NodeMetric{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("duplicate raw metrics: %d", count)
	}
	batch[0].NetInBytes++
	if err := r.SaveNodeMetricBatch("stream", 2, batch); !errors.Is(err, ErrTrafficSequence) {
		t.Fatalf("reused identity accepted: %v", err)
	}
	if err := r.SaveNodeMetricBatch("stream", 4, batch); !errors.Is(err, ErrTrafficSequence) {
		t.Fatalf("sequence gap accepted: %v", err)
	}
}

func TestNodeTrafficUpgradeUsesLastSavedRawSample(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := []*model.NodeMetric{{NodeID: 1, Timestamp: 1000, Uptime: 10, NetInBytes: 1000}}
	if err := r.InsertNodeMetricBatch(old); err != nil {
		t.Fatal(err)
	}
	next := []*model.NodeMetric{{NodeID: 1, Timestamp: 2000, Uptime: 11, NetInBytes: 1200}}
	if err := r.SaveNodeMetricBatch("after-upgrade", 1, next); err != nil {
		t.Fatal(err)
	}
	totals, err := r.NodeTrafficSince(0)
	if err != nil {
		t.Fatal(err)
	}
	if totals[1][0] != 200 {
		t.Fatalf("upgrade lost the saved baseline: %v", totals)
	}
}

func TestNodeTrafficCountsWhatIsNew(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "counters.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	const months = 10_000_000 // seconds of uptime
	want, now := int64(0), int64(1_000_000)
	for i, step := range []struct {
		name                   string
		after, in, uptime, add int64
	}{
		{"first reading", 0, 2_000_000, months, 0},
		{"traffic", 5, 2_000_300, months + 5, 300},
		{"a tunnel restarted, the machine did not", 5, 1_990_000, months + 10, 0},
		{"traffic goes on", 5, 1_990_050, months + 15, 50},
		{"reports held up by a broken line arrive together", 0, 1_990_150, months + 25, 100},
		{"one of them late", 0, 1_990_100, months + 20, 0},
		{"the next in order", 0, 1_990_200, months + 30, 50},
		{"the machine restarted", 90, 700, 40, 700},
		{"it restarted again", 60, 5_000, 30, 5_000},
	} {
		now += step.after * 1000
		sample := &model.NodeMetric{NodeID: 1, Timestamp: now, NetInBytes: step.in, NetOutBytes: step.in, Uptime: step.uptime}
		if err := r.SaveNodeMetricBatch("stream", int64(i+1), []*model.NodeMetric{sample}); err != nil {
			t.Fatal(err)
		}
		totals, err := r.NodeTrafficSince(0)
		if err != nil {
			t.Fatal(err)
		}
		if want += step.add; totals[1] != [2]int64{want, want} {
			t.Fatalf("%s: got %v, want %d", step.name, totals[1], want)
		}
	}
}
