package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

func setupNotifyHandler(t *testing.T) (*Handler, *repo.Repository, func() []notifyMessage) {
	t.Helper()
	r, err := repo.Open(t.TempDir() + "/notify.db")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })

	var mu sync.Mutex
	var got []notifyMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var m notifyMessage
		_ = json.NewDecoder(req.Body).Decode(&m)
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)

	now := time.Now().UnixMilli()
	for k, v := range map[string]string{"notify_enabled": "true", "notify_webhook_url": srv.URL} {
		if err := r.DB().Exec(`INSERT INTO vite_config(name, value, time) VALUES(?, ?, ?)`, k, v, now).Error; err != nil {
			t.Fatal(err)
		}
	}
	h := New(r, "unit-test-secret")
	return h, r, func() []notifyMessage {
		time.Sleep(150 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		return append([]notifyMessage(nil), got...)
	}
}

func TestNodeOfflineNotifyIsDebounced(t *testing.T) {
	old := nodeOfflineGrace
	nodeOfflineGrace = 50 * time.Millisecond
	t.Cleanup(func() { nodeOfflineGrace = old })
	h, r, sent := setupNotifyHandler(t)
	nodeID := mustCreateLatencyNode(t, r, "offline-test", 0, 0)

	// A quick reconnect within the grace period stays silent.
	h.notifyNodeOffline(nodeID)
	h.notifyNodeOnline(nodeID)
	if msgs := sent(); len(msgs) != 0 {
		t.Fatalf("short reconnect must not notify: %v", msgs)
	}

	h.notifyNodeOffline(nodeID)
	if msgs := sent(); len(msgs) != 1 || msgs[0].Title != "服务器掉线" || msgs[0].Event != notifyEventNodeOffline {
		t.Fatalf("offline alert: %v", msgs)
	}
	h.notifyNodeOffline(nodeID)
	if msgs := sent(); len(msgs) != 1 {
		t.Fatalf("an ongoing outage must alert once: %v", msgs)
	}
	h.notifyNodeOnline(nodeID)
	if msgs := sent(); len(msgs) != 2 || msgs[1].Title != "服务器恢复在线" {
		t.Fatalf("recovery alert: %v", msgs)
	}
}

func TestNodeExpiryNotifiesOncePerDate(t *testing.T) {
	h, r, sent := setupNotifyHandler(t)
	now := time.Now()
	insert := func(name string, expiry time.Time, dismissed int) {
		t.Helper()
		if err := r.DB().Exec(`INSERT INTO node(name, secret, server_ip, port, created_time, status, expiry_time, expiry_reminder_dismissed)
			VALUES(?, ?, '203.0.113.1', '1000-2000', ?, 1, ?, ?)`,
			name, name+"-secret", now.UnixMilli(), expiry.UnixMilli(), dismissed).Error; err != nil {
			t.Fatal(err)
		}
	}
	insert("soon", now.Add(48*time.Hour), 0)
	insert("later", now.Add(10*24*time.Hour), 0)
	insert("dismissed", now.Add(24*time.Hour), 1)

	h.checkNodeExpiry(now)
	msgs := sent()
	if len(msgs) != 1 || msgs[0].Event != notifyEventNodeExpiry || msgs[0].Title != "服务器即将到期" {
		t.Fatalf("expiry alert: %v", msgs)
	}
	h.checkNodeExpiry(now.Add(time.Hour))
	if msgs := sent(); len(msgs) != 1 {
		t.Fatalf("the same expiry must alert once: %v", msgs)
	}
}

func TestNoUserRemindersAndDailyReport(t *testing.T) {
	h, r, sent := setupNotifyHandler(t)
	now := time.Now()
	gb := int64(1024 * 1024 * 1024)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if err := r.DB().Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Left over from a multi-user version: nearly out of data, expiring tomorrow.
	exec(`INSERT INTO user(user, pwd, role_id, exp_time, flow, in_flow, out_flow, flow_reset_time, num, created_time, status)
		VALUES('alice', 'x', 1, 0, 10, ?, ?, 0, 10, ?, 1)`, 5*gb, gb*9/2, now.UnixMilli())
	exec(`INSERT INTO user(user, pwd, role_id, exp_time, flow, in_flow, out_flow, flow_reset_time, num, created_time, status)
		VALUES('bob', 'x', 1, ?, 100, 0, 0, 0, 10, ?, 1)`, now.Add(24*time.Hour).UnixMilli(), now.UnixMilli())

	// QINGZHOU is single-user: accounts an older version left behind have no
	// quota or expiry to remind about.
	h.checkUserReminders(now)
	if msgs := sent(); len(msgs) != 0 {
		t.Fatalf("user reminders: %v", msgs)
	}

	// The daily report fires once at its hour.
	exec(`INSERT INTO vite_config(name, value, time) VALUES('notify_daily_hour', ?, 0)`, strconv.Itoa(now.Hour()))
	h.maybeDailyReport(now)
	h.maybeDailyReport(now.Add(time.Minute))
	msgs := sent()
	if len(msgs) != 1 || msgs[0].Event != notifyEventDailyReport || !strings.Contains(msgs[0].Message, "入站流量") {
		t.Fatalf("daily report: %v", msgs)
	}
	if got := mustQueryInt(t, r, `SELECT COUNT(*) FROM vite_config WHERE name = 'notify_daily_last'`); got != 1 {
		t.Fatal("the report date must be stored so restarts don't repeat it")
	}
}

