//go:build no_selfupdate

package main

import (
	"context"

	"github.com/skobkin/go4updates/ui/fyne/update"
)

// newSelfUpdate is the disabled wiring for package-manager builds. Nothing
// here imports selfupdate, so the binary contains no self-update code. The
// dialog shows a disabled action with the reason; return the zero
// update.SelfUpdate instead to show no action at all.
func newSelfUpdate() (update.SelfUpdate, func(context.Context)) {
	return update.SelfUpdate{Disabled: true, DisabledReason: "Updates are managed by your package manager."},
		func(context.Context) {}
}
