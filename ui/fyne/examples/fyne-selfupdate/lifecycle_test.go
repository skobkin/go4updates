package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"fyne.io/fyne/v2/test"

	updates "github.com/skobkin/go4updates"
	"github.com/skobkin/go4updates/ui/fyne/update"
)

// scriptedUpdater runs apply for every Apply.
type scriptedUpdater struct {
	update.Updater

	apply func(report func(update.Progress))
}

func (s scriptedUpdater) Apply(
	_ context.Context, _ updates.Result, report func(update.Progress),
) (update.Applied, error) {
	s.apply(report)

	return update.Applied{}, nil
}

// A second attempt must neither run alongside the first nor, by finishing,
// declare the first one's installation over.
func TestInstallGuardRunsOneAttemptAtATime(t *testing.T) {
	var (
		calls      int
		installing = make(chan struct{})
		release    = make(chan struct{})
		finished   = make(chan struct{})
	)

	guard := &installGuard{Updater: scriptedUpdater{apply: func(report func(update.Progress)) {
		calls++

		if calls == 1 {
			report(update.Progress{Stage: update.StageInstalling})
			close(installing)
			<-release
		}
	}}}
	apply := func() error {
		_, err := guard.Apply(context.Background(), updates.Result{}, func(update.Progress) {})

		return err
	}

	go func() {
		defer close(finished)

		_ = apply()
	}()

	<-installing

	err := apply()

	var typed *update.Error
	if !errors.As(err, &typed) || !typed.Retryable {
		t.Errorf("the overlapping attempt returned %v, want a retryable *update.Error", err)
	}

	if !guard.installing.Load() {
		t.Error("the overlapping attempt ended the running installation's protection")
	}

	close(release)
	<-finished

	if calls != 1 || guard.installing.Load() {
		t.Fatalf("calls = %d, installing = %v", calls, guard.installing.Load())
	}

	if err := apply(); err != nil || calls != 2 {
		t.Fatalf("a later attempt: %v, calls = %d", err, calls)
	}
}

// The cleanup retires the backup it finds, so no update may start before it is
// done: it would retire the backup of that update.
func TestNothingStartsBeforeTheStartupCleanup(t *testing.T) {
	test.NewTempApp(t)

	var events []string

	button := newCheckButton(func(func()) { events = append(events, "check") })
	test.Tap(button)

	cleanUpThenEnable(context.Background(), func(context.Context) {
		test.Tap(button)

		if !button.Disabled() {
			t.Error("the button is enabled during the cleanup")
		}

		events = append(events, "cleanup")
	}, button, func(f func()) { f() })

	test.Tap(button)

	if want := []string{"cleanup", "check"}; !slices.Equal(events, want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
}

func TestOnlyOneCheckOrDialogAtATime(t *testing.T) {
	test.NewTempApp(t)

	window := test.NewTempWindow(t, nil)

	var (
		checks int
		done   func()
	)

	button := newCheckButton(func(d func()) { checks, done = checks+1, d })
	button.Enable()

	test.Tap(button)
	test.Tap(button)

	if checks != 1 {
		t.Fatalf("checks = %d while one is pending", checks)
	}

	// The way stays closed while the dialog is open and reopens with it.
	for name, err := range map[string]error{"result": nil, "error": errors.New("offline")} {
		button.Disable()

		shown := present(window, updates.Result{}, err, update.SelfUpdate{}, done)

		if !button.Disabled() {
			t.Fatalf("%s: enabled while the dialog is open", name)
		}

		shown.Hide()

		if button.Disabled() {
			t.Fatalf("%s: still disabled after the dialog closed", name)
		}
	}
}
