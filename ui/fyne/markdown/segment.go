package markdown

import (
	"context"
	"image"
	"image/color"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	// placeholderHeight is the height of the box shown while an image is
	// being loaded.
	placeholderHeight = float32(72)

	// placeholderBorderWidth is the stroke width of the placeholder border.
	placeholderBorderWidth = float32(1)

	// placeholderLabel is the description used when an image has no title.
	placeholderLabel = "Image"
)

// Placeholder texts. They double as the state a rendered segment is in.
const (
	textImageLoading     = "Loading image..."
	textImageDisabled    = "Remote images are disabled"
	textImageUnsupported = "Unsupported image link"
	textImageUnavailable = "Image unavailable"
)

// loadedImage is a decoded image together with the size it is rendered at.
type loadedImage struct {
	picture image.Image
	size    fyne.Size
}

// visual builds the canvas object showing the image.
func (l *loadedImage) visual() fyne.CanvasObject {
	picture := canvas.NewImageFromImage(l.picture)
	picture.FillMode = canvas.ImageFillContain
	picture.SetMinSize(l.size)

	return container.NewGridWrap(l.size, picture)
}

// lazyImageSegment is a rich text image segment that shows a placeholder
// immediately and loads the image in the background.
//
// It is created for a single [NewRichText] call and rendered by a single
// widget, so the background work it starts is owned by this segment alone.
type lazyImageSegment struct {
	// Source is the image location.
	Source fyne.URI

	// Title is a short human readable description of the image.
	Title string

	// Alignment is the horizontal alignment of the image inside its text.
	Alignment fyne.TextAlign

	loader *imageLoader

	// mu guards the rendering state below, and is held only for the short
	// stretches where that state or the placeholder contents change.
	mu      sync.Mutex
	visual  *fyne.Container
	slot    int // index of the image or its placeholder in visual
	started bool
	failed  bool
	decoded *loadedImage

	// cell is the table cell widget showing the segment, or nil when the
	// segment is not part of a table.
	cell *widget.RichText
}

// newLazyImageSegment replaces an image segment produced by the Markdown
// parser.
func newLazyImageSegment(origin *widget.ImageSegment, loader *imageLoader) *lazyImageSegment {
	return &lazyImageSegment{
		Source:    origin.Source,
		Title:     origin.Title,
		Alignment: origin.Alignment,
		loader:    loader,
	}
}

// Inline returns false: images are rendered as blocks.
func (s *lazyImageSegment) Inline() bool {
	return false
}

// Textual returns the plain text representation of the segment.
func (s *lazyImageSegment) Textual() string {
	return "Image " + strings.TrimSpace(s.Title)
}

// Visual returns the image when it is loaded already, and otherwise a
// placeholder for it. The first call starts the background load when the
// loading policy allows it.
//
// Every call builds a fresh visual, and the outcome of the load is applied to
// the latest one. The load itself is never repeated: Fyne may ask for a new
// visual on every refresh, and a finished load causes a refresh.
func (s *lazyImageSegment) Visual() fyne.CanvasObject {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.visual, s.slot = alignedContainer(s.Alignment, s.content())

	if !s.started && s.loader.allows(s.Source) {
		s.started = true

		go s.load()
	}

	return s.visual
}

// content builds the object showing the current state of the image. It must
// be called with mu held.
func (s *lazyImageSegment) content() fyne.CanvasObject {
	switch {
	case s.decoded != nil:
		return s.decoded.visual()

	case s.failed:
		return s.loader.placeholder(s.label(), textImageUnavailable)

	default:
		return s.loader.placeholder(s.label(), s.loader.blockedText(s.Source))
	}
}

// Update keeps an existing visual in sync with the segment. A visual keeps
// its own contents once built, so there is nothing to copy over.
func (s *lazyImageSegment) Update(fyne.CanvasObject) {}

// Select does nothing: images have no selectable text.
func (s *lazyImageSegment) Select(_, _ fyne.Position) {}

// SelectedText returns the empty string: images have no text.
func (s *lazyImageSegment) SelectedText() string {
	return ""
}

// Unselect does nothing: images have no selectable text.
func (s *lazyImageSegment) Unselect() {}

// load fetches and decodes the image and hands the outcome to the segment. It
// runs in its own goroutine. A failure is logged and reported through the
// placeholder.
func (s *lazyImageSegment) load() {
	decoded, err := s.loader.load(context.Background(), s.Source)
	if err != nil {
		fyne.LogError("go4updates: ui/fyne/markdown: loading image", err)
	}

	fyne.Do(func() {
		s.apply(decoded)
	})
}