// A restart repeats no reminder. One comes again when the problem does.
func TestRemindersComeOnceOverRestarts(t *testing.T) {
	h, r, sent := setupNotifyHandler(t)
	now := time.Now()
	since := now.UnixMilli()
	owner, err := r.CreateUser("张三", "x", auth.RoleMember, 0, 0, 0, 0, 1, 0, since)
	if err != nil {
		t.Fatal(err)
	}
	node := model.Node{Name: "东京", Secret: "s", ServerIP: "198.51.100.2"}
	node.ExpiryTime.Int64, node.ExpiryTime.Valid = now.Add(48*time.Hour).UnixMilli(), true
	phone := model.Subscription{Name: "手机", Token: "phone", Kind: model.SubscriptionShare, Enabled: 1, UserID: owner,
		TrafficLimit: 100, UploadBytes: 40, DownloadBytes: 60, TrafficSince: since}
	tablet := model.Subscription{Name: "手机", Token: "tablet", Kind: model.SubscriptionShare, Enabled: 1,
		ExpireTime: now.Add(24 * time.Hour).UnixMilli(), TrafficSince: since}
	for _, row := range []interface{}{&node, &phone, &tablet} {
		if err := r.DB().Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	change := func(s model.Subscription, fields map[string]interface{}) {
		t.Helper()
		if err := r.DB().Model(&s).Updates(fields).Error; err != nil {
			t.Fatal(err)
		}
	}
	seen := 0
	check := func(want ...string) {
		t.Helper()
		h = New(r, "unit-test-secret")
		h.checkNodeExpiry(now)
		h.checkUserReminders(now)
		var got []string
		for _, m := range sent()[seen:] {
			got = append(got, m.Title+" "+strings.SplitN(m.Message, "\n", 2)[0])
		}
		seen += len(got)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("reminders = %q, want %q", got, want)
		}
	}

	const used, expires = "分享订阅流量已用完，已断开 订阅：手机 #2 · 张三", "分享订阅即将到期 订阅：手机 #3 · 未分配"
	setConfig := func(name, value string) {
		t.Helper()
		if err := r.UpsertConfig(name, value, since); err != nil {
			t.Fatal(err)
		}
	}
	setConfig(notifyConfigEvents, notifyEventNodeExpiry)
	check("服务器即将到期 服务器：东京")
	setConfig(notifyConfigEvents, "")
	check(expires, used) // not sent before
	check()

	// Used up again right after a reset, and renewed for a day only.
	change(phone, map[string]interface{}{"traffic_since": since + 1})
	change(tablet, map[string]interface{}{"expire_time": tablet.ExpireTime + 1})
	check(expires, used)

	change(phone, map[string]interface{}{"traffic_limit": 110})
	check("分享订阅流量即将用完 订阅：手机 #2 · 张三")
	change(phone, map[string]interface{}{"traffic_limit": 0})
	change(tablet, map[string]interface{}{"enabled": 0})
	if err := r.DB().Delete(&node).Error; err != nil {
		t.Fatal(err)
	}
	check()
	left, err := r.GetConfigsByNames([]string{notifyConfigSentNodes, notifyConfigSentSubs})
	if err != nil || left[notifyConfigSentNodes]+left[notifyConfigSentSubs] != "" {
		t.Fatalf("kept what no longer applies: %v, %v", left, err)
	}
}

