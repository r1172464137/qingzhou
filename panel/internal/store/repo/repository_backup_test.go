package repo

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/security"
	"go-backend/internal/store/model"
)

func TestMemberBackupAssignments(t *testing.T) {
	source, err := Open(filepath.Join(t.TempDir(), "source.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	dest, err := Open(filepath.Join(t.TempDir(), "dest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()
	alice := Member{Username: "alice", RoleID: auth.RoleMember, Enabled: true, SubscriptionIDs: []int64{1}}
	changed, err := source.SaveMember(&alice, "member-password", nil)
	if err != nil {
		t.Fatal(err)
	}
	policy := model.RoutePolicy{Name: "default", SplitRules: "[]", MemberIDs: []int64{alice.ID}}
	if err := source.SaveRoutePolicy(&policy); err != nil {
		t.Fatal(err)
	}
	full, err := source.ExportAll()
	if err != nil {
		t.Fatal(err)
	}
	partial, err := source.ExportPartial([]string{"inbounds"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dest.Import(full, []string{"inbounds"}); err == nil {
		t.Fatal("restored assignments for a missing member")
	}
	bob := Member{Username: "bob", RoleID: auth.RoleMember, Enabled: true}
	if _, err := dest.SaveMember(&bob, "member-password", nil); err != nil || bob.ID != alice.ID {
		t.Fatalf("create a different member with the same id: %+v, %v", bob, err)
	}
	partial.Inbounds.RoutePolicies = nil
	if _, err := dest.Import(partial, []string{"inbounds"}); err == nil {
		t.Fatal("restored Alice's subscription for Bob")
	}
	if _, err := dest.Import(full, []string{"users", "inbounds"}); err != nil {
		t.Fatal(err)
	}
	if _, err := dest.Import(partial, []string{"inbounds"}); err != nil {
		t.Fatal(err)
	}
	if _, err := dest.Import(full, []string{"users"}); err != nil {
		t.Fatal(err)
	}
	full.Users[1].Status = 0
	if _, err := dest.Import(full, []string{"users"}); err == nil {
		t.Fatal("disabled a member without revoking the assigned credentials")
	}
	full.Users[1].Status = 1
	full.Users[1].User = "charlie"
	if _, err := dest.Import(full, []string{"users"}); err == nil {
		t.Fatal("replaced an assigned member with a different account")
	}
	user, err := dest.GetUserByID(alice.ID)
	if err != nil || user == nil || user.User != alice.Username || user.Status != 1 {
		t.Fatalf("wrong restored member: %+v, %v", user, err)
	}
	subs, err := dest.ListUserSubscriptions(alice.ID)
	if err != nil || len(subs) != 1 || subs[0].Token != changed[0].Token {
		t.Fatalf("wrong restored subscriptions: %+v, %v", subs, err)
	}
	policies, err := dest.ListRoutePolicies()
	if err != nil || len(policies) != 1 || len(policies[0].MemberIDs) != 1 || policies[0].MemberIDs[0] != alice.ID {
		t.Fatalf("wrong restored policy: %+v, %v", policies, err)
	}
}

func TestRestoreTeamRoutesAndOwnership(t *testing.T) {
	source, err := Open(filepath.Join(t.TempDir(), "original.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	now := time.Now().UnixMilli()
	sub := newDefaultSubscription(randomToken(), "{}", now)
	sub.UserID = 1
	sub.Enabled = 0
	if err := source.CommitSubscription(model.Subscription{}, &sub, false, now); err != nil {
		t.Fatal(err)
	}
	policy := model.RoutePolicy{Name: "自用", MemberIDs: []int64{1}, SplitRules: `[{"ips":["192.0.2.7"],"action":"block"},{"geosite":["test-custom"],"action":"direct","inboundScope":"selected","inboundIds":[11]}]`}
	if err := source.SaveRoutePolicy(&policy); err != nil {
		t.Fatal(err)
	}
	backup, err := source.ExportAll()
	if err != nil {
		t.Fatal(err)
	}
	backup.Inbounds.Kernels = []model.KernelBackup{{ID: 9, NodeID: 1, KernelType: "xray", Enabled: 0}}
	backup.Inbounds.Inbounds = []model.InboundBackup{
		{ID: 11, NodeID: 1, KernelID: 9, Protocol: "vless", Name: "暂停", Enabled: 0, Port: 2001},
		{ID: 12, NodeID: 1, KernelID: 9, Protocol: "vless", Name: "出口", Enabled: 1, Port: 2002},
	}
	dst, err := Open(filepath.Join(t.TempDir(), "restored.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	parts := []string{"users", "inbounds"}
	if _, err := dst.Import(backup, parts); err != nil {
		t.Fatal(err)
	}
	restored, err := dst.ListUserSubscriptions(1)
	if err != nil || len(restored) != 1 || restored[0].ID != sub.ID || restored[0].Token != sub.Token || restored[0].MemberSince != now || restored[0].Enabled != 0 {
		t.Fatalf("restored administrator subscription = %+v, %v", restored, err)
	}
	in, err := dst.GetNodeInbound(11)
	if err != nil || in == nil || in.Enabled != 0 {
		t.Fatalf("restored inbound = %+v, %v", in, err)
	}
	k, err := dst.GetNodeKernel(9)
	if err != nil || k == nil || k.Enabled != 0 || k.CheckPending != 1 {
		t.Fatalf("restored kernel = %+v, %v", k, err)
	}
	policies, err := dst.ListRoutePolicies()
	if err != nil || len(policies) != 1 || !strings.Contains(policies[0].SplitRules, "192.0.2.7/32") || strings.Contains(policies[0].SplitRules, "disabled") {
		t.Fatalf("legacy rule not normalized as enabled: %+v, %v", policies, err)
	}
	backup.Inbounds.RoutePolicies = append(backup.Inbounds.RoutePolicies, model.RoutePolicy{ID: 22, Name: "重复", MemberIDs: []int64{1}, SplitRules: "[]"})
	if _, err := dst.Import(backup, parts); err == nil || !strings.Contains(err.Error(), "重复分配") {
		t.Fatalf("ownership conflict accepted: %v", err)
	}
	backup.Inbounds.RoutePolicies = backup.Inbounds.RoutePolicies[:1]
	backup.Inbounds.Inbounds[0].OutboundID = 12
	backup.Inbounds.Inbounds[1].OutboundID = 11
	if _, err := dst.Import(backup, parts); err == nil || !strings.Contains(err.Error(), "循环") {
		t.Fatalf("restored chain cycle: %v", err)
	}
	in, err = dst.GetNodeInbound(11)
	if err != nil || in == nil || in.OutboundID != 0 {
		t.Fatal("failed restore did not roll back")
	}
}

func TestRestoreRejectsRotatedUnassignedLink(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	backup, err := r.ExportAll()
	if err != nil {
		t.Fatal(err)
	}
	sub, err := r.GetSubscription(1)
	if err != nil || sub.UserID != 0 {
		t.Fatal("expected an unassigned subscription", err)
	}
	previous := sub.Token
	if err := r.ResetSubscriptionCredentials(sub, true); err != nil {
		t.Fatal(err)
	}
	backup.Nodes = []model.NodeBackup{{ID: 94, Name: "rollback"}}
	if _, err := r.Import(backup, []string{"nodes", "inbounds"}); err == nil || !strings.Contains(err.Error(), "已换发") {
		t.Fatalf("restore accepted a revoked link: %v", err)
	}
	if old, err := r.GetSubscriptionByToken(previous); err != nil || old != nil {
		t.Fatal("revoked link returned after merge", err)
	}
	if current, err := r.GetSubscriptionByToken(sub.Token); err != nil || current == nil || current.ID != sub.ID {
		t.Fatal("replacement link was lost", err)
	}
	var count int64
	if err := r.DB().Model(&model.Node{}).Where("id = 94").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("failed import did not roll back the server", err)
	}
}

func TestSubscriptionCounterRecovery(t *testing.T) {
	testSubscriptionCounterRecovery(t, func(t *testing.T) *Repository {
		r, err := Open(filepath.Join(t.TempDir(), "meter.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.Close() })
		return r
	})
}

func TestPostgresSubscriptionCounterRecovery(t *testing.T) {
	testSubscriptionCounterRecovery(t, openTrafficPostgresTest)
}

func testSubscriptionCounterRecovery(t *testing.T, open func(*testing.T) *Repository) {
	source, dest := open(t), open(t)
	noNodes, err := source.ExportPartial([]string{"inbounds"})
	if err != nil {
		t.Fatal(err)
	}
	noNodes.Inbounds.Subscriptions[0].Counters = nil
	if imported, err := source.Import(noNodes, []string{"inbounds"}); err != nil || imported.SubscriptionsRebased != 0 {
		t.Fatalf("no server to rebase: %+v, %v", imported, err)
	}
	if err := source.DB().Create(&model.Node{ID: 10, Name: "meter", Secret: "secret"}).Error; err != nil {
		t.Fatal(err)
	}
	const now = int64(1720000000000)
	report := func(r *Repository, sub, node int64, epoch, dir string, n int64) {
		t.Helper()
		sample := SubscriptionCounterSample{SubscriptionID: sub, Direction: dir, Bytes: n}
		if err := r.ApplySubscriptionCounterSamples(node, epoch, []SubscriptionCounterSample{sample}, now); err != nil {
			t.Fatal(err)
		}
	}
	check := func(r *Repository, id, up, down int64) {
		t.Helper()
		s, err := r.GetSubscription(id)
		if err != nil || s == nil || s.UploadBytes != up || s.DownloadBytes != down {
			t.Fatalf("subscription #%d: want %d/%d, got %+v, %v", id, up, down, s, err)
		}
	}
	empty := newDefaultSubscription(randomToken(), "{}", now)
	if err := source.SaveSubscription(&empty); err != nil {
		t.Fatal(err)
	}
	report(source, 1, 10, "a", "up", 100)
	report(source, 1, 10, "a", "down", 15)
	backup, err := source.ExportAll()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(backup)
	if err != nil {
		t.Fatal(err)
	}
	var restored model.BackupData
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	// The destination has a #1 of its own, so the restored one gets another number.
	report(dest, 1, 10, "z", "up", 70)
	types := []string{"nodes", "inbounds"}
	result, err := dest.Import(&restored, types)
	if err != nil || result.SubscriptionsImported != 2 || result.SubscriptionsRebased != 0 {
		t.Fatal("restore", result, err)
	}
	sub, err := dest.GetSubscriptionByToken(restored.Inbounds.Subscriptions[0].Token)
	if err != nil || sub == nil || sub.ID == 1 {
		t.Fatal("missing remapped subscription", err)
	}
	// What the server still counts under #1 is not for the #1 here.
	report(dest, 1, 10, "a", "up", 104)
	check(dest, 1, 70, 0)
	report(dest, 1, 10, "a", "up", 114)
	check(dest, 1, 80, 0)
	// It counts the new number from zero.
	report(dest, sub.ID, 10, "a", "up", 10)
	report(dest, sub.ID, 10, "a", "up", 10)
	report(dest, sub.ID, 10, "a", "down", 3)
	check(dest, sub.ID, 110, 18)
	report(dest, empty.ID, 10, "a", "up", 7)
	check(dest, empty.ID, 7, 0)
	// A number that was used after the backup, given out again.
	report(dest, 60, 10, "a", "up", 500)
	next := newDefaultSubscription(randomToken(), "{}", now)
	next.ID = 60
	if err := dest.DB().Create(&next).Error; err != nil {
		t.Fatal(err)
	}
	report(dest, 60, 10, "a", "up", 505)
	check(dest, 60, 5, 0)
	report(dest, sub.ID, 10, "b", "up", 10)
	report(dest, sub.ID, 11, "b", "up", 6)
	check(dest, sub.ID, 126, 18)

	report(source, 1, 10, "a", "up", 110)
	partial, err := source.ExportPartial([]string{"inbounds"})
	if err != nil {
		t.Fatal(err)
	}
	report(source, 1, 10, "a", "up", 140)
	if _, err := source.Import(partial, []string{"inbounds"}); err != nil {
		t.Fatal(err)
	}
	report(source, 1, 10, "a", "up", 150)
	check(source, 1, 150, 15)

	restored.Inbounds.Subscriptions[0].Counters = nil // Legacy file without readings.
	result, err = source.Import(&restored, types)
	if err != nil || result.SubscriptionsRebased != 1 {
		t.Fatalf("legacy restore: %+v, %v", result, err)
	}
	if meters, err := source.SubscriptionMeters(0); err != nil || len(meters) != 0 {
		t.Fatal("pending readings must not count as reports", err)
	}
	report(source, 1, 10, "a", "up", 170)
	report(source, 1, 10, "a", "down", 60)
	check(source, 1, 100, 15)
	report(source, 1, 10, "a", "up", 175)
	report(source, 1, 10, "a", "down", 62)
	check(source, 1, 105, 17)
	partial.Inbounds.Subscriptions[0].Counters[0].Bytes = -1
	if _, err := source.Import(partial, []string{"inbounds"}); err == nil {
		t.Fatal("invalid reading accepted")
	}
	report(source, 1, 10, "a", "up", 180)
	check(source, 1, 110, 17)
}

func TestSeedDataDefaultAdminUsesBcrypt(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "seed.db"))
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	defer r.Close()

	admin, err := r.GetUserByUsername("admin_user")
	if err != nil {
		t.Fatalf("get admin user: %v", err)
	}
	if admin == nil {
		t.Fatal("expected seeded admin user")
	}
	if security.IsLegacyPasswordHash(admin.Pwd) {
		t.Fatalf("seeded admin password is legacy MD5: %q", admin.Pwd)
	}
	if ok, legacy := security.VerifyPassword(admin.Pwd, "admin_user"); !ok || legacy {
		t.Fatalf("VerifyPassword() = (%v,%v), want (true,false)", ok, legacy)
	}
}

func TestBackupRoundTripsTunnelProbeTarget(t *testing.T) {
	source, err := Open(filepath.Join(t.TempDir(), "source.db"))
	if err != nil {
		t.Fatalf("open source repo: %v", err)
	}
	defer source.Close()

	now := time.Now().UnixMilli()
	if err := source.DB().Exec(`
		INSERT INTO tunnel(id, name, traffic_ratio, type, protocol, flow, created_time, updated_time, status, in_ip, inx, probe_target_host, probe_target_port)
		VALUES(20, 'backup-target', 1, 2, 'tls', 1, ?, ?, 1, '', 1, 'speed.example.com', 8443)
	`, now, now).Error; err != nil {
		t.Fatalf("insert source tunnel: %v", err)
	}

	backup, err := source.ExportAll()
	if err != nil {
		t.Fatalf("export backup: %v", err)
	}
	if len(backup.Tunnels) != 1 {
		t.Fatalf("expected one exported tunnel, got %d", len(backup.Tunnels))
	}
	if backup.Tunnels[0].ProbeTargetHost != "speed.example.com" || backup.Tunnels[0].ProbeTargetPort != 8443 {
		t.Fatalf("unexpected exported probe target: %+v", backup.Tunnels[0])
	}

	dest, err := Open(filepath.Join(t.TempDir(), "dest.db"))
	if err != nil {
		t.Fatalf("open dest repo: %v", err)
	}
	defer dest.Close()

	result, err := dest.Import(backup, []string{"tunnels"})
	if err != nil {
		t.Fatalf("import backup: %v", err)
	}
	if result.TunnelsImported != 1 {
		t.Fatalf("expected one imported tunnel, got %d", result.TunnelsImported)
	}

	items, err := dest.ListTunnels()
	if err != nil {
		t.Fatalf("list imported tunnels: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected one imported tunnel item, got %d", len(items))
	}
	if items[0]["probeTargetHost"] != "speed.example.com" || items[0]["probeTargetPort"] != 8443 {
		t.Fatalf("unexpected imported probe target: %+v", items[0])
	}
}

func TestBackupRoundTripsNodeNotificationOverrides(t *testing.T) {
	source, err := Open(filepath.Join(t.TempDir(), "source.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	const overrides = `{"latency_bad":false,"node_offline":true}`
	node := model.Node{Name: "custom-notify", Secret: "secret", ServerIP: "198.51.100.1", NotifyEvents: overrides}
	if err := source.DB().Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	backup, err := source.ExportAll()
	if err != nil || len(backup.Nodes) != 1 || backup.Nodes[0].NotifyEvents == nil || *backup.Nodes[0].NotifyEvents != overrides {
		t.Fatalf("exported nodes = %+v, %v", backup, err)
	}
	dest, err := Open(filepath.Join(t.TempDir(), "dest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()
	for i := 0; i < 2; i++ {
		if _, err := dest.Import(backup, []string{"nodes"}); err != nil {
			t.Fatal(err)
		}
		got, err := dest.GetNodeByID(node.ID)
		if err != nil || got == nil || got.NotifyEvents != overrides {
			t.Fatalf("import %d: node = %+v, %v", i, got, err)
		}
		// Importing over an existing record must restore the saved preferences too.
		if err := dest.DB().Model(&model.Node{}).Where("id = ?", node.ID).Update("notify_events", "").Error; err != nil {
			t.Fatal(err)
		}
	}
	// Backups made before per-server notifications keep the saved overrides.
	if err := dest.DB().Model(&model.Node{}).Where("id = ?", node.ID).Update("notify_events", overrides).Error; err != nil {
		t.Fatal(err)
	}
	backup.Nodes[0].NotifyEvents = nil
	if _, err := dest.Import(backup, []string{"nodes"}); err != nil {
		t.Fatal(err)
	}
	if got, err := dest.GetNodeByID(node.ID); err != nil || got == nil || got.NotifyEvents != overrides {
		t.Fatalf("legacy import: node = %+v, %v", got, err)
	}
}

func TestExportAllOmitsSensitiveConfigs(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "export.db"))
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	defer r.Close()

	seedConfig(t, r, "app_name", "QINGZHOU")
	seedConfig(t, r, "app_logo", "logo")
	seedConfig(t, r, "app_favicon", "favicon")
	seedConfig(t, r, "app_bg_image", "bg")
	seedConfig(t, r, "cloudflare_site_key", "site-key")
	seedConfig(t, r, "jwt_secret", "jwt-secret")
	seedConfig(t, r, "license_key", "license-secret")
	seedConfig(t, r, "license_expiry", "2030-01-02T00:00:00.000Z")
	seedConfig(t, r, "license_machine_id", "machine-id")
	seedConfig(t, r, "is_commercial", "true")
	seedConfig(t, r, "machine_fingerprint", "machine-fingerprint")
	seedConfig(t, r, "cloudflare_secret_key", "cloudflare-secret")

	for _, tc := range []struct {
		name   string
		export func() (*model.BackupData, error)
	}{
		{name: "ExportAll", export: r.ExportAll},
		{name: "ExportPartial", export: func() (*model.BackupData, error) { return r.ExportPartial([]string{"configs"}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backup, err := tc.export()
			if err != nil {
				t.Fatalf("export backup: %v", err)
			}
			if backup.Configs["app_name"] != "QINGZHOU" {
				t.Fatalf("expected public config in export, got %+v", backup.Configs)
			}
			if backup.Configs["cloudflare_site_key"] != "site-key" {
				t.Fatalf("expected public config in export, got %+v", backup.Configs)
			}
			for _, key := range []string{"jwt_secret", "license_key", "license_expiry", "license_machine_id", "is_commercial", "machine_fingerprint", "cloudflare_secret_key"} {
				if _, ok := backup.Configs[key]; ok {
					t.Fatalf("expected %s to be omitted from export, got %+v", key, backup.Configs)
				}
			}
		})
	}
}

func TestImportIgnoresSensitiveConfigs(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "import.db"))
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	defer r.Close()

	seedConfig(t, r, "app_name", "before")
	seedConfig(t, r, "jwt_secret", "jwt-before")
	seedConfig(t, r, "license_key", "license-before")
	seedConfig(t, r, "license_expiry", "expiry-before")
	seedConfig(t, r, "license_machine_id", "machine-before")
	seedConfig(t, r, "is_commercial", "true")
	seedConfig(t, r, "machine_fingerprint", "fingerprint-before")
	seedConfig(t, r, "cloudflare_secret_key", "cloudflare-before")

	backup := &model.BackupData{Configs: map[string]string{
		"app_name":              "after",
		"jwt_secret":            "jwt-after",
		"license_key":           "license-after",
		"license_expiry":        "expiry-after",
		"license_machine_id":    "machine-after",
		"is_commercial":         "false",
		"machine_fingerprint":   "fingerprint-after",
		"cloudflare_secret_key": "cloudflare-after",
	}}

	result, err := r.Import(backup, []string{"configs"})
	if err != nil {
		t.Fatalf("import backup: %v", err)
	}
	if result.ConfigsImported != 1 {
		t.Fatalf("expected one imported config, got %d", result.ConfigsImported)
	}

	assertConfigValue(t, r, "app_name", "after")
	assertConfigValue(t, r, "jwt_secret", "jwt-before")
	assertConfigValue(t, r, "license_key", "license-before")
	assertConfigValue(t, r, "license_expiry", "expiry-before")
	assertConfigValue(t, r, "license_machine_id", "machine-before")
	assertConfigValue(t, r, "is_commercial", "true")
	assertConfigValue(t, r, "machine_fingerprint", "fingerprint-before")
	assertConfigValue(t, r, "cloudflare_secret_key", "cloudflare-before")
}

func TestImportUsersDoesNotStoreLegacyMD5Passwords(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "legacy-user-import.db"))
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	defer r.Close()

	now := time.Now().UnixMilli()
	backup := &model.BackupData{
		Version: "1.0",
		Users: []model.UserBackup{{
			ID:            55,
			User:          "legacy-import-user",
			Pwd:           "3c85cdebade1c51cf64ca9f3c09d182d",
			RoleID:        1,
			ExpTime:       2727251700000,
			Flow:          99999,
			InFlow:        0,
			OutFlow:       0,
			FlowResetTime: 1,
			Num:           99999,
			CreatedTime:   now,
			UpdatedTime:   now,
			Status:        1,
		}},
	}

	result, err := r.Import(backup, []string{"users"})
	if err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	if result.UsersImported != 1 {
		t.Fatalf("UsersImported = %d, want 1", result.UsersImported)
	}

	user, err := r.GetUserByUsername("legacy-import-user")
	if err != nil {
		t.Fatalf("get imported user: %v", err)
	}
	if user == nil {
		t.Fatal("expected imported user")
	}
	if security.IsLegacyPasswordHash(user.Pwd) {
		t.Fatalf("imported password remained legacy MD5: %q", user.Pwd)
	}
	if ok, _ := security.VerifyPassword(user.Pwd, "admin_user"); ok {
		t.Fatal("legacy imported password should not remain usable")
	}
	if user.Status != 0 {
		t.Fatalf("legacy imported user status = %d, want disabled status 0", user.Status)
	}
	if user.PasswordChangedAt <= 0 {
		t.Fatalf("PasswordChangedAt = %d, want import revocation timestamp", user.PasswordChangedAt)
	}
}

func seedConfig(t *testing.T, r *Repository, name, value string) {
	t.Helper()
	if err := r.DB().Exec(`
		INSERT INTO vite_config(name, value, time)
		VALUES(?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET value = excluded.value, time = excluded.time
	`, name, value, time.Now().UnixMilli()).Error; err != nil {
		t.Fatalf("seed config %s: %v", name, err)
	}
}

func assertConfigValue(t *testing.T, r *Repository, name, want string) {
	t.Helper()
	cfg, err := r.GetConfigByName(name)
	if err != nil {
		t.Fatalf("get config %s: %v", name, err)
	}
	if cfg == nil || cfg.Value != want {
		t.Fatalf("expected config %s=%q, got %+v", name, want, cfg)
	}
}

func TestSeedDataPreservesCustomAppName(t *testing.T) {
	for _, old := range []string{"青舟", "My Panel", "青舟家庭"} {
		want := old
		path := filepath.Join(t.TempDir(), "rename.db")
		r, err := Open(path)
		if err != nil {
			t.Fatalf("open repo: %v", err)
		}
		assertConfigValue(t, r, "app_name", "青舟")
		backup := &model.BackupData{Configs: map[string]string{"app_name": old}}
		if _, err := r.Import(backup, []string{"configs"}); err != nil {
			t.Fatal(err)
		}
		assertConfigValue(t, r, "app_name", want)
		seedConfig(t, r, "app_name", old)
		r.Close()

		// Reopening runs the seed again, as a panel upgrade does.
		r, err = Open(path)
		if err != nil {
			t.Fatalf("reopen repo: %v", err)
		}
		cfg, err := r.GetConfigByName("app_name")
		r.Close()
		if err != nil || cfg == nil || cfg.Value != want {
			t.Fatalf("app_name %q became %v (%v), want %q", old, cfg, err, want)
		}
	}
}

// A column added to one of these tables has to go into the backup or on this
// list; without it a restore silently drops the setting.
func TestBackupCarriesEverySetting(t *testing.T) {
	leftOut := map[string]string{
		// what the server or the panel finds out again by itself
		"Node.NftError": "", "Node.HostOS": "", "Node.HostKernel": "", "Node.HostArch": "", "Node.HostCPUName": "", "Node.HostVirtualization": "",
		"NodeKernel.InstalledVersion": "", "NodeKernel.Status": "", "NodeKernel.LastError": "", "NodeKernel.CheckPending": "", "NodeKernel.ConfigHash": "", "NodeKernel.AppliedHash": "",
		"RemoteSource.LastFetch": "", "RemoteSource.LastError": "", "RemoteSource.NodeCount": "", "RemoteSource.Userinfo": "",
		"SubscriptionTemplate.LastFetch": "", "SubscriptionTemplate.LastError": "", "Subscription.AppliedActive": "",
		// a reminder that was closed
		"Node.ExpiryReminderDismissed": "",
		// tells of a file on the server, which a restore does not change
		"Node.PreviousVersion": "",
		// set to the time of the restore, which ends old sessions
		"User.PasswordChangedAt": "",
		// part of its forward
		"ForwardPort.ID": "", "ForwardPort.ForwardID": "",
	}
	for _, pair := range [][2]any{
		{model.User{}, model.UserBackup{}}, {model.Node{}, model.NodeBackup{}}, {model.Tunnel{}, model.TunnelBackup{}},
		{model.ChainTunnel{}, model.ChainTunnelBackup{}}, {model.Forward{}, model.ForwardBackup{}}, {model.ForwardPort{}, model.ForwardPortBackup{}}, {model.UserTunnel{}, model.UserTunnelBackup{}},
		{model.SpeedLimit{}, model.SpeedLimitBackup{}}, {model.NodeKernel{}, model.KernelBackup{}}, {model.NodeInbound{}, model.InboundBackup{}},
		{model.NodeInboundRelay{}, model.InboundRelayBackup{}}, {model.Subscription{}, model.SubscriptionBackup{}}, {model.NodeGroup{}, model.NodeGroupBackup{}},
		{model.RemoteSource{}, model.RemoteSourceBackup{}}, {model.SubscriptionTemplate{}, model.TemplateBackup{}},
	} {
		table, backup := reflect.TypeOf(pair[0]), reflect.TypeOf(pair[1])
		for i := range table.NumField() {
			name := table.Field(i).Name
			if _, ok := leftOut[table.Name()+"."+name]; ok || name == "UpdatedTime" {
				continue
			}
			if _, ok := backup.FieldByNameFunc(func(s string) bool { return strings.EqualFold(s, name) }); !ok {
				t.Errorf("%s.%s is not in the backup", table.Name(), name)
			}
		}
	}
}

func TestBackupRestoresLimitsAndAddresses(t *testing.T) {
	open := func(name string) *Repository {
		r, err := Open(filepath.Join(t.TempDir(), name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Close() })
		return r
	}
	fill := func(r *Repository, conns int, address, mode, points string) {
		ip := sql.NullString{String: address, Valid: address != ""}
		for _, row := range []any{
			&model.User{ID: 5, User: "forwarder", Pwd: "$2a$10$x", RoleID: 1, Status: 1, MaxConn: conns},
			&model.Node{ID: 3, Name: "server", Secret: "s", ServerIP: "192.0.2.3", ExtraIPs: ip, Port: "1000-2000", Status: 1, ForwardMode: mode, LatencyTargets: points},
			&model.Tunnel{ID: 4, Name: "tunnel", TrafficRatio: 1, Type: 2, Protocol: "tls", Flow: 1, Status: 1, EntryAddress: address},
			&model.ChainTunnel{ID: 6, TunnelID: 4, ChainType: "3", NodeID: 3, ConnectIP: ip},
			&model.Forward{ID: 7, UserID: 5, UserName: "forwarder", Name: "forward", TunnelID: 4, RemoteAddr: "192.0.2.9:80", Strategy: "fifo", Status: 1, MaxConn: conns},
			&model.ForwardPort{ForwardID: 7, NodeID: 3, Port: 1500, InIP: ip},
		} {
			if err := r.DB().Save(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(r *Repository, conns int, address, mode, points string) {
		t.Helper()
		var u model.User
		var n model.Node
		var tun model.Tunnel
		var c model.ChainTunnel
		var f model.Forward
		for id, row := range map[int64]any{5: &u, 3: &n, 4: &tun, 6: &c, 7: &f} {
			if err := r.DB().First(row, id).Error; err != nil {
				t.Fatal(err)
			}
		}
		var ports []model.ForwardPort
		if err := r.DB().Where("forward_id = 7").Find(&ports).Error; err != nil || len(ports) != 1 {
			t.Fatal("ports of the forward:", ports, err)
		}
		if u.MaxConn != conns || f.MaxConn != conns || tun.EntryAddress != address || c.ConnectIP.String != address || n.ExtraIPs.String != address || ports[0].InIP.String != address || n.ForwardMode != mode || n.LatencyTargets != points {
			t.Fatalf("got user %d, forward %d, addresses %q %q %q %q, mode %q, points %q", u.MaxConn, f.MaxConn, tun.EntryAddress, c.ConnectIP.String, n.ExtraIPs.String, ports[0].InIP.String, n.ForwardMode, n.LatencyTargets)
		}
	}
	types := []string{"users", "nodes", "tunnels", "forwards"}
	source := open("source.db")
	fill(source, 50, "10.0.0.3", "nftables", `["a"]`)
	backup, err := source.ExportPartial(types)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(backup)
	if err != nil {
		t.Fatal(err)
	}
	restore := func(r *Repository, raw []byte) {
		t.Helper()
		var b model.BackupData
		if err := json.Unmarshal(raw, &b); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Import(&b, types); err != nil {
			t.Fatal(err)
		}
	}
	fresh := open("fresh.db")
	restore(fresh, raw)
	check(fresh, 50, "10.0.0.3", "nftables", `["a"]`)

	// On a panel that has the server, its forwards keep running the way they do.
	used := open("used.db")
	fill(used, 9, "10.0.0.9", "agent", "")
	restore(used, raw)
	check(used, 50, "10.0.0.3", "agent", `["a"]`)

	// A backup from before these were saved leaves them alone.
	old := open("old.db")
	fill(old, 9, "10.0.0.9", "agent", `["b"]`)
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	drop := func(list any, keys ...string) {
		for _, item := range list.([]any) {
			for _, key := range keys {
				if _, ok := item.(map[string]any)[key]; !ok {
					t.Fatalf("%s is not exported", key)
				}
				delete(item.(map[string]any), key)
			}
		}
	}
	drop(fields["nodes"], "forwardMode", "latencyTargets", "extraIPs")
	drop(fields["forwards"], "maxConn")
	for _, forward := range fields["forwards"].([]any) {
		drop(forward.(map[string]any)["forwardPorts"], "inIp")
	}
	for _, tunnel := range fields["tunnels"].([]any) {
		drop(tunnel.(map[string]any)["chainTunnels"], "connectIp")
	}
	drop(fields["tunnels"], "entryAddress")
	drop(fields["users"], "maxConn")
	raw, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	restore(old, raw)
	check(old, 9, "10.0.0.9", "agent", `["b"]`)
}

// The panel has gone on working since the backup was made.
func TestRestoreOnTheRunningPanel(t *testing.T) {
	r := openBackupTest(t)
	create := func(rows ...any) {
		t.Helper()
		for _, row := range rows {
			if err := r.DB().Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	hop := func(id, node, port int64) *model.ChainTunnel {
		return &model.ChainTunnel{ID: id, TunnelID: 4, ChainType: "3", NodeID: node, Port: sql.NullInt64{Int64: port, Valid: true}}
	}
	use := func(bytes int64) {
		t.Helper()
		sample := []SubscriptionCounterSample{{SubscriptionID: 1, Direction: "up", Bytes: bytes}}
		if err := r.ApplySubscriptionCounterSamples(1, "a", sample, time.Now().UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	create(
		&model.Node{ID: 1, Name: "here", Secret: "1", Status: 1}, &model.Node{ID: 2, Name: "gone", Secret: "2", Status: 1},
		&model.Node{ID: 3, Name: "shared", Secret: "3", Status: 1, IsRemote: 1},
		&model.Tunnel{ID: 4, Name: "tunnel", Type: 2, Status: 1}, hop(5, 1, 3000), hop(6, 2, 3001),
		&model.NodeKernel{ID: 7, NodeID: 1, KernelType: "xray"},
		&model.NodeInbound{ID: 8, NodeID: 1, KernelID: 7, Name: "old", Protocol: "vless", Port: 443, Enabled: 1},
	)
	use(100)
	backup, err := r.ExportAll()
	if err != nil {
		t.Fatal(err)
	}

	use(130)
	for _, change := range []string{
		"UPDATE node SET status = 0 WHERE id = 1", "DELETE FROM node WHERE id > 1",
		"DELETE FROM chain_tunnel", "DELETE FROM node_inbound",
	} {
		if err := r.DB().Exec(change).Error; err != nil {
			t.Fatal(err)
		}
	}
	create(hop(9, 1, 4000), hop(10, 2, 4001))
	successor := &model.NodeInbound{ID: 11, NodeID: 1, KernelID: 7, Name: "new", Protocol: "vless", Port: 443, Enabled: 1}
	create(successor)
	types := []string{"nodes", "tunnels", "inbounds"}
	if _, err := r.Import(backup, types); err == nil || !strings.Contains(err.Error(), "「old」和现有节点「new」") {
		t.Fatalf("two nodes on one port: %v", err)
	}
	if err := r.DB().Model(successor).Update("enabled", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := r.Import(backup, types); err != nil {
		t.Fatal(err)
	}

	var hops []model.ChainTunnel
	if err := r.DB().Order("id").Find(&hops).Error; err != nil || len(hops) != 2 || hops[0].Port.Int64 != 3000 || hops[1].Port.Int64 != 3001 {
		t.Errorf("hops: %+v, %v", hops, err)
	}
	// Whether an agent is connected is not up to the backup.
	for id, want := range map[int64]int{1: 0, 2: 0, 3: 1} {
		if n, err := r.GetNodeByID(id); err != nil || n == nil || n.Status != want {
			t.Errorf("server %d: %+v, %v; want status %d", id, n, err, want)
		}
	}
	// Neither lost nor booked again.
	use(135)
	sub, err := r.GetSubscription(1)
	if err != nil {
		t.Fatal(err)
	}
	history, err := r.ListSubscriptionTraffic(1, 0)
	if err != nil {
		t.Fatal(err)
	}
	var booked int64
	for _, row := range history {
		booked += row.UploadBytes
	}
	if sub.UploadBytes != 135 || booked != 135 {
		t.Errorf("used %d, in the history %d; want 135", sub.UploadBytes, booked)
	}
}

// The usual move: the servers keep running and report to a new panel, which
// has the backup and by now a member of its own.
func TestFirstReportToARestoredPanel(t *testing.T) {
	old, r := openBackupTest(t), openBackupTest(t)
	now := time.Now().UnixMilli()
	if err := old.DB().Create(&model.Node{ID: 10, Name: "server", Secret: "secret"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := old.ApplySubscriptionCounterSamples(10, "a", []SubscriptionCounterSample{{SubscriptionID: 1, Direction: "up", Bytes: 100}}, now); err != nil {
		t.Fatal(err)
	}
	add := func(r *Repository) int64 {
		t.Helper()
		sub := newDefaultSubscription(randomToken(), "{}", time.Now().UnixMilli())
		if err := r.SaveSubscription(&sub); err != nil {
			t.Fatal(err)
		}
		return sub.ID
	}
	unused := add(old)
	backup, err := old.ExportAll()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Import(backup, []string{"nodes", "inbounds"}); err != nil {
		t.Fatal(err)
	}
	moved, err := r.GetSubscriptionByToken(backup.Inbounds.Subscriptions[0].Token)
	if err != nil || moved == nil || moved.ID == 1 {
		t.Fatalf("the first link of both panels has number 1: %+v, %v", moved, err)
	}
	member := add(r)

	report := func(bytes map[int64]int64) {
		t.Helper()
		var samples []SubscriptionCounterSample
		for id, n := range bytes {
			samples = append(samples, SubscriptionCounterSample{SubscriptionID: id, Direction: "up", Bytes: n})
		}
		sequence, err := r.NextCounterSnapshot(10, "kernel")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.ApplyCounterSnapshot(10, "kernel", sequence, "a", func(tx *Repository) error {
			if err := tx.StartCounters(10, "a", samples, nil, now); err != nil {
				return err
			}
			return tx.ApplySubscriptionCounterSamples(10, "a", samples, now)
		}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want map[int64]int64) {
		t.Helper()
		for id, bytes := range want {
			if s, err := r.GetSubscription(id); err != nil || s == nil || s.UploadBytes != bytes {
				t.Errorf("subscription #%d: want %d, got %+v, %v", id, bytes, s, err)
			}
		}
	}
	// The old panel had given the member's number to somebody, too.
	report(map[int64]int64{1: 130, unused: 7, moved.ID: 0, member: 60})
	check(map[int64]int64{1: 0, unused: 7, moved.ID: 100, member: 0})
	report(map[int64]int64{1: 135, unused: 9, moved.ID: 4, member: 61})
	check(map[int64]int64{1: 5, unused: 9, moved.ID: 104, member: 1})
}

func openBackupTest(t *testing.T) *Repository {
	t.Helper()
	r, err := Open(filepath.Join(t.TempDir(), "backup.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func TestBackupCarriesServiceMonitors(t *testing.T) {
	open := func(name string) *Repository {
		t.Helper()
		r, err := Open(filepath.Join(t.TempDir(), name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.Close() })
		return r
	}
	source, dest := open("source.db"), open("dest.db")
	if err := source.db.Create(&model.Node{ID: 3, Name: "US", Secret: "s", ServerIP: "198.51.100.10", Port: "1000-2000"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, m := range []model.ServiceMonitor{
		{Name: "site", Type: "tcp", Target: "192.0.2.1:443", IntervalSec: 5, NodeID: 3, Enabled: 1},
		{Name: "paused", Type: "tcp", Target: "192.0.2.1:80", IntervalSec: 5},
		{Name: "of a deleted server", Type: "icmp", Target: "192.0.2.1", NodeID: 9, Enabled: 1},
	} {
		if err := source.CreateServiceMonitor(&m); err != nil {
			t.Fatal(err)
		}
	}
	// The same number, another check: it must stay.
	if err := dest.CreateServiceMonitor(&model.ServiceMonitor{Name: "own", Type: "tcp", Target: "192.0.2.9:22", Enabled: 1}); err != nil {
		t.Fatal(err)
	}
	backup, err := source.ExportPartial([]string{"nodes"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // once more changes nothing
		if _, err := dest.Import(backup, []string{"nodes"}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := dest.ListServiceMonitors()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, m := range list {
		got[m.Name] = m.Enabled
	}
	if len(list) != 3 || !reflect.DeepEqual(got, map[string]int{"own": 1, "site": 1, "paused": 0}) {
		t.Fatalf("%+v", list)
	}
}

// The links to GitHub are not in a backup: on a new panel nobody could sign in
// with password login switched off.
func TestRestoreKeepsPasswordLoginWithoutGithub(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for k, v := range map[string]string{"github_oauth_client_id": "id", "github_oauth_secret": "secret"} {
		if err := r.UpsertConfig(k, v, 1); err != nil {
			t.Fatal(err)
		}
	}
	backup := &model.BackupData{Version: "1.0", Configs: map[string]string{"github_login_enabled": "true", "admin_password_login_disabled": "true"}}
	restore := func() (kept, disabled bool) {
		t.Helper()
		result, err := r.Import(backup, []string{"configs"})
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := r.AdminLoginSettings()
		if err != nil {
			t.Fatal(err)
		}
		return result.PasswordLoginKept, cfg.PasswordDisabled
	}
	if kept, disabled := restore(); !kept || disabled {
		t.Fatal(kept, disabled)
	}
	if err := r.CreateUserGithub(&model.UserGithub{UserID: 1, GithubID: 7, Login: "owner"}); err != nil {
		t.Fatal(err)
	}
	if kept, disabled := restore(); kept || !disabled {
		t.Fatal(kept, disabled)
	}
}

func TestBackupCarriesPeerShares(t *testing.T) {
	testBackupCarriesPeerShares(t, openBackupTest)
}

func TestPostgresBackupCarriesPeerShares(t *testing.T) {
	testBackupCarriesPeerShares(t, openTrafficPostgresTest)
}

func testBackupCarriesPeerShares(t *testing.T, open func(*testing.T) *Repository) {
	source, dest := open(t), open(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(source.db.Create(&model.Node{ID: 3, Name: "US", Secret: "s", ServerIP: "198.51.100.10", Port: "1000-2000"}).Error)
	for _, s := range []model.PeerShare{
		{ID: 2, Name: "a", NodeID: 3, Token: "a", CurrentFlow: 400, IsActive: 1, StoppedTime: 5},
		{ID: 4, Name: "of a deleted server", NodeID: 9, Token: "c", IsActive: 1},
		{ID: 5, Name: "b", NodeID: 3, Token: "b"},
	} {
		must(createWithFlag(source.db, &s, "is_active", s.IsActive))
	}
	for _, line := range []model.PeerShareRuntime{
		{ID: 7, Role: "exit", ReservationID: "r7", ResourceKey: "k7"},
		{ID: 8, Role: "forward", ReservationID: "r8", ResourceKey: "k8"},
		{ID: 10, Role: "exit", ReservationID: "r10", ResourceKey: "released"},
	} {
		line.ShareID, line.NodeID = 2, 3
		must(source.db.Create(&line).Error)
	}
	must(source.MarkPeerShareRuntimeReleased(10, 1))
	must(dest.CreatePeerShare(&model.PeerShare{ID: 2, Name: "own", NodeID: 1, Token: "own", IsActive: 1}))

	exported, err := source.ExportPartial([]string{"nodes"})
	must(err)
	raw, err := json.Marshal(exported)
	must(err)
	if strings.Contains(string(raw), "stoppedTime") {
		t.Fatal("the stop time is up to the panel that restores")
	}
	var backup model.BackupData
	must(json.Unmarshal(raw, &backup))
	if len(backup.PeerShares) != 3 || !reflect.DeepEqual(backup.PeerShares[0].Lines, map[string]int64{"k7": 7}) {
		t.Fatalf("%+v", backup.PeerShares)
	}
	restore := func() (a *model.PeerShare) {
		t.Helper()
		_, err := dest.Import(&backup, []string{"nodes"})
		must(err)
		shares, err := dest.ListPeerShares()
		must(err)
		for i, s := range shares {
			switch s.Token {
			case "a":
				a = &shares[i]
			case "b":
				if s.IsActive != 0 {
					t.Fatal("a share that was switched off works again")
				}
			case "own":
				if s.ID != 2 || s.Name != "own" || s.StoppedTime != 0 {
					t.Fatalf("%+v", s)
				}
			}
		}
		if a == nil || len(shares) != 3 {
			t.Fatalf("%+v", shares)
		}
		return a
	}
	line := func(id, share int64, status int) {
		t.Helper()
		l, err := dest.GetPeerShareRuntimeByID(id)
		must(err)
		if l == nil || l.ShareID != share || l.Status != status {
			t.Fatalf("line %d: %+v", id, l)
		}
	}

	before := time.Now().UnixMilli()
	first := restore()
	if first.ID == 2 || first.CurrentFlow != 400 || first.StoppedTime < before {
		t.Fatalf("%+v", first)
	}
	line(7, first.ID, 0)

	// In use here since: only the settings go back.
	must(dest.AddPeerShareCurrentFlow(first.ID, 50))
	must(dest.db.Model(first).Update("name", "renamed").Error)
	must(dest.db.Model(&model.PeerShareRuntime{ID: 7}).Update("status", 1).Error)
	again := restore()
	if again.ID != first.ID || again.CurrentFlow != 450 || again.Name != "a" || again.StoppedTime != first.StoppedTime {
		t.Fatalf("%+v", again)
	}
	line(7, first.ID, 1)

	// A newer backup, as after a rehearsal, has the newer usage and lines.
	backup.ExportedAt = time.Now().Add(time.Hour).UnixMilli()
	backup.PeerShares[0].CurrentFlow, backup.PeerShares[0].Lines["k9"] = 900, 9
	if newer := restore(); newer.CurrentFlow != 900 {
		t.Fatalf("%+v", newer)
	}
	line(9, first.ID, 0)

	// Numbers given from now on do not collide with the restored ones.
	must(dest.CreatePeerShare(&model.PeerShare{Name: "new", NodeID: 3, Token: "new", IsActive: 1}))
	must(dest.CreatePeerShareRuntime(&model.PeerShareRuntime{ShareID: first.ID, NodeID: 3, ReservationID: "new", ResourceKey: "new"}))
}

func TestOldBackupMakesItsNodeGroupsOnce(t *testing.T) {
	source, dest := openBackupTest(t), openBackupTest(t)
	if err := source.db.Create(&model.Subscription{Name: "second", Kind: model.SubscriptionShare, Token: "second", UUID: "u", Password: "p", Enabled: 1, CreatedTime: 1}).Error; err != nil {
		t.Fatal(err)
	}
	backup, err := source.ExportPartial([]string{"inbounds"})
	if err != nil || len(backup.Inbounds.Subscriptions) != 2 {
		t.Fatal(backup, err)
	}
	backup.Inbounds.NodeGroups = nil
	for i := range backup.Inbounds.Subscriptions {
		backup.Inbounds.Subscriptions[i].GroupIDs = ""
	}
	backup.Inbounds.Users = []model.SubUserBackup{{Name: "3.0.10", Token: "user", UUID: "u", Password: "p", Enabled: 1}}
	restore := func() (groups int, chosen, names map[string]string) {
		t.Helper()
		if _, err := dest.Import(backup, []string{"inbounds"}); err != nil {
			t.Fatal(err)
		}
		list, err := dest.ListNodeGroups()
		if err != nil {
			t.Fatal(err)
		}
		subs, err := dest.ListSubscriptions()
		if err != nil {
			t.Fatal(err)
		}
		chosen, names = map[string]string{}, map[string]string{}
		for _, s := range subs {
			chosen[s.Token], names[s.Token] = s.GroupIDs, s.Name
		}
		return len(list), chosen, names
	}
	groups, chosen, _ := restore()
	if chosen["second"] == "" || chosen["user"] == "" {
		t.Fatal(chosen)
	}
	if n, now, _ := restore(); n != groups || !reflect.DeepEqual(now, chosen) {
		t.Fatalf("%d groups became %d: %v", groups, n, now)
	}

	// What somebody has chosen since stays, unlike the settings the backup has.
	own := model.NodeGroup{Name: "own", SourceAll: 1}
	if err := dest.SaveNodeGroup(&own); err != nil {
		t.Fatal(err)
	}
	chosen["second"] = FormatGroupIDs([]int64{own.ID})
	if err := dest.db.Model(&model.Subscription{}).Where("token = ?", "second").Updates(map[string]interface{}{"group_ids": chosen["second"], "name": "renamed"}).Error; err != nil {
		t.Fatal(err)
	}
	if n, now, names := restore(); n != groups+1 || !reflect.DeepEqual(now, chosen) || names["second"] != "second" {
		t.Fatalf("%d groups, %v, %v", n, now, names)
	}
}
