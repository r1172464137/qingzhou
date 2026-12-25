package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"go-backend/internal/auth"
	"go-backend/internal/http/middleware"
	"go-backend/internal/http/response"
	"go-backend/internal/security"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

// Signing in and out, passwords and the captcha.

type loginRequest struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	CaptchaID string `json:"captchaId"`
}

type captchaVerifyRequest struct {
	ID   string `json:"id"`
	Data string `json:"data"`
}

type changePasswordRequest struct {
	NewUsername     string `json:"newUsername"`
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
	ConfirmPassword string `json:"confirmPassword"`
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req loginRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.Err(500, "请求参数错误"))
		return
	}

	if strings.TrimSpace(req.Username) == "" {
		response.WriteJSON(w, response.Err(500, "用户名不能为空"))
		return
	}
	if strings.TrimSpace(req.Password) == "" {
		response.WriteJSON(w, response.Err(500, "密码不能为空"))
		return
	}

	captchaEnabled, err := h.captchaEnabled()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if captchaEnabled {
		captchaID := strings.TrimSpace(req.CaptchaID)
		if captchaID == "" {
			refuseSignIn(w, r, req.Username, -1, "验证码校验失败")
			return
		}

		if !h.consumeCaptchaToken(captchaID) {
			secretCfg, err := h.repo.GetConfigByName("cloudflare_secret_key")
			if err != nil || secretCfg == nil || strings.TrimSpace(secretCfg.Value) == "" {
				response.WriteJSON(w, response.ErrDefault("验证码校验失败"))
				return
			}

			if !h.verifyCloudflareTurnstile(captchaID, strings.TrimSpace(secretCfg.Value)) {
				refuseSignIn(w, r, req.Username, -1, "验证码校验失败")
				return
			}
		}
	}

	address := signInAddress(r)
	if wait := h.signInTries.start(req.Username, address); wait > 0 {
		refuseSignIn(w, r, req.Username, 429, fmt.Sprintf("密码错误次数过多，请 %d 分钟后再试", int(wait.Minutes())+1))
		return
	}
	user, err := h.repo.GetUserByUsername(req.Username)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if user == nil {
		checkMissingAccount(req.Password)
		refuseSignIn(w, r, req.Username, -1, "账号或密码错误")
		return
	}
	// Bind issuance to the version read before bcrypt. A concurrent password
	// reset must still invalidate this login.
	issueAt := loginTime(user.PasswordChangedAt)
	passwordMatched, passwordWasLegacy := security.VerifyPassword(user.Pwd, req.Password)
	if !passwordMatched {
		refuseSignIn(w, r, req.Username, -1, "账号或密码错误")
		return
	}
	h.signInTries.passed(req.Username, address)
	if user.Status == 0 {
		refuseSignIn(w, r, req.Username, -1, "账号被停用")
		return
	}
	// Checked after the password so it doesn't reveal which names exist.
	if user.RoleID != 0 && user.RoleID != auth.RoleMember {
		refuseSignIn(w, r, req.Username, -1, "只有管理员可以登录")
		return
	}
	if user.RoleID == 0 && h.adminPasswordLoginDisabled() {
		refuseSignIn(w, r, req.Username, -1, "已禁止密码登录，请使用 GitHub 或通行证密钥登录")
		return
	}
	if passwordWasLegacy {
		updatedAt := time.Now().UnixMilli()
		hashedPassword, err := security.HashPassword(req.Password)
		if err != nil {
			log.Printf("legacy password rehash skipped user_id=%d path=login err=%v", user.ID, err)
		} else if err := h.repo.UpdateUserPassword(user.ID, hashedPassword, updatedAt); err != nil {
			log.Printf("legacy password rehash update skipped user_id=%d path=login err=%v", user.ID, err)
		} else {
			issueAt = time.UnixMilli(updatedAt + 1)
		}
	}

	token, err := h.issueLoginToken(user, issueAt)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	response.WriteJSON(w, response.OK(map[string]interface{}{
		"token":                 token,
		"name":                  user.User,
		"role_id":               user.RoleID,
		"requirePasswordChange": req.Password == initialPassword,
	}))
}

// initialPassword belongs to the account a new panel starts with. The pages
// have it changed first. Whoever is asked to knows it, so nobody gets stuck.
const initialPassword = "admin_user"

func hasInitialPassword(user *model.User) bool {
	same, _ := security.VerifyPassword(user.Pwd, initialPassword)
	return same
}

func loginTime(passwordChangedAt int64) time.Time {
	return time.UnixMilli(max(time.Now().UnixMilli(), passwordChangedAt+1))
}

func (h *Handler) issueLoginToken(user *model.User, at time.Time) (string, error) {
	return auth.GenerateTokenAt(user.ID, user.User, user.RoleID, h.jwtSecret, at)
}

// logout ends the sign-in a request comes with. The account's other devices
// stay signed in.
func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if !requirePost(w, r) {
		return
	}
	claims, _ := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
	userID, err := parseUserID(claims.Sub)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return
	}
	if err := h.repo.EndSession(userID, claims.SessionID(), claims.Exp); err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	response.WriteJSON(w, response.OKEmpty())
}

