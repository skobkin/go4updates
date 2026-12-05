package update

import (
	"fmt"
	"strings"
	"time"
)

// Texts of the self-update controls.
const (
	updateLabel     = "Update"
	checkingLabel   = "Checking…"
	cancelLabel     = "Cancel"
	cancelingLabel  = "Canceling…"
	installingLabel = "Installing…"
	retryLabel      = "Retry"
	restartLabel    = "Restart"

	textPolicyDisabled = "Self-update is disabled by this application."
	textUnavailable    = "Self-update is not available."
	textReady          = "Ready to install "
	textCanceled       = "Update canceled"
	textFailed         = "The update failed"
	textInstalled      = "Update installed successfully. Restart required to use the new version."
	textRestartFailed  = "The update is installed, but restarting failed. Restart the application manually."

	textPreparing   = "Preparing…"
	textDownloading = "Downloading "
	textVerifying   = "Verifying downloaded file…"
	textExtracting  = "Extracting executable…"
	textInstalling  = "Installing update…"
)

// minETAElapsed is how long a download must have run before its remaining
// time is estimated.
const minETAElapsed = time.Second

// actionKind is what a click on the action button does.
type actionKind uint8

const (
	actionNone  actionKind = iota // the button does nothing
	actionStart                   // Update, or Retry
	actionCancel
	actionRestart
)

// actionID is the meaning of the action button as one view shows it: what a click
// does, and the preflight or run it belongs to. A click carries it, so that a
// button which has not been redrawn yet cannot do what its next label would.
type actionID struct {
	kind       actionKind
	generation uint64
}

// view is everything the self-update part of the dialog shows.
type view struct {
	actionVisible bool
	actionEnabled bool
	actionLabel   string
	actionID      actionID
	closeEnabled  bool

	message   string
	isError   bool
	isSuccess bool
	detail    string

	showProgress bool
	stage        string
	determinate  bool
	fraction     float64
	stats        string
}

// runState is the observed progress of one running update.
type runState struct {
	startedAt time.Time
	stageAt   time.Time

	reported bool
	stage    Stage
	asset    string
	label    string
	current  int64
	total    int64

	// committed is set once installation started: nothing can be canceled
	// anymore.
	committed bool
	canceling bool
	speed     speedMeter
}

// fraction returns the completed share of the stage, when its size is known.
func (r *runState) fraction() (float64, bool) {
	if r.total <= 0 || r.stage >= StageInstalling {
		return 0, false
	}

	return min(float64(r.current)/float64(r.total), 1), true
}

// stageText describes the current stage.
func (r *runState) stageText() string {
	if !r.reported {
		return textPreparing
	}

	switch r.stage {
	case StageDownloading:
		return textDownloading + r.asset
	case StageVerifying:
		if r.label != "" {
			return "Verifying " + r.label + "…"
		}

		return textVerifying
	case StageExtracting:
		return textExtracting
	default:
		return textInstalling
	}
}

// statsText renders the numbers of the current stage. Only what is actually
// known is shown.
func (r *runState) statsText(now time.Time) string {
	if !r.reported || r.stage >= StageInstalling {
		return ""
	}

	var parts []string

	fraction, known := r.fraction()
	if known {
		parts = append(parts, fmt.Sprintf("%d%%", int(fraction*100)))
	}

	if r.stage != StageDownloading {
		return strings.Join(parts, "  ")
	}

	if known {
		parts = append(parts, formatByteProgress(r.current, r.total))
	} else {
		parts = append(parts, formatBytes(r.current))
	}

	rate := r.speed.rate()
	if rate > 0 {
		parts = append(parts, formatBytes(int64(rate))+"/s")
	}

	elapsed := now.Sub(r.stageAt)
	parts = append(parts, "Elapsed "+formatDuration(elapsed))

	if known && rate > 0 && elapsed >= minETAElapsed && r.current < r.total {
		remaining := time.Duration(float64(r.total-r.current) / rate * float64(time.Second))
		parts = append(parts, "ETA "+formatDuration(remaining))
	}

	return strings.Join(parts, "  ")
}
