package handler

import (
	"net/http"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"
)

// Subscription traffic history: quarter-hour rows (legacy rows are hourly)
// summed into the last 24 hours, 30 days or 12 months, in the viewer's
// time zone.

// subTrafficRetention keeps a little over a year, for the monthly view.
const subTrafficRetention = 400 * 24 * time.Hour

type subTrafficRequest struct {
	ID    int64  `json:"id"`
	Range string `json:"range"`
	// TZOffset is the viewer's offset from UTC in minutes (UTC+8 = 480).
	TZOffset int `json:"tzOffset"`
}

type subTrafficPoint struct {
	// Time is the unix ms the bucket starts at.
	Time int64 `json:"time"`
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

type subTrafficView struct {
	trafficCoverage
	Range     string            `json:"range"`
	Estimated bool              `json:"estimated"`
	Points    []subTrafficPoint `json:"points"`
	Up        int64             `json:"up"`
	Down      int64             `json:"down"`
	// Since is when the subscription's used traffic started counting (its
	// creation or last reset), for marking it on the chart.
	Since       int64 `json:"since"`
	MemberSince int64 `json:"memberSince,omitempty"`
}

// subTrafficBuckets returns the bucket starts of a range ending at now:
// 24 hours, 30 days or 12 months.
func subTrafficBuckets(rangeKey string, now time.Time) []time.Time {
	var out []time.Time
	switch rangeKey {
	case "day":
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		for i := 29; i >= 0; i-- {
			out = append(out, today.AddDate(0, 0, -i))
		}
	case "month":
		month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		for i := 11; i >= 0; i-- {
			out = append(out, month.AddDate(0, -i, 0))
		}
	default:
		hour := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location())
		for i := 23; i >= 0; i-- {
			out = append(out, hour.Add(-time.Duration(i)*time.Hour))
		}
	}
	return out
}

// subTraffic sums interval overlaps. Legacy hours crossing a local boundary
// cannot be reconstructed; distribute them proportionally and mark the estimate.
func subTraffic(rows []model.SubscriptionTraffic, rangeKey string, now time.Time) subTrafficView {
	if rangeKey != "day" && rangeKey != "month" {
		rangeKey = "hour"
	}
	starts := subTrafficBuckets(rangeKey, now)
	end := trafficRangeEnd(starts[len(starts)-1], rangeKey)
	view := subTrafficView{Range: rangeKey, Points: make([]subTrafficPoint, len(starts))}
	for i, start := range starts {
		view.Points[i].Time = start.UnixMilli()
	}
	for _, row := range rows {
		minutes := row.BucketMinutes
		if minutes <= 0 {
			minutes = 60
		}
		duration := int64(minutes) * int64(time.Minute/time.Millisecond)
		rowEnd := row.Hour + duration
		for i := range view.Points {
			start, finish := view.Points[i].Time, end.UnixMilli()
			if i+1 < len(view.Points) {
				finish = view.Points[i+1].Time
			}
			left, right := max(start, row.Hour), min(finish, rowEnd)
			if left >= right {
				continue
			}
			if left != row.Hour || right != rowEnd {
				if row.UploadBytes != 0 || row.DownloadBytes != 0 {
					view.Estimated = true
				}
			}
			// Cumulative integer shares preserve every byte across adjacent
			// buckets and avoid overflow from multiplying the entire count.
			up := trafficShare(row.UploadBytes, right-row.Hour, duration) - trafficShare(row.UploadBytes, left-row.Hour, duration)
			down := trafficShare(row.DownloadBytes, right-row.Hour, duration) - trafficShare(row.DownloadBytes, left-row.Hour, duration)
			view.Points[i].Up += up
			view.Points[i].Down += down
			view.Up += up
			view.Down += down
		}
	}
	return view
}

func trafficShare(bytes, elapsed, duration int64) int64 {
	return bytes/duration*elapsed + bytes%duration*elapsed/duration
}

