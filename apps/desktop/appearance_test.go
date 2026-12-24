package main

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const styledText = "# Title\n\nPlain words, a [link](https://example.com) and `inline`.\n\n> Quoted\n\n```go\n// note\nvar text = \"hello\"\nvar answer = 42\nfunc greet() {}\n```\n\n| Task | State |\n| --- | --- |\n| Draft | Done |\n"

func contrast(a, b core.Color) float64 {
	light := func(c core.Color) float64 {
		linear := func(v float64) float64 {
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		r, g, b, _ := c.Components()
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	}
	x, y := light(a), light(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func TestDarkContrast(t *testing.T) {
	pairs := map[string][]string{
		"paper":    {"ink", "body", "muted", "accent", "link", "stale"},
		"surface":  {"body", "muted", "accent", "code-comment", "code-keyword", "code-string", "code-number", "code-name", "code-variable"},
		"lavender": {"body", "muted", "accent"},
		"warning":  {"warning-on"},
	}
	for back, texts := range pairs {
		for _, text := range texts {
			if got := contrast(shades["jimo-"+text][1], shades["jimo-"+back][1]); got < 4.5 {
				t.Errorf("%s on %s has contrast %.2f", text, back, got)
			}
		}
	}
	for _, text := range []string{"ink", "body"} {
		under := shades["jimo-selection"][1].Over(shades["jimo-paper"][1])
		if got := contrast(shades["jimo-"+text][1], under); got < 4.5 {
			t.Errorf("selected %s has contrast %.2f", text, got)
		}
	}
}

func startLook(t *testing.T, stored map[string]string, dark bool) *deskApp {
	t.Helper()
	headless(t)
	a := &deskApp{T: t, dir: t.TempDir()}
	doc := document{original: styledText, path: a.file("look.md", styledText)}
	a.App = nsgotest.StartApp(t, func(app *core.Scope) {
		a.d = newDesk(app, a.dir, nil, nil)
		nsgo.SetMainView(app, func(cx *core.Scope) core.Node { return a.d.workspace(cx, launchRequest{doc: &doc}).session() })
	}, nsgotest.Size(1100, 780), nsgotest.Locale("en"), nsgotest.Storage(stored), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Dark: dark}))
	a.Settle()
	return a
}

// shows checks what each window draws, not only what the app asked for.
func (a *deskApp) shows(dark bool) {
	a.Helper()
	i := 0
	if dark {
		i = 1
	}
	for _, w := range a.d.windows {
		for name, c := range map[string]core.Color{"paper": paper, "ink": ink, "warning": warning} {
			if got := w.cx.ResolveColor(c); got != shades["jimo-"+name][i] {
				a.Errorf("%s is %x with dark %v", name, got, dark)
			}
		}
	}
	for text, name := range map[string]string{"Title": "ink", "Plain words": "body", "Quoted": "muted", "link": "link", "inline": "accent", "note": "code-comment", "hello": "code-string", "42": "code-number"} {
		if got := a.SpanStyle("id:rich-editor-content >> text:" + text + " >> nth=0").Color; got != shades["jimo-"+name][i] {
			a.Errorf("%q is drawn %x with dark %v, want %s", text, got, dark, name)
		}
	}
}

func TestAppearance(t *testing.T) {
	a := startLook(t, nil, false)
	a.shows(false)
	first := a.d.windows[0]
	first.rich.selectRange(3, 3)
	a.Settle()
	mount, caret := first.mount.GetUntracked(), first.rich.State().Selection.Head()

	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Dark: true}
	a.SetEnvironment(env)
	a.shows(true)
	a.ChooseMenu("View", "Appearance", "Light")
	a.Settle()
	a.shows(false)
	if v, _ := first.cx.Storage().GetItem(appearanceKey); v != "light" {
		t.Fatalf("stored %q", v)
	}
	a.ChooseMenu("View", "Appearance", "Dark")
	env.Dark = false
	a.SetEnvironment(env)
	a.shows(true)
	a.ChooseMenu("View", "Appearance", "Match system")
	a.Settle()
	a.shows(false)
	if _, ok := first.cx.Storage().GetItem(appearanceKey); ok {
		t.Fatal("following the system is still stored as a choice")
	}
	if first.mount.GetUntracked() != mount || first.rich.State().Selection.Head() != caret || first.dirty() {
		t.Fatal("changing the appearance disturbed the document")
	}
}

func TestSavedAppearance(t *testing.T) {
	for stored, dark := range map[string]bool{"dark": true, "light": false, "sepia": false} {
		a := startLook(t, map[string]string{appearanceKey: stored}, false)
		a.shows(dark)
	}
}

func TestAppearanceAcrossWindows(t *testing.T) {
	a := startLook(t, nil, false)
	a.ChooseMenu("File", "New Window")
	a.Settle()
	a.count(2)
	a.d.windows[1].setAppearance("dark")
	a.Settle()
	a.shows(true)
	a.ChooseMenu("File", "New Window")
	a.Settle()
	a.count(3)
	a.shows(true)
}

func TestAccentFollowsSystem(t *testing.T) {
	a := startLook(t, nil, false)
	cx := a.d.windows[0].cx
	a.SetAccentColor(core.RGB(0x33aa55))
	a.Settle()
	if got := cx.ResolveColor(core.ColorAccent); got != core.RGB(0x33aa55) {
		t.Fatalf("controls use %x", got)
	}
	a.shows(false)
}

// A PDF page is drawn as an image, on white whatever surrounds it.
func TestDarkKeepsPaperWhite(t *testing.T) {
	if sheet.IsDeferred() || pageMark.IsDeferred() {
		t.Fatal("PDF pages follow the appearance")
	}
}

// Take pictures to look at. A headless browser takes them, so no window opens:
// nsgo test -target web -run Picture .
func TestLightPicture(t *testing.T) { pictures(t, "light") }
func TestDarkPicture(t *testing.T)  { pictures(t, "dark") }

func pictures(t *testing.T, name string) {
	t.Helper()
	if nsgotest.Target() != "web" {
		t.Skip("takes pictures in a browser")
	}
	doc := document{original: styledText}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node { return editorRoot(cx, launchRequest{doc: &doc}) }, nsgotest.Size(1100, 860), nsgotest.Locale("zh-Hans"), nsgotest.Storage(map[string]string{appearanceKey: name}))
	shot := func(part string) {
		app.Advance(450 * time.Millisecond)
		app.Screenshot("appearance-" + name + part)
	}
	app.WaitFor("id:writing", 2*time.Second)
	shot("")
	app.Press("id:file-menu")
	shot("-menu")
	app.Key("escape")
	app.Press("id:language")
	app.WaitFor("id:language-results", 2*time.Second)
	shot("-dialog")
	app.Press("id:close-languages")
	app.WaitForGone("id:language-results", 2*time.Second)
	app.Press("id:mode")
	app.WaitFor("id:source", 2*time.Second)
	shot("-source")
}
