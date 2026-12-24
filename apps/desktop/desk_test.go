package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

type deskApp struct {
	*nsgotest.App
	*testing.T
	d   *desk
	dir string
}

func startDesk(t *testing.T, req launchRequest, os core.OS) *deskApp {
	t.Helper()
	headless(t)
	a := &deskApp{T: t, dir: t.TempDir()}
	a.App = nsgotest.StartApp(t, func(app *core.Scope) {
		a.d = newDesk(app, a.dir, nil, nil)
		nsgo.SetMainView(app, func(cx *core.Scope) core.Node { return a.d.workspace(cx, req).session() })
	}, nsgotest.Size(1100, 780), nsgotest.Locale("en"), nsgotest.Environment(core.Environment{OS: os, Idiom: core.IdiomDesktop}))
	a.Settle()
	return a
}

// use puts the user in a window, as macOS reports a click on it.
func (a *deskApp) use(w *workspace) {
	a.d.cx.Post(func() { a.d.touch(w) })
	a.Settle()
}

func (a *deskApp) count(n int) {
	a.Helper()
	if got := len(a.Surfaces()); got != n || len(a.d.windows) != n {
		a.Fatalf("%d windows and %d workspaces, want %d", got, len(a.d.windows), n)
	}
}

func (a *deskApp) file(name, text string) string {
	a.Helper()
	path := filepath.Join(a.dir, name)
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		a.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		a.Fatal(err)
	}
	return real
}

func (a *deskApp) holding(path string) *workspace {
	a.Helper()
	for _, w := range a.d.windows {
		if w.file.path == path {
			return w
		}
	}
	a.Fatalf("no window has %s", path)
	return nil
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The menu bar is shared on macOS. A choice must reach the window in use.
func TestWindowMenus(t *testing.T) {
	a := startDesk(t, launchRequest{}, core.OSMacOS)
	one, two := a.file("one.txt", "one"), a.file("two.txt", "two")
	a.Launch(nsgotest.Launch{Files: []string{one}})
	a.count(1)
	a.Launch(nsgotest.Launch{Files: []string{two}})
	a.count(2)
	first, second := a.holding(one), a.holding(two)
	a.Surface("index:0").Type("id:source", "A")
	a.Surface("index:1").Type("id:source", "B")
	a.use(first)
	// An edit in the background must not take the menu bar over.
	a.Surface("index:1").Type("id:source", "B")
	a.ChooseMenu("File", "Save")
	if !strings.Contains(read(t, one), "A") || read(t, two) != "two" {
		t.Fatalf("saved the wrong window: %q %q", read(t, one), read(t, two))
	}
	a.ChooseMenu("File", "Copy file path")
	if a.Clipboard != one {
		t.Fatal(a.Clipboard)
	}
	a.use(second)
	a.ChooseMenu("File", "Save")
	if !strings.Contains(read(t, two), "BB") {
		t.Fatal(read(t, two))
	}
	a.ChooseMenu("File", "Close")
	a.count(1)
	a.ChooseMenu("File", "Copy file path")
	if a.Clipboard != one {
		t.Fatal("the menu did not return to the remaining window", a.Clipboard)
	}
}

func TestNewWindow(t *testing.T) {
	for _, system := range []core.OS{core.OSMacOS, core.OSWindows, core.OSLinux} {
		t.Run(string(system), func(t *testing.T) {
			a := startDesk(t, launchRequest{}, system)
			a.Key("mod+shift+n")
			a.count(2)
			next := a.Surface("index:1")
			if !next.Exists("text:Untitled.md") || next.Exists("text:Writing notes") {
				t.Fatal("a new window should start blank")
			}
			next.Type("role:textbox", "draft")
			// The first window can go. The second keeps the app and its draft.
			a.Surface("index:0").Close()
			a.Settle()
			if a.Quits != 0 || len(a.d.windows) != 1 {
				t.Fatal("closing one window ended the app", a.Quits, len(a.d.windows))
			}
			path := a.file("later.md", "# Later\n")
			a.Launch(nsgotest.Launch{Files: []string{path}})
			a.Settle()
			if len(a.d.windows) != 2 || !strings.Contains(a.d.windows[0].value(), "draft") {
				t.Fatal("app-wide handlers ended with the first window")
			}
			a.RequestQuit(false)
			if a.Quits != 0 || len(a.Alerts()) != 1 {
				t.Fatal("quit skipped the draft", a.Quits, len(a.Alerts()))
			}
		})
	}
}

func TestOpenFilesInWindows(t *testing.T) {
	a := startDesk(t, launchRequest{}, core.OSMacOS)
	var paths []string
	for i := range maxOpenWindows + 3 {
		paths = append(paths, a.file(fmt.Sprintf("note-%02d.md", i), "# Note\n"))
	}
	a.Launch(nsgotest.Launch{Files: paths[:1]})
	a.count(1)
	a.Launch(nsgotest.Launch{Files: paths[:1]})
	a.count(1)
	a.Launch(nsgotest.Launch{Files: []string{paths[1], paths[1], paths[0]}})
	a.count(2)
	// Opening from inside a window also finds the other one, before it asks
	// about unsaved work here.
	w := a.holding(paths[0])
	a.use(w)
	a.Surface("index:0").Type("role:textbox", "x")
	a.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{{Path: paths[1]}} }
	a.ChooseMenu("File", "Open…")
	a.Settle()
	if len(a.Alerts()) != 0 || w.file.path != paths[0] || a.d.active.GetUntracked() != a.holding(paths[1]) {
		t.Fatal("the file was opened twice")
	}
	a.Launch(nsgotest.Launch{Files: paths[2:]})
	a.count(2 + maxOpenWindows)
	last := a.holding(paths[1+maxOpenWindows])
	if q := last.inbox.GetUntracked(); len(q) != 1 || q[0] != paths[2+maxOpenWindows] {
		t.Fatal("files over the limit should wait in the last window", q)
	}
}

