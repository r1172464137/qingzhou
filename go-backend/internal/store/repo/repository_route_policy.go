package repo

import (
	"time"

	"errors"
	"go-backend/internal/store/model"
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

var ErrPolicyChanged = errors.New("策略或引用资源已变更，草稿已保留，请刷新后核对")

func (r *Repository) DeleteRoutePolicy(id int64) error {
	return r.db.Delete(&model.RoutePolicy{}, id).Error
}
