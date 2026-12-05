package update

import (
	"context"

	updates "github.com/skobkin/go4updates"
)

// SelfUpdate configures the optional self-update action of the dialog. The
// zero value keeps the dialog view-only.
//
// This package deliberately does not import the selfupdate package, so an
// application can compile self-update out entirely. The selfupdater
// subpackage adapts a *selfupdate.Updater to [Updater].
type SelfUpdate struct {
	// Updater applies updates. A nil Updater offers no update action,
	// unless Disabled asks for a disabled one. Pass a nil interface, not a
	// nil pointer of a concrete type.
	Updater Updater

	// Disabled is the application policy switch: the update action is shown
	// disabled and the Updater is never called.
	Disabled bool

	// DisabledReason is shown when Disabled is set, for example "Updates are
	// managed by your package manager.". A generic reason is used when empty.
	DisabledReason string

	// Restart restarts the application after a successful update. It runs on
	// the UI goroutine when the user asks for it; the library never
	// terminates the process itself. Without it the dialog only reports that
	// a restart is required.
	Restart func() error

	// OnApplied, when set, receives the outcome of every [Updater.Apply] the
	// dialog starts, exactly once, whether it succeeded, failed or was
	// canceled, and whether or not the dialog is still shown. It runs on the
	// goroutine that called Apply, not on the UI goroutine, and before the
	// dialog draws the outcome: use fyne.Do to touch widgets, and return
	// quickly.
	OnApplied func(applied Applied, err error)
}

// Applied describes what one [Updater.Apply] did to the installation.
type Applied struct {
	// Version is the release version that was installed.
	Version string

	// Asset is the release asset that was installed.
	Asset updates.Asset

	// Path is the installation target path.
	Path string

	// Backup is the path of the retained previous version, empty when there
	// is none.
	Backup string
}

// Updater is what the dialog needs from a self-update implementation. Both
// methods are called outside the UI goroutine. A dialog runs one Apply at a
// time; a canceled Check may still be returning when the next one starts.
type Updater interface {
	// Check reports whether result could be applied, without applying it,
	// and returns the file name of the asset that would be installed. The
	// error is shown as the reason the update action is disabled; see
	// [Error].
	Check(ctx context.Context, result updates.Result) (assetName string, err error)

	// Apply installs result, reporting progress synchronously on the calling
	// goroutine. It must report [StageInstalling] before it starts replacing
	// anything: until then the dialog offers to cancel ctx.
	//
	// On success Applied describes the installation. On a failure that left
	// the installation untouched it is the zero value; on one that may have
	// changed the program file it carries the paths involved.
	Apply(ctx context.Context, result updates.Result, onProgress func(Progress)) (Applied, error)
}

// Stage is a phase of an update.
type Stage uint8

// The stages of an update, in order.
const (
	StageDownloading Stage = iota
	StageVerifying
	StageExtracting
	StageInstalling
	StageCompleted
)

// Progress is one progress observation of a running update.
type Progress struct {
	// Stage is the current phase.
	Stage Stage

	// AssetName is the file name of the release asset being installed.
	AssetName string

	// Current is the number of bytes processed within the stage.
	Current int64

	// Total is the byte count of the stage, or zero when unknown.
	Total int64

	// VerificationLabel names what is being verified, such as "SHA-256
	// checksum". When empty the dialog uses generic wording.
	VerificationLabel string
}

// Error lets an [Updater] tell the dialog how to present a failure. Errors of
// other types are shown with a generic summary and may be retried.
type Error struct {
	// Summary is the readable text shown to the user.
	Summary string

	// Retryable reports whether offering another attempt makes sense. Leave
	// it false when the installation may be in an ambiguous state.
	Retryable bool

	// Err is the underlying cause, shown as the diagnostic detail.
	Err error
}

// Error implements error.
func (e *Error) Error() string {
	if e.Err == nil {
		return e.Summary
	}

	return e.Summary + ": " + e.Err.Error()
}

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error {
	return e.Err
}
