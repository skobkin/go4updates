package main

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const corePackage = "github.com/skobkin/go4updates/selfupdate"

func buildGraph(t *testing.T, tags string) []string {
	t.Helper()

	// The go tool is resolved from PATH; tags are constants of this file.
	out, err := exec.Command("go", "list", "-deps", "-tags", tags, ".").Output() //nolint:gosec // constant arguments
	if err != nil {
		t.Fatalf("listing the build graph for %q: %v\n%s", tags, err, out)
	}

	return strings.Fields(string(out))
}

// The no_selfupdate build of a Fyne application must not contain the
// selfupdate package, even though it uses the update dialog.
func TestNoSelfupdateKeepsPackageOutOfBuildGraph(t *testing.T) {
	if graph := buildGraph(t, "ci,no_selfupdate"); slices.Contains(graph, corePackage) {
		t.Fatalf("the no_selfupdate build graph contains %s", corePackage)
	}

	// Proves the check above can fail.
	if graph := buildGraph(t, "ci"); !slices.Contains(graph, corePackage) {
		t.Fatalf("the default build graph lost %s", corePackage)
	}
}

// The regular build compiles only the default wiring, so build the stub too.
func TestNoSelfupdateVariantCompiles(t *testing.T) {
	out := filepath.Join(t.TempDir(), "example-app")

	cmd := exec.Command("go", "build", "-tags", "ci,no_selfupdate", "-o", out, ".") //nolint:gosec // a temporary output path
	if combined, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the no_selfupdate variant: %v\n%s", err, combined)
	}
}
