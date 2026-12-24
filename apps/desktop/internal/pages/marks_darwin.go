package pages

import (
	"math"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

var kindNames = map[string]MarkKind{"Highlight": Highlight, "Underline": Underline, "StrikeOut": StrikeOut}

// Walk numbers annotations per kind, hidden ones included, so that the PDFium
// writer finds the same annotation in the same file.
func (d pdfDocument) eachMark(index int, visit func(annot objc.ID, kind MarkKind, ref int) bool) error {
	page := d.page(index)
	if page == 0 {
		return ErrPage
	}
	list := page.Send(sel("annotations"))
	var seen [StrikeOut + 1]int
	for i := uintptr(0); i < uintptr(list.Send(sel("count"))); i++ {
		annot := list.Send(sel("objectAtIndex:"), i)
		name, _ := readString(annot.Send(sel("type")), 32)
		kind, ok := kindNames[strings.TrimPrefix(name, "/")]
		if !ok {
			continue
		}
		seen[kind]++
		if !visit(annot, kind, seen[kind]) {
			break
		}
	}
	return nil
}

func hiddenAnnotation(annot objc.ID) bool {
	const hidden, noView = 1 << 1, 1 << 5
	key := class("NSString").Send(sel("stringWithUTF8String:"), "/F")
	flags := annot.Send(sel("valueForAnnotationKey:"), key)
	return flags != 0 && (!objc.Send[bool](flags, sel("isKindOfClass:"), class("NSNumber")) ||
		flags.Send(sel("unsignedIntegerValue"))&(hidden|noView) != 0)
}

func (d pdfDocument) marks(index int) ([]Mark, error) {
	if loadGraphics() != nil {
		return nil, ErrUnsupported
	}
	defer pool()()
	page := d.page(index)
	if page == 0 {
		return nil, ErrPage
	}
	b, err := pageBox(page)
	if err != nil {
		return nil, err
	}
	var marks []Mark
	err = d.eachMark(index, func(annot objc.ID, kind MarkKind, ref int) bool {
		points := annot.Send(sel("quadrilateralPoints"))
		n := int(points.Send(sel("count")))
		if n < 4 || n > 4*MaxSelectionBoxes || hiddenAnnotation(annot) {
			return true
		}
		m := Mark{Kind: kind, Ref: ref, Color: markColor(annot.Send(sel("color")))}
		m.Note, _ = readString(annot.Send(sel("contents")), MaxSelectionBytes)
		origin := objc.Send[rect](annot, sel("bounds"))
		var text []string
		for i := 0; i+3 < n; i += 4 {
			var q Quad
			low, high := Point{math.Inf(1), math.Inf(1)}, Point{math.Inf(-1), math.Inf(-1)}
			for j := range q {
				p := objc.Send[Point](points.Send(sel("objectAtIndex:"), uintptr(i+j)), sel("pointValue"))
				p.X, p.Y = p.X+origin.X, p.Y+origin.Y
				low, high = Point{min(low.X, p.X), min(low.Y, p.Y)}, Point{max(high.X, p.X), max(high.Y, p.Y)}
				q[j] = b.display(p.X, p.Y)
			}
			m.Quads = append(m.Quads, q)
			area := rect{low.X, low.Y, high.X - low.X, high.Y - low.Y}
			if area.Width > area.Height {
				a, z := inset(low.Y, high.Y)
				area.Y, area.Height = a, z-a
			} else {
				a, z := inset(low.X, high.X)
				area.X, area.Width = a, z-a
			}
			s, _ := readString(page.Send(sel("selectionForRect:"), area).Send(sel("string")), MaxSelectionBytes)
			if s = strings.TrimSpace(s); s != "" {
				text = append(text, s)
			}
		}
		m.Text = strings.Join(text, "\n")
		marks = append(marks, m)
		return true
	})
	return marks, err
}

func (d pdfDocument) conceal(m Mark, hide bool) error {
	defer pool()()
	found := false
	err := d.eachMark(m.Page, func(annot objc.ID, kind MarkKind, ref int) bool {
		if kind != m.Kind || ref != m.Ref {
			return true
		}
		annot.Send(sel("setShouldDisplay:"), !hide)
		found = true
		return false
	})
	if err == nil && !found {
		err = ErrPage
	}
	return err
}

// Read through CoreGraphics, which NSColor and UIColor share.
func markColor(c objc.ID) Color {
	if c == 0 {
		return Color{}
	}
	color := uintptr(c.Send(sel("CGColor")))
	if color == 0 {
		return Color{}
	}
	n := cg.colorCount(color)
	parts := cg.colorParts(color)
	if parts == nil || n < 2 {
		return Color{}
	}
	at := func(i uintptr) uint8 {
		if n < 4 {
			i = 0 // gray and alpha
		}
		v := unsafe.Slice(parts, n)[i]
		return uint8(math.Round(255 * min(1, max(0, v))))
	}
	return Color{at(0), at(1), at(2)}
}
