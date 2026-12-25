package repo

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"go-backend/internal/auth"
	"go-backend/internal/kernel"
	"go-backend/internal/store/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *Repository) exportInbounds() (*model.InboundsBackup, error) {
	out := &model.InboundsBackup{
		Kernels:  []model.KernelBackup{},
		Inbounds: []model.InboundBackup{},
		Relays:   []model.InboundRelayBackup{},
	}

	policies, err := r.ListRoutePolicies()
	if err != nil {
		return nil, err
	}
	out.RoutePolicies = policies
	var kernels []model.NodeKernel
	if err := r.db.Order("id ASC").Find(&kernels).Error; err != nil {
		return nil, err
	}
	for _, k := range kernels {
		out.Kernels = append(out.Kernels, model.KernelBackup{
			ID: k.ID, NodeID: k.NodeID, KernelType: k.KernelType, Version: k.Version,
			Enabled: k.Enabled, CreatedTime: k.CreatedTime,
		})
	}

	var inbounds []model.NodeInbound
	if err := r.db.Order("id ASC").Find(&inbounds).Error; err != nil {
		return nil, err
	}
	for _, i := range inbounds {
		out.Inbounds = append(out.Inbounds, model.InboundBackup{
			ID: i.ID, KernelID: i.KernelID, NodeID: i.NodeID, Name: i.Name, Protocol: i.Protocol,
			Listen: i.Listen, Port: i.Port, Transport: i.Transport, Security: i.Security,
			Settings: i.Settings, Extra: i.Extra, ShareHost: i.ShareHost, ShareAddressMode: i.ShareAddressMode, Remark: i.Remark,
			RelayOnly: i.RelayOnly, AcceptProxyProtocol: i.AcceptProxyProtocol,
			RelayWhitelist: i.RelayWhitelist, WhitelistExtra: i.WhitelistExtra, Enabled: i.Enabled,
			UploadBytes: i.UploadBytes, DownloadBytes: i.DownloadBytes, Inx: i.Inx,
			CreatedTime: i.CreatedTime, SourceID: i.SourceID, ImportedName: i.ImportedName, OutboundID: i.OutboundID, SplitRules: i.SplitRules, OutboundIPStrategy: i.OutboundIPStrategy, Tags: i.Tags,
		})
	}

	var relays []model.NodeInboundRelay
	if err := r.db.Order("id ASC").Find(&relays).Error; err != nil {
		return nil, err
	}
	for _, rel := range relays {
		out.Relays = append(out.Relays, model.InboundRelayBackup{
			ID: rel.ID, InboundID: rel.InboundID, ForwardID: rel.ForwardID, Name: rel.Name,
			ShareHost: rel.ShareHost, Managed: rel.Managed, CreatedTime: rel.CreatedTime,
		})
	}

	var counters []model.NodeInboundCounter
	if err := r.db.Order("id ASC").Find(&counters).Error; err != nil {
		return nil, err
	}
	for _, c := range counters {
		out.Counters = append(out.Counters, model.InboundCounterBackup{
			InboundID: c.InboundID, Protocol: c.Protocol, Direction: c.Direction,
			Epoch: c.Epoch, Bytes: c.Bytes,
		})
	}
	var sources []model.RemoteSource
	if err := r.db.Order("id ASC").Find(&sources).Error; err != nil {
		return nil, err
	}
	for _, src := range sources {
		out.Sources = append(out.Sources, model.RemoteSourceBackup{
			ID: src.ID, Name: src.Name, URL: src.URL, IntervalHours: src.IntervalHours,
			RelayOnly: src.RelayOnly, Kind: src.Kind, Role: src.Role, UserAgent: src.UserAgent, Enabled: src.Enabled, CreatedTime: src.CreatedTime,
		})
	}
	var templates []model.SubscriptionTemplate
	if err := r.db.Order("id ASC").Find(&templates).Error; err != nil {
		return nil, err
	}
	for _, t := range templates {
		out.Templates = append(out.Templates, model.TemplateBackup{
			ID: t.ID, Name: t.Name, Kind: t.Kind, Content: t.Content, SourceURL: t.SourceURL, BuilderConfig: t.BuilderConfig, CreatedTime: t.CreatedTime,
		})
	}
	var groups []model.NodeGroup
	if err := r.db.Order("id ASC").Find(&groups).Error; err != nil {
		return nil, err
	}
	for _, g := range groups {
		out.NodeGroups = append(out.NodeGroups, model.NodeGroupBackup{
			ID: g.ID, Name: g.Name, SourceAll: g.SourceAll, InboundIDs: g.InboundIDs, SourceIDs: g.SourceIDs,
			Options: g.Options, Inx: g.Inx, CreatedTime: g.CreatedTime,
		})
	}
	var subs []model.Subscription
	if err := r.db.Order("id ASC").Find(&subs).Error; err != nil {
		return nil, err
	}
	var readings []model.SubscriptionCounter
	if err := r.db.Order("subscription_id, node_id, direction").Find(&readings).Error; err != nil {
		return nil, err
	}
	bySubscription := make(map[int64][]model.SubscriptionCounterBackup)
	for _, c := range readings {
		bySubscription[c.SubscriptionID] = append(bySubscription[c.SubscriptionID], model.SubscriptionCounterBackup{
			NodeID: c.NodeID, Direction: c.Direction, Epoch: c.Epoch, Bytes: c.Bytes, UpdatedTime: c.UpdatedTime,
		})
	}
	for _, sub := range subs {
		counters := bySubscription[sub.ID]
		if counters == nil {
			counters = []model.SubscriptionCounterBackup{}
		}
		out.Subscriptions = append(out.Subscriptions, model.SubscriptionBackup{
			ID: sub.ID, Name: sub.Name, Kind: sub.Kind, Token: sub.Token, UUID: sub.UUID, Password: sub.Password,
			SourceAll: sub.SourceAll, InboundIDs: sub.InboundIDs, SourceIDs: sub.SourceIDs, GroupIDs: sub.GroupIDs, Options: sub.Options, ExpireTime: sub.ExpireTime,
			Enabled: sub.Enabled, Remark: sub.Remark, Inx: sub.Inx, CreatedTime: sub.CreatedTime,
			UploadBytes: sub.UploadBytes, DownloadBytes: sub.DownloadBytes, TrafficLimit: sub.TrafficLimit,
			ResetDay: sub.ResetDay, TrafficResetTime: sub.TrafficResetTime, TrafficSince: sub.TrafficSince, UserID: sub.UserID, MemberSince: sub.MemberSince,
			Counters: counters,
		})
	}
	return out, nil
}

