package setup_test

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/moduleforge/core-api/authz/setup"
)

// updateGolden rewrites the golden files from the current generator output.
// Run `go test ./authz/setup/ -run Golden -update` only when a change to the
// generated text is intended, and review the diff: downstream modules and
// app-mfmanager's managed-mode rewriter depend on this exact text.
var updateGolden = flag.Bool("update", false, "rewrite golden files")

// goldenSlugs covers mod-core's own types, a parent type, the sentinel type and
// resource types mod-core has never heard of.
var goldenSlugs = []string{
	"natural_person", "organization", "service_account", "legal_entity",
	"authz_actor_group", "authz_target_group", "type", "user", "tag", "task",
}

// TestGenerateFuncs_GoldenWithoutRowFilter pins GenerateFuncs output for the
// plain GrantTableGenerator byte for byte. The golden file was recorded before
// the row-filter hook existed, so this test proves that a generator without a
// row filter (NewGrantTableGenerator(), &GrantTableGenerator{}) emits exactly
// the text it always did.
func TestGenerateFuncs_GoldenWithoutRowFilter(t *testing.T) {
	t.Parallel()
	for name, gen := range map[string]setup.AccessFuncGenerator{
		"NewGrantTableGenerator": setup.NewGrantTableGenerator(),
		"zero value":             &setup.GrantTableGenerator{},
	} {
		got, err := setup.GenerateFuncs(gen, goldenSlugs)
		if err != nil {
			t.Fatalf("%s: GenerateFuncs: %v", name, err)
		}
		checkGolden(t, name, "grant_table_funcs.golden.sql", got)
	}
}

func checkGolden(t *testing.T, label, file, got string) {
	t.Helper()
	path := filepath.Join("testdata", file)
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatalf("mkdir testdata: %v", err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil { //nolint:gosec // test fixture, not a secret
			t.Fatalf("write golden %s: %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // fixed test fixture path
	if err != nil {
		t.Fatalf("read golden %s: %v", path, err)
	}
	if got != string(want) {
		t.Errorf("%s: output differs from %s (rerun with -update only if the change is intended); got:\n%s", label, path, got)
	}
}
