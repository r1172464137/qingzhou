package contract_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
)

func TestMemberLifecycle(t *testing.T) {
	const secret = "contract-jwt-secret"
	router, r := setupContractRouter(t, secret)
	admin := mustAdminToken(t, secret)
	post := func(action, body string) response.R {
		t.Helper()
		return kernelContractPost(t, router, admin, "/api/v1/member/"+action, body)
	}
	sub := func() model.Subscription {
		t.Helper()
		s, err := r.GetSubscription(1)
		if err != nil || s == nil {
			t.Fatalf("default subscription: %v", err)
		}
		return *s
	}
	if err := r.DB().Exec("UPDATE subscription SET upload_bytes = 234, traffic_limit = 1000, expire_time = 123456, enabled = 0 WHERE id = 1").Error; err != nil {
		t.Fatal(err)
	}
	before := sub()
	if out := post("create", `{"username":"alice","password":"alice-password","roleId":2,"subscriptionIds":[1]}`); out.Code != 0 {
		t.Fatal(out)
	}
	assertUserPasswordIsBcrypt(t, r, "alice", "alice-password")
	alice := mustQueryInt64(t, r, "SELECT id FROM user WHERE user = 'alice'")
	assigned := sub()
	if assigned.UserID != alice || assigned.Token == before.Token || assigned.Password == before.Password || assigned.UUID == before.UUID {
		t.Fatal("assignment must rotate all credentials")
	}
	before.Name = "renamed"
	if err := r.SaveSubscription(&before); err != nil {
		t.Fatal(err)
	}
	saved := sub()
	if saved.Name != before.Name || saved.UserID != alice || saved.Token != assigned.Token || saved.Password != assigned.Password || saved.UUID != assigned.UUID {
		t.Fatal("stale settings save replaced the assignment or credentials")
	}

	seedContractUser(t, r, 70, "legacy", 1, 1)
	list := post("list", `{}`)
	data, err := json.Marshal(list.Data)
	if err != nil || list.Code != 0 {
		t.Fatal(list, err)
	}
	want := `{"adminPasswordDisabled":false,"items":[{"enabled":true,"id":1,"roleId":0,"subscriptionIds":[],"username":"admin_user"},{"enabled":true,"id":` + jsonInt64(alice) + `,"roleId":2,"subscriptionIds":[1],"username":"alice"}],"selfId":1}`
	if string(data) != want {
		t.Fatalf("unexpected member list: %s", data)
	}
	if out := post("create", `{"username":"bob","password":"bob-password","subscriptionIds":[1]}`); out.Code == 0 {
		t.Fatal("cannot take someone else's subscription")
	}
	if out := post("create", `{"username":"bob","password":"bob-password","subscriptionIds":[]}`); out.Code != 0 {
		t.Fatal("failed creation must roll back", out)
	}
	if role := mustQueryInt(t, r, "SELECT role_id FROM user WHERE user = 'bob'"); role != 2 {
		t.Fatalf("default role: %d", role)
	}
	update := func(fields string) response.R {
		t.Helper()
		return post("update", `{"id":`+jsonInt64(alice)+`,`+fields+`}`)
	}
	if out := update(`"enabled":true,"password":"wrong-pass","subscriptionIds":[999]`); out.Code == 0 || sub() != saved {
		t.Fatal("invalid assignment must roll back the entire edit")
	}
	assertUserPasswordIsBcrypt(t, r, "alice", "alice-password")
	login := func(password string) string {
		t.Helper()
		out := kernelContractPost(t, router, "", "/api/v1/user/login", `{"username":"alice","password":"`+password+`"}`)
		if out.Code != 0 {
			t.Fatal(out)
		}
		return out.Data.(map[string]interface{})["token"].(string)
	}
	old := login("alice-password")
	if out := update(`"enabled":true,"password":"changed-pass","subscriptionIds":[1]`); out.Code != 0 || sub() != saved {
		t.Fatal("password reset changed the subscription", out)
	}
	if out := kernelContractPost(t, router, old, "/api/v1/user/subscription/list", `{}`); out.Code != 401 {
		t.Fatal("password reset kept the old session", out)
	}
	current := login("changed-pass")
	if out := update(`"enabled":false,"subscriptionIds":[1]`); out.Code != 0 {
		t.Fatal(out)
	}
	released := sub()
	if out := update(`"enabled":true,"subscriptionIds":[1],"password":"stale-pass","original":{"enabled":true,"subscriptionIds":[1]}`); out.Code != 409 || sub() != released {
		t.Fatal("stale edits must not restore access after another admin revoked it", out)
	}
	if released.UserID != 0 || released.Token == saved.Token || released.UUID == saved.UUID || released.Password == saved.Password {
		t.Fatal("disabling must release the subscription and revoke credentials")
	}
	if released.UploadBytes != 234 || released.TrafficLimit != 1000 || released.ExpireTime != 123456 || released.Enabled != 0 {
		t.Fatal("revocation changed subscription policy or usage")
	}
	if out := update(`"enabled":true,"subscriptionIds":[]`); out.Code != 0 || sub() != released {
		t.Fatal("re-enabling must not restore old assignments", out)
	}
	if out := kernelContractPost(t, router, current, "/api/v1/user/subscription/list", `{}`); out.Code != 401 {
		t.Fatal("re-enabling revived a session", out)
	}
	if out := update(`"enabled":true,"subscriptionIds":[1]`); out.Code != 0 || sub().UserID != alice {
		t.Fatal("reassigning to an enabled member failed", out)
	}
	if err := r.ResetSubscriptionCredentials(&saved, true); err == nil {
		t.Fatal("a reset started before revocation must fail even after reassignment to the same user")
	}
	if out := update(`"enabled":true,"subscriptionIds":[]`); out.Code != 0 || sub().UserID != 0 {
		t.Fatal("unassigning from an enabled member failed", out)
	}
}

