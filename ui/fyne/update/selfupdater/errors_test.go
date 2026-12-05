package selfupdater

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"syscall"
	"testing"

	"github.com/skobkin/go4updates/selfupdate"
	"github.com/skobkin/go4updates/ui/fyne/update"
)

func TestPresentKeepsTheCauseAndClassifies(t *testing.T) {
	const (
		replaced = "The executable may already have been replaced; restart the application to finish or recover"
		cannot   = "Cannot write to the installation directory"
		unpack   = "The downloaded release could not be unpacked"
		platform = "No download for this platform"
		none     = "No update is available"
	)

	tests := []struct {
		cause     error
		summary   string
		retryable bool
	}{
		// ErrReplaced wins over everything joined to it.
		{errors.Join(context.Canceled, selfupdate.ErrReplaced), replaced, false},
		{errors.Join(fs.ErrPermission, selfupdate.ErrReplaced), replaced, false},
		{context.Canceled, "Update canceled", true},
		{selfupdate.ErrNoRelease, none, false},
		{selfupdate.ErrNotUpdateAvailable, none, false},
		{selfupdate.ErrNoMatchingAsset, platform, false},
		{selfupdate.ErrAmbiguousAsset, platform, false},
		{selfupdate.ErrBackupExists, "A previous update is awaiting confirmation; restart the application", false},
		{selfupdate.ErrTargetNotRegular, cannot, false},
		{selfupdate.ErrTargetNotExecutable, cannot, false},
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
