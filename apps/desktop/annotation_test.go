package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"jimo/apps/desktop/internal/pages"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// Drag over "Reading" on the first line of a readerPDF page.
func dragReading(a *nsgotest.App) {
	a.MouseDownAt("id:page-image", core.Point{X: 72, Y: 118}, core.MouseButtonLeft)
	a.HoverAt("id:page-image", core.Point{X: 150, Y: 118})
	a.MouseUpAt("id:page-image", core.Point{X: 207, Y: 118}, core.MouseButtonLeft)
}

func fileMarks(t *testing.T, path string) []pages.Mark {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return byteMarks(t, data)
}

func byteMarks(t *testing.T, data []byte) []pages.Mark {
	t.Helper()
	d, err := pages.Open(data, "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var all []pages.Mark
	for i := range d.Count() {
		marks, err := d.Marks(i)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, marks...)
	}
	return all
}

func enabled(a *nsgotest.App, id string) bool { return !a.Find("id:" + id).Props.Disabled }

func waitSaved(a *nsgotest.App) {
	a.WaitUntil(20*time.Second, func() bool { return !enabled(a, "save") })
}

func TestAnnotatePDF(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses mock dialogs")
	}
	d := fixture(t, "contract.pdf", readerPDF(2))
	copyPath := filepath.Join(filepath.Dir(d.path), "copy.pdf")
	a := openFixture(t, d, "en")
	a.SaveFile = func(s nsgotest.FileSave) string {
		if s.Name != "contract (annotated).pdf" {
			t.Errorf("suggested %q", s.Name)
		}
		return copyPath
	}
	a.WaitFor("id:page-image", 5*time.Second)
	// Reading never marks text.
	dragReading(a)
	a.WaitFor("id:page-highlight-0", 2*time.Second)
	if a.Exists("id:page-marks-0") || enabled(a, "save") {
		t.Fatal("selection became a mark")
	}
	// Turning annotation on marks what is already selected.
	a.Press("id:annotate")
	a.WaitFor("id:page-marks-0", time.Second)
	if a.Exists("id:page-highlight-0") || !enabled(a, "save") {
		t.Fatal("selection kept or file not dirty")
	}
	a.Press("id:mark-underline")
	a.Press("id:mark-blue")
	dragReading(a)
	a.WaitUntil(2*time.Second, func() bool { return a.Exists("text:Clips  2") })
	a.Press("id:mark-undo")
	if a.Exists("text:Clips  2") {
		t.Fatal("undo kept the mark")
	}
	a.Press("id:mark-redo")
	a.Key("mod+s")
	waitSaved(a)
	verifyFile(t, d.path, d.disk)
	marks := fileMarks(t, copyPath)
	if len(marks) != 2 || marks[0].Text != "Reading" || marks[0].Color != markColor(pages.Highlight, "yellow") || marks[1].Kind != pages.Underline || marks[1].Color != markColor(pages.Underline, "blue") {
		t.Fatalf("saved %+v", marks)
	}
	a.WaitFor("text:copy.pdf", time.Second)

	// Undo still works after a save, and the next save goes to the copy without a dialog.
	saves := len(a.Saves)
	a.Press("id:mark-undo")
	if !enabled(a, "save") {
		t.Fatal("undo after saving is a change")
	}
	a.Key("mod+s")
	waitSaved(a)
	if got := fileMarks(t, copyPath); len(got) != 1 || len(a.Saves) != saves {
		t.Fatalf("second save %+v, %d dialogs", got, len(a.Saves)-saves)
	}
	// Going back to an equal state by another route is not a change either.
	a.Press("id:mark-redo")
	a.Press("id:mark-undo")
	if enabled(a, "save") {
		t.Fatal("equal state counts as changed")
	}
	// A different mark at the same undo depth is.
	a.Press("id:mark-undo")
	dragReading(a)
	a.WaitUntil(2*time.Second, func() bool { return enabled(a, "save") })
}

