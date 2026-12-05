package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	updates "github.com/skobkin/go4updates"
)

const testAsset = "example-app_1.5.0_linux_amd64.tar.gz"

// fakeUpdater is a scripted Updater.
type fakeUpdater struct {
	checks, applies int

	applied Applied // what Apply says it did

	checkErr error
	check    func(ctx context.Context) // runs inside Check
	apply    func(ctx context.Context, report func(Progress)) error
}

func (f *fakeUpdater) Check(ctx context.Context, _ updates.Result) (string, error) {
	f.checks++

	if f.check != nil {
		f.check(ctx)
	}

	if f.checkErr != nil {
		return "", f.checkErr
	}

	return testAsset, nil
}

func (f *fakeUpdater) Apply(ctx context.Context, _ updates.Result, report func(Progress)) (Applied, error) {
	f.applies++

	if f.apply == nil {
		return f.applied, nil
	}

	err := f.apply(ctx, report)

	return f.applied, err
}

// harness drives a controller on the test goroutine: background work is
// queued, UI dispatch is immediate, and the clock only moves when told to.
type harness struct {
	t *testing.T
	c *controller

	jobs    []func()
	queued  []func() // held UI dispatches, while delayed is set
	delayed bool
	now     time.Time
	tick    func()
	renders int
	last    view
}

func newHarness(t *testing.T, result updates.Result, config SelfUpdate) *harness {
	t.Helper()

	h := &harness{t: t, now: time.Unix(1000, 0)}
	h.c = newController(result, config, controllerDeps{
		spawn: func(job func()) { h.jobs = append(h.jobs, job) },
		dispatch: func(f func()) {
			if h.delayed {
				h.queued = append(h.queued, f)

				return
			}

			f()
		},
		now: func() time.Time { return h.now },
		ticker: func(tick func()) func() {
			h.tick = tick

			return func() { h.tick = nil }
		},
		render: func(v view) {
			h.renders++
			h.last = v
		},
	})
	h.c.refresh()

	return h
}

// run executes the queued background jobs.
func (h *harness) run() {
	h.t.Helper()

	for len(h.jobs) > 0 {
		job := h.jobs[0]
		h.jobs = h.jobs[1:]
		job()
	}
}

func (h *harness) advance(d time.Duration) { h.now = h.now.Add(d) }

// click presses the action button as it is currently shown.
func (h *harness) click() { h.c.activate(h.last.actionID) }

// flush runs the UI dispatches held back so far.
func (h *harness) flush() {
	h.delayed = false

	for len(h.queued) > 0 {
		f := h.queued[0]
		h.queued = h.queued[1:]
		f()
	}
}

// ready shows the dialog and completes the preflight.
func (h *harness) ready() {
	h.t.Helper()
	h.c.show()
	h.run()

	if !h.last.actionEnabled || h.last.actionLabel != updateLabel {
		h.t.Fatalf("not ready: %+v", h.last)
	}
}

// start presses Update and runs the scripted Apply.
func (h *harness) start() {
	h.t.Helper()
	h.ready()
	h.click()
	h.run()
}

func available() updates.Result {
	return updates.Result{
		CurrentVersion: "1.4.0",
		Status:         updates.StatusUpdateAvailable,
		Latest:         &updates.Release{Version: "1.5.0"},
	}
}

func TestViewOnlyConfigurationHasNoAction(t *testing.T) {
	h := newHarness(t, available(), SelfUpdate{})
	h.c.show()

	if h.last.actionVisible || !h.last.closeEnabled || len(h.jobs) != 0 {
		t.Fatalf("view-only dialog got %+v with %d jobs", h.last, len(h.jobs))
	}
}

