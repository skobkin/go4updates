package update

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// dialogHarness is a self-update dialog whose background work runs when the
// test says so.
type dialogHarness struct {
	d      *selfUpdateDialog
	window fyne.Window
	jobs   []func()
	queued []func() // held UI dispatches, while held is set
	held   bool
	now    time.Time
	closed int
}

func newDialogHarness(t *testing.T, config SelfUpdate) *dialogHarness {
	t.Helper()
	newTestApp(t)

	h := &dialogHarness{window: test.NewWindow(nil), now: time.Unix(1000, 0)}
	h.window.Resize(fyne.NewSize(800, 600))
	h.d = newSelfUpdateDialog(h.window, available(), Options{SelfUpdate: config}, controllerDeps{
		spawn: func(job func()) { h.jobs = append(h.jobs, job) },
		dispatch: func(f func()) {
			if h.held {
				h.queued = append(h.queued, f)

				return
			}

			f()
		},
		now:    func() time.Time { return h.now },
		ticker: func(func()) func() { return func() {} },
	})
	h.d.SetOnClosed(func() { h.closed++ })

	return h
}

func (h *dialogHarness) run() {
	for len(h.jobs) > 0 {
		job := h.jobs[0]
		h.jobs = h.jobs[1:]
		job()
	}
}

func (h *dialogHarness) visible() bool {
	return h.window.Canvas().Overlays().Top() != nil
}

func TestNewDialogStaysViewOnlyByDefault(t *testing.T) {
	newTestApp(t)

	built := NewDialog(test.NewWindow(nil), available(), Options{SelfUpdate: SelfUpdate{
		Restart: func() error { return nil },
	}})

	if _, ok := built.(*dialog.CustomDialog); !ok {
		t.Fatalf("view-only options built %T", built)
	}
}

func TestSelfUpdateDialogWalksThroughAnUpdate(t *testing.T) {
	fake := &fakeUpdater{}
	h := newDialogHarness(t, SelfUpdate{Updater: fake, Restart: func() error { return nil }})
	panel := h.d.panel

	if !panel.action.Visible() || !panel.action.Disabled() || panel.progress.Visible() {
		t.Fatal("before show the action must be visible, disabled and without progress")
	}

	h.d.Show()
	h.run()

	if panel.action.Text != "Update" || panel.action.Disabled() {
		t.Fatalf("after preflight: %q disabled=%v", panel.action.Text, panel.action.Disabled())
	}

	fake.apply = func(_ context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading, AssetName: testAsset})

		if !panel.progress.Visible() || panel.bar.Visible() || !panel.busy.Visible() {
			t.Fatal("unknown size must use the infinite bar")
		}

		if want := "Downloading " + testAsset; panel.stage.Text != want {
			t.Fatalf("stage = %q, want %q", panel.stage.Text, want)
		}

		report(Progress{Stage: StageDownloading, AssetName: testAsset, Current: 10, Total: 10})

		if !panel.bar.Visible() || panel.busy.Visible() || panel.bar.Value != 1 {
			t.Fatalf("known size must use the progress bar, value %v", panel.bar.Value)
		}

		report(Progress{Stage: StageInstalling})

		if !panel.dismiss.Disabled() || !panel.action.Disabled() {
			t.Fatal("close and action must be disabled while installing")
		}

		h.d.Hide()
		h.d.Dismiss()

		if !h.visible() || h.closed != 0 {
			t.Fatal("the dialog was dismissed during installation")
		}

		return nil
	}

	test.Tap(panel.action)
	h.run()

	if panel.progress.Visible() || panel.action.Text != "Restart" || panel.dismiss.Disabled() {
		t.Fatalf("after success: progress=%v action=%q", panel.progress.Visible(), panel.action.Text)
	}

	test.Tap(panel.dismiss)

	if h.visible() || h.closed != 1 {
		t.Fatal("Close did not hide the dialog")
	}
}