func TestAnnotateExisting(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses mock dialogs")
	}
	base := readerPDF(1)
	m := pages.Mark{Color: pages.Color{R: 10, G: 200, B: 80}, Note: "old", Quads: []pages.Quad{pages.Box{X: .1, Y: .1, Width: .22, Height: .05}.Quad()}}
	data, err := pages.Annotate(base, "", []pages.Edit{{After: &m}})
	if err != nil {
		t.Fatal(err)
	}
	d := fixture(t, "reviewed.pdf", data)
	a := openFixture(t, d, "en")
	a.WaitFor("id:page-image", 5*time.Second)
	a.WaitFor("id:mark-pin-1", 3*time.Second)
	if a.Exists("id:page-marks-0") || enabled(a, "save") {
		t.Fatal("untouched mark was redrawn or counted as an edit")
	}
	a.Press("id:clips")
	a.WaitFor("id:color-name-green", time.Second)
	a.Type("id:mark-1-note", "!")
	a.Press("id:mark-1-delete")
	if a.Exists("id:mark-1-card") {
		t.Fatal("card stayed")
	}
	a.Key("mod+z")
	a.Find("id:mark-1-card")
	// Writing the original asks first.
	a.Press("id:file-menu")
	a.Press("id:write-original")
	verifyFile(t, d.path, d.disk)
	a.Answer(0)
	waitSaved(a)
	got := fileMarks(t, d.path)
	if len(got) != 1 || got[0].Color != m.Color || !strings.Contains(got[0].Note, "!") || !strings.Contains(got[0].Note, "old") {
		t.Fatalf("saved %+v", got)
	}
	if len(a.Saves) != 0 {
		t.Fatal("showed a save dialog")
	}
	// An outside change is never overwritten.
	outside := append(bytes.Clone(data), '\n')
	if err := os.WriteFile(d.path, outside, 0600); err != nil {
		t.Fatal(err)
	}
	a.Press("id:mark-1-delete")
	a.Key("mod+s")
	a.WaitUntil(20*time.Second, func() bool { return len(a.Alerts()) > 0 })
	verifyFile(t, d.path, outside)
}

func TestAnnotateNote(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless")
	}
	a := openFixture(t, fixture(t, "note.pdf", readerPDF(1)), "zh-Hans")
	a.WaitFor("id:page-image", 5*time.Second)
	a.Key("mod+shift+h")
	a.Press("id:mark-note")
	dragReading(a)
	a.WaitFor("id:mark-card", 2*time.Second)
	a.Type("id:mark-note-text", "核对日期")
	a.WaitFor("id:mark-pin-1", time.Second)
	a.Press("id:card-pink")
	a.Find("id:mark-card")
	// A click elsewhere closes the card and keeps the note.
	a.MouseDownAt("id:page-image", core.Point{X: 60, Y: 500}, core.MouseButtonLeft)
	a.MouseUpAt("id:page-image", core.Point{X: 60, Y: 500}, core.MouseButtonLeft)
	a.WaitForGone("id:mark-card", time.Second)
	a.Press("id:clips")
	a.Type("id:color-name-pink", "要谈")
	a.Press("id:mark-1-source")
	a.WaitFor("id:mark-active", time.Second)
	a.Press("id:review-clips")
	a.WaitFor("id:clips-copy", time.Second)
	a.Press("id:clips-copy")
	if !strings.HasPrefix(a.Clipboard, "# note\n\n## ") || !strings.Contains(a.Clipboard, "要谈") || !strings.HasSuffix(a.Clipboard, "\n\n- Reading（第 1 页）\n  - 批注：核对日期\n") {
		t.Fatalf("exported %q", a.Clipboard)
	}
	// One undo removes the color, the next the whole note, then the mark.
	for range 3 {
		a.Press("id:mark-undo")
	}
	if a.Exists("id:mark-1-card") || enabled(a, "save") {
		t.Fatal("undo left something behind")
	}
}

func TestAnnotateSigned(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless")
	}
	data := append(readerPDF(1), []byte("% /ByteRange [0 1 2 3]\n")...)
	a := openFixture(t, fixture(t, "signed.pdf", data), "en")
	a.WaitFor("id:page-image", 5*time.Second)
	a.Press("id:annotate")
	a.WaitFor("id:signed-notice", time.Second)
	dragReading(a)
	a.WaitFor("id:page-marks-0", 2*time.Second)
	a.Press("id:file-menu")
	if a.Exists("id:write-original") {
		t.Fatal("offered to rewrite a signed file")
	}
}

// After a save, the draft describes changes to the saved file, not to the
// bytes that were opened first.
func TestAnnotateRecovery(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses mock alerts")
	}
	d, dir := fixture(t, "draft.pdf", readerPDF(1)), t.TempDir()
	copyPath := filepath.Join(filepath.Dir(d.path), "draft-2.pdf")
	start := func(req launchRequest) *nsgotest.App {
		return nsgotest.Start(t, func(cx *core.Scope) core.Node { return editorWithData(cx, req, dir) }, nsgotest.Size(1100, 780), nsgotest.Locale("en"),
			nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	}
	a := start(launchRequest{doc: &d})
	a.SaveFile = func(nsgotest.FileSave) string { return copyPath }
	a.WaitFor("id:page-image", 5*time.Second)
	a.Press("id:annotate")
	dragReading(a)
	a.WaitFor("id:page-marks-0", 2*time.Second)
	a.Key("mod+s")
	waitSaved(a)
	a.Press("id:mark-strike")
	dragReading(a)
	a.WaitUntil(2*time.Second, func() bool { return enabled(a, "save") })
	a.Advance(time.Second)
	paths, _ := filepath.Glob(filepath.Join(dir, "Drafts", "draft-*.json"))
	if len(paths) != 1 {
		t.Fatal(paths)
	}
	raw, _ := os.ReadFile(paths[0])
	var saved draft
	if json.Unmarshal(raw, &saved) != nil || saved.Schema != 4 || saved.Marks == nil || len(saved.Marks.Edits) != 1 || saved.Marks.Path != copyPath || saved.Source != "" {
		t.Fatalf("draft %s", raw)
	}
	kept := filepath.Join(dir, "Drafts", "kept-marks.json")
	if err := writeDraft(kept, saved); err != nil {
		t.Fatal(err)
	}
	b := start(launchRequest{})
	recoverDraft := func() {
		b.Press("id:file-menu")
		b.Hover("id:recent-menu")
		b.Advance(550 * time.Millisecond)
		b.Press("id:recover-draft")
		b.Answer(0)
	}
	recoverDraft()
	b.WaitFor("id:page-marks-0", 5*time.Second)
	if !enabled(b, "save") || !b.Exists("text:Clips  2") {
		t.Fatal("lost marks")
	}
	if _, err := os.Stat(kept); !os.IsNotExist(err) {
		t.Fatal("draft not consumed", err)
	}
	// A file that moved on keeps the draft instead of guessing.
	saved.Marks.Digest[0]++
	if err := writeDraft(kept, saved); err != nil {
		t.Fatal(err)
	}
	b = start(launchRequest{})
	recoverDraft()
	b.WaitFor("id:page-image", 5*time.Second)
	b.WaitUntil(3*time.Second, func() bool { return len(b.Alerts()) > 0 })
	if _, err := os.Stat(kept); err != nil || b.Exists("id:page-marks-0") {
		t.Fatal("applied or dropped a stale draft", err)
	}
}

