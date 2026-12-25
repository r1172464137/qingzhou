package repo

import (
	"time"

	"errors"
	"go-backend/internal/store/model"

	"gorm.io/gorm"
)

func (r *Repository) ListRoutePolicies() ([]model.RoutePolicy, error) {
	var policies []model.RoutePolicy
	err := r.db.Order("id").Find(&policies).Error
	return policies, err
}

func (r *Repository) SaveRoutePolicy(policy *model.RoutePolicy) error {
	loaded := policy.UpdatedTime
	policy.UpdatedTime = max(time.Now().UnixMilli(), loaded+1)
	if policy.ID == 0 {
		return r.db.Create(policy).Error
	}
	result := r.db.Where("updated_time = ?", loaded).Select("name", "outbound_id", "split_rules", "member_ids", "updated_time").Updates(policy)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrPolicyChanged
	}
	return nil
}

// SaveRoutePolicies stores all of the policies or none.
func (r *Repository) SaveRoutePolicies(policies ...*model.RoutePolicy) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		for _, p := range policies {
			if err := (&Repository{db: tx, dbPath: r.dbPath}).SaveRoutePolicy(p); err != nil {
				return err
			}
		}
		return nil
	})
}

// RestoreRoutePolicies goes back from policies just saved to those before
// them, all or none, times included: an open draft can then be saved again.
// A policy that was new, whose before is empty, goes.
func (r *Repository) RestoreRoutePolicies(saved, before []model.RoutePolicy) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		for i := range saved {
			q := tx.Where("id = ? AND updated_time = ?", saved[i].ID, saved[i].UpdatedTime)
			if before[i].ID == 0 {
				q = q.Delete(&model.RoutePolicy{})
			} else {
				q = q.Select("name", "outbound_id", "split_rules", "member_ids", "updated_time").Updates(&before[i])
			}
			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected == 0 {
				return ErrPolicyChanged
			}
		}
		return nil
	})
}

var ErrPolicyChanged = errors.New("策略或引用资源已变更，草稿已保留，请刷新后核对")

func (r *Repository) DeleteRoutePolicy(id int64) error {
	return r.db.Delete(&model.RoutePolicy{}, id).Error
}
