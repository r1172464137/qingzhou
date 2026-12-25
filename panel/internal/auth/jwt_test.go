package auth

import (
	"strings"
	"testing"
	"time"
)

func TestTokenLength(t *testing.T) {
	long, err := GenerateToken(1, strings.Repeat("名", 100), 0, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ValidateToken(long, "secret"); !ok {
		t.Error("the longest user name cannot sign in")
	}
	start := time.Now()
	if _, ok := ValidateToken(strings.Repeat("a", 1<<20), "secret"); ok || time.Since(start) > time.Second {
		t.Errorf("a made-up token of 1 MB took %v", time.Since(start))
	}
}
