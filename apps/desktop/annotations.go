package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"image/png"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"jimo/apps/desktop/internal/pages"
	"jimo/apps/desktop/locales"

	"github.com/nsgo-dev/nsgo/core"
)

// The marks on screen are the truth. The open PDF keeps drawing its own marks
// until one is edited, so an untouched mark always looks as its author left it.
type annotation struct {
	id   int
	mark pages.Mark
	skip bool // left out of the exported copy, not part of the PDF
}

type markChange struct {
	id            int
	before, after *pages.Mark
}

type annotations struct {
	items []annotation
	// origin holds the marks of the bytes that were opened, saved those of the file on disk.
	origin, saved map[int]pages.Mark
	steps         [][]markChange
	cursor        int
	lastID        int
	// noting is the mark whose typing extends the last step.
	noting  int
	scanned bool
	ready   []func()
}

func (a *annotations) find(id int) *annotation {
	for i := range a.items {
		if a.items[i].id == id {
			return &a.items[i]
		}
	}
	return nil
}

// A highlight sits above and left of the next one in reading order.
func (a *annotations) sort() {
	slices.SortStableFunc(a.items, func(x, y annotation) int {
		p, q := x.mark.Quads[0].Bounds(), y.mark.Quads[0].Bounds()
		if c := cmp.Compare(x.mark.Page, y.mark.Page); c != 0 {
			return c
		}
		if math.Abs(p.Y-q.Y) > 0.004 {
			return cmp.Compare(p.Y, q.Y)
		}
		return cmp.Compare(p.X, q.X)
	})
}

func (a *annotations) put(id int, m *pages.Mark) {
	if m == nil {
		a.items = slices.DeleteFunc(a.items, func(x annotation) bool { return x.id == id })
		return
	}
	if x := a.find(id); x != nil {
		x.mark = *m
		return
	}
	a.items = append(a.items, annotation{id: id, mark: *m})
	a.sort()
}

func (a *annotations) do(step []markChange) {
	for _, c := range step {
		a.put(c.id, c.after)
	}
	a.steps = append(a.steps[:a.cursor:a.cursor], step)
	a.cursor = len(a.steps)
	a.noting = 0
}

func (a *annotations) note(id int, text string) {
	x := a.find(id)
	if x == nil || x.mark.Note == text {
		return
	}
	before, after := x.mark, x.mark
	after.Note = text
	if a.noting == id && a.cursor == len(a.steps) && a.cursor > 0 {
		x.mark = after
		a.steps[a.cursor-1] = []markChange{{id, a.steps[a.cursor-1][0].before, &after}}
		return
	}
	a.do([]markChange{{id, &before, &after}})
	a.noting = id
}

func (a *annotations) step(redo bool) bool {
	a.noting = 0
	if redo {
		if a.cursor == len(a.steps) {
			return false
		}
		for _, c := range a.steps[a.cursor] {
			a.put(c.id, c.after)
		}
		a.cursor++
		return true
	}
	if a.cursor == 0 {
		return false
	}
	a.cursor--
	for _, c := range a.steps[a.cursor] {
		a.put(c.id, c.before)
	}
	return true
}

func sameMark(a, b pages.Mark) bool {
	return a.Color == b.Color && a.Note == b.Note && a.Same(b)
}

