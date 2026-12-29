package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// A Dynamic keeps the scroll offsets and typed text of the views its last
// run built, so different content needs an identity of its own.

func startSwitch(t *testing.T, d document, options ...nsgotest.Option) (*nsgotest.App, *workspace) {
	t.Helper()
	if nsgotest.Target() != "" {
		t.Skip("mock picker")
	}
	var w *workspace
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		w = newDesk(cx, "", nil, nil).workspace(cx, launchRequest{doc: &d})
		return w.session()
	}, append([]nsgotest.Option{nsgotest.Size(1100, 780), nsgotest.Locale("en")}, options...)...)
	return app, w
}

func openNext(t *testing.T, app *nsgotest.App, w *workspace, d document) {
	t.Helper()
	app.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{{Path: d.path}} }
	app.Key("mod+o")
	app.WaitUntil(5*time.Second, func() bool { return w.file.path == d.path })
	app.Advance(300 * time.Millisecond)
}

// scrolled is the furthest any scroll view at or below selector moved.
func scrolled(app *nsgotest.App, selector string) float64 {
	var walk func(v *nsgotest.View) float64
	walk = func(v *nsgotest.View) float64 {
		most := max(math.Abs(float64(v.Offset.X)), math.Abs(float64(v.Offset.Y)))
		for _, c := range v.Children {
			most = max(most, walk(c))
		}
		return most
	}
	return walk(app.Find(selector))
}

func wantScrolled(t *testing.T, app *nsgotest.App, selector string, want bool) {
	t.Helper()
	if at := scrolled(app, selector); at > 0 != want {
		t.Fatalf("%s is scrolled by %v, want scrolled %v", selector, at, want)
	}
}

