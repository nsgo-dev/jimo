package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"

	"jimo/apps/desktop/locales"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
)

// Phones open app-private copies, so their paths mean nothing to the user.
func (w *workspace) hasFileManager() bool {
	os := w.cx.Env().OS()
	return os != core.OSIOS && os != core.OSAndroid
}

func (w *workspace) reveal(path string) {
	desktop.RevealFile(w.cx, path, func(err error) {
		if err != nil {
			w.report(err)
		}
	})
}

func (w *workspace) copyPath() {
	w.cx.SetClipboard(w.file.path)
	w.message(w.msg().Copied())
}

// Share hands the saved file to the system's sheet. The user picks the
// recipient there. Jimo itself sends nothing.
func (w *workspace) share() {
	origin := w.origin
	show := func() {
		if w.origin != origin || w.file.path == "" {
			return
		}
		w.cx.Share(core.ShareOptions{Files: []core.SharedFile{{Path: w.file.path}}, Anchor: &w.nameRef}, func(_ bool, err error) {
			if err != nil {
				w.report(err)
			}
		})
	}
	if !w.dirty() {
		show()
		return
	}
	m := w.msg()
	w.pending = true
	w.cx.ShowAlert(core.AlertConfig{Title: m.SaveChanges(w.name()), Actions: []core.AlertAction{{Label: m.Save()}, {Label: m.Cancel(), Role: core.AlertCancel}}}, func(choice int) {
		w.pending = false
		if choice == 0 && w.origin == origin {
			w.write(false, show)
		}
	})
}

// Saving first would either defeat the reload or fail on the conflict that
// prompted it, so the only choices are to drop the edits or stay.
func (w *workspace) reload() {
	if w.file.path == "" || w.pending {
		return
	}
	if !w.dirty() {
		w.reopen()
		return
	}
	m, origin := w.msg(), w.origin
	w.pending = true
	w.cx.ShowAlert(core.AlertConfig{Title: m.Reload(), Message: m.LostChanges(), Actions: []core.AlertAction{{Label: m.Reload(), Role: core.AlertDestructive}, {Label: m.Cancel(), Role: core.AlertCancel}}}, func(choice int) {
		w.pending = false
		if choice == 0 && w.origin == origin {
			w.reopen()
		}
	})
}

func (w *workspace) reopen() {
	history, before := w.history, w.value()
	source := w.file.format == mdFormat && w.source.GetUntracked()
	line := w.viewLine()
	scale, fitted := 0, false
	if p := w.pages; p != nil {
		scale, fitted = p.scale, p.fitted
	}
	w.openPath(w.file.path, func() {
		w.history = history
		if p := w.pages; p != nil {
			if scale > 0 {
				p.scale, p.fitted = scale, fitted
			}
			p.request(min(line, p.doc.Count()-1))
		} else if w.file.format != legacyWord {
			if source && !w.source.GetUntracked() {
				w.toggleSource()
			}
			w.jump(relocated(before, w.value(), line))
		}
		w.message(w.msg().Updated())
	})
}

// The line being read, which may be far from the caret.
func (w *workspace) viewLine() int {
	if w.pages != nil || w.file.format == legacyWord {
		return w.line()
	}
	if !w.source.GetUntracked() {
		return w.readingLine()
	}
	line, seen := w.line(), w.code.VisibleRange()
	if line < seen.Start.Line || line > seen.End.Line {
		return seen.Start.Line
	}
	return line
}

func (w *workspace) startRename() {
	w.newName.Set(w.name())
	w.nameError.Set("")
	w.renaming.Set(true)
	// Typing replaces the name and leaves the extension.
	stem := len(utf16.Encode([]rune(strings.TrimSuffix(w.name(), filepath.Ext(w.name())))))
	w.cx.Post(func() { w.nameInput.SetSelection(0, stem) })
}

func validName(input string) bool {
	name := strings.TrimSpace(input)
	invalid := "/\\\x00\r\n"
	if runtime.GOOS == "windows" {
		invalid += `<>:"|?*`
	}
	return name != "" && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, invalid)
}

