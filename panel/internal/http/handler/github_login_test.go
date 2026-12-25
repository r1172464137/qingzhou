package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/http/response"
	"go-backend/internal/security"
	"go-backend/internal/store/repo"
)

// fakeGithub answers the OAuth token exchange and the user lookup: code
// "octo" belongs to GitHub user 42.
func fakeGithub(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			_ = r.ParseForm()
			if r.Form.Get("client_secret") != "shh" || r.Form.Get("code") != "octo" || r.Form.Get("redirect_uri") == "" {
				_, _ = w.Write([]byte(`{"error":"bad_verification_code"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"tok42"}`))
		case "/user":
			if r.Header.Get("Authorization") != "Bearer tok42" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"id":42,"login":"octocat"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	oldBase, oldAPI := githubOAuthBase, githubUserAPI
	githubOAuthBase, githubUserAPI = srv.URL, srv.URL+"/user"
	t.Cleanup(func() { githubOAuthBase, githubUserAPI = oldBase, oldAPI })
}

func githubPost(t *testing.T, router http.Handler, token, path, body string) response.R {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var out response.R
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("%s: decode: %v", path, err)
	}
	return out
}

func TestPublicBootstrapOnlyIncludesBrandAndMethods(t *testing.T) {
	router, r := setupConfigAccessTestRouter(t)
	seedConfigValue(t, r, "app_name", "小组面板")
	seedConfigValue(t, r, "github_oauth_secret", "private-client-key")
	seedConfigValue(t, r, "github_token", "private-access-key")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/public/bootstrap", nil))
	var result struct {
		Code int `json:"code"`
		Data struct {
			Brand   map[string]string `json:"brand"`
			Methods map[string]bool   `json:"methods"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Code != 0 || result.Data.Brand["app_name"] != "小组面板" || !result.Data.Methods["password"] ||
		strings.Contains(w.Body.String(), "private-") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("bootstrap exposed private data or omitted public settings")
	}
	if captcha, told := result.Data.Methods["captcha"]; !told || captcha {
		t.Fatalf("captcha: %v, told %v", captcha, told)
	}
	for name, value := range map[string]string{"captcha_enabled": "true", "cloudflare_site_key": "site", "cloudflare_secret_key": "secret"} {
		seedConfigValue(t, r, name, value)
	}
	out := githubPost(t, router, "", "/api/v1/user/login/methods", `{}`)
	if methods, _ := out.Data.(map[string]interface{}); methods["captcha"] != true {
		t.Fatalf("the sign-in page is not told about the captcha: %+v", out)
	}
}

// stateOf pulls the state out of the authorize URL a begin call returned.
func stateOf(t *testing.T, out response.R) string {
	t.Helper()
	data, _ := out.Data.(map[string]interface{})
	raw, _ := data["url"].(string)
	u, err := url.Parse(raw)
	if out.Code != 0 || err != nil || u.Query().Get("state") == "" || u.Query().Get("redirect_uri") != "https://panel.example.com/" {
		t.Fatalf("begin: %+v", out)
	}
	return u.Query().Get("state")
}

func TestGithubLoginBindAndLogin(t *testing.T) {
	fakeGithub(t)
	router, r := setupConfigAccessTestRouter(t)
	admin := mustGenerateConfigAccessToken(t, 1, "admin_user", 0)
	begin := `{"redirectUri":"https://panel.example.com/","password":"admin_user"}`

	status := githubPost(t, router, "", "/api/v1/user/github/status", `{}`)
	if status.Data.(map[string]interface{})["enabled"] != false {
		t.Fatalf("unconfigured login must be off: %+v", status)
	}
	seedConfigValue(t, r, "github_login_enabled", "true")
	seedConfigValue(t, r, "github_oauth_client_id", "cid")
	seedConfigValue(t, r, "github_oauth_secret", "shh")
	if !repo.IsSensitiveConfigKey("github_oauth_secret") {
		t.Fatal("client secret must be a sensitive config")
	}
	status = githubPost(t, router, "", "/api/v1/user/github/status", `{}`)
	if status.Data.(map[string]interface{})["enabled"] != true {
		t.Fatalf("status: %+v", status)
	}

	t.Run("unbound account is refused", func(t *testing.T) {
		state := stateOf(t, githubPost(t, router, "", "/api/v1/user/github/login/begin", begin))
		out := githubPost(t, router, "", "/api/v1/user/github/login/finish", `{"code":"octo","state":"`+state+`"}`)
		if out.Code == 0 || !strings.Contains(out.Msg, "未绑定") {
			t.Fatalf("unbound login: %+v", out)
		}
	})

	t.Run("binding needs the password", func(t *testing.T) {
		out := githubPost(t, router, admin, "/api/v1/user/github/bind/begin", `{"redirectUri":"https://panel.example.com/","password":"nope"}`)
		if out.Code == 0 {
			t.Fatalf("wrong password accepted: %+v", out)
		}
		if out := githubPost(t, router, admin, "/api/v1/user/github/bind/begin", `{"redirectUri":"javascript:alert(1)","password":"admin_user"}`); out.Code == 0 {
			t.Fatalf("bad redirect accepted: %+v", out)
		}
	})

	state := stateOf(t, githubPost(t, router, admin, "/api/v1/user/github/bind/begin", begin))
	if out := githubPost(t, router, "", "/api/v1/user/github/login/finish", `{"code":"octo","state":"`+state+`"}`); out.Code == 0 {
		t.Fatal("a bind state must not log in")
	}
	state = stateOf(t, githubPost(t, router, admin, "/api/v1/user/github/bind/begin", begin))
	if out := githubPost(t, router, admin, "/api/v1/user/github/bind/finish", `{"code":"bad","state":"`+state+`"}`); out.Code == 0 {
		t.Fatal("bad code must not bind")
	}
	state = stateOf(t, githubPost(t, router, admin, "/api/v1/user/github/bind/begin", begin))
	if out := githubPost(t, router, admin, "/api/v1/user/github/bind/finish", `{"code":"octo","state":"`+state+`"}`); out.Code != 0 {
		t.Fatalf("bind: %+v", out)
	}
	info := githubPost(t, router, admin, "/api/v1/user/github/info", `{}`)
	if d := info.Data.(map[string]interface{}); d["bound"] != true || d["login"] != "octocat" {
		t.Fatalf("info: %+v", info)
	}

	changedAt := time.Now().Add(time.Second).UnixMilli()
	if err := r.DB().Exec("UPDATE user SET password_changed_at = ? WHERE id = 1", changedAt).Error; err != nil {
		t.Fatal(err)
	}
	state = stateOf(t, githubPost(t, router, "", "/api/v1/user/github/login/begin", begin))
	out := githubPost(t, router, "", "/api/v1/user/github/login/finish", `{"code":"octo","state":"`+state+`"}`)
	if d, _ := out.Data.(map[string]interface{}); out.Code != 0 || d["name"] != "admin_user" || d["token"] == "" || d["requirePasswordChange"] != true {
		t.Fatalf("login: %+v", out)
	}
	// With another password the name alone is no reason to ask for a change:
	// whoever signs in with GitHub may not know the present one.
	initial, err := r.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	other, err := security.HashPassword("another-one")
	if err != nil {
		t.Fatal(err)
	}
	setPassword := func(hash string) {
		t.Helper()
		if err := r.DB().Exec("UPDATE user SET pwd = ? WHERE id = 1", hash).Error; err != nil {
			t.Fatal(err)
		}
	}
	setPassword(other)
	state = stateOf(t, githubPost(t, router, "", "/api/v1/user/github/login/begin", begin))
	again := githubPost(t, router, "", "/api/v1/user/github/login/finish", `{"code":"octo","state":"`+state+`"}`)
	if d, _ := again.Data.(map[string]interface{}); again.Code != 0 || d["requirePasswordChange"] != false {
		t.Fatalf("login: %+v", again)
	}
	setPassword(initial.Pwd)
	var login struct {
		Token string `json:"token"`
	}
	data, _ := json.Marshal(out.Data)
	if err := json.Unmarshal(data, &login); err != nil {
		t.Fatal(err)
	}
	claims, err := auth.ParseClaims(login.Token, "unit-test-secret")
	if err != nil || claims.IatMs != changedAt+1 {
		t.Fatalf("login timestamp %d, error %v", claims.IatMs, err)
	}
	admin = login.Token
	if again := githubPost(t, router, "", "/api/v1/user/github/login/finish", `{"code":"octo","state":"`+state+`"}`); again.Code == 0 {
		t.Fatal("state must be single use")
	}

	if out := githubPost(t, router, admin, "/api/v1/user/github/unbind", `{"password":"admin_user"}`); out.Code != 0 {
		t.Fatalf("unbind: %+v", out)
	}
	state = stateOf(t, githubPost(t, router, "", "/api/v1/user/github/login/begin", begin))
	if out := githubPost(t, router, "", "/api/v1/user/github/login/finish", `{"code":"octo","state":"`+state+`"}`); out.Code == 0 {
		t.Fatal("unbound account must not log in")
	}
}

func TestAccountPasswordLimits(t *testing.T) {
	router, _ := setupConfigAccessTestRouter(t)
	admin := mustGenerateConfigAccessToken(t, 1, "admin_user", 0)
	for _, password := range []string{"12345", "      ", strings.Repeat("青", 21), strings.Repeat("🚢", 20)} {
		body, _ := json.Marshal(changePasswordRequest{NewUsername: "captain", CurrentPassword: "admin_user", NewPassword: password, ConfirmPassword: password})
		if out := githubPost(t, router, admin, "/api/v1/user/updatePassword", string(body)); out.Code == 0 {
			t.Fatal("invalid password accepted")
		}
	}
	if out := githubPost(t, router, admin, "/api/v1/user/updatePassword", `{"newUsername":"captain","currentPassword":"admin_user","newPassword":"青舟轻轻过江","confirmPassword":"青舟轻轻过江"}`); out.Code != 0 {
		t.Fatalf("valid password refused: %+v", out)
	}
}

func TestAdminPasswordLoginCanBeDisabledOnlyWithGithub(t *testing.T) {
	fakeGithub(t)
	router, r := setupConfigAccessTestRouter(t)
	admin := mustGenerateConfigAccessToken(t, 1, "admin_user", 0)
	pwd, err := security.HashPassword("user_pass")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.DB().Exec(`INSERT INTO user(id, user, pwd, role_id, exp_time, flow, flow_reset_time, num, created_time, status) VALUES(2, 'alice', ?, 1, 0, 0, 0, 0, 0, 1)`, pwd).Error; err != nil {
		t.Fatal(err)
	}
	adminLogin := func() response.R {
		return githubPost(t, router, "", "/api/v1/user/login", `{"username":"admin_user","password":"admin_user"}`)
	}
	userLogin := func() response.R {
		return githubPost(t, router, "", "/api/v1/user/login", `{"username":"alice","password":"user_pass"}`)
	}

	if out := githubPost(t, router, admin, "/api/v1/config/update", `{"admin_password_login_disabled":"true"}`); out.Code == 0 {
		t.Fatal("must not disable admin password login without GitHub login")
	}
	if out := githubPost(t, router, admin, "/api/v1/config/update",
		`{"github_login_enabled":"true","github_oauth_client_id":"cid","github_oauth_secret":"shh","admin_password_login_disabled":"true"}`); out.Code == 0 || !strings.Contains(out.Msg, "admin_user") {
		t.Fatalf("must not disable it while an admin has no GitHub bound: %+v", out)
	}
	if adminLogin().Code != 0 {
		t.Fatal("a refused save must leave admin password login on")
	}

	seedConfigValue(t, r, "github_login_enabled", "true")
	seedConfigValue(t, r, "github_oauth_client_id", "cid")
	seedConfigValue(t, r, "github_oauth_secret", "shh")
	state := stateOf(t, githubPost(t, router, admin, "/api/v1/user/github/bind/begin", `{"redirectUri":"https://panel.example.com/","password":"admin_user"}`))
	if out := githubPost(t, router, admin, "/api/v1/user/github/bind/finish", `{"code":"octo","state":"`+state+`"}`); out.Code != 0 {
		t.Fatalf("bind: %+v", out)
	}
	if out := githubPost(t, router, admin, "/api/v1/config/update-single", `{"name":"admin_password_login_disabled","value":"true"}`); out.Code != 0 {
		t.Fatalf("disable: %+v", out)
	}

	if out := adminLogin(); out.Code == 0 || !strings.Contains(out.Msg, "禁止密码登录") {
		t.Fatalf("admin password login must be refused: %+v", out)
	}
	if out := githubPost(t, router, "", "/api/v1/user/login", `{"username":"admin_user","password":"wrong"}`); strings.Contains(out.Msg, "禁止") {
		t.Fatal("a wrong password must not reveal the account is an admin")
	}
	if out := userLogin(); out.Code == 0 || !strings.Contains(out.Msg, "只有管理员") {
		t.Fatalf("only the admin may log in: %+v", out)
	}
	methods := func() map[string]bool {
		t.Helper()
		out := githubPost(t, router, "", "/api/v1/user/login/methods", `{}`)
		raw, _ := json.Marshal(out.Data)
		var m map[string]bool
		if err := json.Unmarshal(raw, &m); err != nil || out.Code != 0 {
			t.Fatalf("login methods: %+v (%v)", out, err)
		}
		return m
	}
	if m := methods(); m["password"] || !m["github"] {
		t.Fatalf("with password login off the page must offer GitHub only: %v", m)
	}
	if out := githubPost(t, router, admin, "/api/v1/user/github/unbind", `{"password":"admin_user"}`); out.Code == 0 {
		t.Fatal("an admin must not unbind while admin password login is off")
	}

	if err := r.DB().Exec(`INSERT INTO user(id, user, pwd, role_id, exp_time, flow, flow_reset_time, num, created_time, status) VALUES(3,'second_admin',?,0,0,0,0,0,0,0)`, pwd).Error; err != nil {
		t.Fatal(err)
	}
	const enable = `{"id":3,"enabled":true,"subscriptionIds":[]}`
	if out := githubPost(t, router, admin, "/api/v1/member/update", enable); out.Code == 0 || !strings.Contains(out.Msg, "绑定 GitHub") {
		t.Fatalf("re-enabled unbound admin: %+v", out)
	}
	second, err := r.GetUserByID(3)
	if err != nil || second.Status != 0 {
		t.Fatalf("failed activation did not roll back: %v", err)
	}
	if out := githubPost(t, router, "", "/api/v1/open_api/sub_store", `{"user":"alice","pwd":"user_pass"}`); out.Code == 0 || !strings.Contains(out.Msg, "鉴权失败") {
		t.Fatalf("legacy role accepted: %+v", out)
	}

	// Turning GitHub login off brings admin password login back.
	seedConfigValue(t, r, "github_login_enabled", "false")
	if out := adminLogin(); out.Code != 0 {
		t.Fatalf("admin password login must return with GitHub login off: %+v", out)
	}
	if out := githubPost(t, router, admin, "/api/v1/member/update", enable); out.Code != 0 {
		t.Fatalf("enable after password fallback: %+v", out)
	}
	if out := githubPost(t, router, admin, "/api/v1/config/update", `{"github_login_enabled":"true","app_name":"do not commit"}`); out.Code == 0 {
		t.Fatal("restoring GitHub re-disabled password login with an unbound admin")
	}
	if cfg, err := r.GetConfigByName("app_name"); err != nil || cfg != nil && cfg.Value == "do not commit" {
		t.Fatal("failed settings batch was committed")
	}
	if m := methods(); !m["password"] || m["github"] {
		t.Fatalf("with GitHub login off the page must offer the password form: %v", m)
	}
}
