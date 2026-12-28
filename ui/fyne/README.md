# go4updates/ui/fyne

Fyne integration for [go4updates](https://github.com/skobkin/go4updates),
provided as a separate Go module so the core library stays free of GUI
dependencies.

Two packages:

- [`markdown`](markdown/) — generic Markdown renderer for Fyne `widget.RichText`,
  reusable independently of update checking. Remote images are disabled by
  default; when explicitly enabled, only HTTP(S) sources are fetched, under
  configurable size and time limits.
- [`update`](update/) — a ready-made "update available" dialog that renders
  release notes through `releasefmt` and the `markdown` package, and can
  optionally apply the update. Its
  [`selfupdater`](update/selfupdater/) subpackage connects it to the core
  `selfupdate` package.

## Installation

Requires Go 1.25 or newer, Fyne 2.8.3 or newer, and
[`github.com/skobkin/go4updates`](https://github.com/skobkin/go4updates). Both
modules are added automatically as dependencies:

```sh
go get github.com/skobkin/go4updates/ui/fyne
```

## Usage

```go
import (
    fyneupdate "github.com/skobkin/go4updates/ui/fyne/update"
)

// Show the dialog in one call, or use NewDialog for custom presentation.
fyneupdate.ShowDialog(window, result, fyneupdate.Options{})
```

`result` is an `updates.Result` produced by the core library — see the
[root README](https://github.com/skobkin/go4updates#readme) for checking
releases and watching multiple targets, and the package documentation for the
full option sets of both packages. With zero options the dialog only shows
release information.

## Self-update

Self-update is opt-in. Give the dialog an updater and it offers to apply the
release:

```go
import (
    "log"

    "github.com/skobkin/go4updates/selfupdate"
    fyneupdate "github.com/skobkin/go4updates/ui/fyne/update"
    "github.com/skobkin/go4updates/ui/fyne/update/selfupdater"
)

updater, err := selfupdate.New(selfupdate.WithAppName("example-app"))
if err != nil {
    return err
}

fyneupdate.ShowDialog(window, result, fyneupdate.Options{
    SelfUpdate: fyneupdate.SelfUpdate{
        Updater: selfupdater.New(updater),
        // Optional. Save state, start the new version, and quit.
        Restart: restart,
        // Optional. Called once for every attempt, off the UI goroutine.
        OnApplied: func(applied fyneupdate.Applied, err error) {
            if err != nil {
                // The paths are set only if the program file may have changed.
                log.Printf("update failed (target %q, previous %q): %v", applied.Path, applied.Backup, err)
                return
            }
            log.Printf("installed %s at %s", applied.Version, applied.Path)
        },
    },
})
```

The dialog then shows the download (size, speed, elapsed and remaining time
when known), verification, extraction, and installation. Download,
verification, and extraction can be canceled, also by closing the dialog.
Once installation starts, Close is disabled and `Hide` does nothing. Failures
are shown with their details and offer Retry where another attempt makes
sense. `NewDialog` and the dialog it returns must be used on the UI goroutine.

`OnApplied` reports each attempt to the application, successful or not, even if
the dialog was closed while it ran. It runs before the dialog draws the outcome,
on the goroutine that applied the update: use `fyne.Do` for widgets and return
quickly.

An update is offered only when all of these allow it:

1. **The build.** Put the wiring above in a file with `//go:build
   !no_selfupdate`, and a stub in one with `//go:build no_selfupdate`. The
   `update` package does not import `selfupdate`, so a build with
   `-tags no_selfupdate` contains no self-update code.
2. **The application.** `SelfUpdate{Disabled: true, DisabledReason: "Updates
   are managed by your package manager."}` shows a disabled action with the
   reason. Without an updater and without `Disabled` there is no action.
3. **The installation.** When the dialog opens, the updater selects the asset
   and runs `CheckInstallability`; a blocker disables the action and is
   explained. The library never attempts privilege escalation.

Two things remain the application's job:

- The dialog never removes the previous executable. Call
  `updater.Cleanup` after the next healthy start, and let it finish before
  offering an update: it retires whatever backup it finds, including one made
  by an update that ran first.
- The dialog does not intercept closing the parent window. Use
  `window.SetCloseIntercept` if the application must not exit while an
  installation runs.

[`examples/fyne-selfupdate`](examples/fyne-selfupdate/) is a complete
application with both build variants. It enables checking only after its
startup cleanup and allows one dialog and one attempt at a time. Resolve
`os.Executable` at startup, before any update, if your restart handler needs it.

That example starts the new version and then quits, which does not work if the
application allows only one running instance: the new process finds the old one
still holding the lock.
[`examples/fyne-selfupdate-singleinstance`](examples/fyne-selfupdate-singleinstance/)
shows the order such an application needs: the restart handler records the
request and quits, and the new version is started after the lock is released.

A custom `update.Updater` can replace the adapter; return `*update.Error` to
control the summary shown and whether Retry is offered, and report
`update.StageInstalling` before replacing anything. Its `Apply` returns an
`update.Applied`: the installation on success, the zero value when nothing
changed, and the paths involved when a failure may have changed the program.

## License

MIT — see [LICENSE](LICENSE).
