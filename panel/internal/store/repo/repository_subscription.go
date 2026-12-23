package repo

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"go-backend/internal/store/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Legacy settings (3.0.10) that became the default subscription.
const (
	legacySubTokenKey = "node_sub_token"
	legacySubRename   = "sub_rename_rules"
	legacySubPrefix   = "sub_name_prefix"
	legacySubSort     = "sub_sort"
	legacySubRegions  = "sub_region_groups"
)

func randomToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// subscriptionCredentials returns a fresh UUID and password for a
// subscription's own credentials.
func subscriptionCredentials() (string, string) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32], randomToken()
}

// newDefaultSubscription is "默认订阅", with its own credentials like every
// subscription.
func newDefaultSubscription(token, options string, now int64) model.Subscription {
	id, pw := subscriptionCredentials()
	return model.Subscription{
		Name: "默认订阅", Kind: model.SubscriptionShare, Token: token, UUID: id, Password: pw, SourceAll: 1,
		Options: options, Enabled: 1, CreatedTime: now, UpdatedTime: now, TrafficSince: now,
	}
}

// shareOwnSubscriptions gives subscriptions that used the owner's
// credentials ("own", before every subscription had its own) their own
// credentials. AppliedActive stays 0, so the sync loop pushes them to the
// kernels; the link (token) is kept.
func shareOwnSubscriptions(db *gorm.DB) error {
	var own []model.Subscription
	if err := db.Where("kind <> ?", model.SubscriptionShare).Find(&own).Error; err != nil {
		return err
	}
	for _, s := range own {
		fields := map[string]interface{}{"kind": model.SubscriptionShare, "applied_active": 0}
		if s.UUID == "" || s.Password == "" {
			fields["uuid"], fields["password"] = subscriptionCredentials()
		}
		if err := db.Model(&model.Subscription{}).Where("id = ?", s.ID).Updates(fields).Error; err != nil {
			return err
		}
	}
	return nil
}

// Seed only on first installation or when migrating old single-subscription data.
func migrateSubscriptions(db *gorm.DB, now int64, initial bool) error {
	if err := shareOwnSubscriptions(db); err != nil {
		return err
	}
	if err := createFirstSubscriptions(db, now, initial); err != nil {
		return err
	}
	if err := db.Model(&model.Subscription{}).Where("user_id <> 0 AND member_since = 0").Update("member_since", now).Error; err != nil {
		return err
	}
	return groupLegacySubscriptions(db, now)
}

// createFirstSubscriptions turns the pre-3.1 single subscription and its
// shared users into subscriptions when there are none yet.
func createFirstSubscriptions(db *gorm.DB, now int64, initial bool) error {
	var count int64
	if err := db.Model(&model.Subscription{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		cfg := map[string]string{}
		var rows []model.ViteConfig
		if err := tx.Where("name IN ?", []string{legacySubTokenKey, legacySubRename, legacySubPrefix, legacySubSort, legacySubRegions}).
			Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			cfg[r.Name] = r.Value
		}
		var users []model.SubUser
		if err := tx.Order("id ASC").Find(&users).Error; err != nil {
			return err
		}
		if !initial && len(users) == 0 && len(cfg) == 0 {
			return nil
		}
		opts, _ := json.Marshal(map[string]interface{}{
			"rename":       cfg[legacySubRename],
			"prefix":       cfg[legacySubPrefix],
			"sort":         cfg[legacySubSort],
			"regionGroups": cfg[legacySubRegions] == "true",
		})
		token := cfg[legacySubTokenKey]
		if len(token) < 32 {
			token = randomToken()
		}
		def := newDefaultSubscription(token, string(opts), now)
		if err := tx.Create(&def).Error; err != nil {
			return err
		}

		for i, u := range users {
			sub := model.Subscription{
				Name: u.Name, Kind: model.SubscriptionShare, Token: u.Token, UUID: u.UUID, Password: u.Password,
				SourceAll: 0, InboundIDs: u.InboundIDs, Options: string(opts), ExpireTime: u.ExpireTime,
				Enabled: u.Enabled, AppliedActive: u.AppliedActive, Remark: u.Remark, Inx: i + 1,
				CreatedTime: u.CreatedTime, UpdatedTime: now,
			}
			if err := tx.Create(&sub).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("1 = 1").Delete(&model.SubUser{}).Error; err != nil {
			return err
		}
		return tx.Where("name IN ?", []string{legacySubTokenKey, legacySubRename, legacySubPrefix, legacySubSort, legacySubRegions}).
			Delete(&model.ViteConfig{}).Error
	})
}

