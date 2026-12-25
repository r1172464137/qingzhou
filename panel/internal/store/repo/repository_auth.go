package repo

import (
	"errors"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/store/model"

	"gorm.io/gorm/clause"
)

func (r *Repository) GetUserAuthState(userID int64) (*auth.UserAuthState, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("repository not initialized")
	}
	var user struct {
		ID                int64 `gorm:"column:id"`
		RoleID            int   `gorm:"column:role_id"`
		Status            int   `gorm:"column:status"`
		PasswordChangedAt int64 `gorm:"column:password_changed_at"`
	}
	if err := r.db.Model(&model.User{}).Select("id", "role_id", "status", "password_changed_at").Where("id = ?", userID).First(&user).Error; err != nil {
		return nil, normalizeNotFoundErr(err)
	}
	var ended []string
	if err := r.db.Model(&model.EndedSession{}).Where("user_id = ?", userID).Pluck("id", &ended).Error; err != nil {
		return nil, err
	}
	return &auth.UserAuthState{
		ID:                user.ID,
		RoleID:            user.RoleID,
		Status:            user.Status,
		PasswordChangedAt: user.PasswordChangedAt,
		EndedSessions:     ended,
	}, nil
}

// EndSession has a token refused before it expires (in seconds). What is kept
// about tokens that have expired by now goes at the same time.
func (r *Repository) EndSession(userID int64, id string, expires int64) error {
	if r == nil || r.db == nil {
		return errors.New("repository not initialized")
	}
	if err := r.db.Where("expires_at <= ?", time.Now().Unix()).Delete(&model.EndedSession{}).Error; err != nil {
		return err
	}
	return r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.EndedSession{ID: id, UserID: userID, ExpiresAt: expires}).Error
}