func TestSelfUpdateDialogShowsSelectableDetails(t *testing.T) {
	fake := &fakeUpdater{apply: func(context.Context, func(Progress)) error { return errors.New("boom") }}
	h := newDialogHarness(t, SelfUpdate{Updater: fake})
	h.d.Show()
	h.run()
	test.Tap(h.d.panel.action)
	h.run()

	panel := h.d.panel
	if panel.message.Text != "The update failed" || panel.message.Importance != widget.DangerImportance {
		t.Fatalf("message = %q", panel.message.Text)
	}

	if !panel.detail.Visible() || !panel.detail.Selectable || panel.detail.Text != "boom" {
		t.Fatalf("detail = %q", panel.detail.Text)
	}

	h.d.Hide()
	h.d.Show()

	if !h.visible() || panel.action.Text != "Retry" {
		t.Fatalf("reopened: %q", panel.action.Text)
	}
}

func TestSelfUpdateDialogShowsTheDisabledReason(t *testing.T) {
	h := newDialogHarness(t, SelfUpdate{Disabled: true, DisabledReason: "Managed by Flatpak."})
	h.d.Show()
	h.run()

	panel := h.d.panel
	if !panel.action.Visible() || !panel.action.Disabled() || panel.message.Text != "Managed by Flatpak." {
		t.Fatalf("action visible=%v message=%q", panel.action.Visible(), panel.message.Text)
	}
}

// A shown Fyne dialog does not grow with its content, so the section must
// never ask for more room than it had when the dialog opened.
func TestSelfUpdateDialogKeepsItsSize(t *testing.T) {
	fake := &fakeUpdater{}
	h := newDialogHarness(t, SelfUpdate{Updater: fake})
	h.d.Show()

	opened := h.d.MinSize()

	assertSameSize := func(state string) {
		t.Helper()

		if got := h.d.MinSize(); got != opened {
			t.Fatalf("%s: dialog needs %v, was shown with %v", state, got, opened)
		}
	}

	h.run()
	assertSameSize("ready")

	fake.apply = func(_ context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading, AssetName: testAsset, Current: 1, Total: 10})
		h.d.controller.tick()
		assertSameSize("downloading")

		return errors.New(strings.Repeat("a long diagnostic detail ", 40))
	}

	test.Tap(h.d.panel.action)
	h.run()
	assertSameSize("failed")
}

// The reserved section must not push the buttons off a small window.
func TestSelfUpdateDialogStaysCloseToTheViewOnlyHeight(t *testing.T) {
	h := newDialogHarness(t, SelfUpdate{Updater: &fakeUpdater{}})
	h.d = newSelfUpdateDialog(h.window, populatedResult(), Options{SelfUpdate: SelfUpdate{Disabled: true}}, fyneDeps())

	viewOnly := NewDialog(h.window, populatedResult(), Options{})

	if got, limit := h.d.MinSize().Height, viewOnly.MinSize().Height+40; got > limit {
		t.Fatalf("self-update dialog is %v high, want at most %v", got, limit)
	}
}

// A hidden dialog is no longer rendered, so closing it must itself stop the
// infinite bar's animation.
func TestHidingStopsTheInfiniteBar(t *testing.T) {
	fake := &fakeUpdater{}
	h := newDialogHarness(t, SelfUpdate{Updater: fake})
	h.d.Show()
	h.run()

	fake.apply = func(ctx context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading, AssetName: testAsset})
		h.d.Hide()

		if h.d.panel.busy.Visible() {
			t.Fatal("the infinite bar still runs in a hidden dialog")
		}

		return ctx.Err()
	}

	test.Tap(h.d.panel.action)
	h.run()
}

// The button must act on what it shows, not on the state it has not drawn yet.
func TestTappingAStaleCancelDoesNotRestart(t *testing.T) {
	restarts := 0
	h := newDialogHarness(t, SelfUpdate{Updater: &fakeUpdater{}, Restart: func() error {
		restarts++

		return nil
	}})
	h.d.Show()
	h.run()
	test.Tap(h.d.panel.action)

	h.held = true
	h.run()
	h.now = h.now.Add(time.Second)

	if h.d.panel.action.Text != "Cancel" {
		t.Fatalf("setup: the button shows %q", h.d.panel.action.Text)
	}

	test.Tap(h.d.panel.action)

	if restarts != 0 {
		t.Fatal("tapping Cancel restarted the application")
	}
}
