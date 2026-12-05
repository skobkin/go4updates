package selfupdater

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"syscall"

	"github.com/skobkin/go4updates/selfupdate"
	"github.com/skobkin/go4updates/ui/fyne/update"
)

// presentation is how a class of failures is shown.
type presentation struct {
	causes    []error
	summary   string
	retryable bool
}

// presentations is searched in order, so ErrReplaced comes first: whatever
// else is joined to it, the installation is in an ambiguous state.
var presentations = []presentation{
	{
		// No advice to restart: the program file may be gone.
		causes: []error{selfupdate.ErrReplaced},
		summary: "The update did not finish cleanly: the program file may have changed or be missing. " +
			"It may need to be recovered before the application can start again.",
	},
	{causes: []error{context.Canceled}, summary: "Update canceled", retryable: true},
	{
		causes:  []error{selfupdate.ErrNoRelease, selfupdate.ErrNotUpdateAvailable},
		summary: "No update is available",
	},
	{causes: []error{selfupdate.ErrNoMatchingAsset}, summary: "No download for this platform"},
	{
		causes:  []error{selfupdate.ErrAmbiguousAsset},
		summary: "Several downloads match this platform, so none was chosen",
	},
	{
		// Conditional advice only: after an interrupted Windows installation
		// the backup exists while the program file is missing.
		causes: []error{selfupdate.ErrBackupExists},
		summary: "A previous update is awaiting confirmation. " +
			"If the program file is missing, recover it before restarting the application.",
	},
	{
		causes:  []error{selfupdate.ErrTargetNotRegular, selfupdate.ErrTargetNotExecutable},
		summary: "The installed program is not a regular executable file",
	},
	{causes: []error{fs.ErrPermission, syscall.EROFS}, summary: "Cannot write to the installation directory"},
	{
		causes:    []error{selfupdate.ErrChecksumMismatch},
		summary:   "The download failed verification",
		retryable: true,
	},
	{causes: []error{selfupdate.ErrNoChecksum}, summary: "The release cannot be verified: no checksum is published"},
	{causes: []error{selfupdate.ErrInsecureURL}, summary: "The download address is not secure"},
	{causes: []error{selfupdate.ErrAssetTooLarge}, summary: "The download exceeds the allowed size"},
	{
		causes: []error{
			selfupdate.ErrExtractedTooLarge, selfupdate.ErrExecutableNotFound,
			selfupdate.ErrAmbiguousExecutable, selfupdate.ErrUnsupportedArchive,
		},
		summary: "The downloaded release could not be unpacked",
	},
}

// present wraps err into an [*update.Error]. A nil error stays nil.
func present(err error) error {
	if err == nil {
		return nil
	}

	if p, ok := classify(err); ok {
		return &update.Error{Summary: p.summary, Retryable: p.retryable, Err: err}
	}

	var status *selfupdate.StatusError
	if errors.As(err, &status) {
		return &update.Error{Summary: "The download server returned an error", Retryable: true, Err: err}
	}

	return &update.Error{Summary: "The update failed", Retryable: true, Err: err}
}

// presentApply is present for a failed Apply, which also knows what the core
// reported doing and whether installation had started.
func presentApply(done selfupdate.Applied, err error, installing bool) error {
	switch {
	case err == nil:
		return nil

	case errors.Is(err, selfupdate.ErrReplaced):
		// Keep the paths in the diagnostic detail, for recovery by hand.
		backup := "no previous version kept"
		if done.Backup != "" {
			backup = fmt.Sprintf("previous version %q", done.Backup)
		}

		return present(fmt.Errorf("program file %q, %s: %w", done.Path, backup, err))
	}

	if _, known := classify(err); !known && installing {
		// Without ErrReplaced a failed Apply has modified nothing.
		return &update.Error{
			Summary:   "The update could not be installed; the current version was not changed",
			Retryable: true,
			Err:       err,
		}
	}

	return present(err)
}

// classify finds the presentation of a known class of failures.
func classify(err error) (presentation, bool) {
	for _, p := range presentations {
		if slices.ContainsFunc(p.causes, func(cause error) bool { return errors.Is(err, cause) }) {
			return p, true
		}
	}

	return presentation{}, false
}