// A receiver may be out of reach for a moment. What it has missed comes later,
// and only there.
func TestUndeliveredMessageIsSentAgain(t *testing.T) {
	old := notifyRetries
	notifyRetries = []time.Duration{40 * time.Millisecond, 200 * time.Millisecond}
	t.Cleanup(func() { notifyRetries = old })
	var mu sync.Mutex
	calls := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls[r.URL.Path]++
		if r.URL.Path == "/hook" && calls["/hook"] < 3 {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	t.Cleanup(srv.Close)
	h := &Handler{notifier: newNotifier()}
	h.sendNotify(notifySettings{WebhookURL: srv.URL + "/hook", TelegramToken: "t", TelegramChatID: "1", TelegramAPIBase: srv.URL}, "app", notifyEventNodeOffline, "title", "message")
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		hook, telegram := calls["/hook"], calls["/bott/sendMessage"]
		mu.Unlock()
		if hook == 3 && telegram == 1 {
			break
		}
		if time.Now().After(deadline) || hook > 3 || telegram > 1 {
			t.Fatalf("webhook %d, telegram %d", hook, telegram)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// receiver is a webhook that answers with the status in it, 200 at first, and
// keeps the titles it has taken.
func receiver(t *testing.T) (settings notifySettings, answer *atomic.Int32, taken func() string) {
	t.Helper()
	answer = &atomic.Int32{}
	answer.Store(http.StatusOK)
	var mu sync.Mutex
	var titles []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m notifyMessage
		_ = json.NewDecoder(r.Body).Decode(&m)
		if status := int(answer.Load()); status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		titles = append(titles, m.Title)
	}))
	t.Cleanup(srv.Close)
	return notifySettings{WebhookURL: srv.URL}, answer, func() string {
		time.Sleep(150 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(titles, " ")
	}
}

// When the panel itself was cut off, its alert must not come after the
// recovery and be the last word.
func TestMessagesKeepTheirOrder(t *testing.T) {
	settings, answer, taken := receiver(t)
	h := &Handler{notifier: newNotifier()}
	send := func(title string) { h.sendNotify(settings, "app", notifyEventNodeOffline, title, "") }
	answer.Store(http.StatusBadGateway)
	send("掉线")
	if got := taken(); got != "" {
		t.Fatal(got)
	}
	answer.Store(http.StatusOK)
	send("恢复")
	if got := taken(); got != "掉线 恢复" {
		t.Fatal(got)
	}
	// A receiver that will never take a message does not hold up the next one.
	answer.Store(http.StatusUnauthorized)
	send("拒收")
	taken()
	answer.Store(http.StatusOK)
	send("之后")
	if got := taken(); got != "掉线 恢复 之后" {
		t.Fatal(got)
	}
}

// A reminder nobody has taken is due again, also after a restart.
func TestUndeliveredReminderStaysDue(t *testing.T) {
	settings, answer, taken := receiver(t)
	r, err := repo.Open(t.TempDir() + "/notify.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	now := time.Now()
	for k, v := range map[string]string{notifyConfigEnabled: "true", notifyConfigWebhookURL: settings.WebhookURL} {
		if err := r.UpsertConfig(k, v, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.DB().Exec(`INSERT INTO node(name, secret, server_ip, port, created_time, status, expiry_time) VALUES('US', 's', '203.0.113.1', '1000-2000', 1, 1, ?)`, now.Add(48*time.Hour).UnixMilli()).Error; err != nil {
		t.Fatal(err)
	}
	answer.Store(http.StatusUnauthorized)
	New(r, "secret").checkNodeExpiry(now)
	answer.Store(http.StatusOK)
	for range 2 {
		New(r, "secret").checkNodeExpiry(now)
	}
	if got := taken(); got != "服务器即将到期" {
		t.Fatalf("%q", got)
	}
}

func TestWrongSettingsAreRefused(t *testing.T) {
	for _, c := range []struct {
		key, value, stored string
		ok                 bool
	}{
		{"notify_daily_hour", " 8 ", "8", true}, {"notify_daily_hour", "", "", true}, {"notify_daily_hour", "24", "", false},
		{"notify_latency_loss_pct", "500", "", false}, {"notify_latency_ms", "-5", "", false}, {"notify_latency_ms", "0", "0", true},
		{"notify_webhook_url", "not a url", "", false}, {"notify_webhook_url", "https://hook.example.com/x", "https://hook.example.com/x", true},
		{"ip", "ftp://1.2.3.4", "", false}, {"ip", "https://panel.example.com", "https://panel.example.com", true}, {"ip", "[2001:db8::1]:6365", "[2001:db8::1]:6365", true}, {"ip", "", "", true},
	} {
		if got, err := normalizeAndValidateConfigValue(c.key, c.value); (err == nil) != c.ok || got != c.stored {
			t.Errorf("%s=%q: %q %v", c.key, c.value, got, err)
		}
	}
}
