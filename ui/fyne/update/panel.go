package update

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// selfUpdateHeight is the room reserved for the self-update section. A shown
// Fyne dialog does not grow with its content, so the section has a fixed
// height and scrolls anything longer.
const selfUpdateHeight = float32(130)

// selfUpdatePanel holds the widgets of the self-update part of the dialog:
// the section shown in the dialog body and the two buttons it drives.
type selfUpdatePanel struct {
	// root is the fixed-size section, body the stack of widgets inside it.
	root *container.Scroll
	body *fyne.Container

	message *widget.Label
	detail  *widget.Label

	progress *fyne.Container
	stage    *widget.Label
	bar      *widget.ProgressBar
	busy     *widget.ProgressBarInfinite
	stats    *widget.Label

	action  *widget.Button
	dismiss *widget.Button

	// shown is the meaning of action as last drawn.
	shown actionID
}

// newSelfUpdatePanel builds the widgets; apply fills them in.
func newSelfUpdatePanel() *selfUpdatePanel {
	p := &selfUpdatePanel{
		message: newWrappedLabel(),
		detail:  newWrappedLabel(),
		stage:   newWrappedLabel(),
		bar:     widget.NewProgressBar(),
		busy:    widget.NewProgressBarInfinite(),
		stats:   newWrappedLabel(),
		action:  widget.NewButton(updateLabel, nil),
		dismiss: widget.NewButton(dismissLabel, nil),
	}
	p.detail.Selectable = true
	// The stats line already carries the percentage.
	p.bar.TextFormatter = func() string { return "" }
	p.action.Importance = widget.SuccessImportance
	p.busy.Hide()

	p.progress = container.NewVBox(p.stage, p.bar, p.busy, p.stats)
	p.body = container.NewVBox(p.progress, p.message, p.detail)
	p.root = container.NewVScroll(p.body)
	p.root.SetMinSize(fyne.NewSize(changelogMinWidth, selfUpdateHeight))

	return p
}

func newWrappedLabel() *widget.Label {
	label := widget.NewLabel("")
	label.Wrapping = fyne.TextWrapWord

	return label
}

// apply shows v. It must run on the UI goroutine.
func (p *selfUpdatePanel) apply(v view) {
	p.message.Importance = widget.MediumImportance

	switch {
	case v.isError:
		p.message.Importance = widget.DangerImportance
	case v.isSuccess:
		p.message.Importance = widget.SuccessImportance
	}

	setText(p.message, v.message)
	setText(p.detail, v.detail)

	setVisible(p.progress, v.showProgress)
	p.stage.SetText(v.stage)
	setText(p.stats, v.stats)

	// The infinite bar animates while visible, so it is hidden whenever the
	// progress section is.
	setVisible(p.bar, v.showProgress && v.determinate)
	setVisible(p.busy, v.showProgress && !v.determinate)
	p.bar.SetValue(v.fraction)

	p.shown = v.actionID
	p.action.SetText(v.actionLabel)
	setEnabled(p.action, v.actionEnabled)
	setVisible(p.action, v.actionVisible)
	setEnabled(p.dismiss, v.closeEnabled)

	p.body.Refresh()
	p.root.Refresh()
}

// setText shows label with text, hiding it when there is none.
func setText(label *widget.Label, text string) {
	label.Text = text
	label.Refresh()
	setVisible(label, text != "")
}

func setVisible(object fyne.CanvasObject, visible bool) {
	if visible {
		object.Show()
	} else {
		object.Hide()
	}
}

func setEnabled(button *widget.Button, enabled bool) {
	if enabled {
		button.Enable()
	} else {
		button.Disable()
	}
}
