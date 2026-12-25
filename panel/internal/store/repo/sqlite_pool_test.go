package repo

import (
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

func TestReadsDoNotWaitForATransaction(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "pool.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	names := func(repository *Repository) (names []string) {
		if err := repository.db.Model(&model.Tunnel{}).Order("id").Pluck("name", &names).Error; err != nil {
			t.Error(err)
		}
		return names
	}
	done := make(chan []string, 1)
	err = r.Transaction(func(tx *Repository) error {
		if err := tx.db.Create(&model.Tunnel{Name: "new", Type: 1, Protocol: "tls", Status: 1}).Error; err != nil {
			return err
		}
		if got := names(tx); len(got) != 1 {
			t.Errorf("the transaction does not see its own tunnel: %v", got)
		}
		go func() { done <- names(r) }()
		select {
		case got := <-done:
			if len(got) != 0 {
				t.Errorf("read what is not committed: %v", got)
			}
		case <-time.After(3 * time.Second):
			t.Error("a read waited for the transaction")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(r); len(got) != 1 {
		t.Fatalf("a read right after the commit: %v", got)
	}
	// Whatever is taken for a read by mistake changes nothing.
	if _, err := r.readers.Exec("DELETE FROM tunnel"); err == nil {
		t.Fatal("the connections for reading can write")
	}
}