func trafficRangeEnd(last time.Time, key string) time.Time {
	switch key {
	case "month":
		return last.AddDate(0, 1, 0)
	case "day":
		return last.AddDate(0, 0, 1)
	}
	return last.Add(time.Hour)
}

func (req subTrafficRequest) localNow() time.Time {
	if req.TZOffset < -14*60 || req.TZOffset > 14*60 {
		req.TZOffset = 0
	}
	return time.Now().In(time.FixedZone("", req.TZOffset*60))
}

func (h *Handler) respondSubTraffic(w http.ResponseWriter, s *model.Subscription, req subTrafficRequest, memberSince int64) {
	now := req.localNow()
	starts := subTrafficBuckets(req.Range, now)
	start := starts[0].UnixMilli()
	hours, err := h.repo.ListSubscriptionTraffic(s.ID, max(memberSince, starts[0].Add(-time.Hour).UnixMilli()))
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	c, err := h.loadSubContext()
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("读取计量入口失败"))
		return
	}
	meters, err := h.loadTrafficMeters(c, start)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("读取计量状态失败"))
		return
	}
	view := subTraffic(hours, req.Range, now)
	view.trafficCoverage = meters.coverage(s.ID, c.inboundIDs(s), start, memberSince, now, view.Up > 0 || view.Down > 0)
	view.Since, view.MemberSince = subTrafficSince(s), memberSince
	response.WriteJSON(w, response.OK(view))
}

func (h *Handler) subscriptionTraffic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	var req subTrafficRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	s, err := h.repo.GetSubscription(req.ID)
	if err != nil || s == nil {
		response.WriteJSON(w, response.ErrDefault("订阅不存在"))
		return
	}
	h.respondSubTraffic(w, s, req, 0)
}

// userSubscriptionTraffic is the same history for one of the caller's own
// subscriptions.
func (h *Handler) userSubscriptionTraffic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}
	uid, err := userIDFromRequest(r)
	if err != nil {
		response.WriteJSON(w, response.ErrDefault("未登录"))
		return
	}
	var req subTrafficRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	h.routePolicyMu.Lock()
	defer h.routePolicyMu.Unlock()
	s, err := h.repo.GetSubscription(req.ID)
	if err != nil || s == nil || s.UserID != uid {
		response.WriteJSON(w, response.ErrDefault("订阅不存在"))
		return
	}
	h.respondSubTraffic(w, s, req, s.MemberSince)
}

type trafficCoverage struct {
	HasData  bool   `json:"hasData"`
	Coverage string `json:"coverage"`
}

type meterKey struct{ sub, node int64 }

type trafficMeters struct {
	// Only managed per-user inbounds on nodes with working counters.
	nodes    map[int64]int64
	reported map[meterKey]int64
}

func (h *Handler) loadTrafficMeters(c *subContext, start int64) (trafficMeters, error) {
	m := trafficMeters{}
	reports, err := h.repo.SubscriptionMeters(start)
	if err != nil {
		return m, err
	}
	nodes, err := h.repo.ListMonitorNodes()
	if err != nil {
		return m, err
	}
	m.reported = make(map[meterKey]int64, len(reports))
	for _, r := range reports {
		m.reported[meterKey{r.SubscriptionID, r.NodeID}] = r.UpdatedTime
	}
	counts := make(map[int64]bool, len(nodes))
	for _, node := range nodes {
		counts[node.ID] = node.NftError == ""
	}
	m.nodes = make(map[int64]int64, len(c.rows))
	for _, row := range c.rows {
		in := kernel.Inbound{Protocol: row.Protocol}
		if !isExternalInbound(&row) && in.SupportsUsers() && counts[row.NodeID] {
			m.nodes[row.ID] = row.NodeID
		}
	}
	return m, nil
}