func headingsWord(t *testing.T, name string) document {
	t.Helper()
	var body strings.Builder
	for i := range 90 {
		fmt.Fprintf(&body, `<w:p><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:r><w:t>%s %d</w:t></w:r></w:p>`, name, i)
	}
	r, err := zip.NewReader(bytes.NewReader(wordFile(t)), int64(len(wordFile(t))))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, f := range r.File {
		if f.Name != "word/document.xml" {
			if err := zw.Copy(f); err != nil {
				t.Fatal(err)
			}
		}
	}
	part, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(part, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>%s</w:body></w:document>`, body.String())
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return fixture(t, name+".docx", b.Bytes())
}

func TestSwitchDocumentStartsAtTop(t *testing.T) {
	long := func(name, head string) document {
		return fixture(t, name, []byte(head+strings.Repeat("A line of "+name+".\n\n", 200)))
	}
	const refs = "[site]: https://example.org\n\n"
	for _, tc := range []struct {
		name, view string
		a, b       document
	}{
		{"rendered", "id:writing", long("a.md", ""), long("b.md", "")},
		{"source", "id:source", long("a.md", refs), long("b.md", refs)},
		{"text", "id:source", long("a.txt", ""), long("b.txt", "")},
		{"word", "id:source", headingsWord(t, "a"), headingsWord(t, "b")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, w := startSwitch(t, tc.a)
			app.WaitFor(tc.view, time.Second)
			app.Scroll(tc.view, 600)
			wantScrolled(t, app, tc.view, true)
			openNext(t, app, w, tc.b)
			wantScrolled(t, app, tc.view, false)
		})
	}
}

func TestSwitchOutlineStartsAtTop(t *testing.T) {
	app, w := startSwitch(t, headingsWord(t, "a"))
	if !app.Exists("id:section-0") {
		w.sidebar.Set(true)
		app.Advance(50 * time.Millisecond)
	}
	top := app.Find("id:section-0").Bounds().Origin.Y
	app.Scroll("id:section-0", 600)
	openNext(t, app, w, headingsWord(t, "b"))
	if y := app.Find("id:section-0").Bounds().Origin.Y; y != top {
		t.Fatalf("outline opened %v points down", top-y)
	}
}

func TestSwitchPDF(t *testing.T) {
	a, b := fixture(t, "a.pdf", readerPDF(3)), fixture(t, "b.pdf", readerPDF(3))
	app, w := startSwitch(t, a)
	app.WaitFor("id:page-image", 5*time.Second)
	number := func(want string) {
		t.Helper()
		if got := app.Find("id:page-number").Text; got != want {
			t.Fatalf("page number %q, want %q", got, want)
		}
	}
	number("1")
	app.Press("id:page-next")
	app.WaitFor("id:page-image", 5*time.Second)
	number("2")
	for range 4 {
		app.Press("id:page-zoom-in")
		app.WaitFor("id:page-image", 5*time.Second)
	}
	across := func() core.Points { return app.Find("id:page-list").Parent.Offset.X }
	before := across()
	w.pages.horizontal.ScrollBy(core.Point{X: 100})
	app.Advance(50 * time.Millisecond)
	if across() == before {
		t.Fatal("the page did not scroll across")
	}
	app.Press("id:page-next")
	app.WaitFor("id:page-image", 5*time.Second)
	number("3")
	if x := across(); x != before {
		t.Fatalf("page opened at %v across, want %v", x, before)
	}
	openNext(t, app, w, b)
	app.WaitFor("id:page-image", 5*time.Second)
	number("1")
	app.Type("id:page-number", "3")
	openNext(t, app, w, a)
	app.WaitFor("id:page-image", 5*time.Second)
	number("1")
}

func TestTextLayerPageStartsAtTop(t *testing.T) {
	app, w := startSwitch(t, fixture(t, "a.pdf", readerPDF(3)), nsgotest.Size(1100, 160))
	app.WaitFor("id:page-image", 5*time.Second)
	app.Press("id:page-text")
	app.WaitFor("id:page-source", time.Second)
	long := strings.Repeat("line\n", 200)
	w.pages.text = long
	bump(w.pages.revision)
	app.Advance(50 * time.Millisecond)
	app.Scroll("id:page-source", 600)
	wantScrolled(t, app, "id:page-source", true)
	app.Press("id:page-next")
	app.WaitFor("id:page-source", 5*time.Second)
	w.pages.text = long
	bump(w.pages.revision)
	app.Advance(50 * time.Millisecond)
	wantScrolled(t, app, "id:page-source", false)
}

func TestPreviewPageStartsAtTop(t *testing.T) {
	app, w := startSwitch(t, fixture(t, "a.md", []byte("text\n")))
	data := readerPDF(3)
	img, count, err := pdfPage(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	w.preview.Set(&proof{generation: w.generation, layout: savedLayout(w.cx), data: data, image: img, count: count})
	app.Advance(400 * time.Millisecond)
	app.Press("id:pdf-zoom")
	app.Advance(50 * time.Millisecond)
	app.Scroll("role:image", 100)
	wantScrolled(t, app, "id:pdf-preview", true)
	app.Press("id:pdf-next")
	app.WaitUntil(5*time.Second, func() bool { return w.preview.GetUntracked().page == 1 })
	app.Advance(50 * time.Millisecond)
	wantScrolled(t, app, "id:pdf-preview", false)
}

func TestComparisonStartsAtTop(t *testing.T) {
	text := func(name string) string {
		var b strings.Builder
		for i := range 300 {
			fmt.Fprintf(&b, "%s %d\n\n", name, i)
		}
		return b.String()
	}
	app, w := startSwitch(t, fixture(t, "a.md", []byte(text("base"))))
	w.startReview(&revisionReview{candidate: w.file, after: text("disk"), label: "disk", conflict: true})
	app.WaitFor("id:disk-diff", time.Second)
	w.review.before = text("here")
	w.review.perspective.Set(1)
	app.WaitFor("id:base-diff", time.Second)
	app.Scroll("id:base-diff", 400)
	wantScrolled(t, app, "id:base-diff", true)
	w.review.perspective.Set(2)
	app.Advance(50 * time.Millisecond)
	wantScrolled(t, app, "id:base-diff", false)
}

func TestPhoneToolbarStartsAtLeading(t *testing.T) {
	app, w := startSwitch(t, fixture(t, "a.docx", wordFile(t)), nsgotest.Size(280, 844), nsgotest.Environment(core.Environment{OS: core.OSIOS, Idiom: core.IdiomPhone}))
	app.Scroll("id:file-menu", 200)
	wantScrolled(t, app, "id:workspace", true)
	next := fixture(t, "b.txt", []byte("text\n"))
	w.openPath(next.path, nil)
	app.WaitUntil(5*time.Second, func() bool { return w.file.path == next.path })
	app.Advance(50 * time.Millisecond)
	wantScrolled(t, app, "id:workspace", false)
}