// apply replaces the placeholder of the current visual with the loaded image,
// or with a placeholder naming the failure when no image was decoded. It runs
// on the Fyne main thread.
func (s *lazyImageSegment) apply(decoded *loadedImage) {
	s.mu.Lock()

	s.decoded = decoded
	s.failed = decoded == nil

	root, cell := s.visual, s.cell
	root.Objects[s.slot] = s.content()

	s.mu.Unlock()

	root.Refresh()

	// Rich text widgets cache their minimum size until they are refreshed.
	// The innermost one goes first, because the outer one measures it.
	if cell != nil {
		cell.Refresh()
	}

	// An owner without a size was never laid out, so its segments may be shown
	// by another widget. Refreshing it would build visuals nobody sees, and
	// the images still loading would be applied to those.
	if owner := s.loader.owner; owner != nil && !owner.Size().IsZero() {
		owner.Refresh()
	}
}

// label returns the description shown inside the placeholder.
func (s *lazyImageSegment) label() string {
	title := strings.TrimSpace(s.Title)
	if title == "" {
		return placeholderLabel
	}

	return title
}

// lazyTableSegment is a table segment whose cells may hold lazily loaded
// images. Fyne renders every cell with a rich text widget of its own, which
// the images have to know to refresh it once they are loaded.
type lazyTableSegment struct {
	widget.TableSegment
}

// Visual returns a new grid laying out the table cells.
func (s *lazyTableSegment) Visual() fyne.CanvasObject {
	visual := s.TableSegment.Visual()
	assignCells(visual)

	return visual
}

// assignCells tells every lazily loaded image below object which cell widget
// shows it.
func assignCells(object fyne.CanvasObject) {
	switch current := object.(type) {
	case *container.Scroll:
		assignCells(current.Content)

	case *fyne.Container:
		for _, child := range current.Objects {
			assignCells(child)
		}

	case *widget.RichText:
		for _, segment := range current.Segments {
			if picture, ok := segment.(*lazyImageSegment); ok {
				picture.mu.Lock()
				picture.cell = current
				picture.mu.Unlock()
			}
		}
	}
}

// alignedContainer places object inside a container that aligns it according
// to alignment, and returns the container together with the slot holding the
// object.
func alignedContainer(alignment fyne.TextAlign, object fyne.CanvasObject) (*fyne.Container, int) {
	switch alignment {
	case fyne.TextAlignLeading:
		return container.NewHBox(object, layout.NewSpacer()), 0

	case fyne.TextAlignTrailing:
		return container.NewHBox(layout.NewSpacer(), object), 1

	default:
		return container.NewHBox(layout.NewSpacer(), object, layout.NewSpacer()), 1
	}
}

// newImagePlaceholder builds the box shown while an image is loading, when it
// failed to load, and when the policy keeps it hidden. It is width wide.
func newImagePlaceholder(width float32, title, status string) fyne.CanvasObject {
	titleLabel := widget.NewLabel(title)
	titleLabel.Alignment = fyne.TextAlignCenter
	titleLabel.Importance = widget.MediumImportance
	titleLabel.Truncation = fyne.TextTruncateEllipsis

	statusLabel := widget.NewLabel(status)
	statusLabel.Alignment = fyne.TextAlignCenter
	statusLabel.Importance = widget.LowImportance

	return container.NewGridWrap(
		fyne.NewSize(width, placeholderHeight),
		container.NewStack(
			placeholderBackground(),
			placeholderFrame(),
			container.NewPadded(container.NewVBox(
				container.NewCenter(titleLabel),
				container.NewCenter(statusLabel),
			)),
		),
	)
}

// placeholderFrame builds the outlined rectangle framing a placeholder.
func placeholderFrame() *canvas.Rectangle {
	frame := canvas.NewRectangle(color.Transparent)
	frame.StrokeColor = borderColor()
	frame.StrokeWidth = placeholderBorderWidth

	return frame
}

// placeholderBackground builds the filled rectangle behind a placeholder.
func placeholderBackground() *canvas.Rectangle {
	background := canvas.NewRectangle(placeholderColor())
	background.CornerRadius = 4

	return background
}

// placeholderColor returns a faint input background color, falling back to
// plain grey before an application exists.
func placeholderColor() color.Color {
	app := fyne.CurrentApp()
	if app == nil {
		return color.NRGBA{R: 0, G: 0, B: 0, A: 10}
	}

	background := toNRGBA(app.Settings().Theme().Color(theme.ColorNameInputBackground, app.Settings().ThemeVariant()))
	background.A = 55

	return background
}

// borderColor returns the placeholder border color, falling back to plain
// grey before an application exists.
func borderColor() color.Color {
	app := fyne.CurrentApp()
	if app == nil {
		return color.NRGBA{R: 120, G: 120, B: 120, A: 90}
	}

	border := toNRGBA(app.Settings().Theme().Color(theme.ColorNameForeground, app.Settings().ThemeVariant()))
	border.A = 80

	return border
}

// toNRGBA converts c into an 8-bit RGBA color so its alpha can be toned down.
func toNRGBA(c color.Color) color.NRGBA {
	red, green, blue, alpha := c.RGBA()

	//nolint:gosec // RGBA() returns 16-bit channels, so shifting them right by 8 yields the 8-bit value.
	return color.NRGBA{
		R: uint8(red >> 8),
		G: uint8(green >> 8),
		B: uint8(blue >> 8),
		A: uint8(alpha >> 8),
	}
}