func (m trafficMeters) coverage(id int64, entries []int64, start, memberSince int64, now time.Time, recorded bool) trafficCoverage {
	if kernel.UserMark(id) == 0 {
		return trafficCoverage{HasData: recorded, Coverage: "订阅编号超出计量范围"}
	}
	if len(entries) == 0 {
		return trafficCoverage{HasData: recorded, Coverage: "当前无入口"}
	}
	// An ownership change discards the entire crossing 15-minute bucket.
	// A zero report in that bucket must not make the new owner's chart look measured.
	const quarter = int64(15 * time.Minute / time.Millisecond)
	visible := (memberSince + quarter - 1) / quarter * quarter
	since := max(start, visible)
	capable, measured := 0, 0
	for _, entry := range entries {
		node, ok := m.nodes[entry]
		if !ok {
			continue
		}
		capable++
		if last, ok := m.reported[meterKey{id, node}]; ok && last >= since {
			measured++
		}
	}
	switch {
	case capable == 0:
		return trafficCoverage{HasData: recorded, Coverage: "当前入口未提供计量"}
	case !recorded && visible > now.UnixMilli():
		return trafficCoverage{HasData: recorded, Coverage: "等待交接后首个完整的 15 分钟时段"}
	case !recorded && measured == 0:
		return trafficCoverage{HasData: recorded, Coverage: "所选时段没有计量上报"}
	case measured == 0 && capable == len(entries):
		return trafficCoverage{HasData: true}
	case measured < len(entries):
		return trafficCoverage{HasData: true, Coverage: "仅部分入口可计量"}
	}
	return trafficCoverage{HasData: true}
}

type trafficSummaryItem struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	UserName  string `json:"userName"`
	Up        int64  `json:"up"`
	Down      int64  `json:"down"`
	Estimated bool   `json:"estimated"`
	trafficCoverage
}

func (h *Handler) subscriptionTrafficSummary(w http.ResponseWriter, r *http.Request) {
	var req subTrafficRequest
	if r.Method != http.MethodPost || decodeJSON(r.Body, &req) != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	items, err := h.trafficSummary(req.Range, req.localNow())
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	var up, down int64
	for _, item := range items {
		up += item.Up
		down += item.Down
	}
	response.WriteJSON(w, response.OK(struct {
		Items []trafficSummaryItem `json:"items"`
		Up    int64                `json:"up"`
		Down  int64                `json:"down"`
	}{items, up, down}))
}

func (h *Handler) trafficSummary(key string, now time.Time) ([]trafficSummaryItem, error) {
	starts := subTrafficBuckets(key, now)
	start := starts[0].UnixMilli()
	end := trafficRangeEnd(starts[len(starts)-1], key).UnixMilli()
	rows, err := h.repo.TrafficSummaryRows(start, end)
	if err != nil {
		return nil, err
	}
	c, err := h.loadSubContext()
	if err != nil {
		return nil, err
	}
	meters, err := h.loadTrafficMeters(c, start)
	if err != nil {
		return nil, err
	}
	names, err := h.repo.UserNames()
	if err != nil {
		return nil, err
	}
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		return nil, err
	}
	items := make([]trafficSummaryItem, len(subs))
	byID := make(map[int64]*trafficSummaryItem, len(subs))
	for i, s := range subs {
		item := &items[i]
		item.ID, item.Name, item.UserName = s.ID, s.Name, names[s.UserID]
		byID[s.ID] = item
	}
	for _, row := range rows {
		item := byID[row.SubscriptionID]
		if item == nil {
			continue
		}
		if row.Hour != 0 {
			boundary := subTraffic([]model.SubscriptionTraffic{row}, key, now)
			item.Up += boundary.Up
			item.Down += boundary.Down
			item.Estimated = item.Estimated || boundary.Estimated
			item.HasData = item.HasData || boundary.Up > 0 || boundary.Down > 0
			continue
		}
		item.HasData = true
		item.Up += row.UploadBytes
		item.Down += row.DownloadBytes
	}
	for i, s := range subs {
		item := &items[i]
		item.trafficCoverage = meters.coverage(s.ID, c.inboundIDs(&s), start, 0, now, item.HasData)
	}
	return items, nil
}