func TestSaveAsAcrossWindows(t *testing.T) {
	a := startDesk(t, launchRequest{}, core.OSMacOS)
	one, two := a.file("one.txt", "one"), a.file("two.txt", "two")
	a.Launch(nsgotest.Launch{Files: []string{one, two}})
	a.count(2)
	a.use(a.holding(one))
	a.SaveFile = func(nsgotest.FileSave) string { return two }
	a.ChooseMenu("File", "Save As…")
	a.Settle()
	if a.holding(one) == nil || read(t, two) != "two" || len(a.Alerts()) == 0 {
		t.Fatal("saved over a document open in another window")
	}
}

func TestRenameAcrossWindows(t *testing.T) {
	a := startDesk(t, launchRequest{}, core.OSMacOS)
	one, two := a.file("one.md", readerSample), a.file("two.md", "# Two\n")
	a.Launch(nsgotest.Launch{Files: []string{one}})
	s := a.Surface("index:0")
	s.Press("id:section-1")
	s.Press("id:clips")
	s.Press("id:clip-section")
	// The clips stay with their window while it moves on to another file.
	a.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{{Path: two}} }
	s.Press("id:open")
	a.Settle()
	a.Launch(nsgotest.Launch{Files: []string{one}})
	a.count(2)
	renamed := filepath.Join(filepath.Dir(one), "renamed.md")
	var err error
	a.d.cx.Post(func() { err = a.holding(one).rename("renamed") })
	a.Settle()
	if err != nil {
		t.Fatal(err)
	}
	reader := a.holding(two)
	if c := reader.clips.items[0]; c.path != renamed || c.name != "renamed.md" {
		t.Fatal("the other window lost the clip's source", c.path)
	}
	a.d.cx.Post(func() { err = reader.rename("renamed") })
	a.Settle()
	if err == nil {
		t.Fatal("took a name another window has open")
	}
	// Its source is open next door, so going there switches windows.
	a.use(reader)
	s.Press("id:clip-0-source")
	a.Settle()
	if a.d.active.GetUntracked() != a.holding(renamed) || reader.file.path != two {
		t.Fatal("the clip opened its source twice")
	}
}

func TestQuitAsksEveryWindow(t *testing.T) {
	a := startDesk(t, launchRequest{}, core.OSMacOS)
	paths := []string{a.file("a.txt", "a"), a.file("b.txt", "b"), a.file("c.txt", "c")}
	a.Launch(nsgotest.Launch{Files: paths})
	a.count(3)
	for i, path := range paths {
		a.Surface(fmt.Sprintf("index:%d", i)).Type("id:source", "new"+filepath.Base(path))
	}
	a.use(a.holding(paths[0]))
	a.RequestQuit(false)
	if len(a.Alerts()) != 1 {
		t.Fatal(len(a.Alerts()))
	}
	a.Answer(0)
	a.Settle()
	if !strings.Contains(read(t, paths[0]), "newa") || a.Quits != 0 || len(a.d.windows) != 2 || len(a.Alerts()) != 1 {
		t.Fatal("first answer", a.Quits, len(a.d.windows), len(a.Alerts()))
	}
	// Cancelling keeps the app and everything not answered yet.
	a.Answer(2)
	a.Settle()
	if a.Quits != 0 || len(a.d.windows) != 2 || !a.holding(paths[1]).dirty() || !a.holding(paths[2]).dirty() {
		t.Fatal("cancel lost work")
	}
	a.RequestQuit(false)
	// A window edited while another one asks is still asked about.
	asking := a.d.active.GetUntracked()
	other := a.holding(paths[1])
	if other == asking {
		other = a.holding(paths[2])
	}
	a.Answer(1)
	a.Settle()
	if a.Quits != 0 || len(a.Alerts()) != 1 || a.d.active.GetUntracked() != other {
		t.Fatal("second window skipped", a.Quits)
	}
	a.Answer(1)
	a.Settle()
	if a.Quits != 1 {
		t.Fatal("quit", a.Quits)
	}
	for _, path := range paths[1:] {
		if strings.Contains(read(t, path), "new") {
			t.Fatal("discarded work was saved", path)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(a.dir, "Drafts", "*.json")); len(left) != 0 {
		t.Fatal("resolved drafts left checkpoints", left)
	}
}

func TestForcedQuitKeepsEveryDraft(t *testing.T) {
	a := startDesk(t, launchRequest{}, core.OSMacOS)
	paths := []string{a.file("a.txt", "a"), a.file("b.txt", "b")}
	a.Launch(nsgotest.Launch{Files: paths})
	for i := range paths {
		a.Surface(fmt.Sprintf("index:%d", i)).Type("id:source", "new")
	}
	a.RequestQuit(true)
	drafts, _ := filepath.Glob(filepath.Join(a.dir, "Drafts", "*.json"))
	if len(drafts) != 2 {
		t.Fatal(drafts)
	}
}

func TestLanguageAcrossWindows(t *testing.T) {
	a := startDesk(t, launchRequest{}, core.OSMacOS)
	a.Key("mod+shift+n")
	a.count(2)
	a.d.cx.Post(func() { a.d.windows[1].setLanguage("de") })
	a.Advance(100 * time.Millisecond)
	for i, w := range a.d.windows {
		if w.language.GetUntracked() != "de" || w.msg().NewFile() != "Neu" {
			t.Error("window", i, w.msg().NewFile())
		}
	}
	a.Surface("index:0").WaitFor("id:section-0", time.Second)
}
