package pages

import (
	"bytes"
	"math"
	"strings"
)

type MarkKind uint8

const (
	Highlight MarkKind = iota
	Underline
	StrikeOut
)

type Color struct{ R, G, B uint8 }

// Quad follows the reading direction on the displayed page: top left, top
// right, bottom left, bottom right. A line runs along the last two corners,
// so a file and the screen agree on rotated pages too.
type Quad [4]Point

// Mark is a text annotation. Ref is its one-based position among marks of the
// same kind on the page of the opened file, or zero before it is in the file.
type Mark struct {
	Page  int
	Kind  MarkKind
	Color Color
	Quads []Quad
	Text  string
	Note  string
	Ref   int
}

// Edit adds a mark (no Before), removes it (no After) or replaces its color
// and note. Before must come from the bytes the edit is applied to.
type Edit struct{ Before, After *Mark }

func (b Box) Quad() Quad {
	r, d := b.X+b.Width, b.Y+b.Height
	return Quad{{b.X, b.Y}, {r, b.Y}, {b.X, d}, {r, d}}
}

// Bounds returns the smallest upright box around the quad.
func (q Quad) Bounds() Box {
	x, y, r, d := q[0].X, q[0].Y, q[0].X, q[0].Y
	for _, p := range q[1:] {
		x, y, r, d = min(x, p.X), min(y, p.Y), max(r, p.X), max(d, p.Y)
	}
	return Box{x, y, r - x, d - y}
}

// Same reports whether two marks cover the same text in the same way.
func (m Mark) Same(o Mark) bool {
	if m.Page != o.Page || m.Kind != o.Kind || len(m.Quads) != len(o.Quads) {
		return false
	}
	for i := range m.Quads {
		for j := range m.Quads[i] {
			a, b := m.Quads[i][j], o.Quads[i][j]
			if math.Abs(a.X-b.X) > 0.003 || math.Abs(a.Y-b.Y) > 0.003 {
				return false
			}
		}
	}
	return true
}

func (m Mark) equal(o Mark) bool {
	return m.Same(o) && m.Color == o.Color && m.Note == o.Note
}

// Signed finds signature dictionaries. A signature covers fixed byte offsets
// of the file, so this entry can never sit inside a compressed stream.
func Signed(data []byte) bool { return bytes.Contains(data, []byte("/ByteRange")) }

// CanMark also needs text access, since marks attach to selected text.
func (d *Document) CanMark() bool { return Writable && d.canCopy && d.canMark }

// Marks reads the visible text annotations of one page. Hidden ones stay
// hidden. Without copy permission there is nothing to attach or export.
func (d *Document) Marks(index int) ([]Mark, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.check(index); err != nil {
		return nil, err
	}
	if !d.canCopy {
		return nil, nil
	}
	marks, err := d.pdf.marks(index)
	for i := range marks {
		marks[i].Page = index
		marks[i].Text = strings.TrimSpace(marks[i].Text)
	}
	return marks, err
}

// Conceal leaves one of the file's own marks out of later renders, so an
// edited version can be drawn in its place. It never changes the file.
func (d *Document) Conceal(m Mark, hide bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.check(m.Page); err != nil {
		return err
	}
	return d.pdf.conceal(m, hide)
}

// inset keeps neighboring lines out of the text under a mark.
func inset(low, high float64) (float64, float64) {
	low, high = min(low, high), max(low, high)
	d := (high - low) * 0.3
	return low + d, high - d
}
