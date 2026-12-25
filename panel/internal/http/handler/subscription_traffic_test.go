package handler

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

// Hours land in the viewer's local days and months; older ones are left
// out.
func TestSubTrafficBuckets(t *testing.T) {
	cst := time.FixedZone("", 8*3600)
	now := time.Date(2026, 3, 2, 10, 30, 0, 0, cst)
	at := func(y int, m time.Month, d, h int) int64 { return time.Date(y, m, d, h, 0, 0, 0, cst).UnixMilli() }
	hours := []model.SubscriptionTraffic{
		{Hour: at(2025, 1, 31, 23), DownloadBytes: 1}, // before the 12 months
		{Hour: at(2026, 2, 28, 23), DownloadBytes: 10, UploadBytes: 1},
		{Hour: at(2026, 3, 1, 0), DownloadBytes: 20},
		{Hour: at(2026, 3, 2, 9), DownloadBytes: 30},
		{Hour: at(2026, 3, 2, 10), DownloadBytes: 40, UploadBytes: 4},
	}
	hour := subTraffic(hours, "hour", now)
	if len(hour.Points) != 24 || hour.Points[23].Down != 40 || hour.Points[22].Down != 30 || hour.Down != 70 ||
		hour.Points[0].Time != at(2026, 3, 1, 11) {
		t.Fatalf("hour: %+v", hour)
	}
	day := subTraffic(hours, "day", now)
	if len(day.Points) != 30 || day.Points[29].Down != 70 || day.Points[28].Down != 20 || day.Points[27].Down != 10 || day.Up != 5 {
		t.Fatalf("day: %+v", day)
	}
	month := subTraffic(hours, "month", now)
	if len(month.Points) != 12 || month.Points[11].Down != 90 || month.Points[10].Down != 10 || month.Down != 100 ||
		month.Points[0].Time != at(2025, 4, 1, 0) {
		t.Fatalf("month: %+v", month)
	}
}

func TestSubTrafficFractionalTimezones(t *testing.T) {
	for _, offset := range []int{330, 345, -210} {
		loc := time.FixedZone("", offset*60)
		now := time.Date(2026, 4, 1, 0, 20, 0, 0, loc)
		midnight := time.Date(2026, 4, 1, 0, 0, 0, 0, loc)
		rows := []model.SubscriptionTraffic{
			{Hour: midnight.Add(-15 * time.Minute).UnixMilli(), BucketMinutes: 15, UploadBytes: 10},
			{Hour: midnight.UnixMilli(), BucketMinutes: 15, UploadBytes: 20},
		}
		for _, key := range []string{"hour", "day", "month"} {
			view := subTraffic(rows, key, now)
			n := len(view.Points)
			if view.Points[n-1].Up != 20 || view.Points[n-2].Up != 10 || view.Up != 30 || view.Estimated {
				t.Fatalf("offset=%d range=%s: %+v", offset, key, view)
			}
			if view.Points[n-1].Time != midnight.UnixMilli() {
				t.Fatal("bucket not aligned to local boundary")
			}
		}
	}
}

func TestSubTrafficLegacyOverlapConservesBytes(t *testing.T) {
	loc := time.FixedZone("", 345*60)
	now := time.Date(2026, 4, 1, 1, 0, 0, 0, loc)
	midnight := time.Date(2026, 4, 1, 0, 0, 0, 0, loc)
	row := model.SubscriptionTraffic{Hour: midnight.Truncate(time.Hour).UnixMilli(), BucketMinutes: 60, UploadBytes: 101, DownloadBytes: 9223372036854775807}
	for _, key := range []string{"day", "month"} {
		view := subTraffic([]model.SubscriptionTraffic{row}, key, now)
		n := len(view.Points)
		if !view.Estimated || view.Up != 101 || view.Down != row.DownloadBytes || view.Points[n-2].Up != 25 || view.Points[n-1].Up != 76 {
			t.Fatalf("%s: %+v", key, view)
		}
	}
	// Include only the overlap when a legacy hour starts before the range.
	start := subTrafficBuckets("day", now)[0]
	row.Hour = start.Truncate(time.Hour).UnixMilli()
	view := subTraffic([]model.SubscriptionTraffic{row}, "day", now)
	if view.Up != 76 || !view.Estimated {
		t.Fatalf("partial first hour: %+v", view)
	}
}

