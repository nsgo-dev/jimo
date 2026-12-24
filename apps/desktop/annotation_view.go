package main

import (
	"fmt"

	"jimo/apps/desktop/internal/pages"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

const (
	pinSize  core.Points = 22
	pinInset core.Points = 6
)

func (p *pageReader) annotateButton() core.Node {
	if !pages.Writable {
		return nil
	}
	m := p.w.msg()
	label := m.Annotate()
	if !p.canMark() {
		label = m.MarksForbidden()
	}
	button := ui.Button{TestID: "annotate", Text: m.Annotate(), Label: label, Icon: lucide.Highlighter, Variant: ui.ButtonGhost, OnPress: p.w.action(cmdAnnotate), Disabled: func() bool { return !p.canMark() }}
	return core.Group{divider(), core.View{StyleFunc: func() core.Style { return selectedFace(p.annotating.Get()) }, Children: []core.Node{button}}}
}

func (p *pageReader) toolButton(id, label string, glyph func() *core.SVG, t markTool) core.Node {
	b := ui.Button{TestID: id, Text: label, Icon: glyph, Variant: ui.ButtonGhost, OnPress: func() { p.pickTool(t); p.w.focusEditor() }}
	return core.View{StyleFunc: func() core.Style { return selectedFace(p.tool.Get() == t) }, Children: []core.Node{b}}
}

func selectedFace(on bool) core.Style {
	st := core.Style{CornerRadius: 7}
	if on {
		st.Background = lavender
	}
	return st
}

// swatches show the shades the tool will really use.
func (w *workspace) swatches(prefix string, kind func() pages.MarkKind, current func() string, pick func(string)) core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		w.desk.markStyle.Get()
		k, selected := kind(), current()
		var dots []core.Node
		for _, c := range palette {
			ring := core.Transparent
			if c.id == selected {
				ring = accent
			}
			dots = append(dots, core.View{TestID: prefix + c.id, Role: core.RoleButton, Label: w.colorLabel(c.id), Selected: func() bool { return c.id == selected },
				OnPress:  func(core.PressEvent) { pick(c.id) },
				Style:    core.Style{Width: core.Pt(26), Height: core.Pt(26), CornerRadius: 13, BorderWidth: 2, BorderColor: ring, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, Cursor: core.CursorPointer},
				Children: []core.Node{core.View{Style: core.Style{Width: core.Pt(16), Height: core.Pt(16), CornerRadius: 8, Background: rgb(markColor(k, c.id)), BorderWidth: 1, BorderColor: ui.Alpha(ink, 0.12)}}}})
		}
		return core.View{Style: row.Merge(core.Style{Gap: 2}), Children: dots}
	})
}

func (w *workspace) annotationBar(cx *core.Scope) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		w.mountBinding.Get()
		p := w.pages
		if p == nil || !p.annotating.Get() || w.focus.Get() {
			return nil
		}
		m := w.msg()
		kind := func() pages.MarkKind { return p.tool.Get().kind() }
		undo := icon("mark-undo", m.Undo(), "mod+z", lucide.Undo2, func() { p.undoMarks(false) })
		undo.Disabled = func() bool { p.noted.Get(); return p.annotations.cursor == 0 }
		redo := icon("mark-redo", m.Redo(), "mod+shift+z", lucide.Redo2, func() { p.undoMarks(true) })
		redo.Disabled = func() bool { p.noted.Get(); return p.annotations.cursor == len(p.annotations.steps) }
		bar := core.View{TestID: "annotation-bar", Style: row.Merge(core.Style{Height: core.Pt(44), Padding: core.Symmetric(0, 14), Borders: core.Edges{Bottom: 1}, BorderColor: line, FlexShrink: core.NoShrink, JustifyContent: core.JustifyCenter}), Children: []core.Node{
			p.toolButton("mark-highlight", m.HighlightText(), lucide.Highlighter, highlightTool),
			p.toolButton("mark-underline", m.UnderlineText(), lucide.Underline, underlineTool),
			p.toolButton("mark-strike", m.Strike(), lucide.Strikethrough, strikeTool),
			p.toolButton("mark-note", m.NoteTool(), lucide.MessageSquare, noteTool),
			divider(),
			w.swatches("mark-", kind, func() string { return w.desk.marks.Tools[kind()] }, func(c string) { p.pickColor(c); w.focusEditor() }),
			divider(), undo, redo, divider(),
			ui.Button{TestID: "mark-done", Text: m.Done(), Variant: ui.ButtonGhost, OnPress: func() { p.annotate(false) }},
		}}
		var notice core.Node
		if p.signed && !w.savesInPlace() {
			notice = core.View{Style: core.Style{Background: core.RGB(0xfff6e5), Padding: core.Symmetric(5, 16), AlignItems: core.AlignCenter, FlexShrink: core.NoShrink},
				Children: []core.Node{core.Text{TestID: "signed-notice", Content: m.SignedMarks(), Style: caption.Merge(core.Style{Color: core.RGB(0x834313)})}}}
		}
		return core.Group{phoneBar(cx, 44, bar), notice}
	})
}