func TestGatesDisableTheAction(t *testing.T) {
	upToDate := available()
	upToDate.Status = updates.StatusUpToDate

	noRelease := available()
	noRelease.Latest = nil

	tests := []struct {
		name       string
		result     updates.Result
		config     SelfUpdate
		wantReason string
		wantDetail string
		wantChecks int
	}{
		{name: "up to date", result: upToDate, config: SelfUpdate{Updater: &fakeUpdater{}}},
		{name: "no release", result: noRelease, config: SelfUpdate{Updater: &fakeUpdater{}}},
		{
			name: "policy with default reason", result: available(),
			config:     SelfUpdate{Updater: &fakeUpdater{}, Disabled: true},
			wantReason: "Self-update is disabled by this application.",
		},
		{
			name: "policy without updater", result: available(),
			config:     SelfUpdate{Disabled: true, DisabledReason: "Updates are managed by your package manager."},
			wantReason: "Updates are managed by your package manager.",
		},
		{
			name: "preflight with readable error", result: available(),
			config: SelfUpdate{Updater: &fakeUpdater{checkErr: &Error{
				Summary: "No download for this platform", Err: io.ErrUnexpectedEOF,
			}}},
			wantReason: "No download for this platform", wantDetail: "unexpected EOF", wantChecks: 1,
		},
		{
			name: "preflight with plain error", result: available(),
			config:     SelfUpdate{Updater: &fakeUpdater{checkErr: errors.New("boom")}},
			wantReason: "Self-update is not available.", wantDetail: "boom", wantChecks: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, tt.result, tt.config)
			h.c.show()
			h.run()
			h.click()
			h.run()

			v := h.last
			if !v.actionVisible || v.actionEnabled || v.message != tt.wantReason || v.detail != tt.wantDetail {
				t.Fatalf("got %+v, want disabled with %q / %q", v, tt.wantReason, tt.wantDetail)
			}

			if fake, ok := tt.config.Updater.(*fakeUpdater); ok {
				if fake.checks != tt.wantChecks || fake.applies != 0 {
					t.Fatalf("checks = %d, applies = %d", fake.checks, fake.applies)
				}
			}
		})
	}
}

func TestPreflightShowsCheckingThenTheAssetName(t *testing.T) {
	h := newHarness(t, available(), SelfUpdate{Updater: &fakeUpdater{}})
	h.c.show()

	if h.last.actionEnabled || h.last.actionLabel != "Checking…" {
		t.Fatalf("during preflight: %+v", h.last)
	}

	h.run()

	if want := "Ready to install " + testAsset; h.last.message != want {
		t.Fatalf("message = %q, want %q", h.last.message, want)
	}
}

func TestDownloadProgressIsTruthful(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(_ context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading, AssetName: testAsset})

		if want := "Downloading " + testAsset; h.last.stage != want || !h.last.showProgress || h.last.determinate {
			t.Fatalf("transition: %+v", h.last)
		}

		rendersBefore := h.renders

		h.advance(8 * time.Second)
		report(Progress{Stage: StageDownloading, AssetName: testAsset, Current: 43_500_000, Total: 64_000_000})

		if h.renders != rendersBefore {
			t.Fatal("an intermediate byte event was pushed straight to the UI")
		}

		h.tick()

		want := "67%  43.5 / 64 MB  5.4 MB/s  Elapsed 8s  ETA 4s"
		if h.last.stats != want || !h.last.determinate || h.last.fraction < 0.679 || h.last.fraction > 0.680 {
			t.Fatalf("stats = %q (fraction %v), want %q", h.last.stats, h.last.fraction, want)
		}

		// Review focus: a stalled download keeps the clock running, and the
		// speed and the estimate disappear.
		for range 60 {
			h.advance(time.Second)
			h.tick()
		}

		if want := "67%  43.5 / 64 MB  Elapsed 1m 08s"; h.last.stats != want {
			t.Fatalf("stalled stats = %q, want %q", h.last.stats, want)
		}

		// Review focus: more bytes than announced never exceed 100% and
		// carry no estimate.
		h.advance(time.Second)
		report(Progress{Stage: StageDownloading, AssetName: testAsset, Current: 70_000_000, Total: 64_000_000})
		h.tick()

		if h.last.fraction != 1 || h.last.stats[:5] != "100% " {
			t.Fatalf("overrun: %+v", h.last)
		}

		if got := h.last.stats; containsETA(got) {
			t.Fatalf("overrun shows an estimate: %q", got)
		}

		return nil
	}

	h.start()
}

func containsETA(s string) bool {
	for i := 0; i+3 <= len(s); i++ {
		if s[i:i+3] == "ETA" {
			return true
		}
	}

	return false
}

