package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func openMac(t *testing.T, d document, options ...nsgotest.Option) *nsgotest.App {
	t.Helper()
	options = append([]nsgotest.Option{nsgotest.Size(1100, 780), nsgotest.Locale("en"), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop})}, options...)
	return nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return editorWithData(cx, launchRequest{doc: &d}, t.TempDir())
	}, options...)
}

func menuItem(t *testing.T, app *nsgotest.App, group, label string) nsgotest.MenuItem {
	t.Helper()
	for _, g := range app.Menu {
		if g.Label != group {
			continue
		}
		for _, item := range g.Items {
			if item.Label == label {
				return item
			}
		}
	}
	t.Fatalf("no menu item %s > %s", group, label)
	return nsgotest.MenuItem{}
}

func headless(t *testing.T) {
	t.Helper()
	if nsgotest.Target() != "" {
		t.Skip("uses mock desktop services")
	}
}

func TestFileLocation(t *testing.T) {
	headless(t)
	d := fixture(t, "Meeting notes.md", []byte("# Notes\n"))
	app := openMac(t, d)
	app.ChooseMenu("File", "Show in Finder")
	if !slices.Equal(app.RevealedFiles, []string{d.path}) {
		t.Fatal(app.RevealedFiles)
	}
	app.ChooseMenu("File", "Copy file path")
	if app.Clipboard != d.path {
		t.Fatal(app.Clipboard)
	}
	app.ChooseMenu("File", "Share…")
	if len(app.Shares) != 1 || app.Shares[0].Files[0].Path != d.path {
		t.Fatal(app.Shares)
	}
	app.Press("id:file-menu")
	app.Press("id:document.reveal")
	if len(app.RevealedFiles) != 2 {
		t.Fatal("the in-window menu did not reveal the file")
	}
	app.Key("mod+n")
	for _, label := range []string{"Show in Finder", "Copy file path", "Rename…", "Load disk version", "Share…"} {
		if !menuItem(t, app, "File", label).Disabled {
			t.Errorf("%s is available without a file", label)
		}
	}
	verifyFile(t, d.path, d.disk)
}

func TestShareSavesFirst(t *testing.T) {
	headless(t)
	d := fixture(t, "note.txt", []byte("old"))
	app := openMac(t, d)
	app.Type("id:source", "new ")
	app.ChooseMenu("File", "Share…")
	app.Answer(1)
	if len(app.Shares) != 0 {
		t.Fatal("cancel shared the file")
	}
	verifyFile(t, d.path, d.disk)
	app.ChooseMenu("File", "Share…")
	app.Answer(0)
	if len(app.Shares) != 1 {
		t.Fatal("saved file was not shared")
	}
	if b, _ := os.ReadFile(d.path); !strings.Contains(string(b), "new ") {
		t.Fatalf("shared a stale file: %q", b)
	}
}

func TestRenameTarget(t *testing.T) {
	d := document{path: filepath.Join("folder", "note.md")}
	for input, want := range map[string]string{
		"plan": "plan.md", " plan.md ": "plan.md", "plan.markdown": "plan.markdown", "Plan v1.2": "Plan v1.2.md", "方案": "方案.md",
		"plan.txt": "", "plan.pdf": "", "": "", "  ": "", "..": "", ".md": "", "a/b.md": "", `a\b.md`: "", "a\nb": "",
	} {
		got, err := renameTarget(d, input)
		if want == "" {
			if err == nil {
				t.Errorf("%q accepted as %s", input, got)
			}
		} else if err != nil || got != filepath.Join("folder", want) {
			t.Errorf("%q => %s, %v", input, got, err)
		}
	}
}

