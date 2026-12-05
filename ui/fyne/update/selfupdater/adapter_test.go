package selfupdater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	updates "github.com/skobkin/go4updates"
	"github.com/skobkin/go4updates/selfupdate"
	"github.com/skobkin/go4updates/ui/fyne/update"
)

const (
	appName    = "example-app"
	oldPayload = "v1-binary"
	newPayload = "v2-binary"
)

// fixture serves one release over TLS and builds an adapter updating a fake
// executable in a temporary directory.
type fixture struct {
	updater update.Updater
	result  updates.Result
	target  string
}

func newFixture(t *testing.T, digest func([]byte) string) fixture {
	t.Helper()

	var archive bytes.Buffer

	writer := zip.NewWriter(&archive)

	member, err := writer.Create(appName)
	if runtime.GOOS == "windows" {
		member, err = writer.Create(appName + ".exe")
	}

	if err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(member, newPayload); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	name := appName + "_2.0.0_" + runtime.GOOS + "_" + runtime.GOARCH + ".zip"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/" + name:
			_, _ = w.Write(archive.Bytes())
		case "/" + name + ".sha256":
			_, _ = io.WriteString(w, digest(archive.Bytes()))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	target := filepath.Join(t.TempDir(), appName)
	if err := os.WriteFile(target, []byte(oldPayload), 0o755); err != nil { //nolint:gosec // a fake executable
		t.Fatal(err)
	}

	core, err := selfupdate.New(
		selfupdate.WithTargetPath(target),
		selfupdate.WithAppName(appName),
		selfupdate.WithHTTPClient(server.Client()),
	)
	if err != nil {
		t.Fatal(err)
	}

	return fixture{
		updater: New(core),
		target:  target,
		result: updates.Result{
			CurrentVersion: "1.0.0",
			Status:         updates.StatusUpdateAvailable,
			Latest: &updates.Release{Version: "2.0.0", Assets: []updates.Asset{
				{Name: name, URL: server.URL + "/" + name},
				{Name: name + ".sha256", URL: server.URL + "/" + name + ".sha256"},
			}},
		},
	}
}

func goodDigest(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()

	got, err := os.ReadFile(path) //nolint:gosec // a path inside the test directory
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != want {
		t.Fatalf("%s holds %q, want %q", path, got, want)
	}
}

func TestAdapterAppliesARealUpdate(t *testing.T) {
	f := newFixture(t, goodDigest)

	asset, err := f.updater.Check(context.Background(), f.result)
	if err != nil {
		t.Fatal(err)
	}

	if asset != f.result.Latest.Assets[0].Name {
		t.Fatalf("asset = %q", asset)
	}

	var stages []update.Stage

	applied, err := f.updater.Apply(context.Background(), f.result, func(p update.Progress) {
		if len(stages) == 0 || stages[len(stages)-1] != p.Stage {
			stages = append(stages, p.Stage)
		}

		if p.AssetName != asset || p.VerificationLabel != "SHA-256 checksum" {
			t.Errorf("unexpected progress %+v", p)
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []update.Stage{
		update.StageDownloading, update.StageVerifying, update.StageExtracting,
		update.StageInstalling, update.StageCompleted,
	}
	if !slices.Equal(stages, want) {
		t.Fatalf("stages = %v, want %v", stages, want)
	}

	assertContent(t, f.target, newPayload)

	if applied.Version != "2.0.0" || applied.Asset.Name != asset || applied.Backup != applied.Path+selfupdate.BackupSuffix {
		t.Fatalf("applied = %+v", applied)
	}

	assertContent(t, applied.Path, newPayload)

	// The backup is left for the application to retire.
	assertContent(t, f.target+selfupdate.BackupSuffix, oldPayload)

	// A second attempt is blocked by that backup, with a readable reason.
	_, err = f.updater.Check(context.Background(), f.result)
	if !errors.Is(err, selfupdate.ErrBackupExists) {
		t.Fatalf("second check: %v", err)
	}

	var typed *update.Error
	if !errors.As(err, &typed) || typed.Retryable {
		t.Fatalf("second check: %#v", err)
	}
}

func TestAdapterReportsAChecksumMismatch(t *testing.T) {
	f := newFixture(t, func([]byte) string { return goodDigest([]byte("something else")) })

	applied, err := f.updater.Apply(context.Background(), f.result, func(update.Progress) {})
	if applied != (update.Applied{}) {
		t.Fatalf("an untouched installation reported %+v", applied)
	}

	var typed *update.Error
	if !errors.As(err, &typed) || !typed.Retryable || !errors.Is(err, selfupdate.ErrChecksumMismatch) {
		t.Fatalf("got %v", err)
	}

	assertContent(t, f.target, oldPayload)
}

func TestAdapterReportsAFailedInstallation(t *testing.T) {
	f := newFixture(t, goodDigest)

	_, err := f.updater.Apply(context.Background(), f.result, func(p update.Progress) {
		if p.Stage != update.StageInstalling {
			return
		}

		// Take the staged executable away, so that installing it fails.
		staged, err := filepath.Glob(filepath.Join(filepath.Dir(f.target), appName+".go4updates.new*"))
		if err != nil || len(staged) != 1 {
			t.Fatalf("staged files: %v, %v", staged, err)
		}

		if err := os.Remove(staged[0]); err != nil {
			t.Fatal(err)
		}
	})

	var typed *update.Error
	if !errors.As(err, &typed) || !typed.Retryable {
		t.Fatalf("got %v", err)
	}

	if want := "The update could not be installed; the current version was not changed"; typed.Summary != want {
		t.Fatalf("summary = %q, want %q (%v)", typed.Summary, want, err)
	}

	assertContent(t, f.target, oldPayload)
}

func TestAdapterRefusesResultsWithoutAnUpdate(t *testing.T) {
	f := newFixture(t, goodDigest)

	f.result.Status = updates.StatusUpToDate
	if _, err := f.updater.Check(context.Background(), f.result); !errors.Is(err, selfupdate.ErrNotUpdateAvailable) {
		t.Fatalf("up to date: %v", err)
	}

	f.result.Latest = nil
	if _, err := f.updater.Check(context.Background(), f.result); !errors.Is(err, selfupdate.ErrNoRelease) {
		t.Fatalf("no release: %v", err)
	}
}

func TestNewWithoutAnUpdaterOffersNothing(t *testing.T) {
	if got := New(nil); got != nil {
		t.Fatalf("New(nil) = %#v, want a nil interface", got)
	}
}
