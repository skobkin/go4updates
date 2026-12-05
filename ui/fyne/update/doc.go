// Package update presents a release check result in a Fyne dialog.
//
// [NewDialog] builds a dialog from an updates.Result: it names the installed
// and the latest version, renders the release changelog as Markdown through
// the [markdown] package, and offers an "Open release" action next to a plain
// close action.
//
//	update.ShowDialog(window, result, update.Options{
//		Markdown: markdown.Options{RemoteImages: true},
//		Format:   releasefmt.Options{ShortCommitSHA: true},
//	})
//
// The dialog renders the result it is given: it never discovers releases,
// compares versions, or subscribes to a watcher. The open action opens the
// release page through Options.OpenURL, or through the running Fyne
// application when no opener is configured.
//
// Self-update is opt-in through [Options.SelfUpdate]. With it the dialog
// offers to apply the update, shows download, verification, extraction and
// installation progress, and offers a restart through the application's own
// handler. SelfUpdate.OnApplied reports the outcome of every attempt to the
// application. It never updates without the user asking, never terminates the
// process, and never cleans up the previous executable: call
// selfupdate.Updater.Cleanup after the next healthy start, and let it finish
// before offering another update. This package does not import selfupdate; the
// selfupdater subpackage connects the two, so a build that leaves it out
// contains no self-update code.
//
//	updater, err := selfupdate.New(selfupdate.WithAppName("example-app"))
//	if err != nil {
//		return err
//	}
//	update.ShowDialog(window, result, update.Options{
//		SelfUpdate: update.SelfUpdate{Updater: selfupdater.New(updater)},
//	})
package update