// editsFrom compares by value, so undoing back to a saved state is not a change.
func (a *annotations) editsFrom(base map[int]pages.Mark) []pages.Edit {
	var edits []pages.Edit
	seen := make(map[int]bool, len(a.items))
	for _, x := range a.items {
		seen[x.id] = true
		m := x.mark
		if old, ok := base[x.id]; !ok {
			edits = append(edits, pages.Edit{After: &m})
		} else if !sameMark(old, m) {
			edits = append(edits, pages.Edit{Before: &old, After: &m})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(base)) {
		if !seen[id] {
			m := base[id]
			edits = append(edits, pages.Edit{Before: &m})
		}
	}
	return edits
}

func (a *annotations) dirty() bool { return len(a.editsFrom(a.saved)) > 0 }

func (a *annotations) snapshot() map[int]pages.Mark {
	out := make(map[int]pages.Mark, len(a.items))
	for _, x := range a.items {
		out[x.id] = x.mark
	}
	return out
}

// overlaid marks are drawn by Jimo. The page image already shows the others.
func (a *annotations) overlaid(x annotation) bool {
	old, ok := a.origin[x.id]
	return !ok || old.Color != x.mark.Color
}

// Color names and the last color of each tool belong to the user, not to one file.
type markSettings struct {
	Names map[string]string
	Tools [3]string
}

const (
	markSettingsKey = "pdf.annotations.v1"
	annotatedKey    = "pdf.annotated.v1"
	maxAnnotated    = 64
)

type paletteColor struct {
	id         string
	fill, line pages.Color
	label      func(locales.Messages) string
}

// Thin lines need a darker shade than a highlight to stay legible on white.
var palette = []paletteColor{
	{"yellow", pages.Color{R: 0xff, G: 0xe3, B: 0x5c}, pages.Color{R: 0xb8, G: 0x7a}, locales.Messages.MarkYellow},
	{"green", pages.Color{R: 0xa6, G: 0xe0, B: 0x8a}, pages.Color{R: 0x2b, G: 0x8a, B: 0x3e}, locales.Messages.MarkGreen},
	{"blue", pages.Color{R: 0x93, G: 0xcd, B: 0xfb}, pages.Color{R: 0x19, G: 0x71, B: 0xc2}, locales.Messages.MarkBlue},
	{"pink", pages.Color{R: 0xff, G: 0x9f, B: 0xb8}, pages.Color{R: 0xe0, G: 0x24, B: 0x5e}, locales.Messages.MarkPink},
	{"purple", pages.Color{R: 0xbd, G: 0x9b, B: 0xf2}, pages.Color{R: 0x70, G: 0x48, B: 0xc8}, locales.Messages.MarkPurple},
}

const otherColor = "other"

func markColor(kind pages.MarkKind, id string) pages.Color {
	for _, c := range palette {
		if c.id == id {
			if kind == pages.Highlight {
				return c.fill
			}
			return c.line
		}
	}
	return palette[0].fill
}

func rgb(c pages.Color) core.Color {
	return core.RGB(uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B))
}

// Marks from other apps join the group of the nearest hue but keep their color.
func colorGroup(c pages.Color) string {
	for _, p := range palette {
		if p.fill == c || p.line == c {
			return p.id
		}
	}
	r, g, b := float64(c.R), float64(c.G), float64(c.B)
	high, low := max(r, g, b), min(r, g, b)
	if high-low < 0.15*255 {
		return otherColor
	}
	var hue float64
	switch high {
	case r:
		hue = math.Mod((g-b)/(high-low)+6, 6)
	case g:
		hue = (b-r)/(high-low) + 2
	default:
		hue = (r-g)/(high-low) + 4
	}
	switch hue *= 60; {
	case hue >= 25 && hue < 70:
		return "yellow"
	case hue >= 70 && hue < 170:
		return "green"
	case hue >= 170 && hue < 240:
		return "blue"
	case hue >= 240 && hue < 300:
		return "purple"
	}
	return "pink"
}

func (d *desk) loadMarkSettings() {
	s := markSettings{}
	raw, _ := d.cx.Storage().GetItem(markSettingsKey)
	_ = json.Unmarshal([]byte(raw), &s)
	if s.Names == nil {
		s.Names = map[string]string{}
	}
	for i, fallback := range []string{"yellow", "pink", "pink"} {
		if !slices.ContainsFunc(palette, func(c paletteColor) bool { return c.id == s.Tools[i] }) {
			s.Tools[i] = fallback
		}
	}
	d.marks = s
}

func (d *desk) saveMarkSettings() {
	data, _ := json.Marshal(d.marks)
	_ = d.cx.Storage().SetItem(markSettingsKey, string(data))
	bump(d.markStyle)
}

func (w *workspace) colorLabel(id string) string {
	if name := w.desk.marks.Names[id]; name != "" {
		return name
	}
	for _, c := range palette {
		if c.id == id {
			return c.label(w.msg())
		}
	}
	return w.msg().MarkOther()
}

func (w *workspace) nameColor(id, name string) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		// Back to the plain color name.
		delete(w.desk.marks.Names, id)
	} else {
		w.desk.marks.Names[id] = name
	}
	w.desk.saveMarkSettings()
}

// Files this user has already written annotations to are saved in place.
// Being annotated is not enough: a colleague's copy is still someone's original.
func (d *desk) annotatedPaths() []string {
	var paths []string
	raw, _ := d.cx.Storage().GetItem(annotatedKey)
	_ = json.Unmarshal([]byte(raw), &paths)
	return paths
}

