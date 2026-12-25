package repo

import (
	"encoding/json"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

func TestEmptySubscriptionListSurvivesRestart(t *testing.T) {
	path := t.TempDir() + "/empty.db"
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	def, err := r.DefaultSubscription()
	if err != nil || def == nil {
		t.Fatal("new database needs its default subscription")
	}
	if err := r.DeleteSubscription(def.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := r.DefaultSubscription(); err != nil || got != nil {
		t.Fatal("reading default must not create a subscription")
	}
	_ = r.Close()
	r, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if rows, err := r.ListSubscriptions(); err != nil || len(rows) != 0 {
		t.Fatalf("deleted subscriptions reappeared on startup: %d, %v", len(rows), err)
	}
}

func TestMigrateLegacySubscriptions(t *testing.T) {
	path := t.TempDir() + "/sub.db"
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a 3.0.10 database: no subscriptions yet, the old token and
	// settings in vite_config, one shared user.
	db := r.DB()
	if err := db.Where("1 = 1").Delete(&model.Subscription{}).Error; err != nil {
		t.Fatal(err)
	}
	token := "0123456789abcdef0123456789abcdef"
	for k, v := range map[string]string{legacySubTokenKey: token, legacySubRename: "a => b", legacySubRegions: "true"} {
		if err := db.Create(&model.ViteConfig{Name: k, Value: v, Time: 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.SubUser{Name: "小明", Token: "fedcba9876543210fedcba9876543210", UUID: "u-1",
		Password: "p-1", InboundIDs: "3,5", ExpireTime: 99, Enabled: 1, CreatedTime: 1, UpdatedTime: 1}).Error; err != nil {
		t.Fatal(err)
	}
	_ = r.Close()

	r, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	subs, err := r.ListSubscriptions()
	if err != nil || len(subs) != 2 {
		t.Fatalf("subscriptions: %v %v", subs, err)
	}
	def, share := subs[0], subs[1]
	var opts map[string]interface{}
	_ = json.Unmarshal([]byte(def.Options), &opts)
	if def.Kind != model.SubscriptionShare || def.UUID == "" || def.Token != token || def.SourceAll != 1 || opts["rename"] != "a => b" || opts["regionGroups"] != true {
		t.Fatalf("default keeps the old link and settings: %+v", def)
	}
	if share.Kind != model.SubscriptionShare || share.Token != "fedcba9876543210fedcba9876543210" || share.UUID != "u-1" ||
		share.InboundIDs != "3,5" || share.SourceAll != 0 || share.ExpireTime != 99 {
		t.Fatalf("shared user keeps link, credentials and inbounds: %+v", share)
	}
	var left int64
	db = r.DB()
	db.Model(&model.ViteConfig{}).Where("name = ?", legacySubTokenKey).Count(&left)
	if left != 0 {
		t.Fatal("the old token must be removed so it can't be used again")
	}
	db.Model(&model.SubUser{}).Count(&left)
	if left != 0 {
		t.Fatal("shared users are moved, not copied")
	}
}

// A year of traffic takes a while to read, and everybody else needs the
// database meanwhile.
func TestStatisticsDoNotHoldTheDatabase(t *testing.T) {
	r, err := Open(t.TempDir() + "/stats.db")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.db.Create(&model.SubscriptionTraffic{SubscriptionID: 1, Hour: 7_200_000, UploadBytes: 5}).Error; err != nil {
		t.Fatal(err)
	}
	// Somebody else is busy with the connection.
	tx := r.db.Begin()
	defer tx.Rollback()
	done := make(chan []model.SubscriptionTraffic, 1)
	go func() {
		rows, _ := r.TrafficSummaryRows(3_600_000, 14_400_000)
		done <- rows
	}()
	select {
	case rows := <-done:
		if len(rows) != 1 || rows[0].UploadBytes != 5 {
			t.Fatalf("rows: %+v", rows)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the statistics share the connection with everybody else")
	}
}
