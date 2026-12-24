package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"jimo/apps/desktop/internal/pages"
	"jimo/apps/desktop/locales"

	"github.com/nsgo-dev/nsgo/core"
)

func formatExtension(name string) string { return filepath.Ext(name) }

// savesInPlace is false for a signed file whatever the user did before:
// writing to it would change what was signed.
func (w *workspace) savesInPlace() bool {
	p := w.pages
	return p != nil && !p.signed && w.file.path != "" && slices.Contains(w.desk.annotatedPaths(), w.file.path)
}

func (w *workspace) annotatedName() string {
	ext := formatExtension(w.name())
	stem := strings.TrimSuffix(w.name(), ext)
	if suffix := strings.TrimSpace(w.msg().AnnotatedName("")); suffix != "" && strings.HasSuffix(stem, suffix) {
		return stem + " 2" + ext
	}
	return w.msg().AnnotatedName(stem) + ext
}

func (w *workspace) writePDF(as bool, next func()) { w.writeMarks(as, false, next) }

// writeMarks applies the edits to the bytes that were opened, never to an
// earlier result, so undo keeps working across saves. Marks added while the
// writer runs stay unsaved.
func (w *workspace) writeMarks(as, original bool, next func()) {
	p := w.pages
	if p == nil || w.pending || !p.canMark() {
		return
	}
	if !as && !p.annotations.dirty() {
		if next != nil {
			next()
		}
		return
	}
	w.pending = true
	origin, target, digest := w.origin, w.file.path, w.file.digest
	state := p.annotations.snapshot()
	edits := p.annotations.editsFrom(p.annotations.origin)
	base, password := p.base, p.password
	inPlace := original || !as && w.savesInPlace()
	fail := func(err error) {
		w.pending = false
		if errors.Is(err, pages.ErrWrite) || errors.Is(err, pages.ErrLimit) {
			err = issue(locales.Messages.Failed)
		}
		w.report(err)
	}
	done := func(path string, data []byte, message string) {
		w.pending = false
		p.annotations.saved = state
		p.annotations.noting = 0
		w.pdfSaved(path, sha256.Sum256(data), message)
		if next != nil && !w.dirty() {
			next()
		}
	}
	go func() {
		data := base
		var err error
		if len(edits) > 0 {
			data, err = pages.Annotate(base, password, edits)
		}
		if err == nil && inPlace {
			err = replacePDF(target, digest, data)
		}
		w.cx.Post(func() {
			if w.origin != origin || p.ctx.Err() != nil {
				w.pending = false
				return
			}
			if err != nil {
				fail(err)
				return
			}
			if inPlace {
				done(target, data, w.msg().Saved())
				return
			}
			w.cx.SaveFile(core.SaveOptions{Name: w.annotatedName(), Start: filepath.Dir(target), Data: data, Accept: func(path string) error {
				if w.origin != origin {
					return issue(locales.Messages.PreviewAgain)
				}
				return w.acceptPDF(path)
			}}, func(saved bool, path string, err error) {
				if err != nil {
					fail(err)
				} else if !saved || w.origin != origin {
					w.pending = false
				} else {
					done(path, data, w.msg().CopySaved())
				}
			})
		})
	}()
}