// A name in the same folder that keeps the document's format. An extension
// Jimo does not know is part of the name, as in "Plan v1.2".
func renameTarget(d document, input string) (string, error) {
	if !validName(input) {
		return "", os.ErrInvalid
	}
	name := strings.TrimSpace(input)
	p := formatFor(name)
	if p == nil || filepath.Ext(name) == "" {
		name += filepath.Ext(d.path)
		p = formatFor(name)
	}
	if p == nil || p.id != d.format {
		return "", issue(locales.Messages.FormatMismatch)
	}
	return filepath.Join(filepath.Dir(d.path), name), nil
}

// Fallback for file systems without an exclusive rename.
func renameChecked(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(from, to)
}

func renameFile(from, to string) error {
	// A case change finds the file itself on case-insensitive volumes.
	// Hard links also share an identity, so the name has to match too.
	if strings.EqualFold(from, to) && samePath(from, to) {
		return os.Rename(from, to)
	}
	err := renameExclusive(from, to)
	if errors.Is(err, fs.ErrExist) {
		return issue(locales.Messages.NameTaken)
	}
	return err
}

func (w *workspace) rename(input string) error {
	from := w.file.path
	to, err := renameTarget(w.file, input)
	if err != nil || to == from {
		return err
	}
	// Clips find their source by path. Taking over a name that other clips
	// still cite would let this document answer for them.
	for _, c := range w.clips.items {
		if c.path != from && strings.EqualFold(c.path, to) {
			return issue(locales.Messages.NameTaken)
		}
	}
	if err := renameFile(from, to); err != nil {
		return err
	}
	w.cancelProof()
	w.file.path = to
	for i := range w.clips.items {
		if c := &w.clips.items[i]; c.path == from {
			c.path, c.name = to, filepath.Base(to)
		}
	}
	for i := range w.history {
		if w.history[i].path == from {
			w.history[i].path = to
		}
	}
	if c := w.change.GetUntracked(); c != nil && c.incoming.path == from {
		c.incoming.path = to
	}
	w.replaceRecent(from)
	bump(w.clips.revision)
	bump(w.mountBinding)
	bump(w.content)
	return nil
}

func (w *workspace) renameDialog() core.Node {
	m := w.msg()
	close := func() { w.renaming.Set(false) }
	submit := func() {
		if w.pending || !validName(w.newName.GetUntracked()) {
			return
		}
		if err := w.rename(w.newName.GetUntracked()); err != nil {
			w.nameError.Set(describeError(m, err))
			return
		}
		close()
	}
	return ui.Dialog{Title: strings.TrimSuffix(m.Rename(), "…"), TestID: "rename-dialog", Open: w.renaming.Get, OnOpenChange: func(open bool, _ base.Reason) {
		if !open {
			close()
		}
	}, OnClose: w.focusEditor,
		Children: []core.Node{
			ui.Input{Ref: &w.nameInput, TestID: "file-name", Label: m.FileName(), AutoFocus: true, Value: w.newName.Get, OnChange: func(s string) { w.newName.Set(s); w.nameError.Set("") }, OnSubmit: func(string) { submit() }},
			core.Show{When: func() bool { return w.nameError.Get() != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{TestID: "name-error", Role: core.RoleAlert, ContentFunc: w.nameError.Get, Style: caption.Merge(core.Style{Color: body})}
			}},
		},
		Footer: []core.Node{ui.Button{Text: m.Cancel(), Variant: ui.ButtonGhost, OnPress: close}, ui.Button{TestID: "apply-rename", Text: m.Apply(), Disabled: func() bool { return !validName(w.newName.Get()) }, OnPress: submit}}}
}

// The in-window menu lists the same commands as the native File menu.
func (w *workspace) fileActions() core.Node {
	labels := map[commandID]string{}
	for _, c := range w.commands() {
		labels[c.id] = c.label
	}
	var items []core.Node
	for _, id := range []commandID{cmdReveal, cmdCopyPath, cmdRename, cmdReload, cmdShare} {
		if w.supported(id) {
			items = append(items, ui.MenuItem{Text: labels[id], TestID: string(id), OnSelect: w.action(id), Disabled: func() bool {
				w.mountBinding.Get()
				return w.file.path == ""
			}})
		}
	}
	return core.Group(append(items, ui.MenuSeparator{}))
}
