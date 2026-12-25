package handler

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"go-backend/internal/store/model"
)

const (
	notifyEventUserQuota   = "user_quota"
	notifyEventDailyReport = "daily_report"

	notifyConfigDailyHour     = "notify_daily_hour"
	notifyConfigDailyLast     = "notify_daily_last"
	notifyConfigDailySnapshot = "notify_daily_inbound_total"
	notifyConfigSentNodes     = "notify_sent_nodes"
	notifyConfigSentSubs      = "notify_sent_subscriptions"

	notifyFlowWarnRatio  = 0.9
	notifyCheckInterval  = 10 * time.Minute
	defaultDailyHour     = 9
	notifyUserExpiryDays = 3
)

func formatBytes(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.2f %s", v, units[i])
}

// reminder is a problem that lasts until somebody deals with it.
type reminder struct {
	key                   string
	nodeID                int64 // 0 unless a server is meant
	event, title, message string
}

// remindOnce sends the reminders that are due and were not sent yet. The keys of
// those sent are stored, so a restart does not repeat them. One that is no longer
// due is forgotten, and sent again when it comes back.
func (h *Handler) remindOnce(stored string, due []reminder, now time.Time) {
	cfg, err := h.repo.GetConfigsByNames([]string{stored})
	if err != nil {
		return
	}
	sent := strings.Fields(cfg[stored])
	var keep []string
	reachable := true
	for _, r := range due {
		if slices.Contains(sent, r.key) {
			keep = append(keep, r.key)
			continue
		}
		// One that is switched off or that nobody took is not stored: it comes
		// once it is enabled, or in the next round.
		if settings, app, ok := h.notifyConfigForNode(r.nodeID, r.event); ok && reachable {
			if reachable = h.deliver(settings, app, r); reachable {
				keep = append(keep, r.key)
			}
		}
	}
	if keys := strings.Join(keep, " "); keys != cfg[stored] {
		if err := h.repo.UpsertConfig(stored, keys, now.UnixMilli()); err != nil {
			log.Printf("sent reminders not stored, they will come again: %v", err)
		}
	}
}

// deliver sends a reminder now and reports whether any channel has taken it. A
// channel that has not gets it with the other messages that wait for it.
func (h *Handler) deliver(settings notifySettings, app string, r reminder) bool {
	msg := notifyMessage{Event: r.event, Title: r.title, Message: r.message, Time: time.Now().UnixMilli(), App: app}
	var missed []notifyChannel
	channels := h.notifier.channels(settings)
	for _, c := range channels {
		if err := c.send(context.Background(), msg); err != nil {
			log.Printf("reminder by %s failed: %v", c.name, err)
			missed = append(missed, c)
		}
	}
	if len(missed) == len(channels) {
		return false
	}
	for _, c := range missed {
		h.notifier.queue(c.name).add(c, msg)
	}
	return true
}

func expiryText(expMs int64, now time.Time) (string, bool) {
	exp := time.UnixMilli(expMs)
	left := exp.Sub(now)
	if left <= 0 {
		return exp.Format("2006-01-02 15:04") + "（已到期）", true
	}
	return fmt.Sprintf("%s（剩余约 %d 天）", exp.Format("2006-01-02 15:04"), int(left.Hours()/24)+1), false
}

// checkUserReminders reports shared subscriptions near their traffic limit
// or expiry.
func (h *Handler) checkUserReminders(now time.Time) {
	subs, err := h.repo.ListSubscriptions()
	if err != nil {
		return
	}
	names, err := h.repo.UserNames()
	if err != nil {
		return
	}
	var due []reminder
	for i := range subs {
		s := &subs[i]
		if !isShare(s) || s.Enabled != 1 {
			continue
		}
		owner := "未分配"
		if s.UserID != 0 {
			owner = names[s.UserID]
		}
		label := fmt.Sprintf("订阅：%s #%d · %s\n", s.Name, s.ID, owner)
		if r, ok := quotaReminder(s, label); ok {
			due = append(due, r)
		}
		if s.ExpireTime == 0 || time.UnixMilli(s.ExpireTime).Sub(now) > notifyUserExpiryDays*24*time.Hour {
			continue
		}
		text, expired := expiryText(s.ExpireTime, now)
		title := "分享订阅即将到期"
		if expired {
			title = "分享订阅已到期，已断开"
		}
		due = append(due, reminder{
			key: fmt.Sprintf("expiry:%d:%d", s.ID, s.ExpireTime), event: notifyEventUserQuota, title: title,
			message: label + "到期：" + text,
		})
	}
	h.remindOnce(notifyConfigSentSubs, due, now)
}

