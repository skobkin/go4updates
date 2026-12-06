// Command fyne-selfupdate-singleinstance demonstrates restarting after a
// self-update in an application that allows only one running instance:
//
//	go build ./examples/fyne-selfupdate-singleinstance
//	go build -tags no_selfupdate ./examples/fyne-selfupdate-singleinstance
//
// It concentrates on the restart. The install guard, the close intercept and
// the outcome logging of ../fyne-selfupdate apply here too and are left out.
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
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	updates "github.com/skobkin/go4updates"
	"github.com/skobkin/go4updates/source/github"
	"github.com/skobkin/go4updates/ui/fyne/update"
)

const (
	// appName is the application name release assets are matched against.
	appName = "example-app"
	// lockAddress is the loopback address held by the running instance.
	lockAddress = "127.0.0.1:47651"
)

// currentVersion is normally injected at build time.
var currentVersion = "1.0.0"

func main() {
	// Resolve the path before any update: afterwards the running file is
	// no longer the one installed under this name.
	executable, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}

	err = runSingleInstance(
		func() (func(), error) { return acquireLock(lockAddress) },
		runApplication,
		func() error { return startProgram(executable) },
	)
	if err != nil {
		log.Fatal(err)
	}
}

// runApplication shows the window until the application quits and reports
// whether the user asked to restart into an installed update.
func runApplication() (restart bool) {
	application := app.New()
	window := application.NewWindow(appName)

	selfUpdate, confirmHealthy := newSelfUpdate()
	if selfUpdate.Updater != nil {
		// Only record the request: the lock is still held here. A real
		// application saves its state first and returns an error if it cannot.
		selfUpdate.Restart = func() error {
			restart = true

			application.Quit()

			return nil
		}
	}

	var button *widget.Button

	// One check or dialog at a time, and none before the startup cleanup.
	button = widget.NewButton("Check for updates", func() {
		button.Disable()

		go check(window, selfUpdate, button.Enable)
	})
	button.Disable()

	window.SetContent(container.NewCenter(button))
	window.Resize(fyne.NewSize(800, 700))
	application.Lifecycle().SetOnStarted(func() {
		go func() {
			confirmHealthy(context.Background())
			fyne.Do(button.Enable)
		}()
	})

	window.ShowAndRun()

	return restart
}

// check looks for a release, shows the outcome, and calls done when that
// dialog closes.
func check(window fyne.Window, selfUpdate update.SelfUpdate, done func()) {
	result, err := latest(context.Background())

	fyne.Do(func() {
		var shown dialog.Dialog
		if err != nil {
			shown = dialog.NewError(err, window)
		} else {
			shown = update.NewDialog(window, result, update.Options{SelfUpdate: selfUpdate})
		}

		shown.SetOnClosed(done)
		shown.Show()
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

// startProgram starts the installed version without waiting for it. Drop any
// argument here that must not be repeated, such as a file to import.
func startProgram(executable string) error {
	command := exec.Command(executable, os.Args[1:]...) //nolint:gosec // restarting this very program

	return command.Start()
}
