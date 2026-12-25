package repo

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

func TestGetUserAuthStateReturnsPasswordChangedAt(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer r.Close()

	now := time.Now().UnixMilli()
	userID, err := r.CreateUser("admin_user", "pwd", 0, 2727251700000, 99999, 1, 99999, 1, 0, now)
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}

	state, err := r.GetUserAuthState(userID)
	if err != nil {
		t.Fatalf("GetUserAuthState() error = %v", err)
	}
	if state == nil || state.PasswordChangedAt != now || state.Status != 1 || state.RoleID != 0 {
		t.Fatalf("unexpected auth state: %+v", state)
	}
}

// Older panels create the default administrator, whose password everybody
// knows, when the first account is missing. Switched off, it does no harm.
func TestFirstAccountStays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admins.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	owner := Member{Username: "owner", Enabled: true}
	if _, err := r.SaveMember(&owner, "hash", nil); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteMember(1); err == nil {
		t.Fatal("the first account was deleted")
	}
	if err := r.db.Model(&model.User{}).Where("id = 1").Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if r, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	names, err := r.UserNames()
	first, stateErr := r.GetUserAuthState(1)
	if err != nil || stateErr != nil || len(names) != 2 || first.Status != 0 {
		t.Fatalf("after a restart: %v %+v %v %v", names, first, err, stateErr)
	}
}

func TestEndedSessionsAreKeptUntilTheyExpire(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { checkEndedSessions(t, openBackupTest(t)) })
	t.Run("PostgreSQL", func(t *testing.T) { checkEndedSessions(t, openTrafficPostgresTest(t)) })
}

func checkEndedSessions(t *testing.T, r *Repository) {
	now := time.Now()
	user, err := r.CreateUser("member", "pwd", 2, 0, 0, 0, 0, 0, 1, now.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	later := now.Add(time.Hour).Unix()
	for _, end := range []struct {
		user    int64
		id      string
		expires int64
	}{{user, "expired", now.Add(-time.Minute).Unix()}, {user, "ended", later}, {user, "ended", later}, {1, "of the administrator", later}} {
		if err := r.EndSession(end.user, end.id, end.expires); err != nil {
			t.Fatal(end, err)
		}
	}
	state, err := r.GetUserAuthState(user)
	if err != nil || !slices.Equal(state.EndedSessions, []string{"ended"}) {
		t.Fatal(state, err)
	}
	if err := r.DeleteMember(user); err != nil {
		t.Fatal(err)
	}
	var left []string
	if err := r.db.Model(&model.EndedSession{}).Pluck("id", &left).Error; err != nil || !slices.Equal(left, []string{"of the administrator"}) {
		t.Fatal(left, err)
	}
}