// markLayer draws new and edited marks. Multiplying keeps the text readable,
// as PDF apps do with the saved highlight.
func (p *pageReader) markLayer(index int) core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		p.marks.Get()
		p.noted.Get()
		active := p.card.Get()
		if active == 0 {
			active = p.focused
		}
		var drawn []annotation
		var nodes []core.Node
		var chosen *annotation
		for _, x := range p.annotations.items {
			if x.mark.Page != index {
				continue
			}
			if p.annotations.overlaid(x) {
				drawn = append(drawn, x)
			}
			if x.id == active {
				chosen = &x
			}
			if x.mark.Note != "" {
				nodes = append(nodes, core.View{TestID: fmt.Sprintf("mark-pin-%d", x.id), Label: x.mark.Note,
					Style: core.Style{Position: core.Absolute, Top: core.Pct(float32(100 * x.mark.Quads[0].Bounds().Y)), Right: core.Pt(pinInset), Width: core.Pt(pinSize), Height: core.Pt(pinSize),
						CornerRadius: 6, Background: rgb(markColor(pages.Highlight, pinColor(x.mark.Color))), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, PointerEvents: core.PointerEventsNone},
					Children: []core.Node{ui.IconButton{Icon: lucide.MessageSquare, Label: x.mark.Note, Size: pinSize, IconSize: 13, Tint: func() core.Color { return body }}}})
			}
		}
		layer := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Width: core.Pct(100), Height: core.Pct(100), PointerEvents: core.PointerEventsNone}
		if len(drawn) > 0 {
			multiply := layer
			multiply.BlendMode = core.BlendMultiply
			nodes = append([]core.Node{core.Canvas{TestID: fmt.Sprintf("page-marks-%d", index), Style: multiply, Draw: func(d *core.Drawing, size core.Size) {
				for _, x := range drawn {
					drawMark(d, x.mark, float32(size.Width), float32(size.Height))
				}
			}}}, nodes...)
		}
		if chosen != nil {
			quads := chosen.mark.Quads
			nodes = append(nodes, core.Canvas{TestID: "mark-active", Style: layer, Draw: func(d *core.Drawing, size core.Size) {
				d.SetStrokeColor(accent)
				d.SetLineWidth(1.5)
				for _, q := range quads {
					b := q.Bounds()
					w, h := float32(size.Width), float32(size.Height)
					x, y, r, z := float32(b.X)*w-1.5, float32(b.Y)*h-1.5, float32(b.X+b.Width)*w+1.5, float32(b.Y+b.Height)*h+1.5
					d.BeginPath()
					d.MoveTo(x, y).LineTo(r, y).LineTo(r, z).LineTo(x, z).ClosePath()
					d.Stroke()
				}
			}})
		}
		if len(nodes) == 0 {
			return nil
		}
		return core.Group(nodes)
	})
}

// cardLayer follows only which card is open, so typing and recoloring leave
// the focused note mounted.
func (p *pageReader) cardLayer(index int) core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		x := p.annotations.find(p.card.Get())
		if x == nil || x.mark.Page != index {
			return nil
		}
		b, anchor := quadsBounds(x.mark.Quads), &core.Ref{}
		return core.Group{core.View{Ref: anchor, Style: core.Style{Position: core.Absolute, PointerEvents: core.PointerEventsNone,
			Top: core.Pct(float32(100 * b.Y)), Left: core.Pct(float32(100 * b.X)), Width: core.Pct(float32(100 * b.Width)), Height: core.Pct(float32(100 * b.Height))}}, p.markCard(x.id, anchor)}
	})
}