func TestTrafficSummaryOnlyEstimatesPartialRangeEdges(t *testing.T) {
	r, err := repo.Open(t.TempDir() + "/traffic.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	h := New(r, "test")
	s := &model.Subscription{Name: "summary", Token: "summary", Kind: model.SubscriptionShare, Enabled: 1}
	if err := r.SaveSubscription(s); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 4, 1, 1, 0, 0, 0, time.FixedZone("", 345*60))
	start := subTrafficBuckets("day", now)[0].Truncate(time.Hour)
	check := func(hour time.Time, total int64, estimated bool) {
		t.Helper()
		if err := r.DB().Create(&model.SubscriptionTraffic{SubscriptionID: s.ID, Hour: hour.UnixMilli(), BucketMinutes: 60, UploadBytes: 101}).Error; err != nil {
			t.Fatal(err)
		}
		items, err := h.trafficSummary("day", now)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.ID == s.ID {
				if item.Up != total || item.Estimated != estimated {
					t.Fatalf("summary: %+v", item)
				}
				return
			}
		}
		t.Fatal("subscription not in summary")
	}
	check(start.Add(24*time.Hour), 101, false)
	check(start, 177, true)
}

func TestMemberTrafficCoverageStartsAfterHandover(t *testing.T) {
	now := time.Date(2026, 4, 1, 12, 7, 0, 0, time.UTC)
	since := now.UnixMilli()
	m := trafficMeters{nodes: map[int64]int64{2: 9}, reported: map[meterKey]int64{{1, 9}: since - 1}}
	check := func(entries []int64, when time.Time, measured bool, reason string) {
		t.Helper()
		got := m.coverage(1, entries, 0, since, when, false)
		if got.HasData != measured || got.Coverage != reason {
			t.Fatalf("entries %v at %v: %+v", entries, when, got)
		}
	}
	if got := m.coverage(1, []int64{2, 3}, 0, since, now, true); !got.HasData || got.Coverage != "仅部分入口可计量" {
		t.Fatalf("mixed entries with a carried balance: %+v", got)
	}
	check([]int64{3}, now, false, "当前入口未提供计量")
	check([]int64{2}, now, false, "刚开始计量，用量会在约 15 分钟内显示")
	later := now.Add(30 * time.Minute)
	check([]int64{2}, later, false, "所选时段没有计量上报")
	m.reported[meterKey{1, 9}] = since + 1
	check([]int64{2}, later, false, "所选时段没有计量上报")
	m.reported[meterKey{1, 9}] = later.UnixMilli()
	check([]int64{2}, later, true, "")
	check([]int64{2, 3}, later, true, "仅部分入口可计量")

	// Nobody used it before: the first report counts, within the quarter too.
	made := &model.Subscription{CreatedTime: since, MemberSince: since}
	soon := now.Add(time.Minute)
	m.reported[meterKey{1, 9}] = since - 1
	if got := m.coverage(1, []int64{2}, since, handedOver(made), soon, false); got.HasData || got.Coverage != "刚开始计量，用量会在约 15 分钟内显示" {
		t.Fatalf("new subscription before the first report: %+v", got)
	}
	m.reported[meterKey{1, 9}] = soon.UnixMilli()
	if got := m.coverage(1, []int64{2}, since, handedOver(made), soon, false); !got.HasData || got.Coverage != "" {
		t.Fatalf("new subscription after the first report: %+v", got)
	}
}

// A member reads 0 B as soon as a server has reported a subscription made for
// him. One that was there before has to wait for the next quarter of an hour.
func TestNewSubscriptionIsMeasuredAtOnce(t *testing.T) {
	c := newCompany(t)
	made := idOf(c.must("subscription", c.call(c.h.subscriptionSave, `{"name":"laptop","groupIds":[%d],"assignTo":%d}`, c.group, c.member)))
	check := func(id int64, measured bool, reason string) {
		t.Helper()
		out := c.must("own subscriptions", c.call(func(w http.ResponseWriter, r *http.Request) {
			c.h.userSubscriptionList(w, withClaims(r, c.member))
		}, `{}`))
		raw, _ := json.Marshal(out.Data)
		var views []userSubscriptionView
		if err := json.Unmarshal(raw, &views); err != nil {
			t.Fatal(err)
		}
		for _, v := range views {
			if v.ID == id && (v.HasData != measured || v.Coverage != reason) {
				t.Fatalf("subscription %d: %+v", id, v.trafficCoverage)
			}
		}
	}
	const waiting = "刚开始计量，用量会在约 15 分钟内显示"
	check(made, false, waiting)
	check(c.sub, false, waiting)
	samples := []repo.SubscriptionCounterSample{{SubscriptionID: made, Direction: "up"}, {SubscriptionID: c.sub, Direction: "up"}}
	if err := c.r.ApplySubscriptionCounterSamples(c.us, "e1", samples, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	check(made, true, "")
	check(c.sub, false, waiting)
}
