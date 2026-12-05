package main

import (
	"context"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	updates "github.com/skobkin/go4updates"
	"github.com/skobkin/go4updates/ui/fyne/update"
)

// This file keeps the example's update activity in order: the startup cleanup
// first, then one check or dialog at a time, and at most one installation.

// newCheckButton builds the way into an update. It starts disabled, see
// cleanUpThenEnable. A tap disables it and calls check, which calls done on the
// UI goroutine once it has nothing left on screen.
func newCheckButton(check func(done func())) *widget.Button {
	button := widget.NewButton("Check for updates", nil)
	button.OnTapped = func() {
		button.Disable()
		check(button.Enable)
	}
	button.Disable()

	return button
}

// cleanUpThenEnable runs the startup cleanup and only then enables button. The
// cleanup retires whatever backup it finds, so it must be over before this
// process can create one. Call it outside the UI goroutine.
func cleanUpThenEnable(
	ctx context.Context, cleanup func(context.Context), button *widget.Button, dispatch func(func()),
) {
	cleanup(ctx)
	dispatch(button.Enable)
}

// present shows the outcome of a check and calls done when that dialog closes.
func present(
	window fyne.Window, result updates.Result, err error, selfUpdate update.SelfUpdate, done func(),
) dialog.Dialog {
	var shown dialog.Dialog
	if err != nil {
		shown = dialog.NewError(err, window)
	} else {
		shown = update.NewDialog(window, result, update.Options{SelfUpdate: selfUpdate})
	}

	shown.SetOnClosed(done)
	shown.Show()

	return shown
}

// installGuard lets one Apply run at a time and remembers that it is
// installing. A canceled attempt may still be returning when the next dialog
// asks for another one.
type installGuard struct {
	update.Updater

	running    atomic.Bool
	installing atomic.Bool
}

// Apply implements update.Updater.
func (g *installGuard) Apply(
	ctx context.Context, result updates.Result, onProgress func(update.Progress),
) (update.Applied, error) {
	if !g.running.CompareAndSwap(false, true) {
		return update.Applied{}, &update.Error{
			Summary:   "The previous attempt is still stopping; try again in a moment",
			Retryable: true,
		}
	}

	defer g.running.Store(false)
	defer g.installing.Store(false)

	return g.Updater.Apply(ctx, result, func(p update.Progress) {
		if p.Stage == update.StageInstalling {
			g.installing.Store(true)
		}

		onProgress(p)
	})
}
