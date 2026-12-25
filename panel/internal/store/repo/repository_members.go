package repo

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/store/model"

	"gorm.io/gorm/clause"
)

var (
	ErrMemberChanged = errors.New("另一位管理员已修改该账号，请重新编辑")
	ErrUsernameTaken = errors.New("用户名已存在")
)

type MemberState struct {
	Enabled         bool    `json:"enabled"`
	SubscriptionIDs []int64 `json:"subscriptionIds"`
}

type Member struct {
	ID              int64   `json:"id"`
	Username        string  `json:"username"`
	RoleID          int     `json:"roleId"`
	Enabled         bool    `json:"enabled"`
	SubscriptionIDs []int64 `json:"subscriptionIds" gorm:"-"`
}

func (r *Repository) HasEnabledMembers() (bool, error) {
	var count int64
	err := r.db.Model(&model.User{}).Where("role_id = ? AND status = 1", auth.RoleMember).Count(&count).Error
	return count > 0, err
}

func (r *Repository) ListMembers() ([]Member, error) {
	var items []Member
	if err := r.db.Model(&model.User{}).Select(`id, "user" AS username, role_id, status = 1 AS enabled`).
		Where("role_id IN ?", []int{0, auth.RoleMember}).Order("id").Find(&items).Error; err != nil {
		return nil, err
	}
	var subs []model.Subscription
	if err := r.db.Select("id", "user_id").Where("user_id <> 0").Order("id").Find(&subs).Error; err != nil {
		return nil, err
	}
	owners := make(map[int64][]int64, len(items))
	for _, item := range items {
		owners[item.ID] = []int64{}
	}
	for _, s := range subs {
		owners[s.UserID] = append(owners[s.UserID], s.ID)
	}
	for i := range items {
		items[i].SubscriptionIDs = owners[items[i].ID]
	}
	return items, nil
}

func (r *Repository) SaveMember(member *Member, passwordHash string, original *MemberState) ([]model.Subscription, error) {
	var changed []model.Subscription
	err := r.Transaction(func(tx *Repository) error {
		if err := tx.lockAccountWrites(); err != nil {
			return err
		}
		switch member.ID {
		case 0:
			if member.RoleID == 0 && len(member.SubscriptionIDs) > 0 {
				return errors.New("请先创建管理员，再分配订阅")
			}
			id, err := tx.createMember(member, passwordHash)
			if err != nil {
				return err
			}
			member.ID = id
			if member.RoleID == 0 {
				if err := tx.checkAdminLogin(false); err != nil {
					return err
				}
			}
		default:
			if err := tx.updateMember(member, passwordHash, original); err != nil {
				return err
			}
		}
		if !member.Enabled {
			member.SubscriptionIDs = nil
		}
		var err error
		changed, err = tx.setMemberSubscriptions(member.ID, member.SubscriptionIDs)
		return err
	})
	return changed, err
}

// Existing databases do not all have a unique index on usernames.
// SQLite is serialized by its single writer connection.
func (r *Repository) lockAccountWrites() error {
	if r.db.Dialector.Name() == "postgres" {
		return r.db.Exec(`LOCK TABLE "user" IN SHARE ROW EXCLUSIVE MODE`).Error
	}
	return nil
}

func (r *Repository) checkUsername(name string, except int64) error {
	taken, err := r.UsernameExistsExceptID(name, except)
	if err != nil {
		return err
	}
	if taken {
		return ErrUsernameTaken
	}
	return nil
}

func (r *Repository) createMember(member *Member, passwordHash string) (int64, error) {
	if err := r.checkUsername(member.Username, 0); err != nil {
		return 0, err
	}
	return r.CreateUser(member.Username, passwordHash, member.RoleID, 0, 0, 0, 0, 1, 0, time.Now().UnixMilli())
}

// lockMember reads an account the panel manages and keeps it as it is until the
// transaction ends.
func (r *Repository) lockMember(id int64) (model.User, error) {
	var user model.User
	result := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "user", "role_id", "status").
		Where("id = ? AND role_id IN ?", id, []int{0, auth.RoleMember}).Find(&user)
	if result.Error == nil && result.RowsAffected == 0 {
		return user, errors.New("账号不存在")
	}
	return user, result.Error
}

// checkOtherAdmin refuses to let go of the last enabled administrator.
func (r *Repository) checkOtherAdmin(user model.User) error {
	if user.RoleID != 0 || user.Status != 1 {
		return nil
	}
	var others int64
	if err := r.db.Model(&model.User{}).Where("role_id = 0 AND status = 1 AND id <> ?", user.ID).Count(&others).Error; err != nil {
		return err
	}
	if others == 0 {
		return errors.New("至少保留一名启用的管理员")
	}
	return nil
}

