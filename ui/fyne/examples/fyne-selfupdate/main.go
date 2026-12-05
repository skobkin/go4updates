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

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"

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

	button := newCheckButton(func(done func()) { go check(window, selfUpdate, done) })
	window.SetContent(container.NewCenter(button))
	window.Resize(fyne.NewSize(800, 700))

	// Reaching this point is the health check of this example; a real
	// application should verify more before retiring the previous version.
	// Checking for updates stays disabled until the cleanup is done.
	application.Lifecycle().SetOnStarted(func() {
		go cleanUpThenEnable(context.Background(), confirmHealthy, button, fyne.Do)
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
func check(window fyne.Window, selfUpdate update.SelfUpdate, done func()) {
	result, err := latest(context.Background())

	fyne.Do(func() { present(window, result, err, selfUpdate, done) })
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