func TestAnnotationHistory(t *testing.T) {
	mark := func(y float64) *pages.Mark {
		return &pages.Mark{Quads: []pages.Quad{pages.Box{X: .1, Y: y, Width: .2, Height: .05}.Quad()}}
	}
	a := annotations{origin: map[int]pages.Mark{}, saved: map[int]pages.Mark{}}
	a.do([]markChange{{id: 1, after: mark(.5)}})
	a.do([]markChange{{id: 2, after: mark(.2)}})
	if a.items[0].id != 2 {
		t.Fatal("not in reading order")
	}
	a.saved = a.snapshot()
	a.step(false)
	a.do([]markChange{{id: 3, after: mark(.3)}})
	if a.cursor != 2 || !a.dirty() {
		t.Fatal("a different state at the saved depth looks clean")
	}
	for _, s := range []string{"a", "ab", "abc"} {
		a.note(3, s)
	}
	if len(a.steps) != 3 {
		t.Fatal("typing made several steps", len(a.steps))
	}
	a.step(false)
	if a.find(3).mark.Note != "" {
		t.Fatal("note survived undo")
	}
	a.step(true)
	a.note(3, "later")
	if len(a.steps) != 4 {
		t.Fatal("typing after undo joined an old step")
	}
}

func TestColorGroups(t *testing.T) {
	for _, c := range palette {
		if colorGroup(c.fill) != c.id || colorGroup(c.line) != c.id {
			t.Error(c.id)
		}
	}
	// Preview's own colors, plain red and gray.
	got := []string{}
	for _, v := range []uint32{0xfacd5a, 0x7cc868, 0x69b0f1, 0xfb5c89, 0xc885da, 0xff0000, 0x888888} {
		got = append(got, colorGroup(pages.Color{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}))
	}
	if !slices.Equal(got, []string{"yellow", "green", "blue", "pink", "purple", "pink", otherColor}) {
		t.Error(got)
	}
}

func TestInlineText(t *testing.T) {
	for in, want := range map[string]string{
		"甲方应在\n五日内": "甲方应在五日内", "two\nlines": "two lines", "# x *y* [z](u) <b>": `\# x \*y\* \[z\](u) \<b\>`, " 中文 word\n中文 ": "中文 word 中文", "": "",
	} {
		if got := inlineText(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Leaving with unsaved marks offers to save them, and goes on only once the
// copy is written.
func TestAnnotateLeave(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses mock dialogs")
	}
	d := fixture(t, "leave.pdf", readerPDF(1))
	out, path := filepath.Join(filepath.Dir(d.path), "kept.pdf"), ""
	a := openFixture(t, d, "en")
	a.SaveFile = func(nsgotest.FileSave) string { return path }
	a.WaitFor("id:page-image", 5*time.Second)
	a.Press("id:annotate")
	dragReading(a)
	a.WaitFor("id:page-marks-0", 2*time.Second)
	a.Press("id:new")
	a.Answer(0)
	a.WaitUntil(20*time.Second, func() bool { return len(a.Saves) == 1 })
	a.Advance(300 * time.Millisecond)
	if !a.Exists("id:page-marks-0") || !enabled(a, "save") {
		t.Fatal("cancelling the save panel lost the marks")
	}
	path = out
	a.Press("id:new")
	a.Answer(0)
	a.WaitFor("id:writing", 20*time.Second)
	if marks := fileMarks(t, out); len(marks) != 1 {
		t.Fatal(marks)
	}
	verifyFile(t, d.path, d.disk)
}
