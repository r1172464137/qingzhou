package contract_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"go-backend/internal/http/handler"
)

// The AI skill must not name addresses the panel does not have.
func TestSkillNamesExistingAddresses(t *testing.T) {
	_, r := setupContractRouter(t, "contract-jwt-secret")
	mux := http.NewServeMux()
	handler.New(r, "contract-jwt-secret").Register(mux)

	const skill = "../../../skills/qingzhou-api/"
	files := []string{"../../../doc/ai-skill.md", skill + "SKILL.md"}
	for _, dir := range []string{"references/*.md", "references/examples/*.md"} {
		found, err := filepath.Glob(skill + dir)
		if err != nil || len(found) == 0 {
			t.Fatalf("no files in %s: %v", dir, err)
		}
		files = append(files, found...)
	}
	// In full, or for the shell function api of the examples.
	address := regexp.MustCompile(`(?:/api/v1/|\bapi )([a-z-]+/[A-Za-z/-]+)`)
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range address.FindAllStringSubmatch(string(text), -1) {
			path := "/api/v1/" + match[1]
			if _, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, path, nil)); pattern != path {
				t.Errorf("%s names %s", filepath.Base(file), path)
			}
		}
	}
}