// quotaReminder is about a share subscription near or at its traffic limit. Its
// key holds the start of the period: after a reset it is another one.
func quotaReminder(s *model.Subscription, label string) (reminder, bool) {
	used, limit := subUsed(s), s.TrafficLimit
	r := reminder{event: notifyEventUserQuota, message: fmt.Sprintf("%s已用：%s / %s", label, formatBytes(used), formatBytes(limit))}
	switch {
	case limit <= 0 || float64(used) < float64(limit)*notifyFlowWarnRatio:
		return r, false
	case used >= limit:
		r.key, r.title = fmt.Sprintf("full:%d:%d", s.ID, subTrafficSince(s)), "分享订阅流量已用完，已断开"
	default:
		r.key, r.title = fmt.Sprintf("warn:%d:%d", s.ID, subTrafficSince(s)), "分享订阅流量即将用完"
		r.message += fmt.Sprintf("（%.0f%%）", float64(used)*100/float64(limit))
	}
	return r, true
}

// dailyReportHour is the configured hour (0-23) in the panel's time zone.
func (h *Handler) dailyReportHour() int {
	cfg, err := h.repo.GetConfigByName(notifyConfigDailyHour)
	if err != nil || cfg == nil || strings.TrimSpace(cfg.Value) == "" {
		return defaultDailyHour
	}
	v, err := strconv.Atoi(strings.TrimSpace(cfg.Value))
	if err != nil || v < 0 || v > 23 {
		return defaultDailyHour
	}
	return v
}

// maybeDailyReport sends the summary once a day at the configured hour.
// The last sent date is stored so restarts don't repeat it.
func (h *Handler) maybeDailyReport(now time.Time) {
	if h.notifier == nil || now.Hour() != h.dailyReportHour() {
		return
	}
	if _, _, ok := h.notifyConfig(notifyEventDailyReport); !ok {
		return
	}
	today := now.Format("2006-01-02")
	if cfg, err := h.repo.GetConfigByName(notifyConfigDailyLast); err == nil && cfg != nil && cfg.Value == today {
		return
	}
	_ = h.repo.UpsertConfig(notifyConfigDailyLast, today, now.UnixMilli())
	h.notify(notifyEventDailyReport, "每日汇总 "+today, h.dailyReportText(now))
}

func (h *Handler) dailyReportText(now time.Time) string {
	var lines []string
	if online, total, err := h.repo.CountNodesOnline(); err == nil && total > 0 {
		lines = append(lines, fmt.Sprintf("服务器在线：%d / %d", online, total))
	}
	if kernels, err := h.repo.ListNodeKernels(0); err == nil && len(kernels) > 0 {
		bad := 0
		for _, k := range kernels {
			if k.Status == kernelStatusError {
				bad++
			}
		}
		lines = append(lines, fmt.Sprintf("内核出错：%d / %d", bad, len(kernels)))
	}
	if h.reachProbes != nil {
		h.reachProbes.mu.RLock()
		down, checked := 0, 0
		for _, p := range h.reachProbes.results {
			if p.Skipped {
				continue
			}
			checked++
			if !p.OK {
				down++
			}
		}
		h.reachProbes.mu.RUnlock()
		if checked > 0 {
			lines = append(lines, fmt.Sprintf("节点连不上：%d / %d", down, checked))
		}
	}
	if total, err := h.repo.SumInboundTraffic(); err == nil {
		text := "入站流量（累计）：" + formatBytes(total)
		if cfg, err := h.repo.GetConfigByName(notifyConfigDailySnapshot); err == nil && cfg != nil {
			if prev, err := strconv.ParseInt(cfg.Value, 10, 64); err == nil && total >= prev {
				text = "入站流量（过去一天）：" + formatBytes(total-prev)
			}
		}
		lines = append(lines, text)
		_ = h.repo.UpsertConfig(notifyConfigDailySnapshot, strconv.FormatInt(total, 10), now.UnixMilli())
	}
	if flow, err := h.repo.SumStatisticsFlowSince(now.Add(-24 * time.Hour).UnixMilli()); err == nil && flow > 0 {
		lines = append(lines, "转发流量（过去 24 小时）："+formatBytes(flow))
	}
	if subs, err := h.repo.ListSubscriptions(); err == nil {
		active, soon, total := 0, 0, 0
		for i := range subs {
			if !isShare(&subs[i]) {
				continue
			}
			total++
			if subActive(&subs[i], now) {
				active++
				if subs[i].ExpireTime > 0 && time.UnixMilli(subs[i].ExpireTime).Sub(now) <= notifyUserExpiryDays*24*time.Hour {
					soon++
				}
			}
		}
		if total > 0 {
			lines = append(lines, fmt.Sprintf("分享订阅：%d 个有效，%d 个 3 天内到期", active, soon))
		}
	}
	if len(lines) == 0 {
		return "暂无数据"
	}
	return strings.Join(lines, "\n")
}

// runNotifyLoop runs the periodic reminders: node and user expiry,
// traffic limits and the daily summary.
func (h *Handler) runNotifyLoop(ctx context.Context) {
	defer h.jobsWG.Done()
	ticker := time.NewTicker(notifyCheckInterval)
	defer ticker.Stop()
	for {
		now := time.Now()
		h.checkNodeExpiry(now)
		h.checkUserReminders(now)
		h.maybeDailyReport(now)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