func TestUnknownSizeHasNoPercentageOrEstimate(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(_ context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading, AssetName: testAsset})
		h.advance(2 * time.Second)
		report(Progress{Stage: StageDownloading, AssetName: testAsset, Current: 10_000_000})
		h.tick()

		if want := "10 MB  5 MB/s  Elapsed 2s"; h.last.stats != want || h.last.determinate {
			t.Fatalf("stats = %q determinate=%v, want %q", h.last.stats, h.last.determinate, want)
		}

		return nil
	}

	h.start()
}

func TestStageLabels(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(_ context.Context, report func(Progress)) error {
		steps := []struct {
			p           Progress
			stage       string
			stats       string
			determinate bool
		}{
			{Progress{Stage: StageVerifying, VerificationLabel: "SHA-256 checksum"}, "Verifying SHA-256 checksum…", "", false},
			{Progress{Stage: StageVerifying, Current: 50, Total: 100, VerificationLabel: "SHA-256 checksum"}, "Verifying SHA-256 checksum…", "50%", true},
			{Progress{Stage: StageExtracting}, "Extracting executable…", "", false},
			{Progress{Stage: StageInstalling}, "Installing update…", "", false},
		}

		for _, step := range steps {
			step.p.AssetName = testAsset
			report(step.p)
			h.tick()

			if h.last.stage != step.stage || h.last.stats != step.stats || h.last.determinate != step.determinate {
				t.Fatalf("%+v rendered as %+v", step.p, h.last)
			}
		}

		return nil
	}

	h.start()
}

func TestVerificationWithoutALabelIsGeneric(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(_ context.Context, report func(Progress)) error {
		report(Progress{Stage: StageVerifying})

		if want := "Verifying downloaded file…"; h.last.stage != want {
			t.Fatalf("stage = %q, want %q", h.last.stage, want)
		}

		return nil
	}

	h.start()
}

func TestCancelReturnsToARetryableState(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(ctx context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading})

		if h.last.actionLabel != "Cancel" || !h.last.actionEnabled || !h.last.closeEnabled {
			t.Fatalf("running: %+v", h.last)
		}

		// Review focus: the second click of a double click must not cancel.
		h.advance(100 * time.Millisecond)
		h.click()

		if ctx.Err() != nil {
			t.Fatal("a double click canceled the update")
		}

		h.advance(time.Second)
		h.click()

		if ctx.Err() == nil {
			t.Fatal("Cancel did not cancel the context")
		}

		if h.last.actionLabel != "Canceling…" || h.last.actionEnabled {
			t.Fatalf("canceling: %+v", h.last)
		}

		h.click() // a further click starts nothing

		return fmt.Errorf("downloading: %w", ctx.Err())
	}

	h.start()

	v := h.last
	if v.message != "Update canceled" || v.isError || v.actionLabel != "Retry" || !v.actionEnabled || v.showProgress {
		t.Fatalf("after cancel: %+v", v)
	}

	if fake.applies != 1 || h.tick != nil {
		t.Fatalf("applies = %d, ticker still running = %v", fake.applies, h.tick != nil)
	}

	fake.apply = nil

	h.click()
	h.run()

	if fake.applies != 2 || !h.last.isSuccess {
		t.Fatalf("retry: applies = %d, %+v", fake.applies, h.last)
	}
}

// Review focus: when the cancellation came too late, the truth wins.
func TestSuccessAfterCancelIsReportedAsSuccess(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(_ context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading})
		h.advance(time.Second)
		h.click()

		return nil
	}

	h.start()

	if !h.last.isSuccess {
		t.Fatalf("got %+v", h.last)
	}
}

func TestClosingCancelsAndSilencesTheRun(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(ctx context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading})

		if !h.c.closeRequested() {
			t.Fatal("close refused while downloading")
		}

		if ctx.Err() == nil {
			t.Fatal("close did not cancel")
		}

		renders := h.renders

		report(Progress{Stage: StageVerifying})
		h.tick()

		if h.renders != renders {
			t.Fatal("a closed dialog was updated")
		}

		return ctx.Err()
	}

	h.start()

	h.c.show()

	if h.last.message != "Update canceled" || h.last.actionLabel != "Retry" {
		t.Fatalf("reopened: %+v", h.last)
	}
}