func pinColor(c pages.Color) string {
	if g := colorGroup(c); g != otherColor {
		return g
	}
	return "yellow"
}

func quadsBounds(quads []pages.Quad) pages.Box {
	b := quads[0].Bounds()
	for _, q := range quads[1:] {
		o := q.Bounds()
		x, y := min(b.X, o.X), min(b.Y, o.Y)
		b = pages.Box{X: x, Y: y, Width: max(b.X+b.Width, o.X+o.Width) - x, Height: max(b.Y+b.Height, o.Y+o.Height) - y}
	}
	return b
}

func drawMark(d *core.Drawing, m pages.Mark, w, h float32) {
	at := func(p pages.Point) (float32, float32) { return float32(p.X) * w, float32(p.Y) * h }
	if m.Kind == pages.Highlight {
		d.SetFillColor(rgb(m.Color))
		for _, q := range m.Quads {
			d.BeginPath()
			for i, corner := range []int{0, 1, 3, 2} {
				if x, y := at(q[corner]); i == 0 {
					d.MoveTo(x, y)
				} else {
					d.LineTo(x, y)
				}
			}
			d.ClosePath().Fill()
		}
		return
	}
	d.SetStrokeColor(rgb(m.Color))
	for _, q := range m.Quads {
		b := q.Bounds()
		d.SetLineWidth(max(1, min(3, 0.07*min(float32(b.Height)*h, float32(b.Width)*w))))
		from, to := q[2], q[3]
		if m.Kind == pages.StrikeOut {
			from = pages.Point{X: (q[0].X + q[2].X) / 2, Y: (q[0].Y + q[2].Y) / 2}
			to = pages.Point{X: (q[1].X + q[3].X) / 2, Y: (q[1].Y + q[3].Y) / 2}
		}
		d.BeginPath()
		d.MoveTo(at(from))
		d.LineTo(at(to))
		d.Stroke()
	}
}

func (p *pageReader) noteOf(id int) string {
	p.noted.Get()
	if x := p.annotations.find(id); x != nil {
		return x.mark.Note
	}
	return ""
}

func (p *pageReader) markCard(id int, anchor *core.Ref) core.Node {
	x := p.annotations.find(id)
	if x == nil {
		return nil
	}
	w, m, kind := p.w, p.w.msg(), x.mark.Kind
	locked := func() bool { return !p.canMark() }
	remove := icon("mark-delete", m.DeleteMark(), "", lucide.Trash, func() { p.deleteMark(id) })
	remove.Disabled = locked
	current := func() string {
		p.noted.Get()
		if x := p.annotations.find(id); x != nil {
			return colorGroup(x.mark.Color)
		}
		return ""
	}
	return core.Overlay{Anchor: anchor, Placement: core.PlaceBottom, Align: core.AlignStart, Offset: 8, Margin: 8, TestID: "mark-card", Role: core.RoleDialog, Label: m.NoteTool(),
		OnPressOutside: func(core.Point) { p.closeCard() }, OnCancel: func() { p.closeCard(); w.focusEditor() },
		Style: core.Style{Width: core.Pt(284), Background: paper, CornerRadius: 10, BorderWidth: 1, BorderColor: line, Padding: core.All(10), Gap: 8, ShadowColor: ui.Alpha(ink, 0.18), ShadowRadius: 12, ShadowOffset: core.Point{Y: 8}},
		Children: []core.Node{
			core.View{Style: row, Children: []core.Node{w.swatches("card-", func() pages.MarkKind { return kind }, current, func(c string) { p.recolor(id, c) }), space(), remove}},
			ui.Input{TestID: "mark-note-text", Label: m.NoteTool(), Placeholder: m.Note(), Multiline: true, AutoFocus: true, Disabled: locked,
				Value: func() string { return p.noteOf(id) }, OnChange: func(s string) { p.writeNote(id, s) }, Style: core.Style{Height: core.Pt(72)}},
		}}
}

