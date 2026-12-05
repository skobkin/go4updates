// Command fyne-selfupdate demonstrates the update dialog with self-update,
// made optional at build time:
//
//	go build ./examples/fyne-selfupdate                      # self-update wired in
//	go build -tags no_selfupdate ./examples/fyne-selfupdate  # excluded entirely
//
// updater.go holds the enabled wiring. updater_stub.go replaces it in
// package-manager and Flatpak builds, which then still show release notes
// but never offer to update.
//
// Add the "ci" tag to build it without graphics headers, as CI does.
package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	updates "github.com/skobkin/go4updates"
	"github.com/skobkin/go4updates/source/github"
	"github.com/skobkin/go4updates/ui/fyne/update"
)

// appName is the application name release assets are matched against.
const appName = "example-app"

// currentVersion is normally injected at build time.
var currentVersion = "1.0.0"

func main() {
	// Resolve the path before any update: afterwards the running file is
	// no longer the one installed under this name.
	executable, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}

	application := app.New()
	window := application.NewWindow(appName)

	selfUpdate, confirmHealthy := newSelfUpdate()
	if selfUpdate.Updater != nil {
		guard := &installGuard{Updater: selfUpdate.Updater}
		selfUpdate.Updater = guard
		selfUpdate.Restart = func() error { return restart(application, executable) }
		selfUpdate.OnApplied = logOutcome

		// The dialog protects itself; the window around it is the
		// application's to protect.
		window.SetCloseIntercept(func() {
			if !guard.installing.Load() {
				window.Close()
			}
		})
	}

	window.SetContent(container.NewCenter(widget.NewButton("Check for updates", func() {
		go check(window, selfUpdate)
	})))
	window.Resize(fyne.NewSize(800, 700))

	// Reaching this point is the health check of this example; a real
	// application should verify more before retiring the previous version.
	application.Lifecycle().SetOnStarted(func() {
		go confirmHealthy(context.Background())
	})

	window.ShowAndRun()
}

// logOutcome records every update attempt. The paths are set on success and
// when a failure may have changed the program file.
func logOutcome(applied update.Applied, err error) {
	if err != nil {
		log.Printf("update failed (target %q, previous %q): %v", applied.Path, applied.Backup, err)

		return
	}

	log.Printf("installed %s at %s, previous version kept at %q", applied.Version, applied.Path, applied.Backup)
}

// check looks for a release and shows the dialog with the outcome.
func check(window fyne.Window, selfUpdate update.SelfUpdate) {
	result, err := latest(context.Background())

	fyne.Do(func() {
		if err != nil {
			dialog.ShowError(err, window)

			return
		}

		update.ShowDialog(window, result, update.Options{SelfUpdate: selfUpdate})
	})
}

func latest(ctx context.Context) (updates.Result, error) {
	source, err := github.New("example-org/example-app")
	if err != nil {
		return updates.Result{}, err
	}

	return updates.NewChecker(updates.CheckerOptions{}).Check(ctx, updates.Target{
		CurrentVersion: currentVersion,
		Source:         source,
	})
}

// installGuard remembers that an installation is in progress.
type installGuard struct {
	update.Updater

	installing atomic.Bool
}

// Apply implements update.Updater.
func (g *installGuard) Apply(
	ctx context.Context, result updates.Result, onProgress func(update.Progress),
) (update.Applied, error) {
	defer g.installing.Store(false)

	return g.Updater.Apply(ctx, result, func(p update.Progress) {
		if p.Stage == update.StageInstalling {
			g.installing.Store(true)
		}

		onProgress(p)
	})
}

// restart starts the installed version and quits this one. A real
// application saves its state first and returns an error if it cannot.
func restart(application fyne.App, executable string) error {
	command := exec.Command(executable, os.Args[1:]...) //nolint:gosec // restarting this very program
	if err := command.Start(); err != nil {
		return err
	}

	application.Quit()

	return nil
}
