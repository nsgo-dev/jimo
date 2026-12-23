package main

import (
	"slices"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/base/editor"
	rich "github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
)

const textScaleKey = "view.textScale.v1"

var textScales = []int{80, 90, 100, 110, 125, 150, 175, 200}

func (w *workspace) savedTextScale() int {
	raw, _ := w.cx.Storage().GetItem(textScaleKey)
	if n, err := strconv.Atoi(raw); err == nil && slices.Contains(textScales, n) {
		return n
	}
	return 100
}

func (w *workspace) scaled(size core.Points) core.Points {
	return size * core.Points(w.textScale.Get()) / 100
}

func (w *workspace) canZoom(id commandID) bool {
	if w.pages != nil {
		return w.pages.enabled(id)
	}
	n := w.textScale.GetUntracked()
	switch id {
	case cmdZoomIn:
		return n < textScales[len(textScales)-1]
	case cmdZoomOut:
		return n > textScales[0]
	}
	return n != 100
}

// PDFs and text share the zoom commands. Each keeps its own scale.
func (w *workspace) zoom(delta int) {
	if p := w.pages; p != nil {
		if delta == 0 {
			p.fit()
		} else {
			p.zoom(delta)
		}
		return
	}
	next := 100
	if delta != 0 {
		i := slices.Index(textScales, w.textScale.GetUntracked()) + delta
		next = textScales[min(max(i, 0), len(textScales)-1)]
	}
	w.setTextScale(next)
}

func (w *workspace) setTextScale(next int) {
	old := w.textScale.GetUntracked()
	if next == old {
		return
	}
	if err := w.cx.Storage().SetItem(textScaleKey, strconv.Itoa(next)); err != nil {
		w.message(err.Error())
	}
	id := w.origin
	if !w.source.GetUntracked() {
		pos, y, ok := w.visibleBlock()
		w.textScale.Set(next)
		if w.typewriter.GetUntracked() {
			w.centerCaret()
			return
		}
		if !ok {
			return
		}
		// Hold the block being read in place once the new sizes are laid out.
		w.cx.AfterFunc(18*time.Millisecond, func() {
			if id != w.origin || w.scroll == nil || w.source.GetUntracked() || w.textScale.GetUntracked() != next {
				return
			}
			if b := w.richRef.PageBounds(pos); b.Size.Height > 0 {
				if delta := b.Origin.Y - y; delta > 1 || delta < -1 {
					w.scroll.ScrollBy(core.Point{Y: delta})
				}
			}
		})
		return
	}
	// The code editor takes its font at construction.
	sels, folds, focused := w.code.Selections(), w.code.Folds(), w.editorArea.HoldsFocus()
	top := w.code.VisibleRange().Start.Line
	w.textScale.Set(next)
	bump(w.mount)
	w.cx.Post(func() {
		if id != w.origin || !w.source.GetUntracked() {
			return
		}
		w.code.SetFolds(folds)
		w.code.SetSelections(sels)
		if focused {
			w.code.Focus()
		}
		w.cx.AfterFunc(18*time.Millisecond, func() {
			if id == w.origin && w.source.GetUntracked() && w.textScale.GetUntracked() == next {
				w.scrollCodeTo(top)
			}
		})
	})
}

func (w *workspace) scrollCodeTo(line int) {
	if b := w.code.RangeBounds(editor.Range{Start: editor.Position{Line: line}, End: editor.Position{Line: line, Column: 1}}); len(b) > 0 {
		at := w.code.ScrollOffset()
		at.Y += b[0].Frame.Origin.Y
		w.code.SetScrollOffset(at)
		return
	}
	w.code.ScrollToLine(line)
}

// The first text block on screen, and where it is.
func (w *workspace) visibleBlock() (int, core.Points, bool) {
	area, ok := w.editorArea.Bounds()
	if !ok || w.rich == nil {
		return 0, 0, false
	}
	pos := 0
	for _, n := range w.rich.State().Doc.Content.Content {
		if n.IsTextblock() {
			b := w.richRef.PageBounds(pos + 1)
			if b.Size.Height > 0 && b.Origin.Y >= area.Origin.Y && b.Origin.Y < area.Origin.Y+area.Size.Height {
				return pos + 1, b.Origin.Y, true
			}
		}
		pos += n.NodeSize()
	}
	return 0, 0, false
}

func scaleStyles(s rich.Styles, scale func(core.Points) core.Points) rich.Styles {
	resize := func(st core.Style) core.Style {
		st.FontSize, st.LineHeight = scale(st.FontSize), scale(st.LineHeight)
		return st
	}
	s.Content = resize(s.Content)
	for k, st := range s.Nodes {
		s.Nodes[k] = resize(st)
	}
	for k, st := range s.Marks {
		s.Marks[k] = resize(st)
	}
	return s
}