// Marks and clips share one list: a mark is a clip that also lives in the PDF.
func (w *workspace) markCards() []core.Node {
	p, m := w.pages, w.msg()
	var nodes []core.Node
	for _, g := range w.markGroups() {
		var dot pages.Color
		if g.color == otherColor {
			dot = pages.Color{R: 0xc8, G: 0xc6, B: 0xc2}
		} else {
			dot = markColor(pages.Highlight, g.color)
		}
		var title core.Node = core.Text{Content: m.MarkOther(), Style: core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold, Color: ink}}
		if g.color != otherColor {
			title = ui.Input{TestID: "color-name-" + g.color, Label: m.ColorName(), DefaultValue: w.colorLabel(g.color), OnChange: func(s string) { w.nameColor(g.color, s) }, OnSubmit: func(string) { w.focusEditor() },
				Style: core.Style{Width: core.Pct(100), FontWeight: core.FontWeightSemibold, Color: ink, Background: core.Transparent, BorderColor: core.Transparent}}
		}
		nodes = append(nodes, core.View{Style: row.Merge(core.Style{Gap: 8, Margin: core.Edges{Top: 4}}), Children: []core.Node{
			core.View{Style: core.Style{Width: core.Pt(12), Height: core.Pt(12), CornerRadius: 6, Background: rgb(dot), FlexShrink: core.NoShrink}},
			core.View{Style: fill, Children: []core.Node{title}}, core.Text{Content: fmt.Sprint(len(g.items)), Style: caption}}})
		for _, x := range g.items {
			nodes = append(nodes, p.markClip(x))
		}
	}
	return nodes
}

func (p *pageReader) markClip(x annotation) core.Node {
	m, id := p.w.msg(), x.id
	test := fmt.Sprintf("mark-%d-", id)
	text := core.Style{FontSize: 13, LineHeight: 20, Color: body}
	switch x.mark.Kind {
	case pages.Underline:
		text.TextDecoration = core.TextDecorationUnderline
	case pages.StrikeOut:
		text.TextDecoration = core.TextDecorationLineThrough
	}
	remove := icon(test+"delete", m.DeleteMark(), "", lucide.Trash, func() { p.deleteMark(id) })
	remove.Disabled = func() bool { return !p.canMark() }
	return core.View{TestID: test + "card", Style: core.Style{Background: paper, CornerRadius: 9, BorderColor: line, BorderWidth: 1, Padding: core.All(12), Gap: 7}, Children: []core.Node{
		core.Text{Content: x.mark.Text, MaxLines: 4, Style: text},
		core.View{Style: row, Children: []core.Node{
			core.Text{Content: m.PageRef(fmt.Sprint(x.mark.Page + 1)), MaxLines: 1, Style: fill.Merge(caption)},
			icon(test+"source", m.ReturnSource(), "", lucide.CornerUpLeft, func() { p.showMark(id) }), remove,
		}},
		ui.Input{TestID: test + "note", Label: m.NoteTool(), Placeholder: m.Note(), Disabled: func() bool { return !p.canMark() },
			Value: func() string { return p.noteOf(id) }, OnFocus: func() { p.annotations.noting = 0 }, OnChange: func(s string) { p.writeNote(id, s) }},
		ui.Checkbox{TestID: test + "include", Text: m.IncludeClip(), Checked: func() bool { return !x.skip }, OnChange: func(v bool) {
			if a := p.annotations.find(id); a != nil {
				a.skip = !v
				bump(p.w.clips.revision)
			}
		}},
	}}
}

// showMark scrolls to a mark and outlines it, without changing the selection.
func (p *pageReader) showMark(id int) {
	x := p.annotations.find(id)
	if x == nil {
		return
	}
	if p.textMode {
		p.toggleLayer()
	}
	p.closeCard()
	p.focused = id
	s := pages.Selection{Page: x.mark.Page}
	for _, q := range x.mark.Quads {
		s.Boxes = append(s.Boxes, q.Bounds())
	}
	p.reveal = &s
	bump(p.marks)
	if p.rows[s.Page] != nil {
		p.scrollToMark(s.Page)
	} else {
		p.loadPage(s.Page)
	}
}
