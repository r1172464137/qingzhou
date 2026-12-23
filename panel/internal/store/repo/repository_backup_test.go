package repo

import (
	"encoding/json"
	"path/filepath"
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
	// The destination already owns #1. Both that link and its reading must survive.
	report(dest, 1, 10, "a", "up", 70)
	types := []string{"nodes", "inbounds"}
	result, err := dest.Import(&restored, types)
	if err != nil || result.SubscriptionsImported != 2 || result.SubscriptionsRebased != 0 {
		t.Fatal("restore", result, err)
	}
	sub, err := dest.GetSubscriptionByToken(restored.Inbounds.Subscriptions[0].Token)
	if err != nil || sub == nil || sub.ID == 1 {
		t.Fatal("missing remapped subscription", err)
	}
	report(dest, sub.ID, 10, "a", "up", 110)
	report(dest, sub.ID, 10, "a", "up", 110)
	report(dest, sub.ID, 10, "a", "down", 18)
	check(dest, sub.ID, 110, 18)
	report(dest, 1, 10, "a", "up", 80)
	check(dest, 1, 80, 0)
	report(dest, empty.ID, 10, "a", "up", 7)
	check(dest, empty.ID, 7, 0)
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
