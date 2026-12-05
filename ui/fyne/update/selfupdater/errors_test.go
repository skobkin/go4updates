package selfupdater

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"syscall"
	"testing"

	"github.com/skobkin/go4updates/selfupdate"
	"github.com/skobkin/go4updates/ui/fyne/update"
)

// replacedSummary must not promise that restarting works: the program file may
// be gone.
const replacedSummary = "The update did not finish cleanly: the program file may have changed or be missing. " +
	"It may need to be recovered before the application can start again."

func TestPresentApply(t *testing.T) {
	const notInstalled = "The update could not be installed; the current version was not changed"

	paths := selfupdate.Applied{Path: "/opt/app/app", Backup: "/opt/app/app.go4updates.old"}

	tests := []struct {
		name       string
		done       selfupdate.Applied
		cause      error
		installing bool
		summary    string
		retryable  bool
		detail     []string
	}{
		{
			name: "replaced", done: paths, installing: true,
			cause: selfupdate.ErrReplaced, summary: replacedSummary,
			detail: []string{`"/opt/app/app"`, `"/opt/app/app.go4updates.old"`},
		},
		{
			name: "replaced without a backup", done: selfupdate.Applied{Path: "/opt/app/app"}, installing: true,
			cause: selfupdate.ErrReplaced, summary: replacedSummary,
			detail: []string{`"/opt/app/app"`, "no previous version kept"},
		},
		{
			name: "ordinary installation failure", installing: true,
			cause: errors.New("rename failed"), summary: notInstalled, retryable: true,
		},
		{
			name: "classified installation failure", installing: true,
			cause: fs.ErrPermission, summary: "Cannot write to the installation directory",
		},
		{name: "earlier failure", cause: errors.New("connection reset"), summary: "The update failed", retryable: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := presentApply(tt.done, tt.cause, tt.installing)

			var typed *update.Error
			if !errors.As(err, &typed) || !errors.Is(err, tt.cause) {
				t.Fatalf("got %v", err)
			}

			if typed.Summary != tt.summary || typed.Retryable != tt.retryable {
				t.Fatalf("got %q retryable=%v, want %q retryable=%v",
					typed.Summary, typed.Retryable, tt.summary, tt.retryable)
			}

			for _, want := range tt.detail {
				if !strings.Contains(typed.Err.Error(), want) {
					t.Errorf("detail %q lacks %q", typed.Err.Error(), want)
				}
			}
		})
	}

	if err := presentApply(paths, nil, true); err != nil {
		t.Errorf("success = %#v", err)
	}
}

func TestPresentKeepsTheCauseAndClassifies(t *testing.T) {
	const (
		cannot    = "Cannot write to the installation directory"
		unpack    = "The downloaded release could not be unpacked"
		missing   = "No download for this platform"
		ambiguous = "Several downloads match this platform, so none was chosen"
		unusable  = "The installed program is not a regular executable file"
		none      = "No update is available"
		// Conditional advice only: after an interrupted Windows installation
		// the backup exists while the program file is missing.
		awaiting = "A previous update is awaiting confirmation. " +
			"If the program file is missing, recover it before restarting the application."
	)

	tests := []struct {
		cause     error
		summary   string
		retryable bool
	}{
		// ErrReplaced wins over everything joined to it.
		{errors.Join(context.Canceled, selfupdate.ErrReplaced), replacedSummary, false},
		{errors.Join(fs.ErrPermission, selfupdate.ErrReplaced), replacedSummary, false},
		{context.Canceled, "Update canceled", true},
		{selfupdate.ErrNoRelease, none, false},
		{selfupdate.ErrNotUpdateAvailable, none, false},
		{selfupdate.ErrNoMatchingAsset, missing, false},
		{selfupdate.ErrAmbiguousAsset, ambiguous, false},
		{selfupdate.ErrBackupExists, awaiting, false},
		{selfupdate.ErrTargetNotRegular, unusable, false},
		{selfupdate.ErrTargetNotExecutable, unusable, false},
		{fs.ErrPermission, cannot, false},
		{syscall.EROFS, cannot, false},
		{selfupdate.ErrChecksumMismatch, "The download failed verification", true},
		{selfupdate.ErrNoChecksum, "The release cannot be verified: no checksum is published", false},
		{selfupdate.ErrInsecureURL, "The download address is not secure", false},
		{selfupdate.ErrAssetTooLarge, "The download exceeds the allowed size", false},
		{selfupdate.ErrExtractedTooLarge, unpack, false},
		{selfupdate.ErrExecutableNotFound, unpack, false},
		{selfupdate.ErrAmbiguousExecutable, unpack, false},
		{selfupdate.ErrUnsupportedArchive, unpack, false},
		{&selfupdate.StatusError{StatusCode: 503}, "The download server returned an error", true},
		{errors.New("connection reset"), "The update failed", true},
	}

	for _, tt := range tests {
		err := present(fmt.Errorf("applying: %w", tt.cause))

		var typed *update.Error
		if !errors.As(err, &typed) {
			t.Fatalf("%v: got %T", tt.cause, err)
		}

		if typed.Summary != tt.summary || typed.Retryable != tt.retryable {
			t.Errorf("%v: got %q retryable=%v, want %q retryable=%v",
				tt.cause, typed.Summary, typed.Retryable, tt.summary, tt.retryable)
		}

		if !errors.Is(err, tt.cause) {
			t.Errorf("%v: cause lost", tt.cause)
		}
	}

	if err := present(nil); err != nil {
		t.Errorf("present(nil) = %#v", err)
	}
}
