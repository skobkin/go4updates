package update

import (
	"context"
	"errors"
	"sync"
	"time"

	updates "github.com/skobkin/go4updates"
)

// cancelGuard is how long after the start of an update the action button
// ignores clicks, so that the second click of a double click on Update does
// not cancel the update it just started.
const cancelGuard = 500 * time.Millisecond

// phase is the state of the self-update part of a dialog.
type phase uint8

const (
	phaseViewOnly    phase = iota // no self-update action at all
	phaseUnavailable              // the action is shown disabled
	phaseUnchecked                // the preflight has not run yet
	phaseChecking                 // the preflight is running
	phaseReady                    // an update can be started
	phaseRunning                  // Apply is running
	phaseFailed                   // the last run failed or was canceled
	phaseSucceeded                // the update is installed
)

// controllerDeps are the seams between the controller and its environment.
type controllerDeps struct {
	// spawn runs a job in the background.
	spawn func(job func())

	// dispatch runs f on the UI goroutine. It is only called from background
	// goroutines.
	dispatch func(f func())

	now func() time.Time

	// ticker calls tick periodically until stop is called.
	ticker func(tick func()) (stop func())

	// render shows a view. It is only called on the UI goroutine.
	render func(view)
}

// controller is the self-update state machine of one dialog. Methods named
// after user actions run on the UI goroutine; the background jobs report back
// through observe, tick, and the finish methods.
type controller struct {
	result updates.Result
	config SelfUpdate
	deps   controllerDeps

	mu sync.Mutex

	phase  phase
	closed bool

	// generation identifies the current preflight or run; reports carrying
	// an older one are dropped.
	generation uint64
	cancel     context.CancelFunc

	run runState

	asset      string
	message    string
	detail     string
	canceled   bool
	retryable  bool
	restarting bool
	restartErr error
}

// newController returns the state machine for result under config.
func newController(result updates.Result, config SelfUpdate, deps controllerDeps) *controller {
	c := &controller{result: result, config: config, deps: deps}

	switch {
	case config.Disabled:
		c.phase = phaseUnavailable
		c.message = config.DisabledReason

		if c.message == "" {
			c.message = textPolicyDisabled
		}
	case config.Updater == nil:
		c.phase = phaseViewOnly
	case result.Status != updates.StatusUpdateAvailable || result.Latest == nil:
		c.phase = phaseUnavailable
	default:
		c.phase = phaseUnchecked
	}

	return c
}

// show is called when the dialog is shown; it starts a pending preflight.
func (c *controller) show() {
	c.mu.Lock()
	c.closed = false

	var job func()

	if c.phase == phaseUnchecked {
		ctx, cancel := context.WithCancel(context.Background())
		c.generation++
		c.phase, c.cancel = phaseChecking, cancel
		generation := c.generation
		job = func() {
			defer cancel()

			asset, err := c.config.Updater.Check(ctx, c.result)
			c.finishCheck(generation, asset, err)
		}
	}
	c.mu.Unlock()

	c.refresh()

	if job != nil {
		c.deps.spawn(job)
	}
}

// finishCheck records the outcome of a preflight.
func (c *controller) finishCheck(generation uint64, asset string, err error) {
	c.mu.Lock()

	if generation != c.generation || c.phase != phaseChecking {
		c.mu.Unlock()

		return
	}

	if err != nil {
		c.phase = phaseUnavailable
		c.message, c.detail, _ = describe(err, textUnavailable)
	} else {
		c.phase, c.asset = phaseReady, asset
	}
	c.mu.Unlock()

	c.deps.dispatch(c.refresh)
}

// describe splits err into a readable summary, a diagnostic detail, and
// whether retrying makes sense.
func describe(err error, fallback string) (summary, detail string, retryable bool) {
	var typed *Error
	if !errors.As(err, &typed) {
		return fallback, err.Error(), true
	}

	if typed.Err != nil {
		detail = typed.Err.Error()
	}

	return typed.Summary, detail, typed.Retryable
}