func TestRenameFile(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	for _, name := range []string{"a.md", "b.md"} {
		if err := os.WriteFile(at(name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, rename := range map[string]func(string, string) error{"exclusive": renameFile, "fallback": renameChecked} {
		if err := rename(at("a.md"), at("b.md")); err == nil {
			t.Fatal(name, "replaced a file")
		}
	}
	verifyFile(t, at("a.md"), []byte("a.md"))
	verifyFile(t, at("b.md"), []byte("b.md"))
	if err := os.Symlink("missing", at("link.md")); err == nil {
		if err := renameFile(at("a.md"), at("link.md")); err == nil {
			t.Fatal("replaced a dangling link")
		}
	}
	if err := renameFile(at("a.md"), at("A.md")); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == "A.md" }) {
		t.Fatal(entries)
	}
}

func TestRenameWorkflow(t *testing.T) {
	headless(t)
	d := fixture(t, "before.md", []byte(readerSample))
	taken := filepath.Join(filepath.Dir(d.path), "taken.md")
	if err := os.WriteFile(taken, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	after := filepath.Join(filepath.Dir(d.path), "after.md")
	app := openMac(t, d)
	app.Press("id:section-1")
	app.Press("id:clips")
	app.Press("id:clip-section")
	app.Key("mod+/")
	app.WaitFor("id:source", time.Second)
	app.Type("id:source", "DRAFT")
	app.ChooseMenu("File", "Rename…")
	app.WaitFor("id:file-name", time.Second)
	app.Clear("id:file-name")
	app.Type("id:file-name", "taken")
	app.Press("id:apply-rename")
	app.WaitFor("id:name-error", time.Second)
	verifyFile(t, taken, []byte("other"))
	// The open dialog owns the shortcuts.
	app.Key("mod+s")
	verifyFile(t, d.path, d.disk)
	app.Clear("id:file-name")
	app.Type("id:file-name", "after")
	app.Press("id:apply-rename")
	app.WaitForGone("id:file-name", time.Second)
	app.WaitFor("text:after.md  ·  Unsaved", time.Second)
	if _, err := os.Stat(d.path); !os.IsNotExist(err) {
		t.Fatal("old name remains", err)
	}
	verifyFile(t, after, d.disk)
	raw, _ := app.Storage().GetItem(recentKey)
	var recent []string
	if json.Unmarshal([]byte(raw), &recent) != nil || !slices.Equal(recent, []string{after}) {
		t.Fatal(raw)
	}
	app.Key("mod+s")
	if b, _ := os.ReadFile(after); !strings.Contains(string(b), "DRAFT") {
		t.Fatal("the next save missed the renamed file")
	}
	if _, err := os.Stat(d.path); !os.IsNotExist(err) {
		t.Fatal("save recreated the old name")
	}
	app.Key("mod+z")
	app.Key("mod+s")
	verifyFile(t, after, d.disk)
	// The clip follows its file, including from another document.
	app.Key("mod+n")
	app.Press("id:clip-0-source")
	app.WaitFor("text:after.md >> nth=0", time.Second)
}

// A deleted file's clips must not be answered by a document that takes its name.
func TestRenameKeepsClipSources(t *testing.T) {
	headless(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md")
	for _, path := range []string{a, b} {
		if err := os.WriteFile(path, []byte(readerSample), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := readDocument(b)
	if err != nil {
		t.Fatal(err)
	}
	app := openMac(t, d)
	app.Press("id:section-1")
	app.Press("id:clips")
	app.Press("id:clip-section")
	app.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{{Path: a}} }
	app.Key("mod+o")
	app.WaitFor("text:a.md >> nth=0", time.Second)
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	app.ChooseMenu("File", "Rename…")
	app.WaitFor("id:file-name", time.Second)
	app.Clear("id:file-name")
	app.Type("id:file-name", "b")
	app.Press("id:apply-rename")
	app.WaitFor("id:name-error", time.Second)
	if _, err := os.Stat(a); err != nil {
		t.Fatal(err)
	}
}

func TestRenameDuringConflict(t *testing.T) {
	headless(t)
	d := fixture(t, "a.md", []byte("# One\n\ntext\n"))
	app := openMac(t, d)
	app.Key("mod+/")
	app.WaitFor("id:source", time.Second)
	app.Type("id:source", "mine ")
	if err := os.WriteFile(d.path, []byte("# One\n\ndisk\n"), 0600); err != nil {
		t.Fatal(err)
	}
	app.WaitFor("id:compare", 5*time.Second)
	app.ChooseMenu("File", "Rename…")
	app.WaitFor("id:file-name", time.Second)
	app.Clear("id:file-name")
	app.Type("id:file-name", "b")
	app.Press("id:apply-rename")
	app.WaitForGone("id:file-name", time.Second)
	b := filepath.Join(filepath.Dir(d.path), "b.md")
	app.Key("mod+s")
	verifyFile(t, b, []byte("# One\n\ndisk\n"))
	if len(app.Alerts()) == 0 {
		t.Fatal("rename lost the disk conflict")
	}
	app.Answer(0)
	app.ChooseMenu("File", "Load disk version")
	app.Answer(1)
	app.WaitFor("text:b.md  ·  Unsaved", time.Second)
	app.ChooseMenu("File", "Load disk version")
	app.Answer(0)
	app.WaitForGone("text:b.md  ·  Unsaved", time.Second)
	// Reloading keeps the source view.
	if v := app.WaitFor("id:source", time.Second); v == nil {
		t.Fatal("reload changed the view")
	}
	verifyFile(t, b, []byte("# One\n\ndisk\n"))
}

func TestTextZoom(t *testing.T) {
	headless(t)
	for _, name := range []string{"zoom.md", "zoom.txt", "zoom.docx"} {
		t.Run(name, func(t *testing.T) {
			data := []byte(readerSample)
			if strings.HasSuffix(name, "docx") {
				data = wordFile(t)
			}
			d := fixture(t, name, data)
			app := openMac(t, d)
			scale := func() string { s, _ := app.Storage().GetItem(textScaleKey); return s }
			if !menuItem(t, app, "View", "Actual size").Disabled {
				t.Error("nothing to reset")
			}
			app.Key("mod+=")
			app.Key("mod+=")
			if scale() != "125" {
				t.Fatal(scale())
			}
			for range 8 {
				app.Key("mod+=")
			}
			if scale() != "200" || !menuItem(t, app, "View", "Zoom in").Disabled {
				t.Fatal("upper limit", scale())
			}
			app.Key("mod+0")
			if scale() != "100" {
				t.Fatal(scale())
			}
			for range 8 {
				app.Key("mod+-")
			}
			if scale() != "80" || !menuItem(t, app, "View", "Zoom out").Disabled {
				t.Fatal("lower limit", scale())
			}
			verifyFile(t, d.path, d.disk)
		})
	}
}

func TestTextZoomKeepsDraft(t *testing.T) {
	headless(t)
	d := fixture(t, "long.txt", []byte(strings.Repeat("line of text\n", 400)))
	app := openMac(t, d, nsgotest.Storage(map[string]string{textScaleKey: "150"}))
	app.Type("id:source", "ab")
	app.Key("mod+-")
	app.Advance(100 * time.Millisecond)
	app.Type("id:source", "cd")
	app.Key("mod+s")
	b, _ := os.ReadFile(d.path)
	if !strings.Contains(string(b), "abcd") {
		t.Fatalf("zoom moved the caret: %q", b[:40])
	}
	app.Key("mod+z")
	app.Key("mod+z")
	app.Key("mod+z")
	app.Key("mod+z")
	app.Key("mod+s")
	verifyFile(t, d.path, d.disk)
}

// Closing the dialog returns the keyboard to the draft, undo included.
func TestRenameReturnsFocus(t *testing.T) {
	headless(t)
	d := fixture(t, "note.md", []byte(readerSample))
	app := openMac(t, d)
	app.Key("mod+/")
	app.WaitFor("id:source", time.Second)
	app.Type("id:source", "DRAFT")
	app.ChooseMenu("File", "Rename…")
	app.WaitFor("id:file-name", time.Second)
	app.Key("escape")
	app.WaitForGone("id:file-name", time.Second)
	app.Key("mod+z")
	app.Key("mod+s")
	verifyFile(t, d.path, d.disk)
}

func TestReloadKeepsPlace(t *testing.T) {
	headless(t)
	d := fixture(t, "long.txt", []byte(strings.Repeat("filler\n", 300)+"target\n"+strings.Repeat("filler\n", 300)))
	app := openMac(t, d)
	app.Key("mod+l")
	app.Type("id:go-line-input", "301")
	app.Key("enter")
	app.Advance(500 * time.Millisecond)
	next := "added\nadded\n" + string(d.disk)
	if err := os.WriteFile(d.path, []byte(next), 0600); err != nil {
		t.Fatal(err)
	}
	app.ChooseMenu("File", "Load disk version")
	app.Advance(100 * time.Millisecond)
	app.Type("id:source", "HERE")
	app.Key("mod+s")
	if b, _ := os.ReadFile(d.path); !strings.Contains(string(b), "HEREtarget") {
		t.Fatal("reload lost the reading position")
	}
}

func TestFileActionsWindow(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "ar"} {
		t.Run(lang, func(t *testing.T) {
			d := fixture(t, "note.md", []byte(readerSample))
			app := openFixture(t, d, lang)
			app.WaitFor("id:writing", time.Second)
			app.Press("id:file-menu")
			app.WaitFor("id:document.rename", time.Second)
			captureFormat(t, app, "file-menu-"+lang)
			app.Press("id:document.rename")
			app.WaitFor("id:file-name", time.Second)
			captureFormat(t, app, "rename-"+lang)
			app.Type("id:file-name", "renamed")
			app.Press("id:apply-rename")
			app.WaitForGone("id:file-name", 2*time.Second)
			if _, err := os.Stat(filepath.Join(filepath.Dir(d.path), "renamed.md")); err != nil {
				t.Error("typing should replace the name and keep the extension", err)
			}
			for range 3 {
				app.Key("mod+=")
			}
			captureFormat(t, app, "zoom-"+lang)
			if s, _ := app.Storage().GetItem(textScaleKey); s != "150" {
				t.Error("scale", s)
			}
		})
	}
}