func TestInstallingRefusesCancelAndClose(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(ctx context.Context, report func(Progress)) error {
		report(Progress{Stage: StageInstalling})

		if h.last.actionEnabled || h.last.closeEnabled {
			t.Fatalf("installing: %+v", h.last)
		}

		h.advance(time.Second)
		h.click()

		if h.c.closeRequested() {
			t.Fatal("close accepted while installing")
		}

		if ctx.Err() != nil {
			t.Fatal("the installation was canceled")
		}

		return nil
	}

	h.start()

	if !h.last.closeEnabled {
		t.Fatalf("close still disabled: %+v", h.last)
	}
}

func TestDuplicateActivationStartsOneUpdate(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})
	h.ready()
	h.click()
	h.click()
	h.run()

	if fake.applies != 1 {
		t.Fatalf("applies = %d", fake.applies)
	}
}

func TestSuccessOffersRestartOnlyWithAHandler(t *testing.T) {
	const success = "Update installed successfully. Restart required to use the new version."

	t.Run("without handler", func(t *testing.T) {
		h := newHarness(t, available(), SelfUpdate{Updater: &fakeUpdater{}})
		h.start()

		if h.last.message != success || h.last.actionVisible || !h.last.closeEnabled {
			t.Fatalf("got %+v", h.last)
		}
	})

	t.Run("with failing then working handler", func(t *testing.T) {
		restarts := 0
		failure := errors.New("unsaved work")

		h := newHarness(t, available(), SelfUpdate{Updater: &fakeUpdater{}, Restart: func() error {
			restarts++

			return failure
		}})
		h.start()

		if h.last.message != success || h.last.actionLabel != "Restart" || !h.last.actionEnabled || restarts != 0 {
			t.Fatalf("got %+v after %d restarts", h.last, restarts)
		}

		h.click()

		if restarts != 1 || !h.last.isError || h.last.detail != "unsaved work" || h.last.actionLabel != "Restart" {
			t.Fatalf("failed restart: %+v", h.last)
		}

		failure = nil

		h.click()

		if restarts != 2 || h.last.isError || h.last.message != success {
			t.Fatalf("second restart: %+v", h.last)
		}
	})
}

func TestApplyFailures(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		message   string
		detail    string
		retryable bool
	}{
		{"plain error", errors.New("boom"), "The update failed", "boom", true},
		{
			"retryable", &Error{Summary: "The download failed verification", Retryable: true, Err: errors.New("digest")},
			"The download failed verification", "digest", true,
		},
		{
			"replaced", &Error{Summary: "May already be replaced", Err: context.Canceled},
			"May already be replaced", "context canceled", false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeUpdater{apply: func(context.Context, func(Progress)) error { return tt.err }}
			h := newHarness(t, available(), SelfUpdate{Updater: fake})
			h.start()

			v := h.last
			if !v.isError || v.message != tt.message || v.detail != tt.detail || v.actionEnabled != tt.retryable {
				t.Fatalf("got %+v", v)
			}

			h.click()
			h.run()

			want := 1
			if tt.retryable {
				want = 2
			}

			if fake.applies != want {
				t.Fatalf("applies = %d, want %d", fake.applies, want)
			}
		})
	}
}

func TestEventsAfterApplyReturnedAreDropped(t *testing.T) {
	var late func(Progress)

	fake := &fakeUpdater{apply: func(_ context.Context, report func(Progress)) error {
		late = report

		return nil
	}}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})
	h.start()

	renders := h.renders

	late(Progress{Stage: StageDownloading})

	if h.renders != renders || !h.last.isSuccess {
		t.Fatalf("a stale event changed the dialog: %+v", h.last)
	}
}

// With asynchronous dispatch an update can finish while the button still says
// Cancel. Clicking it then must not do what the next label would do.
func TestStaleClickAfterSuccessDoesNotRestart(t *testing.T) {
	restarts := 0
	h := newHarness(t, available(), SelfUpdate{Updater: &fakeUpdater{}, Restart: func() error {
		restarts++

		return nil
	}})
	h.ready()
	h.click()

	h.delayed = true
	h.run()

	if h.last.actionLabel != "Cancel" {
		t.Fatalf("setup: the button shows %q", h.last.actionLabel)
	}

	h.advance(time.Second)
	h.click()

	if restarts != 0 {
		t.Fatal("clicking Cancel restarted the application")
	}

	h.flush()
	h.click()

	if restarts != 1 {
		t.Fatalf("restarts = %d after clicking Restart", restarts)
	}
}

