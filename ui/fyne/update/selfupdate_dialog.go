package update

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	updates "github.com/skobkin/go4updates"
)

// refreshInterval is how often the numbers of a running update are redrawn.
const refreshInterval = 250 * time.Millisecond

// selfUpdateDialog is the update dialog with a self-update action. It ties
// showing and hiding to the lifecycle of the state machine.
type selfUpdateDialog struct {
	*dialog.CustomDialog

	controller *controller
	panel      *selfUpdatePanel
}

var _ dialog.Dialog = (*selfUpdateDialog)(nil)

// fyneDeps runs background work on goroutines and UI work through fyne.Do.
func fyneDeps() controllerDeps {
	return controllerDeps{
		spawn:    func(job func()) { go job() },
		dispatch: fyne.Do,
		now:      time.Now,
		ticker:   newTicker(refreshInterval),
	}
}

// newSelfUpdateDialog builds the dialog with the self-update section. The
// render dependency of deps is filled in here.
func newSelfUpdateDialog(parent fyne.Window, result updates.Result, opts Options, deps controllerDeps) *selfUpdateDialog {
	panel := newSelfUpdatePanel()
	content := newDialogContent(result, opts, panel.root)

	deps.render = panel.apply
	d := &selfUpdateDialog{
		CustomDialog: dialog.NewCustomWithoutButtons(dialogTitle, content.root, parent),
		controller:   newController(result, opts.SelfUpdate, deps),
		panel:        panel,
	}

	panel.dismiss.OnTapped = d.Hide
	panel.action.OnTapped = func() { d.controller.activate(panel.shown) }
	d.SetButtons([]fyne.CanvasObject{panel.dismiss, content.open, panel.action})
	d.controller.refresh()

	return d
}

// Show shows the dialog and runs the pending preflight check.
func (d *selfUpdateDialog) Show() {
	d.CustomDialog.Show()
	d.controller.show()
}

// Hide cancels a running check or download and hides the dialog. It does
// nothing while an update is being installed.
func (d *selfUpdateDialog) Hide() {
	if d.controller.closeRequested() {
		// Nothing is rendered from here on until Show, so stop the
		// animation now.
		d.panel.busy.Hide()
		d.CustomDialog.Hide()
	}
}

// Dismiss is the same as Hide.
func (d *selfUpdateDialog) Dismiss() {
	d.Hide()
}