// importInbounds upserts kernels, inbounds and relay links by id. Kernels
// come back as pending with no applied config, so the panel pushes them to
// the nodes again (and installs the kernel where it is missing).
func importInbounds(tx *gorm.DB, backup *model.BackupData, now int64, result *model.ImportResult) (int, error) {
	b := backup.Inbounds
	var members []model.User
	if err := tx.Select("id", "user", "created_time", "status", "role_id").Where("role_id IN ?", []int{0, auth.RoleMember}).Find(&members).Error; err != nil {
		return 0, err
	}
	identities := make(map[int64]model.BackupMember, len(b.Members))
	for _, member := range b.Members {
		if _, ok := identities[member.ID]; ok {
			return 0, fmt.Errorf("备份中账号 #%d 的身份重复", member.ID)
		}
		identities[member.ID] = member
	}
	for _, user := range backup.Users {
		if user.RoleID == auth.RoleMember || user.RoleID == 0 {
			if m, ok := identities[user.ID]; ok && (m.User != user.User || m.CreatedTime != user.CreatedTime || m.RoleID != nil && *m.RoleID != user.RoleID || m.RoleID == nil && user.RoleID != auth.RoleMember) {
				return 0, fmt.Errorf("备份中账号 #%d 的身份不一致", user.ID)
			}
			identities[user.ID] = model.BackupMember{ID: user.ID, RoleID: &user.RoleID, User: user.User, CreatedTime: user.CreatedTime}
		}
	}
	matched := make(map[int64]bool)
	for _, m := range members {
		source, ok := identities[m.ID]
		if !ok || source.User != m.User || source.CreatedTime != m.CreatedTime {
			continue
		}
		role := auth.RoleMember
		if source.RoleID != nil {
			role = *source.RoleID
		}
		if role == m.RoleID {
			matched[m.ID] = m.Status == 1
		}
	}
	restoreIDs := map[int64]bool{}
	for i := range b.RoutePolicies {
		p := b.RoutePolicies[i]
		if restoreIDs[p.ID] {
			return 0, fmt.Errorf("备份中策略 #%d 重复", p.ID)
		}
		restoreIDs[p.ID] = true
		p.UpdatedTime = now
		for _, id := range p.MemberIDs {
			if _, ok := matched[id]; !ok {
				return 0, fmt.Errorf("路由策略的成员 #%d 与本地账号不匹配，请一并恢复账号", id)
			}
		}
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&p).Error; err != nil {
			return 0, err
		}
	}
	for _, k := range b.Kernels {
		var occupied int64
		if err := tx.Model(&model.NodeKernel{}).Where("node_id = ? AND kernel_type = ? AND id <> ?", k.NodeID, k.KernelType, k.ID).Count(&occupied).Error; err != nil {
			return 0, err
		}
		if occupied != 0 {
			return 0, fmt.Errorf("服务器 #%d 的 %s 内核与备份编号冲突", k.NodeID, k.KernelType)
		}
		version := k.Version
		if version == "" {
			version = "latest"
		}
		item := model.NodeKernel{
			ID: k.ID, NodeID: k.NodeID, KernelType: k.KernelType, Version: version,
			Status: "pending", Enabled: k.Enabled, CreatedTime: k.CreatedTime, UpdatedTime: now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"node_id", "kernel_type", "version", "installed_version", "status", "last_error",
				"config_hash", "applied_hash", "check_pending", "enabled", "updated_time",
			}),
		}).Create(&item).Error; err != nil {
			return 0, err
		}
		if k.Enabled == 0 {
			if err := tx.Model(&item).Update("enabled", 0).Error; err != nil {
				return 0, err
			}
		}
	}

	// Sources first: imported nodes point at them. A refresh fills in the
	// status fields.
	for _, src := range b.Sources {
		kind := src.Kind
		if kind != model.RemoteSourceFile {
			kind = model.RemoteSourceURL // backups from before file sources
		}
		item := model.RemoteSource{
			ID: src.ID, Name: src.Name, URL: src.URL, IntervalHours: src.IntervalHours,
			RelayOnly: src.RelayOnly, Kind: kind, Role: src.Role, UserAgent: src.UserAgent, Enabled: src.Enabled, CreatedTime: src.CreatedTime, UpdatedTime: now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"name", "url", "interval_hours", "relay_only", "kind", "role", "user_agent", "enabled", "updated_time"}),
		}).Create(&item).Error; err != nil {
			return 0, err
		}
	}

	// Templates keep their ids: subscription options refer to them.
	for _, t := range b.Templates {
		item := model.SubscriptionTemplate{
			ID: t.ID, Name: t.Name, Kind: t.Kind, Content: t.Content, SourceURL: t.SourceURL, BuilderConfig: t.BuilderConfig,
			CreatedTime: t.CreatedTime, UpdatedTime: now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"name", "kind", "content", "source_url", "builder_config", "updated_time"}),
		}).Create(&item).Error; err != nil {
			return 0, err
		}
	}

	for _, i := range b.Inbounds {
		listen := i.Listen
		if listen == "" {
			listen = "::"
		}
		// Backups made before the per-inbound policy have none; an unknown
		// value would fail rendering the whole kernel, so it becomes auto.
		strategy := i.OutboundIPStrategy
		switch strategy {
		case "auto", "ipv4_only", "ipv6_only", "prefer_ipv4", "prefer_ipv6":
		default:
			strategy = "auto"
		}
		item := model.NodeInbound{
			ID: i.ID, KernelID: i.KernelID, NodeID: i.NodeID, Name: i.Name, Protocol: i.Protocol,
			Listen: listen, Port: i.Port, Transport: i.Transport, Security: i.Security,
			Settings: i.Settings, Extra: i.Extra, ShareHost: i.ShareHost, ShareAddressMode: i.ShareAddressMode, Remark: i.Remark,
			RelayOnly: i.RelayOnly, AcceptProxyProtocol: i.AcceptProxyProtocol,
			RelayWhitelist: i.RelayWhitelist, WhitelistExtra: i.WhitelistExtra, Enabled: i.Enabled,
			UploadBytes: i.UploadBytes, DownloadBytes: i.DownloadBytes, Inx: i.Inx,
			CreatedTime: i.CreatedTime, UpdatedTime: now, SourceID: i.SourceID, ImportedName: i.ImportedName, OutboundID: i.OutboundID,
			SplitRules: i.SplitRules, OutboundIPStrategy: strategy, Tags: i.Tags,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"kernel_id", "node_id", "name", "protocol", "listen", "port", "transport", "security",
				"settings", "extra", "share_host", "share_address_mode", "remark", "relay_only", "accept_proxy_protocol",
				"relay_whitelist", "whitelist_extra", "enabled", "upload_bytes", "download_bytes",
				"inx", "updated_time", "source_id", "imported_name", "outbound_id", "split_rules", "outbound_ip_strategy", "tags",
			}),
		}).Create(&item).Error; err != nil {
			return 0, err
		}
		if i.Enabled == 0 {
			if err := tx.Model(&item).Update("enabled", 0).Error; err != nil {
				return 0, err
			}
		}
	}

	for _, rel := range b.Relays {
		if err := tx.Where("forward_id = ? AND id <> ?", rel.ForwardID, rel.ID).
			Delete(&model.NodeInboundRelay{}).Error; err != nil {
			return 0, err
		}
		item := model.NodeInboundRelay{
			ID: rel.ID, InboundID: rel.InboundID, ForwardID: rel.ForwardID, Name: rel.Name,
			ShareHost: rel.ShareHost, Managed: rel.Managed, CreatedTime: rel.CreatedTime,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"inbound_id", "forward_id", "name", "share_host", "managed"}),
		}).Create(&item).Error; err != nil {
			return 0, err
		}
	}

	// Counter baselines keep the next traffic sample from being counted
	// twice when the restored panel talks to the same nodes.
	for _, c := range b.Counters {
		item := model.NodeInboundCounter{
			InboundID: c.InboundID, Protocol: c.Protocol, Direction: c.Direction,
			Epoch: c.Epoch, Bytes: c.Bytes, UpdatedTime: now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "inbound_id"}, {Name: "protocol"}, {Name: "direction"}},
			DoUpdates: clause.AssignmentColumns([]string{"epoch", "bytes", "updated_time"}),
		}).Create(&item).Error; err != nil {
			return 0, err
		}
	}
	// Node groups keep their ids, like inbounds and templates: subscriptions
	// refer to them.
	for _, g := range b.NodeGroups {
		item := model.NodeGroup{
			ID: g.ID, Name: g.Name, SourceAll: g.SourceAll, InboundIDs: g.InboundIDs, SourceIDs: g.SourceIDs,
			Options: g.Options, Inx: g.Inx, CreatedTime: g.CreatedTime, UpdatedTime: now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"name", "source_all", "inbound_ids", "source_ids", "options", "inx", "updated_time"}),
		}).Create(&item).Error; err != nil {
			return 0, err
		}
	}
	// Subscriptions keep their links and credentials, matched by token.
	// AppliedActive starts at 0 so the expiry loop pushes the active share
	// subscriptions to the kernels.
	subs := append([]model.SubscriptionBackup(nil), b.Subscriptions...)
	for _, u := range b.Users {
		subs = append(subs, model.SubscriptionBackup{
			Name: u.Name, Kind: model.SubscriptionShare, Token: u.Token, UUID: u.UUID, Password: u.Password,
			InboundIDs: u.InboundIDs, ExpireTime: u.ExpireTime, Enabled: u.Enabled, Remark: u.Remark,
			CreatedTime: u.CreatedTime,
		})
	}
	// A collision with a local link must not consume a later backup ID.
	var lastID int64
	if err := tx.Model(&model.Subscription{}).Select("COALESCE(MAX(id), 0)").Scan(&lastID).Error; err != nil {
		return 0, err
	}
	seenIDs := map[int64]bool{}
	seenTokens := map[string]bool{}
	for _, sb := range subs {
		if sb.ID > 0 && seenIDs[sb.ID] || sb.Token != "" && seenTokens[sb.Token] {
			return 0, fmt.Errorf("备份中订阅「%s」的编号或链接重复", sb.Name)
		}
		seenIDs[sb.ID] = true
		seenTokens[sb.Token] = true
		lastID = max(lastID, sb.ID)
	}
	// unread is for a link without readings: the first report of each server
	// only sets them. reported are the servers the backup has readings of.
	var unread []model.SubscriptionCounterBackup
	reported := map[int64]bool{}
	var nodeIDs []int64
	if err := tx.Model(&model.Node{}).Pluck("id", &nodeIDs).Error; err != nil {
		return 0, err
	}
	for _, n := range backup.Nodes {
		nodeIDs = append(nodeIDs, n.ID)
	}
	for _, k := range b.Kernels {
		nodeIDs = append(nodeIDs, k.NodeID)
	}
	slices.Sort(nodeIDs)
	for _, id := range slices.Compact(nodeIDs) {
		if id <= 0 {
			continue
		}
		unread = append(unread,
			model.SubscriptionCounterBackup{NodeID: id, Direction: "up"},
			model.SubscriptionCounterBackup{NodeID: id, Direction: "down"})
	}
	for _, sb := range subs {
		for _, c := range sb.Counters {
			reported[c.NodeID] = true
		}
	}
	for _, sb := range subs {
		if sb.Token == "" {
			continue
		}
		if sb.UserID != 0 && !matched[sb.UserID] {
			return 0, fmt.Errorf("订阅「%s」的成员账号不匹配或已停用，请一并恢复账号", sb.Name)
		}
		var existing model.Subscription
		res := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("token = ?", sb.Token).Limit(1).Find(&existing)
		if res.Error != nil {
			return 0, res.Error
		}
		item := model.Subscription{
			Name: sb.Name, Kind: sb.Kind, Token: sb.Token, UUID: sb.UUID, Password: sb.Password,
			SourceAll: sb.SourceAll, InboundIDs: sb.InboundIDs, SourceIDs: sb.SourceIDs, GroupIDs: sb.GroupIDs, Options: sb.Options, ExpireTime: sb.ExpireTime,
			Enabled: sb.Enabled, Remark: sb.Remark, Inx: sb.Inx, CreatedTime: sb.CreatedTime, UpdatedTime: now,
			UploadBytes: sb.UploadBytes, DownloadBytes: sb.DownloadBytes, TrafficLimit: sb.TrafficLimit,
			ResetDay: sb.ResetDay, TrafficResetTime: sb.TrafficResetTime, TrafficSince: sb.TrafficSince, UserID: sb.UserID,
		}
		// Every subscription has its own credentials (older backups may
		// carry owner-credential ones).
		item.Kind = model.SubscriptionShare
		if item.UUID == "" || item.Password == "" {
			item.UUID, item.Password = subscriptionCredentials()
		}
		if item.UserID != 0 {
			item.MemberSince = sb.MemberSince
			if item.MemberSince <= 0 {
				item.MemberSince = now
			}
		}
		if res.RowsAffected == 0 && sb.ID > 0 {
			var byID model.Subscription
			if err := tx.Select("id", "created_time").Where("id = ?", sb.ID).Find(&byID).Error; err != nil {
				return 0, err
			}
			if byID.ID == 0 {
				item.ID = sb.ID
			}
			if byID.ID != 0 && byID.CreatedTime == item.CreatedTime && item.CreatedTime != 0 {
				return 0, fmt.Errorf("订阅「%s」的链接已换发，不能用旧链接覆盖本地记录", item.Name)
			}
		}
		var reports int64
		if res.RowsAffected > 0 {
			if existing.UserID != item.UserID {
				return 0, fmt.Errorf("订阅「%s」的链接已有不同归属，请先解除分配并换发链接", item.Name)
			}
			item.ID = existing.ID
			item.MemberSince = max(item.MemberSince, existing.MemberSince)
			// A backup from before node groups has none: the link keeps those it
			// has here, instead of getting another one each time.
			if item.GroupIDs == "" {
				item.GroupIDs = existing.GroupIDs
			}
			// Has this panel gone on counting since the backup was made? Then
			// what it has is newer: usage, readings and history stay as they are.
			err := tx.Model(&model.SubscriptionCounter{}).Where("subscription_id = ? AND updated_time >= ?", item.ID, backup.ExportedAt).Count(&reports).Error
			if err != nil {
				return 0, err
			}
			if reports > 0 {
				item.UploadBytes, item.DownloadBytes = existing.UploadBytes, existing.DownloadBytes
				item.TrafficResetTime, item.TrafficSince = existing.TrafficResetTime, existing.TrafficSince
			}
			if err := tx.Save(&item).Error; err != nil {
				return 0, err
			}
		}
		if res.RowsAffected == 0 {
			if item.ID == 0 {
				lastID++
				item.ID = lastID
			}
			if err := tx.Create(&item).Error; err != nil {
				return 0, err
			}
		}
		result.SubscriptionsImported++
		number, readings := item.ID, sb.Counters
		switch {
		case reports > 0:
			continue
		case sb.ID > 0 && sb.ID != item.ID:
			// The number was taken. The servers still count this link under
			// the old one, for which nobody here must pay, and start at zero
			// with the new one.
			number, readings = sb.ID, unread
		case sb.Counters == nil:
			readings = unread
			if len(unread) > 0 {
				result.SubscriptionsRebased++
			}
		default:
			// All that a server without a reading of this link reports is new.
			for _, c := range unread {
				if reported[c.NodeID] && !slices.ContainsFunc(sb.Counters, func(r model.SubscriptionCounterBackup) bool {
					return r.NodeID == c.NodeID && r.Direction == c.Direction
				}) {
					c.UpdatedTime = 1 // A reading of zero, older than any statistics.
					readings = append(readings, c)
				}
			}
		}
		if err := tx.Where("subscription_id = ?", number).Delete(&model.SubscriptionCounter{}).Error; err != nil {
			return 0, err
		}
		rows := make([]model.SubscriptionCounter, 0, len(readings))
		for _, c := range readings {
			if c.NodeID <= 0 || (c.Direction != "up" && c.Direction != "down") || c.Bytes < 0 || len(c.Epoch) > 32 || c.UpdatedTime < 0 {
				return 0, fmt.Errorf("订阅「%s」的流量读数无效", item.Name)
			}
			rows = append(rows, model.SubscriptionCounter{
				SubscriptionID: number, NodeID: c.NodeID, Direction: c.Direction,
				Epoch: c.Epoch, Bytes: c.Bytes, UpdatedTime: c.UpdatedTime,
			})
		}
		if len(rows) == 0 {
			continue
		}
		if err := tx.CreateInBatches(rows, 100).Error; err != nil {
			return 0, err
		}
	}
	return len(b.Inbounds), nil
}