func (w *workspace) acceptPDF(path string) error {
	if !strings.EqualFold(filepath.Ext(path), ".pdf") {
		return issue(locales.Messages.FormatMismatch)
	}
	if w.sameFile(path) {
		return issue(locales.Messages.NoOverwrite)
	}
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return issue(locales.Messages.FormatMismatch)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// pdfSaved moves the window to the file it just wrote. The page text is the
// same, so clips that matched the old bytes still match the new ones.
func (w *workspace) pdfSaved(path string, digest [32]byte, message string) {
	from, old := w.file.path, w.file.digest
	for _, o := range w.desk.windows {
		if o != w && path != from {
			continue
		}
		changed := false
		for i := range o.clips.items {
			if c := &o.clips.items[i]; c.path == from && c.version == old {
				c.path, c.name, c.version, c.disk = path, filepath.Base(path), digest, digest
				changed = true
			}
		}
		if changed {
			bump(o.clips.revision)
		}
	}
	w.file.path, w.file.digest = path, digest
	w.desk.rememberAnnotated(path)
	w.rememberFile()
	w.changed.Set(false)
	bump(w.mountBinding)
	bump(w.clips.revision)
	bump(w.content)
	w.message(message)
}

func (w *workspace) canWriteOriginal() bool {
	p := w.pages
	return p != nil && p.canMark() && !p.signed && !w.savesInPlace()
}

func (w *workspace) writeOriginal() {
	if w.pending || !w.canWriteOriginal() || !w.dirty() {
		return
	}
	m, origin := w.msg(), w.origin
	w.pending = true
	w.cx.ShowAlert(core.AlertConfig{Title: m.WriteOriginalAsk(w.name()), Actions: []core.AlertAction{
		{Label: strings.TrimSuffix(m.WriteOriginal(), "…"), Role: core.AlertDestructive}, {Label: m.Cancel(), Role: core.AlertCancel},
	}}, func(choice int) {
		w.pending = false
		if choice == 0 && w.origin == origin {
			w.writeMarks(false, true, nil)
		}
	})
}

// replacePDF writes beside the target and refuses if the file is no longer
// the one the user opened or last saved.
func replacePDF(path string, digest [32]byte, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".jimo-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(info.Mode().Perm())
	}
	if err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	current, err := fileDigest(path, pages.MaxFileSize)
	if err != nil {
		return err
	}
	if current != digest {
		return errChanged
	}
	return os.Rename(tmp.Name(), path)
}

// savedMarks describes unsaved annotations as changes to the file on disk.
// The PDF itself never goes into a draft.
type savedMarks struct {
	Path   string
	Digest [32]byte
	Edits  []pages.Edit
}

func (w *workspace) markDraft() *savedMarks {
	p := w.pages
	if p == nil || !p.annotations.dirty() {
		return nil
	}
	return &savedMarks{Path: w.file.path, Digest: w.file.digest, Edits: p.annotations.editsFrom(p.annotations.saved)}
}

func (s *savedMarks) valid(count int) bool {
	for _, e := range s.Edits {
		if e.Before == nil && e.After == nil {
			return false
		}
		for _, m := range []*pages.Mark{e.Before, e.After} {
			if m != nil && (m.Page < 0 || m.Page >= count || m.Kind > pages.StrikeOut || len(m.Quads) == 0 || len(m.Quads) > pages.MaxSelectionBoxes) {
				return false
			}
		}
	}
	return len(s.Edits) > 0
}

// restoreMarks replays a draft as one undo step. It changes nothing unless
// every mark the draft refers to is still in the file.
func (p *pageReader) restoreMarks(s *savedMarks) bool {
	if !p.canMark() || !s.valid(p.doc.Count()) {
		return false
	}
	a := &p.annotations
	used := map[int]bool{}
	var step []markChange
	for _, e := range s.Edits {
		if e.Before == nil {
			m := *e.After
			m.Ref = 0
			a.lastID++
			step = append(step, markChange{id: a.lastID, after: &m})
			continue
		}
		i := slices.IndexFunc(a.items, func(x annotation) bool { return !used[x.id] && sameMark(x.mark, *e.Before) })
		if i < 0 {
			return false
		}
		x := a.items[i]
		used[x.id] = true
		c := markChange{id: x.id, before: &x.mark}
		if e.After != nil {
			m := x.mark
			m.Color, m.Note = e.After.Color, e.After.Note
			c.after = &m
		}
		step = append(step, c)
	}
	p.edit(step)
	return true
}

// recoverMarks keeps the draft until its marks are back on the page and in a
// new checkpoint. Opening may first ask for a password.
func (w *workspace) recoverMarks(path string, data []byte, d draft) {
	w.guard(func() {
		w.openPath(d.Marks.Path, func() {
			p := w.pages
			if p == nil || w.file.path != d.Marks.Path {
				return
			}
			p.whenScanned(func() {
				if w.file.digest != d.Marks.Digest || !p.restoreMarks(d.Marks) {
					w.report(issue(locales.Messages.Stale))
					return
				}
				w.restoreClips(d)
				if err := w.checkpoint(); err != nil {
					w.report(err)
					return
				}
				if now, err := os.ReadFile(path); err == nil && bytes.Equal(now, data) {
					if err := removeDraft(path); err != nil {
						w.report(err)
					}
				}
			})
		})
	})
}
