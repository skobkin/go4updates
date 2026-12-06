//go:build !no_selfupdate

package main

import (
	"context"
	"log"

	"github.com/skobkin/go4updates/selfupdate"
	"github.com/skobkin/go4updates/ui/fyne/update"
	"github.com/skobkin/go4updates/ui/fyne/update/selfupdater"
)

// newSelfUpdate is the enabled wiring of standalone builds. The returned
// function retires the previous version after a healthy start.
func newSelfUpdate() (update.SelfUpdate, func(context.Context)) {
	updater, err := selfupdate.New(selfupdate.WithAppName(appName))
	if err != nil {
		log.Printf("self-update is unavailable: %v", err)

		return update.SelfUpdate{Disabled: true, DisabledReason: "Self-update could not be set up."},
			func(context.Context) {}
	}

	return update.SelfUpdate{Updater: selfupdater.New(updater)}, func(ctx context.Context) {
		if err := updater.Cleanup(ctx); err != nil {
			log.Printf("cleaning up after an update: %v", err)
		}
	}
}
