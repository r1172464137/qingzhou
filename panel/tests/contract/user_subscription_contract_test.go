package contract_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go-backend/internal/security"
	"go-backend/internal/store/model"
)

func TestUserSubscriptionsContract(t *testing.T) {
	const secret = "contract-jwt-secret"
	router, r := setupContractRouter(t, secret)
	admin := mustAdminToken(t, secret)
	groupID := saveNodeGroup(t, router, admin, `{"name":"共用节点","sourceAll":true}`)
	hash, err := security.HashPassword("member-pass")
	if err != nil {
		t.Fatal(err)
	}
	create := func(name string) (string, model.Subscription) {
		t.Helper()
		id, err := r.CreateUser(name, hash, 2, 0, 0, 0, 0, 1, 0, time.Now().UnixMilli()-1000)
		if err != nil {
			t.Fatal(err)
		}
		out := kernelContractPost(t, router, "", "/api/v1/user/login", `{"username":"`+name+`","password":"member-pass"}`)
		if out.Code != 0 {
			t.Fatalf("member login: %+v", out)
		}
		token := out.Data.(map[string]interface{})["token"].(string)
		saved := kernelContractPost(t, router, admin, "/api/v1/subscription/save", `{"name":"`+name+`","groupIds":[`+jsonInt64(groupID)+`],"remark":"private","resetDay":1,"trafficLimit":1000}`)
		if saved.Code != 0 {
			t.Fatal(saved)
		}
		subID := int64(saved.Data.(map[string]interface{})["id"].(float64))
		if err := r.AssignUserSubscriptions(id, []int64{subID}); err != nil {
			t.Fatal(err)
		}
		sub, err := r.GetSubscription(subID)
		if err != nil {
			t.Fatal(err)
		}
		return token, *sub
	}
	alice, a := create("alice")
	bob, b := create("bob")
	const mine = "/api/v1/user/subscription/"
	for _, path := range []string{"member/list", "member/create", "member/update", "member/delete", "subscription/list", "subscription/save", "subscription/reset", "subscription/traffic", "config/get", "node/list", "user/passkey/list", "route-policy/list", "route-policy/save", "route-policy/delete"} {
		res := kernelContractPost(t, router, alice, "/api/v1/"+path, `{}`)
		if res.Code != 403 {
			t.Fatalf("%s should be admin-only: %+v", path, res)
		}
	}
	ws := httptest.NewRecorder()
	router.ServeHTTP(ws, httptest.NewRequest(http.MethodGet, "/system-info?type=0&secret="+alice, nil))
	if ws.Code != http.StatusForbidden {
		t.Fatalf("member websocket: %d", ws.Code)
	}
	for token, sub := range map[string]model.Subscription{alice: a, bob: b} {
		list := kernelContractPost(t, router, token, mine+"list", `{"userId":1}`)
		data, _ := json.Marshal(list.Data)
		var views []struct {
			Name, Path, Status string
			NextResetTime      int64
		}
		if list.Code != 0 || json.Unmarshal(data, &views) != nil || len(views) != 1 || views[0].Name != sub.Name || views[0].Status != "ok" || views[0].NextResetTime <= time.Now().UnixMilli() || !strings.HasSuffix(views[0].Path, sub.Token) {
			t.Fatalf("personal view: %+v", list)
		}
		for _, field := range []string{"options", "groupIds", "remark", "userId", "password", "uuid", "token"} {
			if strings.Contains(string(data), `"`+field+`":`) {
				t.Fatalf("leaked %s", field)
			}
		}
	}
	body := func(id int64) string { return `{"id":` + jsonInt64(id) + `}` }
	for _, action := range []string{"traffic", "reset"} {
		other := kernelContractPost(t, router, alice, mine+action, body(b.ID))
		missing := kernelContractPost(t, router, alice, mine+action, body(99999))
		if other.Code == 0 || other.Code != missing.Code || other.Msg != missing.Msg {
			t.Fatalf("foreign %s: %+v", action, other)
		}
		own := kernelContractPost(t, router, alice, mine+action, body(a.ID))
		if own.Code != 0 {
			t.Fatalf("own %s: %+v", action, own)
		}
	}
	changed, err := r.GetSubscription(a.ID)
	if err != nil || changed.Token == a.Token || changed.UUID == a.UUID || changed.Password == a.Password || changed.UserID != a.UserID {
		t.Fatal("personal credentials did not rotate", err)
	}
	old := httptest.NewRecorder()
	router.ServeHTTP(old, httptest.NewRequest(http.MethodGet, "/api/v1/open_api/sub/"+a.Token, nil))
	if old.Code != http.StatusNotFound {
		t.Fatalf("old subscription returned %d", old.Code)
	}
	unchanged, err := r.GetSubscription(b.ID)
	if err != nil || *unchanged != b {
		t.Fatal("other subscription changed", err)
	}
	pwd := kernelContractPost(t, router, alice, "/api/v1/user/updatePassword", `{"newUsername":"alice","currentPassword":"member-pass","newPassword":"changed-password","confirmPassword":"changed-password"}`)
	if pwd.Code != 0 || kernelContractPost(t, router, alice, mine+"list", `{}`).Code != 401 {
		t.Fatal("member password change must invalidate old token", pwd)
	}
}

// Tools that ask with name and password get the sum of a member's subscriptions.
func TestUsageQueryAddsUpSubscriptions(t *testing.T) {
	router, r := setupContractRouter(t, "contract-jwt-secret")
	seedContractUser(t, r, 70, "alice", 2, 1)
	check := func(want string) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/open_api/sub_store", strings.NewReader(`{"user":"alice","pwd":"contract-pass"}`)))
		if w.Body.String() != want || w.Header().Get("subscription-userinfo") != want {
			t.Fatalf("usage = %q, want %q", w.Body.String(), want)
		}
	}
	add := func(s model.Subscription) {
		t.Helper()
		s.UserID, s.Token = 70, s.Name
		if err := r.SaveSubscription(&s); err != nil {
			t.Fatal(err)
		}
	}
	check("upload=0; download=0; total=0; expire=0")
	add(model.Subscription{Name: "phone", UploadBytes: 1, DownloadBytes: 20, TrafficLimit: 100})
	check("upload=1; download=20; total=100; expire=0")
	add(model.Subscription{Name: "laptop", UploadBytes: 2, DownloadBytes: 30, TrafficLimit: 200, ExpireTime: 9_000_000})
	add(model.Subscription{Name: "tablet", UploadBytes: 3, TrafficLimit: 300, ExpireTime: 5_000_000})
	check("upload=6; download=50; total=600; expire=5000")
	add(model.Subscription{Name: "unlimited"})
	check("upload=6; download=50; total=0; expire=5000")
}