// activate handles a click on the action button. shown is the action the
// clicked button displayed; a click on one that no longer matches the state is
// dropped, and the pending redraw shows what the button does now.
func (c *controller) activate(shown actionID) {
	c.mu.Lock()

	if shown.kind == actionNone || shown != c.viewLocked().actionID {
		c.mu.Unlock()

		return
	}

	switch shown.kind {
	case actionStart:
		c.mu.Unlock()
		c.start()

		return
	case actionCancel:
		if c.deps.now().Sub(c.run.startedAt) >= cancelGuard {
			c.cancelRunLocked()
		}
	case actionRestart:
		c.restarting = true
		c.mu.Unlock()

		err := c.config.Restart()

		c.mu.Lock()
		c.restarting, c.restartErr = false, err
	}
	c.mu.Unlock()

	c.refresh()
}

// start begins applying the update. Only the UI goroutine calls it.
func (c *controller) start() {
	ctx, cancel := context.WithCancel(context.Background())

	c.mu.Lock()
	now := c.deps.now()
	c.generation++
	generation := c.generation
	c.phase, c.cancel = phaseRunning, cancel
	c.message, c.detail, c.canceled = "", "", false
	c.run = runState{startedAt: now, stageAt: now, asset: c.asset}
	c.run.speed.start(now)
	c.mu.Unlock()

	c.refresh()

	stop := c.deps.ticker(c.tick)

	c.deps.spawn(func() {
		defer cancel()

		applied, err := c.config.Updater.Apply(ctx, c.result, func(p Progress) { c.observe(generation, p) })

		stop()

		// Reported here, once per call, independently of what finish makes of
		// the outcome and of whether anything is drawn.
		if c.config.OnApplied != nil {
			c.config.OnApplied(applied, err)
		}

		c.finish(generation, err)
	})
}

// cancelRunLocked cancels the running update unless it is already installing.
// The caller holds c.mu, which observe also takes to commit the run, so the
// two cannot interleave.
func (c *controller) cancelRunLocked() {
	if c.run.committed || c.run.canceling {
		return
	}

	c.run.canceling = true
	c.cancel()
}

// observe records a progress report of the run. Stage changes and completed
// byte counts are shown at once; everything else waits for the next tick.
func (c *controller) observe(generation uint64, p Progress) {
	c.mu.Lock()

	if generation != c.generation || c.phase != phaseRunning || (c.run.committed && p.Stage < StageInstalling) {
		c.mu.Unlock()

		return
	}

	changed := !c.run.reported || p.Stage != c.run.stage
	if changed {
		now := c.deps.now()
		c.run.reported, c.run.stage, c.run.stageAt = true, p.Stage, now
		c.run.speed.start(now)
		c.run.current, c.run.total = 0, 0
	}

	completed := p.Total > 0 && p.Current == p.Total && c.run.current != p.Current
	c.run.current, c.run.total = p.Current, p.Total
	c.run.label = p.VerificationLabel

	if p.AssetName != "" {
		c.run.asset = p.AssetName
	}

	if p.Stage >= StageInstalling {
		c.run.committed = true
	}
	c.mu.Unlock()

	if changed || completed {
		c.deps.dispatch(c.refresh)
	}
}

// tick refreshes the numbers of a running update, including while no
// progress arrives.
func (c *controller) tick() {
	c.mu.Lock()
	if c.phase == phaseRunning && c.run.reported && c.run.stage == StageDownloading {
		c.run.speed.sample(c.run.current, c.deps.now())
	}
	c.mu.Unlock()

	c.deps.dispatch(c.refresh)
}