func (r *Repository) updateMember(member *Member, passwordHash string, original *MemberState) error {
	user, err := r.lockMember(member.ID)
	if err != nil {
		return err
	}
	member.RoleID = user.RoleID
	if !member.Enabled {
		if err := r.checkOtherAdmin(user); err != nil {
			return err
		}
	}
	if original != nil {
		var assigned []int64
		if err := r.db.Model(&model.Subscription{}).Where("user_id = ?", member.ID).Order("id").Pluck("id", &assigned).Error; err != nil {
			return err
		}
		if original.Enabled != (user.Status == 1) || !slices.Equal(assigned, original.SubscriptionIDs) {
			return ErrMemberChanged
		}
	}
	rename := member.Username != "" && member.Username != user.User
	if rename {
		if err := r.renameUser(user.ID, member.Username); err != nil {
			return err
		}
	}
	if !rename && passwordHash == "" && member.Enabled == (user.Status == 1) {
		return nil
	}
	now := time.Now().UnixMilli()
	fields := map[string]interface{}{"status": 0, "password_changed_at": now, "updated_time": now}
	if member.Enabled {
		fields["status"] = 1
	}
	if passwordHash != "" {
		fields["pwd"] = passwordHash
	}
	reenablingAdmin := user.RoleID == 0 && member.Enabled && user.Status != 1
	if err := r.db.Model(&user).Updates(fields).Error; err != nil {
		return err
	}
	if reenablingAdmin {
		return r.checkAdminLogin(false)
	}
	return nil
}

// DeleteMember removes an account nothing is assigned to, with its ways to sign in
// and the permissions and counters older versions kept for it.
func (r *Repository) DeleteMember(id int64) error {
	if id == 1 {
		// Panels up to 0.3.0 create the default administrator, whose password
		// everybody knows, when they start and this account is missing.
		return errors.New("初始管理员账号不能删除，可以改名、重置密码或停用")
	}
	return r.Transaction(func(tx *Repository) error {
		if err := tx.lockAccountWrites(); err != nil {
			return err
		}
		user, err := tx.lockMember(id)
		if err != nil {
			return err
		}
		if err := tx.checkOtherAdmin(user); err != nil {
			return err
		}
		if err := tx.checkMemberUnused(id); err != nil {
			return err
		}
		grants := tx.db.Model(&model.UserTunnel{}).Select("id").Where("user_id = ?", id)
		if err := tx.db.Where("user_tunnel_id IN (?)", grants).Delete(&model.GroupPermissionGrant{}).Error; err != nil {
			return err
		}
		for _, owned := range []interface{}{
			&model.Passkey{}, &model.UserGithub{}, &model.EndedSession{}, &model.UserTunnel{}, &model.UserGroupUser{},
			&model.UserQuota{}, &model.MonitorPermission{}, &model.StatisticsFlow{},
		} {
			if err := tx.db.Where("user_id = ?", id).Delete(owned).Error; err != nil {
				return err
			}
		}
		return tx.db.Delete(&user).Error
	})
}

// checkMemberUnused names what would be lost with the account.
func (r *Repository) checkMemberUnused(id int64) error {
	var subs, forwards int64
	if err := r.db.Model(&model.Subscription{}).Where("user_id = ?", id).Count(&subs).Error; err != nil {
		return err
	}
	if subs > 0 {
		return fmt.Errorf("该账号还有 %d 条订阅，请先解除分配或删除订阅", subs)
	}
	policies, err := r.ListRoutePolicies()
	if err != nil {
		return err
	}
	for _, p := range policies {
		if slices.Contains(p.MemberIDs, id) {
			return fmt.Errorf("该账号还在策略「%s」中，请先在策略管理里移出", p.Name)
		}
	}
	if err := r.db.Model(&model.Forward{}).Where("user_id = ?", id).Count(&forwards).Error; err != nil {
		return err
	}
	if forwards > 0 {
		return fmt.Errorf("该账号还有 %d 条转发规则（包括中转线路），请先在「节点管理 → 中转」删除，或改为停用账号", forwards)
	}
	return nil
}

func (r *Repository) setMemberSubscriptions(userID int64, ids []int64) ([]model.Subscription, error) {
	var subs []model.Subscription
	if err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "user_id", "group_ids", "updated_time").
		Where("user_id = ? OR id IN ?", userID, ids).Order("id").Find(&subs).Error; err != nil {
		return nil, err
	}
	wanted := make(map[int64]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	var changed []model.Subscription
	found := 0
	for _, sub := range subs {
		owner := int64(0)
		if wanted[sub.ID] {
			if sub.UserID != 0 && sub.UserID != userID {
				return nil, errors.New("订阅已分配给其他账号")
			}
			found++
			owner = userID
		}
		if sub.UserID == owner {
			continue
		}
		rotateSubscriptionOwner(&sub, owner, time.Now().UnixMilli())
		if err := r.db.Select("user_id", "member_since", "token", "uuid", "password", "updated_time").Updates(&sub).Error; err != nil {
			return nil, err
		}
		changed = append(changed, sub)
	}
	if found != len(ids) {
		return nil, errors.New("订阅不存在或重复")
	}
	return changed, nil
}

func rotateSubscriptionOwner(s *model.Subscription, owner, now int64) {
	s.UserID = owner
	s.MemberSince = 0
	if owner != 0 {
		s.MemberSince = now
	}
	s.Token = randomToken()
	s.UUID, s.Password = subscriptionCredentials()
	s.UpdatedTime = max(now, s.UpdatedTime+1)
}