func (d *desk) setAnnotatedPaths(paths []string) {
	data, _ := json.Marshal(paths[:min(len(paths), maxAnnotated)])
	_ = d.cx.Storage().SetItem(annotatedKey, string(data))
}

func (d *desk) rememberAnnotated(path string) {
	paths := slices.DeleteFunc(d.annotatedPaths(), func(p string) bool { return p == path })
	d.setAnnotatedPaths(append([]string{path}, paths...))
}

type markTool int

const (
	noTool markTool = iota
	highlightTool
	underlineTool
	strikeTool
	noteTool
)

func (t markTool) kind() pages.MarkKind {
	switch t {
	case underlineTool:
		return pages.Underline
	case strikeTool:
		return pages.StrikeOut
	}
	return pages.Highlight
}

func (p *pageReader) canMark() bool { return p.doc != nil && p.doc.CanMark() }

// Reading a long PDF's marks takes a while, so the pages come first.
func (p *pageReader) scanMarks() {
	if !p.canCopy() {
		p.marksReady()
		return
	}
	go func() {
		var found []pages.Mark
		flush := func(done bool) {
			batch := found
			found = nil
			p.w.cx.Post(func() {
				if p.ctx.Err() != nil {
					return
				}
				a := &p.annotations
				for _, m := range batch {
					a.lastID++
					a.origin[a.lastID], a.saved[a.lastID] = m, m
					a.items = append(a.items, annotation{id: a.lastID, mark: m})
				}
				if len(batch) > 0 {
					a.sort()
					p.marksChanged()
				}
				if done {
					p.marksReady()
				}
			})
		}
		for i := range p.doc.Count() {
			if p.ctx.Err() != nil {
				return
			}
			marks, err := p.doc.Marks(i)
			if err == nil {
				found = append(found, marks...)
			}
			if len(found) > 0 && i%64 == 0 {
				flush(false)
			}
		}
		flush(true)
	}()
}

func (p *pageReader) marksReady() {
	p.annotations.scanned = true
	ready := p.annotations.ready
	p.annotations.ready = nil
	bump(p.w.clips.revision)
	for _, f := range ready {
		f()
	}
}

func (p *pageReader) whenScanned(f func()) {
	if p.annotations.scanned {
		f()
	} else {
		p.annotations.ready = append(p.annotations.ready, f)
	}
}

// marksChanged redraws what depends on which marks exist. Typing a note only
// calls noteChanged, which leaves the focused field mounted.
func (p *pageReader) marksChanged() {
	bump(p.marks)
	bump(p.w.clips.revision)
	p.noteChanged()
	p.concealEdited()
}

func (p *pageReader) noteChanged() {
	bump(p.noted)
	p.w.generation++
	bump(p.w.revision)
	bump(p.w.content)
}

func (p *pageReader) edit(step []markChange) {
	if len(step) == 0 || !p.canMark() {
		return
	}
	p.annotations.do(step)
	p.marksChanged()
}

func (p *pageReader) undoMarks(redo bool) {
	if !p.canMark() || !p.annotations.step(redo) {
		return
	}
	if p.annotations.find(p.card.GetUntracked()) == nil {
		p.card.Set(0)
	}
	p.marksChanged()
}

// apply marks a selection. Selections that span pages become one mark per
// page and one undo step.
func (p *pageReader) apply(parts []pages.Selection, tool markTool) {
	if !p.canMark() || tool == noTool {
		return
	}
	color := markColor(tool.kind(), p.w.desk.marks.Tools[tool.kind()])
	var step []markChange
	for _, s := range parts {
		if strings.TrimSpace(s.Text) == "" || len(s.Boxes) == 0 {
			continue
		}
		m := pages.Mark{Page: s.Page, Kind: tool.kind(), Color: color, Text: strings.TrimSpace(s.Text)}
		for _, b := range s.Boxes {
			m.Quads = append(m.Quads, b.Quad())
		}
		p.annotations.lastID++
		step = append(step, markChange{id: p.annotations.lastID, after: &m})
	}
	if len(step) == 0 {
		return
	}
	p.clearSelection()
	p.edit(step)
	if tool == noteTool {
		p.openCard(step[len(step)-1].id)
	}
}

func (p *pageReader) recolor(id int, color string) {
	x := p.annotations.find(id)
	if x == nil {
		return
	}
	p.w.desk.marks.Tools[x.mark.Kind] = color
	p.w.desk.saveMarkSettings()
	before, after := x.mark, x.mark
	if after.Color = markColor(x.mark.Kind, color); after.Color != before.Color {
		p.edit([]markChange{{id, &before, &after}})
	}
}