// finish records the outcome of a run. A successful Apply is reported as
// success even when a cancellation was requested too late.
func (c *controller) finish(generation uint64, err error) {
	c.mu.Lock()

	if generation != c.generation || c.phase != phaseRunning {
		c.mu.Unlock()

		return
	}

	if err == nil {
		c.phase = phaseSucceeded
	} else {
		c.phase = phaseFailed
		c.message, c.detail, c.retryable = describe(err, textFailed)

		var typed *Error

		ambiguous := errors.As(err, &typed) && !typed.Retryable
		if c.run.canceling && !ambiguous && errors.Is(err, context.Canceled) {
			c.message, c.detail, c.retryable, c.canceled = textCanceled, "", true, true
		}
	}
	c.mu.Unlock()

	c.deps.dispatch(c.refresh)
}

// closeRequested handles the dialog being closed. It reports false while an
// installation is running, which must not be abandoned; otherwise anything
// in progress is canceled and no further views are rendered until show.
func (c *controller) closeRequested() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch c.phase {
	case phaseRunning:
		if c.run.committed {
			return false
		}

		c.cancelRunLocked()
	case phaseChecking:
		c.cancel()
		c.generation++
		c.phase = phaseUnchecked
	}

	c.closed = true

	return true
}

// refresh renders the current state. Because it always reads the latest
// state, a late dispatch can never bring back an outdated one.
func (c *controller) refresh() {
	c.mu.Lock()
	closed := c.closed
	v := c.viewLocked()
	c.mu.Unlock()

	if !closed {
		c.deps.render(v)
	}
}

// viewLocked builds the view of the current state. The caller holds c.mu.
func (c *controller) viewLocked() view {
	v := view{
		actionVisible: c.phase != phaseViewOnly,
		actionLabel:   updateLabel,
		closeEnabled:  true,
	}

	switch c.phase {
	case phaseUnavailable:
		v.message, v.detail = c.message, c.detail
	case phaseChecking:
		v.actionLabel = checkingLabel
	case phaseReady:
		v.actionEnabled, v.actionID = true, c.actionIDLocked(actionStart)
		v.message = textReady + c.asset
	case phaseRunning:
		c.runningViewLocked(&v)
	case phaseFailed:
		v.message, v.detail, v.isError = c.message, c.detail, !c.canceled

		if c.retryable {
			v.actionLabel, v.actionEnabled = retryLabel, true
			v.actionID = c.actionIDLocked(actionStart)
		}
	case phaseSucceeded:
		v.message, v.isSuccess = textInstalled, true
		v.actionVisible = c.config.Restart != nil
		v.actionLabel, v.actionEnabled = restartLabel, !c.restarting

		if v.actionVisible && v.actionEnabled {
			v.actionID = c.actionIDLocked(actionRestart)
		}

		if c.restartErr != nil {
			v.message, v.detail = textRestartFailed, c.restartErr.Error()
			v.isSuccess, v.isError = false, true
		}
	}

	return v
}

// runningViewLocked fills in the view of a running update.
func (c *controller) runningViewLocked(v *view) {
	v.showProgress = true
	v.stage = c.run.stageText()
	v.stats = c.run.statsText(c.deps.now())
	v.fraction, v.determinate = c.run.fraction()

	switch {
	case c.run.committed:
		v.actionLabel, v.closeEnabled = installingLabel, false
	case c.run.canceling:
		v.actionLabel = cancelingLabel
	default:
		v.actionLabel, v.actionEnabled = cancelLabel, true
		v.actionID = c.actionIDLocked(actionCancel)
	}
}

// actionIDLocked ties kind to the current preflight or run. The caller holds c.mu.
func (c *controller) actionIDLocked(kind actionKind) actionID {
	return actionID{kind: kind, generation: c.generation}
}

// newTicker returns a ticker dependency firing every interval.
func newTicker(interval time.Duration) func(func()) func() {
	return func(tick func()) func() {
		ticker := time.NewTicker(interval)
		done := make(chan struct{})

		go func() {
			defer ticker.Stop()

			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					tick()
				}
			}
		}()

		return func() { close(done) }
	}
}
