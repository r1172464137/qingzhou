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
