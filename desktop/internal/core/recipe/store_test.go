package recipe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRecipeStoreLifecycleAndRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recipes.json")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(st.Catalog()) != 12 {
		t.Fatalf("expected 12 builtin recipes, got %d", len(st.Catalog()))
	}
	for _, rec := range st.Catalog() {
		if err := validateRecipe(rec); err != nil {
			t.Fatalf("builtin recipe %s failed validation: %v", rec.ID, err)
		}
	}
	if len(st.Installed()) != 9 {
		t.Fatalf("expected 9 default-installed Hana recipes, got %d", len(st.Installed()))
	}

	// Install from store
	r, err := st.Install("decision-matrix")
	if err != nil || !r.Installed {
		t.Fatalf("Install failed: r=%+v err=%v", r, err)
	}
	if len(st.Installed()) != 10 {
		t.Fatalf("expected 10 installed, got %d", len(st.Installed()))
	}

	// Reject recipe with secret
	if _, err := st.InstallLocal(Recipe{
		ID:           "bad",
		Name:         "Bad",
		TemplateHTML: "<div>ghp_123456789012345678901234567890123456</div>",
	}); !errors.Is(err, ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected, got %v", err)
	}

	// Fetch remote registry
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_ = json.NewEncoder(w).Encode(registryDoc{
			Recipes: []Recipe{
				{ID: "remote-sql", Name: "SQL 探查卡", Summary: "远程配方", Category: CategoryDev, TemplateHTML: "<div>ok</div>"},
			},
		})
	}))
	defer srv.Close()

	n, err := st.FetchRegistry(context.Background(), srv.URL)
	if err != nil || n != 1 {
		t.Fatalf("FetchRegistry: n=%d err=%v", n, err)
	}
	if _, ok := st.Get("remote-sql"); !ok {
		t.Fatalf("expected remote-sql in catalog")
	}

	// Uninstall + reload persistence
	if err := st.Uninstall("decision-matrix"); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	reloaded, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if len(reloaded.Installed()) != 9 {
		t.Fatalf("expected 9 installed after reload, got %d", len(reloaded.Installed()))
	}

	// Merging an older recipes.json must keep new DefaultOn recipes enabled while respecting explicit false
	legacyPath := filepath.Join(t.TempDir(), "legacy-recipes.json")
	legacyData := `{"installed":{"hana-magic-piano":false}}`
	if err := writeTestFile(legacyPath, legacyData); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	merged, err := Open(legacyPath)
	if err != nil {
		t.Fatalf("open legacy: %v", err)
	}
	if piano, ok := merged.Get("hana-magic-piano"); !ok || piano.Installed {
		t.Fatalf("expected hana-magic-piano to stay explicitly uninstalled")
	}
	if comp, ok := merged.Get("hana-folio-comparison"); !ok || !comp.Installed {
		t.Fatalf("expected new DefaultOn hana-folio-comparison to be enabled after legacy merge")
	}
}

func writeTestFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}
