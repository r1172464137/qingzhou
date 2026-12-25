package repo

import (
	"errors"
	"fmt"
	"strings"

	"go-backend/internal/store/model"

	"gorm.io/gorm"
)

func (r *Repository) GetUserGithub(userID int64) (*model.UserGithub, error) {
	var row model.UserGithub
	err := r.db.Where("user_id = ?", userID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (r *Repository) GetUserGithubByGithubID(githubID int64) (*model.UserGithub, error) {
	var row model.UserGithub
	err := r.db.Where("github_id = ?", githubID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (r *Repository) CreateUserGithub(row *model.UserGithub) error {
	return r.db.Create(row).Error
}

type AdminLogin struct {
	ClientID, Secret                string
	GithubEnabled, PasswordDisabled bool
}

var loginKeys = []string{"github_login_enabled", "github_oauth_client_id", "github_oauth_secret", "admin_password_login_disabled"}

func (r *Repository) AdminLoginSettings() (AdminLogin, error) {
	values, err := r.GetConfigsByNames(loginKeys)
	if err != nil {
		return AdminLogin{}, err
	}
	cfg := AdminLogin{
		ClientID: strings.TrimSpace(values["github_oauth_client_id"]),
		Secret:   strings.TrimSpace(values["github_oauth_secret"]),
	}
	cfg.GithubEnabled = strings.TrimSpace(values["github_login_enabled"]) == "true" && cfg.ClientID != "" && cfg.Secret != ""
	cfg.PasswordDisabled = cfg.GithubEnabled && strings.TrimSpace(values["admin_password_login_disabled"]) == "true"
	return cfg, nil
}

// Account changes, OAuth unbinding and the sign-in switch share the same
// write lock. Reject the whole change if it leaves an admin without GitHub.
func (r *Repository) checkAdminLogin(disablingPassword bool) error {
	cfg, err := r.AdminLoginSettings()
	if err != nil {
		return err
	}
	if disablingPassword && !cfg.GithubEnabled {
		return errors.New("请先启用并配置 GitHub 登录，再禁止密码登录")
	}
	if !cfg.PasswordDisabled {
		return nil
	}
	unbound, err := r.ListAdminsWithoutGithub()
	if err != nil {
		return err
	}
	if len(unbound) > 0 {
		return fmt.Errorf("管理员 %s 还没有绑定 GitHub，请先开启管理员密码登录，再到「账号与登录」绑定 GitHub", strings.Join(unbound, "、"))
	}
	return nil
}

// keepPasswordLogin switches password login on again when a restore has
// switched it off for an administrator without GitHub. Backups do not carry
// those links, so on a new panel nobody could sign in.
func (r *Repository) keepPasswordLogin(now int64) (bool, error) {
	cfg, err := r.AdminLoginSettings()
	if err != nil || !cfg.PasswordDisabled {
		return false, err
	}
	unbound, err := r.ListAdminsWithoutGithub()
	if err != nil || len(unbound) == 0 {
		return false, err
	}
	return true, r.UpsertConfig("admin_password_login_disabled", "false", now)
}

func (r *Repository) SavePanelSettings(values map[string]string, now int64) error {
	for _, key := range loginKeys {
		if _, ok := values[key]; !ok {
			continue
		}
		return r.Transaction(func(tx *Repository) error {
			if err := tx.lockAccountWrites(); err != nil {
				return err
			}
			for k, v := range values {
				if err := tx.UpsertConfig(k, v, now); err != nil {
					return err
				}
			}
			return tx.checkAdminLogin(strings.TrimSpace(values["admin_password_login_disabled"]) == "true")
		})
	}
	return r.UpsertConfigs(values, now)
}

func (r *Repository) DeleteUserGithub(userID int64) error {
	return r.Transaction(func(tx *Repository) error {
		if err := tx.lockAccountWrites(); err != nil {
			return err
		}
		result := tx.db.Where("user_id = ?", userID).Delete(&model.UserGithub{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errors.New("未绑定 GitHub 账号")
		}
		return tx.checkAdminLogin(false)
	})
}

// ListAdminsWithoutGithub names the enabled admins with no GitHub account
// bound, who could not log in once admin password login is off.
func (r *Repository) ListAdminsWithoutGithub() ([]string, error) {
	var names []string
	err := r.db.Model(&model.User{}).
		Where("role_id = 0 AND status = 1").
		Where("id NOT IN (?)", r.db.Model(&model.UserGithub{}).Select("user_id")).
		Order("id").Pluck("user", &names).Error
	return names, err
}