// checkRestoredPorts refuses a merge that puts a node of the backup on the port
// of one that is here: the kernel cannot start with both, which takes down
// every node of the server.
func checkRestoredPorts(tx *gorm.DB, inbounds []model.InboundBackup) error {
	type address struct {
		node int64
		port int
	}
	restored := make(map[int64]bool, len(inbounds))
	ports := make(map[address]string)
	for _, i := range inbounds {
		restored[i.ID] = true
		if i.Enabled == 1 && i.KernelID != 0 {
			ports[address{i.NodeID, i.Port}] = i.Name
		}
	}
	var current []model.NodeInbound
	if err := tx.Where("enabled = 1 AND kernel_id <> 0").Order("id ASC").Find(&current).Error; err != nil {
		return err
	}
	for _, in := range current {
		if name, taken := ports[address{in.NodeID, in.Port}]; taken && !restored[in.ID] {
			return fmt.Errorf("备份中的节点「%s」和现有节点「%s」使用同一台服务器的端口 %d，请先停用或删除「%s」再恢复", name, in.Name, in.Port, in.Name)
		}
	}
	return nil
}

func validateRestoredRoutes(tx *gorm.DB, restoring bool) error {
	r := &Repository{db: tx}
	var users []model.User
	if err := tx.Select("id", "user", "role_id", "status").Find(&users).Error; err != nil {
		return err
	}
	accounts := make(map[int64]model.User)
	names := map[string]bool{}
	hasAdmin := false
	for _, u := range users {
		if names[u.User] {
			return fmt.Errorf("恢复后用户名「%s」重复", u.User)
		}
		names[u.User] = true
		if u.RoleID != 0 && u.RoleID != auth.RoleMember {
			continue
		}
		accounts[u.ID] = u
		if u.RoleID == 0 && u.Status == 1 {
			hasAdmin = true
		}
	}
	if !hasAdmin {
		return fmt.Errorf("恢复后至少要有一名启用的管理员")
	}
	rows, err := r.ListNodeInbounds()
	if err != nil {
		return err
	}
	nodes := make(map[int64]model.NodeInbound, len(rows))
	eligible := map[int64]bool{}
	for _, row := range rows {
		nodes[row.ID] = row
		in := kernel.Inbound{Protocol: row.Protocol}
		eligible[row.ID] = row.KernelID != 0 && in.SupportsUsers()
	}
	subs, err := r.ListSubscriptions()
	if err != nil {
		return err
	}
	groups, err := r.ListNodeGroups()
	if err != nil {
		return err
	}
	byGroup := map[int64]model.NodeGroup{}
	for _, group := range groups {
		byGroup[group.ID] = group
	}
	memberEntries := map[int64][]int64{}
	now := unixMilliNow()
	for _, sub := range subs {
		if sub.UserID != 0 && accounts[sub.UserID].Status != 1 {
			return fmt.Errorf("订阅「%s」的账号 #%d 无效或已停用", sub.Name, sub.UserID)
		}
		for _, id := range ParseGroupIDs(sub.GroupIDs) {
			group, ok := byGroup[id]
			if !ok {
				return fmt.Errorf("订阅「%s」引用的节点组 #%d 不存在", sub.Name, id)
			}
			if sub.UserID == 0 || sub.Enabled != 1 || sub.ExpireTime > 0 && sub.ExpireTime <= now || sub.TrafficLimit > 0 && sub.UploadBytes+sub.DownloadBytes >= sub.TrafficLimit {
				continue
			}
			ids := ParseGroupIDs(group.InboundIDs)
			for _, row := range rows {
				if eligible[row.ID] && row.Enabled == 1 && (group.SourceAll == 1 || slices.Contains(ids, row.ID)) {
					memberEntries[sub.UserID] = append(memberEntries[sub.UserID], row.ID)
				}
			}
		}
	}
	pending := map[int64]bool{}
	links := map[int64][]int64{}
	reaches := func(from, to int64) bool {
		return kernel.ChainReaches(from, to, func(id int64) []int64 { return links[id] })
	}
	validate := func(name string, entryID, exitID int64, raw string, members []int64, policyID int64) error {
		if exitID != 0 && (nodes[exitID].ID == 0 || entryID == exitID) {
			return fmt.Errorf("%s 的默认出口 #%d 不存在或指向自身", name, exitID)
		}
		if exitID != 0 && entryID != 0 {
			links[entryID] = append(links[entryID], exitID)
		}
		if exitID != 0 && policyID != 0 && nodes[exitID].Enabled != 1 {
			return fmt.Errorf("%s 的默认出口已停用", name)
		}
		if strings.TrimSpace(raw) == "" {
			return nil
		}
		var rules []kernel.SplitRule
		if err := json.Unmarshal([]byte(raw), &rules); err != nil {
			return fmt.Errorf("%s 分流规则格式错误，%w", name, err)
		}
		rules, err := kernel.NormalizeSplitRules(rules, rules...)
		if err != nil {
			return fmt.Errorf("%s，%w", name, err)
		}
		for i, rule := range rules {
			if entryID != 0 && (rule.MemberScope == kernel.ScopeSelected || rule.InboundScope == kernel.ScopeSelected) {
				return fmt.Errorf("%s 第 %d 条只能在策略中限定成员或入口", name, i+1)
			}
			for _, uid := range rule.MemberIDs {
				if !slices.Contains(members, uid) {
					return fmt.Errorf("%s 第 %d 条指定的账号 #%d 不在此策略中", name, i+1, uid)
				}
			}
			ids := slices.Clone(rule.InboundIDs)
			for _, id := range ids {
				if !eligible[id] {
					return fmt.Errorf("%s 第 %d 条指定的入口 #%d 缺失或不支持独立身份", name, i+1, id)
				}
			}
			if rule.Disabled {
				continue
			}
			if rule.OutboundID != 0 && nodes[rule.OutboundID].ID == 0 {
				return fmt.Errorf("%s 第 %d 条的出口 #%d 不存在", name, i+1, rule.OutboundID)
			}
			if rule.OutboundID != 0 && policyID != 0 && nodes[rule.OutboundID].Enabled != 1 {
				return fmt.Errorf("%s 第 %d 条的出口已停用", name, i+1)
			}
			if entryID != 0 {
				ids = append(ids, entryID)
				if rule.OutboundID != 0 {
					links[entryID] = append(links[entryID], rule.OutboundID)
				}
			}
			if rule.InboundScope == kernel.ScopeAll {
				for _, uid := range members {
					for _, id := range memberEntries[uid] {
						if rule.Applies(uid, id) {
							ids = append(ids, id)
						}
					}
				}
			}
			for _, id := range ids {
				row := nodes[id]
				if rule.OutboundID == id {
					return fmt.Errorf("%s 第 %d 条入口和出口同为「%s」", name, i+1, row.Name)
				}
				if policyID != 0 && rule.OutboundID != 0 && reaches(rule.OutboundID, id) {
					return fmt.Errorf("%s 第 %d 条与入口「%s」形成循环", name, i+1, row.Name)
				}
				if len(rule.Geosite)+len(rule.GeoIP) > 0 {
					pending[row.KernelID] = true
				}
			}
		}
		if restoring && len(rules) > 0 {
			canonical, _ := json.Marshal(rules)
			if string(canonical) != raw {
				target := tx.Model(&model.NodeInbound{ID: entryID})
				if policyID != 0 {
					target = tx.Model(&model.RoutePolicy{ID: policyID})
				}
				return target.Update("split_rules", string(canonical)).Error
			}
		}
		return nil
	}
	for _, row := range rows {
		if err := validate("节点「"+row.Name+"」", row.ID, row.OutboundID, row.SplitRules, nil, 0); err != nil {
			return err
		}
	}
	for id, targets := range links {
		for _, target := range targets {
			if reaches(target, id) {
				return fmt.Errorf("节点「%s」的出站链路形成循环", nodes[id].Name)
			}
		}
	}
	policies, err := r.ListRoutePolicies()
	if err != nil {
		return err
	}
	assigned := map[int64]string{}
	for _, p := range policies {
		for _, uid := range p.MemberIDs {
			if _, ok := accounts[uid]; !ok {
				return fmt.Errorf("策略「%s」的成员 #%d 不存在", p.Name, uid)
			}
			if old, ok := assigned[uid]; ok {
				return fmt.Errorf("成员 #%d 重复分配到「%s」和「%s」", uid, old, p.Name)
			}
			assigned[uid] = p.Name
			if p.OutboundID != 0 && slices.ContainsFunc(memberEntries[uid], func(id int64) bool { return reaches(p.OutboundID, id) }) {
				return fmt.Errorf("策略「%s」的默认出口与成员 #%d 的入口形成循环", p.Name, uid)
			}
		}
		if err := validate("策略「"+p.Name+"」", 0, p.OutboundID, p.SplitRules, p.MemberIDs, p.ID); err != nil {
			return err
		}
	}
	if restoring && len(pending) > 0 {
		var ids []int64
		for id := range pending {
			ids = append(ids, id)
		}
		return tx.Model(&model.NodeKernel{}).Where("id IN ?", ids).Updates(map[string]interface{}{"check_pending": 1, "status": "pending", "last_error": "恢复的自定义分类待验证", "applied_hash": ""}).Error
	}
	return nil
}
