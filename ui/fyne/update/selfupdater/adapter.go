// Package selfupdater connects a *selfupdate.Updater to the Fyne update
// dialog.
//
// It is separate from the update package so that importing the dialog never
// pulls self-update code into a build. Import it only from the file that a
// "!no_selfupdate" build constraint guards:
//
//	updater, err := selfupdate.New(selfupdate.WithAppName("example-app"))
//	if err != nil {
//		return err
//	}
//	options := update.Options{
//		SelfUpdate: update.SelfUpdate{Updater: selfupdater.New(updater)},
//	}
package selfupdater

import (
	"context"

	updates "github.com/skobkin/go4updates"
	"github.com/skobkin/go4updates/selfupdate"
	"github.com/skobkin/go4updates/ui/fyne/update"
)

type adapter struct {
	updater *selfupdate.Updater
}

// New adapts updater to the dialog. A nil updater yields a nil
// [update.Updater], so the dialog offers no update action.
//
// Failures are reported as [*update.Error] with a readable summary; the
// original error stays available to errors.Is and errors.As.
func New(updater *selfupdate.Updater) update.Updater {
	if updater == nil {
		return nil
	}

	return adapter{updater: updater}
}

// Check selects the release asset and runs the installation preflight.
func (a adapter) Check(ctx context.Context, result updates.Result) (string, error) {
	if result.Latest == nil {
		return "", present(selfupdate.ErrNoRelease)
	}

	if result.Status != updates.StatusUpdateAvailable {
		return "", present(selfupdate.ErrNotUpdateAvailable)
	}

	asset, err := a.updater.SelectAsset(*result.Latest)
	if err != nil {
		return "", present(err)
	}

	if err := a.updater.CheckInstallability(ctx); err != nil {
		return "", present(err)
	}

	return asset.Name, nil
}

// Apply installs the release, translating the progress reports.
func (a adapter) Apply(
	ctx context.Context, result updates.Result, onProgress func(update.Progress),
) (update.Applied, error) {
	label := a.updater.VerificationDescription()
	installing := false

	done, err := a.updater.ApplyWithProgress(ctx, result, func(p selfupdate.Progress) {
		// The core calls back on this goroutine.
		installing = installing || p.Stage == selfupdate.StageInstalling

		if onProgress == nil {
			return
		}

		onProgress(update.Progress{
			Stage:             stage(p.Stage),
			AssetName:         p.AssetName,
			Current:           p.Current,
			Total:             p.Total,
			VerificationLabel: label,
		})
	})

	return applied(done), presentApply(done, err, installing)
}

// applied translates what the core reports it did.
func applied(done selfupdate.Applied) update.Applied {
	return update.Applied{Version: done.Version, Asset: done.Asset, Path: done.Path, Backup: done.Backup}
}

// stage translates a core stage. An unknown one is treated as installing,
// which is the stage that allows nothing to be canceled.
func stage(s selfupdate.Stage) update.Stage {
	switch s {
	case selfupdate.StageDownloading:
		return update.StageDownloading
	case selfupdate.StageVerifying:
		return update.StageVerifying
	case selfupdate.StageExtracting:
		return update.StageExtracting
	case selfupdate.StageCompleted:
		return update.StageCompleted
	default:
		return update.StageInstalling
	}
}