func (r *Repository) ListSubscriptions() ([]model.Subscription, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	// Rows from older versions or backups get their node group first.
	if err := r.GroupLegacySubscriptions(); err != nil {
		return nil, err
	}
	var out []model.Subscription
	err := r.db.Order("inx ASC, id ASC").Find(&out).Error
	return out, err
}

// ListUserSubscriptions lists the subscriptions assigned to a panel user.
func (r *Repository) ListUserSubscriptions(userID int64) ([]model.Subscription, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	// Rows from older versions or backups get their node group first.
	if err := r.GroupLegacySubscriptions(); err != nil {
		return nil, err
	}
	var out []model.Subscription
	err := r.db.Where("user_id = ?", userID).Order("inx ASC, id ASC").Find(&out).Error
	return out, err
}

// AssignUserSubscriptions changes the set without allowing an implicit transfer.
func (r *Repository) AssignUserSubscriptions(userID int64, ids []int64) error {
	return r.Transaction(func(tx *Repository) error {
		if err := tx.requireSubscriptionOwner(userID); err != nil {
			return err
		}
		_, err := tx.setMemberSubscriptions(userID, ids)
		return err
	})
}

// UserNames maps panel user ids to their names.
func (r *Repository) UserNames() (map[int64]string, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	// Separate column names get quoted: user is reserved in PostgreSQL.
	var users []model.User
	if err := r.db.Select("id", "user").Find(&users).Error; err != nil {
		return nil, err
	}
	out := make(map[int64]string, len(users))
	for _, u := range users {
		out[u.ID] = u.User
	}
	return out, nil
}

func (r *Repository) GetSubscription(id int64) (*model.Subscription, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	// Rows from older versions or backups get their node group first.
	if err := r.GroupLegacySubscriptions(); err != nil {
		return nil, err
	}
	var s model.Subscription
	res := r.db.Where("id = ?", id).Limit(1).Find(&s)
	if res.Error != nil || res.RowsAffected == 0 {
		return nil, res.Error
	}
	return &s, nil
}

func (r *Repository) GetSubscriptionByToken(token string) (*model.Subscription, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	// Rows from older versions or backups get their node group first.
	if err := r.GroupLegacySubscriptions(); err != nil {
		return nil, err
	}
	var s model.Subscription
	res := r.db.Where("token = ?", token).Limit(1).Find(&s)
	if res.Error != nil || res.RowsAffected == 0 {
		return nil, res.Error
	}
	return &s, nil
}

// DefaultSubscription is the first subscription (the one the old
// single-subscription API refers to), if it still exists.
func (r *Repository) DefaultSubscription() (*model.Subscription, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	var s model.Subscription
	res := r.db.Order("inx ASC, id ASC").Limit(1).Find(&s)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &s, nil
}

func (r *Repository) SaveSubscription(s *model.Subscription) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	if s.ID == 0 {
		return r.db.Create(s).Error
	}
	// A settings edit can race with assignment, link resets and traffic updates.
	result := r.db.Clauses(clause.Returning{}).Select("*").
		Omit("user_id", "member_since", "token", "uuid", "password", "upload_bytes", "download_bytes", "traffic_reset_time", "traffic_since").
		Updates(s)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

var ErrSubscriptionChanged = errors.New("订阅已变更，请刷新后重试")

func (r *Repository) requireSubscriptionOwner(id int64) error {
	var user model.User
	result := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
		Where("id = ? AND status = 1 AND role_id IN (0, 2)", id).Limit(1).Find(&user)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("请选择启用的账号")
	}
	return nil
}

// CommitSubscription writes settings and ownership together. Counters may
// change during an edit, so only an explicit reset replaces them.
func (r *Repository) CommitSubscription(before model.Subscription, s *model.Subscription, reset bool, now int64) error {
	return r.Transaction(func(tx *Repository) error {
		if s.UserID != 0 && before.UserID != s.UserID {
			if err := tx.requireSubscriptionOwner(s.UserID); err != nil {
				return err
			}
		}
		if before.ID == 0 {
			if s.UserID != 0 {
				s.MemberSince = now
			}
			return tx.SaveSubscription(s)
		}
		s.UpdatedTime = max(now, before.UpdatedTime+1)
		fields := []string{"name", "kind", "group_ids", "options", "expire_time", "enabled", "remark", "traffic_limit", "reset_day", "updated_time"}
		if s.UserID != before.UserID {
			rotateSubscriptionOwner(s, s.UserID, s.UpdatedTime)
			fields = append(fields, "user_id", "member_since", "uuid", "password", "token")
		}
		if reset {
			s.TrafficSince = max(s.TrafficSince, s.MemberSince)
			fields = append(fields, "upload_bytes", "download_bytes", "traffic_since")
		}
		if reset || s.ResetDay != before.ResetDay && s.ResetDay != 0 {
			fields = append(fields, "traffic_reset_time")
		}
		result := tx.db.Clauses(clause.Returning{}).Where("user_id = ? AND updated_time = ? AND token = ?", before.UserID, before.UpdatedTime, before.Token).Select(fields).Updates(s)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrSubscriptionChanged
		}
		return nil
	})
}

