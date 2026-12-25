package repo

import (
	"testing"

	"go-backend/internal/store/model"
)

// These flags are 1 by default in the database, and GORM takes a 0 for "not
// given": what was created as switched off, or had failed, became the opposite.
func TestZeroFlagsAreStored(t *testing.T) {
	r, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	in := &model.NodeInbound{Name: "off", Protocol: "vless", Port: 443}
	watch := &model.ServiceMonitor{Name: "off", Type: "tcp", Target: "192.0.2.1:443"}
	for _, create := range []error{
		r.CreateNodeInbound(in), r.CreateServiceMonitor(watch), r.InsertTunnelQuality(&model.TunnelQuality{TunnelID: 1, Timestamp: 5, ErrorMessage: "x"}),
	} {
		if create != nil {
			t.Fatal(create)
		}
	}
	row, err := r.GetNodeInbound(in.ID)
	if err != nil || row.Enabled != 0 || in.Enabled != 0 {
		t.Errorf("node: %+v %v", row, err)
	}
	stored, err := r.GetServiceMonitor(watch.ID)
	if err != nil || stored.Enabled != 0 || stored.IntervalSec != 60 {
		t.Errorf("service check: %+v %v", stored, err)
	}
	probes, err := r.GetTunnelQualityHistory(1, 0, 10)
	if err != nil || len(probes) != 1 || probes[0].Success != 0 {
		t.Errorf("probe: %+v %v", probes, err)
	}
}