func (p *pageReader) deleteMark(id int) {
	x := p.annotations.find(id)
	if x == nil || !p.canMark() {
		return
	}
	before := x.mark
	if p.card.GetUntracked() == id {
		p.card.Set(0)
	}
	p.edit([]markChange{{id: id, before: &before}})
	// Undo works from the page, so do not leave the focus on a removed button.
	p.w.focusEditor()
}

func (p *pageReader) writeNote(id int, text string) {
	if !p.canMark() {
		return
	}
	p.annotations.note(id, text)
	p.noteChanged()
}

func (p *pageReader) openCard(id int) {
	p.annotations.noting = 0
	p.card.Set(id)
}

func (p *pageReader) closeCard() {
	if p.card.GetUntracked() != 0 {
		p.annotations.noting = 0
		p.card.Set(0)
	}
}

func (p *pageReader) pickTool(t markTool) {
	p.closeCard()
	if len(p.selection) > 0 && !p.textMode {
		p.tool.Set(t)
		p.apply(p.selection, t)
		return
	}
	if p.tool.GetUntracked() == t {
		t = noTool
	}
	p.tool.Set(t)
}

func (p *pageReader) pickColor(color string) {
	t := p.tool.GetUntracked()
	if t == noTool {
		t = highlightTool
	}
	p.w.desk.marks.Tools[t.kind()] = color
	p.w.desk.saveMarkSettings()
	if p.tool.GetUntracked() != t || len(p.selection) > 0 {
		p.pickTool(t)
	}
}

func (p *pageReader) annotate(on bool) {
	if on && !p.canMark() {
		return
	}
	p.closeCard()
	p.annotating.Set(on)
	p.tool.Set(noTool)
	if !on {
		p.w.focusEditor()
		return
	}
	// Compile the writer while the user reads instead of during the first save.
	go pages.Prepare()
	if p.textMode {
		p.toggleLayer()
	}
	p.pickTool(highlightTool)
	p.w.focusEditor()
}

// markAt finds the topmost mark, or its note symbol, under a page position.
func (p *pageReader) markAt(at pagePoint) int {
	ref := p.rows[at.page]
	if ref == nil {
		return 0
	}
	b, ok := ref.Bounds()
	if !ok || b.Size.Width <= 0 || b.Size.Height <= 0 {
		return 0
	}
	slackX, slackY := 2/float64(b.Size.Width), 2/float64(b.Size.Height)
	for _, x := range slices.Backward(p.annotations.items) {
		if x.mark.Page != at.page {
			continue
		}
		if x.mark.Note != "" {
			top := x.mark.Quads[0].Bounds().Y
			if at.xy.X >= 1-float64((pinSize+pinInset)/b.Size.Width) && at.xy.Y >= top && at.xy.Y <= top+float64(pinSize/b.Size.Height) {
				return x.id
			}
		}
		for _, q := range x.mark.Quads {
			r := q.Bounds()
			if at.xy.X >= r.X-slackX && at.xy.X <= r.X+r.Width+slackX && at.xy.Y >= r.Y-slackY && at.xy.Y <= r.Y+r.Height+slackY {
				return x.id
			}
		}
	}
	return 0
}

// concealEdited takes edited marks out of the page image, and puts them back
// after an undo, then swaps in fresh images without remounting the list.
func (p *pageReader) concealEdited() {
	a := &p.annotations
	stale := map[int][]pages.Mark{}
	for id, m := range a.origin {
		x := a.find(id)
		hide := x == nil || a.overlaid(*x)
		if hide != p.concealed[id] {
			p.concealed[id] = hide
			stale[m.Page] = nil
		}
	}
	if len(stale) == 0 {
		return
	}
	hidden := map[int]bool{}
	for id, m := range a.origin {
		if _, ok := stale[m.Page]; ok {
			stale[m.Page] = append(stale[m.Page], m)
			hidden[id] = p.concealed[id]
		}
	}
	want := map[pages.MarkKind]map[[2]int]bool{}
	for id, hide := range hidden {
		m := a.origin[id]
		if want[m.Kind] == nil {
			want[m.Kind] = map[[2]int]bool{}
		}
		want[m.Kind][[2]int{m.Page, m.Ref}] = hide
	}
	p.concealID++
	id, seq, width := p.concealID, p.requestID.Load(), p.rasterWidth()
	go func() {
		// Later edits wait here, so the last one decides what the image shows.
		p.concealing.Lock()
		defer p.concealing.Unlock()
		for page, marks := range stale {
			for _, m := range marks {
				_ = p.doc.Conceal(m, want[m.Kind][[2]int{m.Page, m.Ref}])
			}
			data, err := p.doc.Render(page, width)
			if err != nil {
				continue
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(data))
			if err != nil {
				continue
			}
			p.w.cx.Post(func() {
				if p.ctx.Err() == nil && p.requestID.Load() == seq && p.freshID[page] <= id {
					p.freshID[page] = id
					p.fresh[page] = raster{data, float32(cfg.Width) / float32(cfg.Height)}
					bump(p.painted)
				}
			})
		}
	}()
}