func (r *Repository) DeleteSubscription(id int64) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", id).Delete(&model.Subscription{}).Error; err != nil {
			return err
		}
		if err := tx.Where("subscription_id = ?", id).Delete(&model.SubscriptionCounter{}).Error; err != nil {
			return err
		}
		if err := tx.Where("subscription_id = ?", id).Delete(&model.SubscriptionTraffic{}).Error; err != nil {
			return err
		}
		return nil
	})
}

func (r *Repository) UpdateSubscriptionApplied(id, updated int64, active int) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	return r.db.Model(&model.Subscription{}).Where("id = ? AND updated_time = ?", id, updated).Update("applied_active", active).Error
}

// SubscriptionCounterSample is one cumulative per-user counter of a node.
type SubscriptionCounterSample struct {
	SubscriptionID int64
	Direction      string // "up" or "down"
	Bytes          int64
}

// ApplySubscriptionCounterSamples adds what each counter grew by since the
// last sample of the same epoch (the whole value after a counter reset) to
// the subscriptions' traffic.
func (r *Repository) ApplySubscriptionCounterSamples(nodeID int64, epoch string, samples []SubscriptionCounterSample, now int64) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	if len(samples) == 0 {
		return nil
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		// Reports already in flight must not recreate deleted history.
		reported := make([]int64, 0, len(samples))
		for _, sample := range samples {
			reported = append(reported, sample.SubscriptionID)
		}
		var subscriptions []model.Subscription
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id IN ?", reported).Order("id").Find(&subscriptions).Error; err != nil {
			return err
		}
		exists := make(map[int64]bool, len(subscriptions))
		for _, s := range subscriptions {
			exists[s.ID] = true
		}
		var states []model.SubscriptionCounter
		if err := tx.Where("node_id = ?", nodeID).Find(&states).Error; err != nil {
			return err
		}
		type key struct {
			id  int64
			dir string
		}
		prev := make(map[key]model.SubscriptionCounter, len(states))
		for _, st := range states {
			prev[key{st.SubscriptionID, st.Direction}] = st
		}
		up := map[int64]int64{}
		down := map[int64]int64{}
		for _, s := range samples {
			if !exists[s.SubscriptionID] || s.Bytes < 0 || (s.Direction != "up" && s.Direction != "down") {
				continue
			}
			delta := s.Bytes
			old, seen := prev[key{s.SubscriptionID, s.Direction}]
			if seen && old.Epoch == epoch {
				if s.Bytes < old.Bytes {
					continue
				}
				delta = s.Bytes - old.Bytes
			}
			// Old backups have no reading. The first sample establishes a baseline only.
			if seen && old.UpdatedTime == 0 {
				delta = 0
			}
			if delta > 0 {
				if s.Direction == "up" {
					up[s.SubscriptionID] += delta
				} else {
					down[s.SubscriptionID] += delta
				}
			}
			row := model.SubscriptionCounter{NodeID: nodeID, SubscriptionID: s.SubscriptionID, Direction: s.Direction,
				Epoch: epoch, Bytes: s.Bytes, UpdatedTime: now}
			prev[key{s.SubscriptionID, s.Direction}] = row
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "node_id"}, {Name: "subscription_id"}, {Name: "direction"}},
				DoUpdates: clause.AssignmentColumns([]string{"epoch", "bytes", "updated_time"}),
			}).Create(&row).Error; err != nil {
				return err
			}
		}
		ids := map[int64]bool{}
		for id := range up {
			ids[id] = true
		}
		for id := range down {
			ids[id] = true
		}
		hour := now - now%int64(15*time.Minute/time.Millisecond)
		var hourly []model.SubscriptionTraffic
		for id := range ids {
			if err := tx.Model(&model.Subscription{}).Where("id = ?", id).Updates(map[string]interface{}{
				"upload_bytes":   gorm.Expr("upload_bytes + ?", up[id]),
				"download_bytes": gorm.Expr("download_bytes + ?", down[id]),
			}).Error; err != nil {
				return err
			}
			hourly = append(hourly, model.SubscriptionTraffic{SubscriptionID: id, Hour: hour, BucketMinutes: 15, UploadBytes: up[id], DownloadBytes: down[id]})
		}
		if len(hourly) == 0 {
			return nil
		}
		// Quarter-hour history aligns with half-hour and quarter-hour time zones.
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "subscription_id"}, {Name: "hour"}},
			DoUpdates: clause.Assignments(map[string]interface{}{
				// The first new bucket can overlap an existing legacy hour.
				"bucket_minutes": gorm.Expr("CASE WHEN subscription_traffic.bucket_minutes > excluded.bucket_minutes THEN subscription_traffic.bucket_minutes ELSE excluded.bucket_minutes END"),
				"upload_bytes":   gorm.Expr("subscription_traffic.upload_bytes + excluded.upload_bytes"),
				"download_bytes": gorm.Expr("subscription_traffic.download_bytes + excluded.download_bytes"),
			}),
		}).Create(&hourly).Error
	})
}