func TestStaleClickAfterFailureDoesNotRetry(t *testing.T) {
	fake := &fakeUpdater{apply: func(context.Context, func(Progress)) error { return errors.New("boom") }}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})
	h.ready()
	h.click()

	h.delayed = true
	h.run()

	h.advance(time.Second)
	h.click()
	h.run()

	if fake.applies != 1 {
		t.Fatalf("clicking Cancel started another attempt: applies = %d", fake.applies)
	}

	h.flush()
	h.click()
	h.run()

	if fake.applies != 2 {
		t.Fatalf("applies = %d after clicking Retry", fake.applies)
	}
}

// With the installing redraw still pending, Cancel and Close look usable.
// Neither may cancel the installation.
func TestCancelAndCloseWithAPendingInstallingRedraw(t *testing.T) {
	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(ctx context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading})

		h.delayed = true
		report(Progress{Stage: StageInstalling})

		if h.last.actionLabel != cancelLabel || !h.last.actionEnabled || !h.last.closeEnabled {
			t.Fatalf("setup: %+v", h.last)
		}

		h.advance(time.Second)
		h.click()

		if h.c.closeRequested() {
			t.Fatal("Close was accepted while installing")
		}

		if ctx.Err() != nil {
			t.Fatal("the installation was canceled")
		}

		h.flush()

		if h.last.actionLabel != installingLabel || h.last.actionEnabled || h.last.closeEnabled {
			t.Fatalf("after the redraw: %+v", h.last)
		}

		return nil
	}

	h.start()

	if !h.last.isSuccess {
		t.Fatalf("after installing: %+v", h.last)
	}
}

// A run that reached installation must not leave its retry uncancelable, and
// its own Cancel button must not act on the retry.
func TestCancelAfterRetryingAFailedInstallation(t *testing.T) {
	var firstCancel actionID

	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})

	fake.apply = func(_ context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading})
		firstCancel = h.last.actionID

		h.delayed = true
		report(Progress{Stage: StageInstalling})

		return &Error{Summary: "not installed", Retryable: true, Err: errors.New("rename failed")}
	}
	h.start()
	h.flush()

	if h.last.actionLabel != retryLabel || !h.last.actionEnabled {
		t.Fatalf("after the failure: %+v", h.last)
	}

	fake.apply = func(ctx context.Context, report func(Progress)) error {
		h.delayed = true
		report(Progress{Stage: StageDownloading})

		h.advance(time.Second)
		h.c.activate(firstCancel)

		if ctx.Err() != nil {
			t.Fatal("the Cancel button of the failed attempt canceled the retry")
		}

		h.click()

		if ctx.Err() == nil {
			t.Fatal("Cancel did not cancel the retry")
		}

		return ctx.Err()
	}
	h.click()
	h.run()
	h.flush()

	v := h.last
	if fake.applies != 2 || v.message != textCanceled || v.actionLabel != retryLabel || !v.actionEnabled {
		t.Fatalf("applies = %d, after canceling the retry: %+v", fake.applies, v)
	}
}

// outcomes records what OnApplied was told.
type outcomes struct {
	applied []Applied
	errs    []error
}

func (o *outcomes) record(applied Applied, err error) {
	o.applied = append(o.applied, applied)
	o.errs = append(o.errs, err)
}

func installedPaths() Applied {
	return Applied{
		Version: "1.5.0",
		Asset:   updates.Asset{Name: testAsset},
		Path:    "/opt/example-app/example-app",
		Backup:  "/opt/example-app/example-app.go4updates.old",
	}
}