type markGroup struct {
	color string
	items []annotation
}

func (w *workspace) markGroups() []markGroup {
	p := w.pages
	if p == nil {
		return nil
	}
	var groups []markGroup
	for i := range len(palette) + 1 {
		id := otherColor
		if i < len(palette) {
			id = palette[i].id
		}
		var items []annotation
		for _, x := range p.annotations.items {
			if colorGroup(x.mark.Color) == id {
				items = append(items, x)
			}
		}
		if len(items) > 0 {
			groups = append(groups, markGroup{id, items})
		}
	}
	return groups
}

func (w *workspace) clipTotals() (included, total int) {
	included, total = w.clips.included(), len(w.clips.items)
	if p := w.pages; p != nil {
		for _, x := range p.annotations.items {
			total++
			if !x.skip {
				included++
			}
		}
	}
	return included, total
}

// Until every page is read, an exported list would silently miss marks.
func (w *workspace) clipsReady() bool {
	included, _ := w.clipTotals()
	return included > 0 && (w.pages == nil || w.pages.annotations.scanned)
}

func (w *workspace) clipMarkdown() string {
	headings := w.clips.headings.GetUntracked()
	marks, rest := w.markMarkdown(headings), combine(w.clips.items, headings)
	if marks != "" && rest != "" {
		return marks + "\n" + rest
	}
	return marks + rest
}

func (w *workspace) markMarkdown(headings bool) string {
	var parts []string
	cjk := strings.HasPrefix(w.language.GetUntracked(), "zh") || strings.HasPrefix(w.language.GetUntracked(), "ja")
	if w.language.GetUntracked() == "" {
		lang := w.cx.Env().Language()
		cjk = strings.HasPrefix(lang, "zh") || strings.HasPrefix(lang, "ja")
	}
	open, end, colon := " (", ")", ": "
	if cjk {
		open, end, colon = "（", "）", "："
	}
	for _, g := range w.markGroups() {
		var lines []string
		for _, x := range g.items {
			if x.skip || x.mark.Text == "" && x.mark.Note == "" {
				continue
			}
			text := inlineText(x.mark.Text)
			if x.mark.Kind == pages.StrikeOut && text != "" {
				text = "~~" + text + "~~"
			}
			lines = append(lines, "- "+text+open+w.msg().PageRef(strconv.Itoa(x.mark.Page+1))+end)
			if note := inlineText(x.mark.Note); note != "" {
				lines = append(lines, "  - "+w.msg().NoteTool()+colon+note)
			}
		}
		if len(lines) == 0 {
			continue
		}
		if headings {
			parts = append(parts, "## "+inlineText(w.colorLabel(g.color)))
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	if len(parts) == 0 {
		return ""
	}
	if headings {
		name := strings.TrimSuffix(w.name(), formatExtension(w.name()))
		parts = append([]string{"# " + inlineText(name)}, parts...)
	}
	return strings.Join(parts, "\n\n") + "\n"
}

// inlineText joins the lines of a PDF paragraph and keeps its characters
// literal in Markdown. Lines of Chinese and Japanese join without a space.
func inlineText(s string) string {
	var b strings.Builder
	var last rune
	gap := false
	wide := func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) || r >= 0x3000 && r <= 0x303f || r >= 0xff00 && r <= 0xffef
	}
	broken := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			gap = true
			broken = broken || r == '\n' || r == '\r'
			continue
		}
		if gap && last != 0 && !(broken && wide(last) && wide(r)) {
			b.WriteByte(' ')
		}
		gap, broken = false, false
		if strings.ContainsRune("\\`*_[]<>~$", r) || last == 0 && strings.ContainsRune("#+-=", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
		last = r
	}
	return b.String()
}