// ListSubscriptionTraffic returns a subscription's aggregates from fromMs on,
// oldest first.
func (r *Repository) ListSubscriptionTraffic(id, fromMs int64) ([]model.SubscriptionTraffic, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	var out []model.SubscriptionTraffic
	err := r.db.Where("subscription_id = ? AND hour >= ?", id, fromMs).Order("hour ASC").Find(&out).Error
	return out, err
}

// PurgeSubscriptionTraffic drops the hours before beforeMs.
func (r *Repository) PurgeSubscriptionTraffic(beforeMs int64) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	return r.db.Where("hour < ?", beforeMs).Delete(&model.SubscriptionTraffic{}).Error
}

// ResetCandidates returns only subscriptions that could need a reset before
// this counter report. The handler checks their individual day and routes.
func (r *Repository) ResetCandidates(ids []int64, midnight int64) ([]model.Subscription, error) {
	var subs []model.Subscription
	err := r.db.Where("id IN ? AND reset_day > 0 AND traffic_reset_time < ?", ids, midnight).Find(&subs).Error
	return subs, err
}

// The periodic check and several servers can observe the same due date.
func (r *Repository) ResetSubscriptionTraffic(s *model.Subscription, now int64) error {
	next := max(s.UpdatedTime+1, now)
	result := r.db.Model(s).Where("updated_time = ? AND traffic_reset_time = ?", s.UpdatedTime, s.TrafficResetTime).
		Updates(map[string]interface{}{
			"upload_bytes": 0, "download_bytes": 0, "traffic_reset_time": now, "traffic_since": now, "updated_time": next,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrSubscriptionChanged
	}
	return nil
}

// MarkSubscriptionResetTime records when the traffic was last reset.
func (r *Repository) MarkSubscriptionResetTime(id int64, at int64) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	return r.db.Model(&model.Subscription{}).Where("id = ?", id).Update("traffic_reset_time", at).Error
}

// An assignment change rotates the token. A reset begun before that change
// must not return working credentials to the previous owner.
func (r *Repository) ResetSubscriptionCredentials(s *model.Subscription, rotateClient bool) error {
	previous := s.Token
	s.Token = randomToken()
	s.UpdatedTime = max(s.UpdatedTime+1, time.Now().UnixMilli())
	fields := []string{"token", "updated_time"}
	if rotateClient {
		s.UUID, s.Password = subscriptionCredentials()
		fields = append(fields, "uuid", "password")
	}
	result := r.db.Model(s).Where("user_id = ? AND token = ?", s.UserID, previous).Select(fields).Updates(s)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrSubscriptionChanged
	}
	return nil
}

// TrafficSummaryRows keeps the two boundary hours separate for proportional
// rounding. Everything between them is summed by the database.
func (r *Repository) TrafficSummaryRows(start, end int64) ([]model.SubscriptionTraffic, error) {
	var rows []model.SubscriptionTraffic
	hour := time.Hour.Milliseconds()
	err := r.db.Model(&model.SubscriptionTraffic{}).
		Select("subscription_id, bucket_minutes, CASE WHEN hour < ? OR hour > ? THEN hour ELSE 0 END AS hour, SUM(upload_bytes) AS upload_bytes, SUM(download_bytes) AS download_bytes", start, end-hour).
		Where("hour > ? AND hour < ?", start-hour, end).
		Group("1, 2, 3").Scan(&rows).Error
	return rows, err
}

func (r *Repository) SubscriptionMeters(from int64) ([]model.SubscriptionCounter, error) {
	var rows []model.SubscriptionCounter
	err := r.db.Model(&model.SubscriptionCounter{}).
		Select("subscription_id, node_id, MAX(updated_time) AS updated_time").
		Where("updated_time > 0 AND updated_time >= ?", from).Group("subscription_id, node_id").Scan(&rows).Error
	return rows, err
}
