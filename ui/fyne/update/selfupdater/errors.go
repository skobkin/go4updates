package selfupdater

import (
	"context"
	"errors"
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
		causes:  []error{selfupdate.ErrReplaced},
		summary: "The executable may already have been replaced; restart the application to finish or recover",
	},
	{causes: []error{context.Canceled}, summary: "Update canceled", retryable: true},
	{
		causes:  []error{selfupdate.ErrNoRelease, selfupdate.ErrNotUpdateAvailable},
		summary: "No update is available",
	},
	{
		causes:  []error{selfupdate.ErrNoMatchingAsset, selfupdate.ErrAmbiguousAsset},
		summary: "No download for this platform",
	},
	{
		causes:  []error{selfupdate.ErrBackupExists},
		summary: "A previous update is awaiting confirmation; restart the application",
	},
	{
		causes: []error{
			selfupdate.ErrTargetNotRegular, selfupdate.ErrTargetNotExecutable,
			fs.ErrPermission, syscall.EROFS,
		},
		summary: "Cannot write to the installation directory",
	},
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

	for _, p := range presentations {
		if slices.ContainsFunc(p.causes, func(cause error) bool { return errors.Is(err, cause) }) {
			return &update.Error{Summary: p.summary, Retryable: p.retryable, Err: err}
		}
	}

	var status *selfupdate.StatusError
	if errors.As(err, &status) {
		return &update.Error{Summary: "The download server returned an error", Retryable: true, Err: err}
	}

	return &update.Error{Summary: "The update failed", Retryable: true, Err: err}
}