func (h *Handler) updatePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	claims, ok := r.Context().Value(middleware.ClaimsContextKey).(auth.Claims)
	if !ok {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return
	}

	userID, err := parseUserID(claims.Sub)
	if err != nil {
		response.WriteJSON(w, response.Err(401, "无效的token或token已过期"))
		return
	}

	var req changePasswordRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		response.WriteJSON(w, response.ErrDefault("修改账号密码时发生错误"))
		return
	}

	req.NewUsername = strings.TrimSpace(req.NewUsername)
	if err := validateUsername(req.NewUsername); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if strings.TrimSpace(req.CurrentPassword) == "" {
		response.WriteJSON(w, response.ErrDefault("当前密码不能为空"))
		return
	}
	if err := validateNewPassword(req.NewPassword); err != nil {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if strings.TrimSpace(req.ConfirmPassword) == "" {
		response.WriteJSON(w, response.ErrDefault("确认密码不能为空"))
		return
	}
	if req.NewPassword != req.ConfirmPassword {
		response.WriteJSON(w, response.ErrDefault("新密码和确认密码不匹配"))
		return
	}

	user, err := h.repo.GetUserByID(userID)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if user == nil {
		response.WriteJSON(w, response.ErrDefault("用户不存在"))
		return
	}

	passwordMatched, _ := security.VerifyPassword(user.Pwd, req.CurrentPassword)
	if !passwordMatched {
		response.WriteJSON(w, response.ErrDefault("当前密码错误"))
		return
	}

	hashedPassword, err := security.HashPassword(req.NewPassword)
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	err = h.repo.UpdateUserNameAndPassword(userID, req.NewUsername, hashedPassword, time.Now().UnixMilli())
	if err == repo.ErrUsernameTaken {
		response.WriteJSON(w, response.ErrDefault(err.Error()))
		return
	}
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}

	response.WriteJSON(w, response.OKEmpty())
}

func validateUsername(name string) error {
	if n := utf8.RuneCountInString(name); n < 3 || n > 20 {
		return fmt.Errorf("用户名长度应为 3–20 个字符")
	}
	return nil
}

func validateNewPassword(password string) error {
	if n := utf8.RuneCountInString(password); n < 6 || n > 20 || strings.TrimSpace(password) == "" {
		return fmt.Errorf("密码长度应为 6–20 个字符，不能全为空格")
	}
	if len(password) > 72 {
		return fmt.Errorf("密码过长，请缩短后重试")
	}
	if password == initialPassword {
		return fmt.Errorf("这是人人都知道的初始密码，请换一个")
	}
	return nil
}

func (h *Handler) checkCaptcha(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	enabled, err := h.captchaEnabled()
	if err != nil {
		response.WriteJSON(w, response.Err(-2, err.Error()))
		return
	}
	if enabled {
		response.WriteJSON(w, response.OK(1))
		return
	}
	response.WriteJSON(w, response.OK(0))
}

func (h *Handler) captchaVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求失败"))
		return
	}

	var req captchaVerifyRequest
	if err := decodeJSON(r.Body, &req); err != nil {
		h.writeCaptchaVerifyResult(w, false, "")
		return
	}
	id := strings.TrimSpace(req.ID)
	data := strings.TrimSpace(req.Data)
	if id == "" || data == "" {
		h.writeCaptchaVerifyResult(w, false, "")
		return
	}

	secret := ""
	if cfg, err := h.repo.GetConfigByName("cloudflare_secret_key"); err == nil && cfg != nil {
		secret = strings.TrimSpace(cfg.Value)
	}
	switch {
	case secret == "" && data == "ok":
		// Sign-in asks for no captcha then: there is nothing to remember.
	case secret != "" && h.verifyCloudflareTurnstile(data, secret):
		h.markCaptchaToken(id)
	default:
		h.writeCaptchaVerifyResult(w, false, "")
		return
	}
	h.writeCaptchaVerifyResult(w, true, id)
}

func (h *Handler) captchaEnabled() (bool, error) {
	cfg, err := h.repo.GetConfigByName("captcha_enabled")
	if err != nil {
		return false, err
	}
	if cfg == nil || !strings.EqualFold(strings.TrimSpace(cfg.Value), "true") {
		return false, nil
	}

	siteCfg, err := h.repo.GetConfigByName("cloudflare_site_key")
	if err != nil {
		return false, err
	}
	if siteCfg == nil || strings.TrimSpace(siteCfg.Value) == "" {
		return false, nil
	}

	secretCfg, err := h.repo.GetConfigByName("cloudflare_secret_key")
	if err != nil {
		return false, err
	}
	if secretCfg == nil || strings.TrimSpace(secretCfg.Value) == "" {
		return false, nil
	}

	return true, nil
}

func (h *Handler) markCaptchaToken(token string) {
	if h == nil {
		return
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	now := time.Now().UnixMilli()
	exp := now + int64(5*time.Minute/time.Millisecond)

	h.captchaMu.Lock()
	defer h.captchaMu.Unlock()
	if h.captchaTokens == nil {
		h.captchaTokens = make(map[string]int64)
	}
	for k, v := range h.captchaTokens {
		if v <= now {
			delete(h.captchaTokens, k)
		}
	}
	h.captchaTokens[token] = exp
}

func (h *Handler) consumeCaptchaToken(token string) bool {
	if h == nil {
		return false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	now := time.Now().UnixMilli()

	h.captchaMu.Lock()
	defer h.captchaMu.Unlock()
	if h.captchaTokens == nil {
		return false
	}
	for k, v := range h.captchaTokens {
		if v <= now {
			delete(h.captchaTokens, k)
		}
	}
	exp, ok := h.captchaTokens[token]
	if !ok {
		return false
	}
	delete(h.captchaTokens, token)
	return exp > now
}

func (h *Handler) writeCaptchaVerifyResult(w http.ResponseWriter, success bool, token string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	payload := map[string]interface{}{
		"success": success,
		"data": map[string]interface{}{
			"validToken": token,
		},
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func (h *Handler) verifyCloudflareTurnstile(token, secretKey string) bool {
	if token == "" || secretKey == "" {
		return false
	}
	resp, err := http.PostForm("https://challenges.cloudflare.com/turnstile/v0/siteverify", url.Values{
		"secret":   {secretKey},
		"response": {token},
	})
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var body struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return false
	}
	return body.Success
}