func TestMemberRestrictions(t *testing.T) {
	const secret = "contract-jwt-secret"
	router, r := setupContractRouter(t, secret)
	admin := mustAdminToken(t, secret)
	seedContractUser(t, r, 70, "legacy", 1, 1)
	for _, body := range []string{
		`{"username":"ab","password":"abc123","roleId":2,"subscriptionIds":[]}`,
		`{"username":"abc","password":"abc12","roleId":2,"subscriptionIds":[]}`,
		`{"username":"abc","password":"abc123","roleId":1,"subscriptionIds":[]}`,
		`{"username":"admin_user","password":"abc123","roleId":2,"subscriptionIds":[]}`,
		`{"username":"abc","password":"abc123","roleId":0,"subscriptionIds":[1]}`,
	} {
		if out := kernelContractPost(t, router, admin, "/api/v1/member/create", body); out.Code == 0 {
			t.Fatalf("invalid creation accepted: %s", body)
		}
	}
	if out := kernelContractPost(t, router, admin, "/api/v1/member/create", `{"username":"other","password":"other-pass","roleId":0,"subscriptionIds":[]}`); out.Code != 0 {
		t.Fatal(out)
	}
	logged := kernelContractPost(t, router, "", "/api/v1/user/login", `{"username":"other","password":"other-pass"}`)
	if logged.Code != 0 {
		t.Fatal(logged)
	}
	token := logged.Data.(map[string]interface{})["token"].(string)
	if out := kernelContractPost(t, router, token, "/api/v1/subscription/list", `{}`); out.Code != 0 {
		t.Fatal("new admin cannot manage subscriptions", out)
	}
	otherID := jsonInt64(mustQueryInt64(t, r, "SELECT id FROM user WHERE user = 'other'"))
	for _, body := range []string{
		`{"id":1,"enabled":false,"subscriptionIds":[]}`,
		`{"id":1,"enabled":true,"password":"abc123","subscriptionIds":[]}`,
		`{"id":70,"enabled":true,"subscriptionIds":[]}`,
		`{"id":` + otherID + `,"enabled":true,"roleId":2,"subscriptionIds":[]}`,
		`{"id":` + otherID + `,"subscriptionIds":[]}`,
	} {
		if out := kernelContractPost(t, router, admin, "/api/v1/member/update", body); out.Code == 0 {
			t.Fatalf("invalid update accepted: %s", body)
		}
	}
	if err := r.UpsertConfigs(map[string]string{
		"github_login_enabled": "true", "github_oauth_client_id": "cid", "github_oauth_secret": "secret", "admin_password_login_disabled": "true",
	}, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if out := kernelContractPost(t, router, admin, "/api/v1/member/create", `{"username":"third","password":"abc123","roleId":0,"subscriptionIds":[]}`); out.Code == 0 || !strings.Contains(out.Msg, "密码") {
		t.Fatal("admin creation with password login disabled", out)
	}
	methods := kernelContractPost(t, router, "", "/api/v1/user/login/methods", `{}`)
	if methods.Code != 0 || methods.Data.(map[string]interface{})["password"] != false {
		t.Fatal("an admin-only panel should hide the disabled password form", methods)
	}
	if out := kernelContractPost(t, router, admin, "/api/v1/member/create", `{"username":"alice","password":"alice-pass","roleId":2,"subscriptionIds":[]}`); out.Code != 0 {
		t.Fatal(out)
	}
	methods = kernelContractPost(t, router, "", "/api/v1/user/login/methods", `{}`)
	if methods.Code != 0 || methods.Data.(map[string]interface{})["password"] != true {
		t.Fatal("members require the password form", methods)
	}
	if out := kernelContractPost(t, router, "", "/api/v1/user/login", `{"username":"alice","password":"alice-pass"}`); out.Code != 0 {
		t.Fatal("disabling admin password login locked out a member", out)
	}
	if out := kernelContractPost(t, router, "", "/api/v1/user/login", `{"username":"other","password":"other-pass"}`); out.Code == 0 {
		t.Fatal("showing the password form enabled admin login", out)
	}
}

// A name in other letters is taken. Accounts of older versions that differ in
// nothing else go on as they are.
func TestUsernamesIgnoreCase(t *testing.T) {
	const secret = "contract-jwt-secret"
	router, r := setupContractRouter(t, secret)
	admin := mustAdminToken(t, secret)
	seedContractUser(t, r, 70, "Twin", 2, 1)
	seedContractUser(t, r, 71, "twin", 2, 1)
	taken := func(out response.R) {
		t.Helper()
		if out.Code != -1 || out.Msg != "用户名已存在" {
			t.Fatalf("name accepted or refused without the reason: %+v", out)
		}
	}
	change := func(from, to string) response.R {
		t.Helper()
		in := kernelContractPost(t, router, "", "/api/v1/user/login", `{"username":"`+from+`","password":"contract-pass"}`)
		if in.Code != 0 {
			t.Fatal(in)
		}
		return kernelContractPost(t, router, in.Data.(map[string]interface{})["token"].(string), "/api/v1/user/updatePassword",
			`{"newUsername":"`+to+`","currentPassword":"contract-pass","newPassword":"contract-pass","confirmPassword":"contract-pass"}`)
	}
	for _, name := range []string{"TWIN", "Admin_User"} {
		taken(kernelContractPost(t, router, admin, "/api/v1/member/create", `{"username":"`+name+`","password":"abc123"}`))
		taken(kernelContractPost(t, router, admin, "/api/v1/member/update", `{"id":71,"username":"`+name+`","enabled":true,"subscriptionIds":[]}`))
		taken(change("twin", name))
	}
	for from, to := range map[string]string{"Twin": "Twin", "twin": "twin2"} {
		if out := change(from, to); out.Code != 0 {
			t.Fatalf("%s to %s: %+v", from, to, out)
		}
	}
	if out := change("Twin", "TWIN"); out.Code != 0 {
		t.Fatal("the only one of that name cannot write it differently", out)
	}
}

func TestMemberRenameAndDelete(t *testing.T) {
	const secret = "contract-jwt-secret"
	router, r := setupContractRouter(t, secret)
	admin := mustAdminToken(t, secret)
	post := func(path, body string) response.R {
		t.Helper()
		return kernelContractPost(t, router, admin, "/api/v1/"+path, body)
	}
	create := func(body string) int64 {
		t.Helper()
		out := post("member/create", body)
		if out.Code != 0 {
			t.Fatal(out)
		}
		return int64(out.Data.(map[string]interface{})["id"].(float64))
	}
	login := func(name string) response.R {
		t.Helper()
		return kernelContractPost(t, router, "", "/api/v1/user/login", `{"username":"`+name+`","password":"alice-pass"}`)
	}
	id := create(`{"username":"alcie","password":"alice-pass","subscriptionIds":[1]}`)
	forward := model.Forward{UserID: id, UserName: "alcie", Name: "f", TunnelID: 1, RemoteAddr: "198.51.100.1:80", Status: 1}
	grant := model.UserTunnel{UserID: id, TunnelID: 1}
	for _, row := range []interface{}{
		&forward, &grant, &model.Passkey{ID: "key", UserID: id}, &model.UserGithub{UserID: id, GithubID: 5}, &model.UserGroupUser{UserID: id, UserGroupID: 1},
		&model.UserQuota{UserID: id}, &model.MonitorPermission{UserID: id}, &model.StatisticsFlow{UserID: id},
	} {
		if err := r.DB().Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := r.DB().Create(&model.GroupPermissionGrant{UserTunnelID: grant.ID}).Error; err != nil {
		t.Fatal(err)
	}
	before, err := r.GetSubscription(1)
	if err != nil {
		t.Fatal(err)
	}
	session := login("alcie").Data.(map[string]interface{})["token"].(string)
	update := func(fields string) response.R {
		t.Helper()
		return post("member/update", `{"id":`+jsonInt64(id)+`,"enabled":true,`+fields+`}`)
	}
	if out := update(`"username":" al ","subscriptionIds":[1]`); out.Code == 0 {
		t.Fatal("too short a name accepted")
	}
	if out := update(`"username":"alice","subscriptionIds":[1]`); out.Code != 0 {
		t.Fatal(out)
	}
	if name := mustQueryString(t, r, "SELECT user_name FROM forward WHERE id = ?", forward.ID); name != "alice" {
		t.Fatalf("forward still shows %q", name)
	}
	if after, err := r.GetSubscription(1); err != nil || *after != *before {
		t.Fatal("renaming changed the subscription", err)
	}
	if out := kernelContractPost(t, router, session, "/api/v1/user/subscription/list", `{}`); out.Code != 401 {
		t.Fatal("the old name stays in the session", out)
	}
	if login("alcie").Code == 0 || login("alice").Code != 0 {
		t.Fatal("sign-in does not follow the new name")
	}

	remove := func(id int64) response.R {
		t.Helper()
		return post("member/delete", `{"id":`+jsonInt64(id)+`}`)
	}
	refused := func(reason string) {
		t.Helper()
		if out := remove(id); out.Code == 0 || !strings.Contains(out.Msg, reason) {
			t.Fatalf("deletion should be refused for %s: %+v", reason, out)
		}
	}
	refused("1 条订阅")
	if out := update(`"subscriptionIds":[]`); out.Code != 0 {
		t.Fatal(out)
	}
	policy := post("route-policy/save", `{"id":0,"name":"办公","memberIds":[`+jsonInt64(id)+`],"outboundId":0,"splitRules":[]}`)
	if policy.Code != 0 {
		t.Fatal(policy)
	}
	refused("策略「办公」")
	if out := post("route-policy/assign", `{"userId":`+jsonInt64(id)+`,"policyId":0,"confirmRemoval":false}`); out.Code != 0 {
		t.Fatal(out)
	}
	refused("1 条转发规则")
	if err := r.DeleteForwardCascade(forward.ID); err != nil {
		t.Fatal(err)
	}
	session = login("alice").Data.(map[string]interface{})["token"].(string)
	if out := remove(id); out.Code != 0 {
		t.Fatal(out)
	}
	for _, table := range []string{"passkey", "user_github", "user_tunnel", "user_group_user", "user_quota", "monitor_permission", "statistics_flow", "group_permission_grant"} {
		if left := mustQueryInt(t, r, "SELECT COUNT(*) FROM "+table); left != 0 {
			t.Errorf("%s keeps a row of the deleted account", table)
		}
	}
	if out := kernelContractPost(t, router, session, "/api/v1/user/subscription/list", `{}`); out.Code != 401 || login("alice").Code == 0 {
		t.Fatal("the deleted account can still sign in", out)
	}

	other := create(`{"username":"alice","password":"alice-pass","roleId":0}`)
	if out := remove(1); out.Code == 0 {
		t.Fatal("deleted the own account")
	}
	if err := r.DB().Exec("UPDATE user SET status = 0 WHERE id = 1").Error; err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteMember(other); err == nil || !strings.Contains(err.Error(), "至少保留一名") {
		t.Fatalf("deleted the last administrator: %v", err)
	}
	seedContractUser(t, r, 70, "legacy", 1, 1)
	if err := r.DeleteMember(70); err == nil {
		t.Fatal("deleted an account that is not in the list")
	}
}