func TestOnAppliedReportsEveryAttemptOnce(t *testing.T) {
	var got outcomes

	failure := errors.New("boom")
	fake := &fakeUpdater{apply: func(context.Context, func(Progress)) error { return failure }}
	h := newHarness(t, available(), SelfUpdate{Updater: fake, OnApplied: got.record})
	h.start()

	if len(got.errs) != 1 || !errors.Is(got.errs[0], failure) {
		t.Fatalf("after the failed attempt: %v", got.errs)
	}

	fake.apply, fake.applied = nil, installedPaths()
	h.click()
	h.run()
	h.c.closeRequested()
	h.c.show()

	if len(got.errs) != 2 || got.errs[1] != nil || got.applied[1] != installedPaths() {
		t.Fatalf("after the retry: %+v %v", got.applied, got.errs)
	}
}

// The application learns the outcome whether or not anything is drawn: with
// the dialog hidden, and before the UI has run a single dispatch.
func TestOnAppliedDoesNotDependOnRendering(t *testing.T) {
	var got outcomes

	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake, OnApplied: got.record})

	fake.apply = func(ctx context.Context, report func(Progress)) error {
		report(Progress{Stage: StageDownloading})
		h.c.closeRequested()

		return ctx.Err()
	}

	h.ready()
	h.click()
	h.delayed = true
	h.run()

	if len(got.errs) != 1 || !errors.Is(got.errs[0], context.Canceled) {
		t.Fatalf("hidden dialog: %v", got.errs)
	}
}

// The hook runs before the outcome is drawn, so the application has seen it
// before the user can act on it. A failure that may have changed the program
// file keeps the paths.
func TestOnAppliedComesBeforeTheOutcomeAndKeepsPaths(t *testing.T) {
	replaced := &Error{Summary: "May already be replaced", Err: errors.New("sync failed")}
	fake := &fakeUpdater{
		applied: installedPaths(),
		apply:   func(context.Context, func(Progress)) error { return replaced },
	}

	var (
		h     *harness
		calls int
	)

	h = newHarness(t, available(), SelfUpdate{Updater: fake, OnApplied: func(applied Applied, err error) {
		calls++

		if h.last.isError {
			t.Fatalf("the outcome was already shown: %+v", h.last)
		}

		if applied != installedPaths() || !errors.Is(err, replaced) {
			t.Fatalf("got %+v, %v", applied, err)
		}
	}})
	h.start()

	if calls != 1 || !h.last.isError {
		t.Fatalf("calls = %d, view %+v", calls, h.last)
	}
}

// Review focus: hiding during the preflight must not leave "Checking…".
func TestReopeningAfterAClosedPreflightChecksAgain(t *testing.T) {
	var canceled bool

	fake := &fakeUpdater{}
	h := newHarness(t, available(), SelfUpdate{Updater: fake})
	fake.check = func(ctx context.Context) { canceled = ctx.Err() != nil }

	h.c.show()
	h.c.closeRequested()
	h.run()

	if !canceled {
		t.Fatal("close did not cancel the preflight")
	}

	h.ready()

	if fake.checks != 2 {
		t.Fatalf("checks = %d", fake.checks)
	}
}

// Progress arrives on a worker goroutine while the UI goroutine renders;
// run with -race.
func TestProgressDeliveryAcrossGoroutines(t *testing.T) {
	ui := make(chan func(), 1024)
	done := make(chan struct{})

	var wg sync.WaitGroup

	var last view

	fake := &fakeUpdater{apply: func(_ context.Context, report func(Progress)) error {
		for i := range int64(500) {
			report(Progress{Stage: StageDownloading, AssetName: testAsset, Current: i, Total: 500})
		}

		report(Progress{Stage: StageInstalling})

		return nil
	}}

	c := newController(available(), SelfUpdate{Updater: fake}, controllerDeps{
		spawn:    func(job func()) { wg.Go(job) },
		dispatch: func(f func()) { ui <- f },
		now:      time.Now,
		ticker:   newTicker(time.Millisecond),
		render:   func(v view) { last = v },
	})

	c.show()
	wg.Wait()

	for len(ui) > 0 {
		(<-ui)()
	}

	c.activate(last.actionID)

	go func() {
		wg.Wait()
		close(done)
	}()

	for {
		select {
		case f := <-ui:
			f()
		case <-done:
			for len(ui) > 0 {
				(<-ui)()
			}

			if !last.isSuccess {
				t.Fatalf("final view: %+v", last)
			}

			return
		}
	}
}
