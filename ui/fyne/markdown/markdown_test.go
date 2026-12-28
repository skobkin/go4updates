package markdown

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

func TestNewRichTextParsesSegments(t *testing.T) {
	newTestApp(t)

	body := "# Heading\n\nA paragraph.\n\n```go\nfmt.Println(\"hi\")\n```\n\n- first\n- second\n"

	rich := NewRichText(body, Options{})

	if len(rich.Segments) == 0 {
		t.Fatal("expected the parsed Markdown to produce segments")
	}

	text := segmentText(rich.Segments)
	for _, expected := range []string{"Heading", "A paragraph.", "fmt.Println(\"hi\")", "first", "second"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("expected the rendered text to contain %q, got:\n%s", expected, text)
		}
	}
}

func TestNewRichTextRewritesImageSegments(t *testing.T) {
	newTestApp(t)

	body := "![logo](https://example.com/logo.png)\n\n- ![nested](https://example.com/nested.png)\n"

	rich := NewRichText(body, Options{})

	if segments := collectLazySegments(rich.Segments); len(segments) != 2 {
		t.Fatalf("expected two lazily loaded image segments, found %d", len(segments))
	}

	if containsPlainImageSegment(rich.Segments) {
		t.Fatal("expected every parsed image segment to be replaced")
	}
}

func TestNewRichTextRewritesTableImageSegments(t *testing.T) {
	newTestApp(t)

	rich := NewRichText(tableMarkdown("https://example.com"), Options{})

	if segments := collectLazySegments(rich.Segments); len(segments) != 2 {
		t.Fatalf("expected two lazily loaded image segments, found %d", len(segments))
	}

	if containsPlainImageSegment(rich.Segments) {
		t.Fatal("expected every parsed image segment to be replaced")
	}
}

func TestNewRichTextTableImagesDisabledLoadNothing(t *testing.T) {
	newTestApp(t)

	server := newImageServer(t, testImage(t, formatPNG))
	rich := NewRichText(tableMarkdown(server.URL), Options{})

	layOut(t, rich)

	assertNever(t, func() bool { return server.count() > 0 })

	// The cells must have been built, or the lack of requests proves nothing.
	segments := collectLazySegments(rich.Segments)
	if len(segments) != 2 {
		t.Fatalf("expected two lazily loaded image segments, found %d", len(segments))
	}

	for _, segment := range segments {
		if got := statusTextOf(segment); got != textImageDisabled {
			t.Fatalf("expected the %q placeholder, got %q", textImageDisabled, got)
		}
	}
}

func TestNewRichTextLoadsRemoteTableImages(t *testing.T) {
	newTestApp(t)

	server := newImageServer(t, testImage(t, formatPNG))
	rich := NewRichText(tableMarkdown(server.URL), Options{RemoteImages: true})

	layOut(t, rich)

	for _, segment := range collectLazySegments(rich.Segments) {
		waitFor(t, func() bool { return containsImage(segment.visual) })
	}

	if got := server.count(); got != 2 {
		t.Fatalf("expected one request per image, got %d", got)
	}
}

func TestNewRichTextGrowsWithLoadedImages(t *testing.T) {
	const imageHeight = 300

	var body bytes.Buffer
	if err := png.Encode(&body, image.NewNRGBA(image.Rect(0, 0, imageHeight, imageHeight))); err != nil {
		t.Fatalf("encoding test image: %v", err)
	}

	tests := map[string]func(url string) string{
		"paragraph": imageMarkdown,
		"table":     tableMarkdown,
	}

	for name, markdown := range tests {
		t.Run(name, func(t *testing.T) {
			newTestApp(t)

			server := newImageServer(t, body.Bytes())
			rich := NewRichText(markdown(server.URL), Options{RemoteImages: true})

			layOut(t, rich)

			segments := collectLazySegments(rich.Segments)
			before := rich.MinSize().Height

			for _, segment := range segments {
				waitFor(t, func() bool { return containsImage(segment.visual) })
			}

			// The size is cached by Fyne, for the widget and for every cell.
			want := before + float32(len(segments))*(imageHeight-placeholderHeight)
			assertClose(t, want, rich.MinSize().Height, "height")
		})
	}
}

func TestNewRichTextSegmentsLoadInAnotherWidget(t *testing.T) {
	newTestApp(t)

	body := testImage(t, formatPNG)
	release := make(chan struct{})
	server := newCountingServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/slow.png" {
			<-release
		}

		_, _ = writer.Write(body)
	})

	text := fmt.Sprintf("![fast](%[1]s/fast.png)\n\n![slow](%[1]s/slow.png)\n", server.URL)
	segments := NewRichText(text, Options{RemoteImages: true}).Segments

	layOut(t, widget.NewRichText(segments...))

	images := collectLazySegments(segments)
	fast, slow := images[0].visual, images[1].visual

	waitFor(t, func() bool { return containsImage(fast) })
	close(release)

	// The first finished load must not detach the image still loading.
	waitFor(t, func() bool { return containsImage(slow) })
}

func TestNewRichTextAcceptsFormattedTaskLabels(t *testing.T) {
	newTestApp(t)

	// Fyne before 2.8.3 panics on task labels that do not start with text.
	rich := NewRichText("- [x] **bold** label\n- [ ] [link](https://example.com)\n", Options{})

	text := segmentText(rich.Segments)
	for _, want := range []string{"bold", "link"} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected %q in the rendered text %q", want, text)
		}
	}
}

func TestLazySegmentsKeepsTheInputTable(t *testing.T) {
	image := &widget.ImageSegment{Title: "logo"}
	table := &widget.TableSegment{
		Rows:       [][][]widget.RichTextSegment{{{image}}},
		Alignments: []fyne.TextAlign{fyne.TextAlignCenter},
	}

	rewritten := lazySegments([]widget.RichTextSegment{table}, newImageLoader(Options{}.withDefaults()))

	clone, ok := rewritten[0].(*lazyTableSegment)
	if !ok {
		t.Fatalf("expected a lazy table segment, got %T", rewritten[0])
	}

	if clone.Headers != nil {
		t.Fatal("expected a table without a header to stay without one")
	}

	if len(clone.Alignments) != 1 || clone.Alignments[0] != fyne.TextAlignCenter {
		t.Fatalf("expected the alignments to be kept, got %v", clone.Alignments)
	}

	if table.Rows[0][0][0] != image {
		t.Fatal("expected the input table to stay unchanged")
	}

	if len(collectLazySegments(rewritten)) != 1 {
		t.Fatal("expected the cell image to be replaced")
	}
}

// tableMarkdown returns a table with an image in its header and in its body.
func tableMarkdown(url string) string {
	return fmt.Sprintf("| ![head](%[1]s/head.png) |\n| --- |\n| ![body](%[1]s/body.png) |\n", url)
}

// containsPlainImageSegment reports whether an image segment produced by the
// Markdown parser is still present.
func containsPlainImageSegment(segments []widget.RichTextSegment) bool {
	for _, segment := range segments {
		switch current := segment.(type) {
		case *widget.ImageSegment:
			return true

		case *widget.ListSegment:
			if containsPlainImageSegment(current.Items) {
				return true
			}

		case *widget.ParagraphSegment:
			if containsPlainImageSegment(current.Texts) {
				return true
			}

		case *widget.TableSegment:
			if slices.ContainsFunc(tableCells(current), containsPlainImageSegment) {
				return true
			}

		case *lazyTableSegment:
			if slices.ContainsFunc(tableCells(&current.TableSegment), containsPlainImageSegment) {
				return true
			}
		}
	}

	return false
}
