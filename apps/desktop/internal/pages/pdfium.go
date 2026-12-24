//go:build !ios

package pages

import (
	"math"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// Readers may not take the last engine, or saving would fail with several PDFs open.
const maxReaders = 4

// Compile once, but keep each document in its own instance without a host filesystem. Limit linear memory to 512 MiB per instance.
var pdfPool = sync.OnceValues(func() (pdfium.Pool, error) {
	return webassembly.Init(webassembly.Config{
		MaxTotal: maxReaders + 1,
		FSConfig: wazero.NewFSConfig(),
		RuntimeConfig: wazero.NewRuntimeConfig().WithMemoryLimitPages(8192).
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling),
	})
})

func newEngine() (pdfium.Pdfium, error) {
	pool, err := pdfPool()
	if err != nil {
		return nil, ErrUnsupported
	}
	engine, err := pool.GetInstance(5 * time.Second)
	if err != nil {
		return nil, ErrLimit
	}
	return engine, nil
}

// pdfiumFile holds what reading and writing share.
type pdfiumFile struct {
	engine pdfium.Pdfium
	doc    references.FPDF_DOCUMENT
}

func (d pdfiumFile) page(index int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: d.doc, Index: index}}
}

// Map normalized display coordinates through PDFium's crop and rotation transform.
const extent = 1 << 20

func (d pdfiumFile) position(page requests.Page, p Point) (Point, error) {
	r, err := d.engine.FPDF_DeviceToPage(&requests.FPDF_DeviceToPage{
		Page: page, SizeX: extent, SizeY: extent,
		DeviceX: int(math.Round(p.X * extent)), DeviceY: int(math.Round(p.Y * extent)),
	})
	if err != nil {
		return Point{}, ErrPage
	}
	return Point{r.PageX, r.PageY}, nil
}

func (d pdfiumFile) display(page requests.Page, x, y float64) (Point, error) {
	pt, err := d.engine.FPDF_PageToDevice(&requests.FPDF_PageToDevice{Page: page, SizeX: extent, SizeY: extent, PageX: x, PageY: y})
	if err != nil {
		return Point{}, ErrPage
	}
	return Point{float64(pt.DeviceX) / extent, float64(pt.DeviceY) / extent}, nil
}

var subtypes = [...]enums.FPDF_ANNOTATION_SUBTYPE{
	Highlight: enums.FPDF_ANNOT_SUBTYPE_HIGHLIGHT,
	Underline: enums.FPDF_ANNOT_SUBTYPE_UNDERLINE,
	StrikeOut: enums.FPDF_ANNOT_SUBTYPE_STRIKEOUT,
}

const concealed = enums.FPDF_ANNOT_FLAG_HIDDEN | enums.FPDF_ANNOT_FLAG_NOVIEW

func (d pdfiumFile) annotCount(index int) (int, error) {
	n, err := d.engine.FPDFPage_GetAnnotCount(&requests.FPDFPage_GetAnnotCount{Page: d.page(index)})
	if err != nil {
		return 0, ErrPage
	}
	return n.Count, nil
}

func (d pdfiumFile) withAnnot(page, i int, use func(references.FPDF_ANNOTATION) error) error {
	a, err := d.engine.FPDFPage_GetAnnot(&requests.FPDFPage_GetAnnot{Page: d.page(page), Index: i})
	if err != nil {
		return ErrPage
	}
	defer d.engine.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: a.Annotation})
	return use(a.Annotation)
}

// Number annotations per kind, hidden ones included, exactly as the PDFKit reader does.
func (d pdfiumFile) eachMark(page int, visit func(a references.FPDF_ANNOTATION, i int, kind MarkKind, ref int) error) error {
	count, err := d.annotCount(page)
	if err != nil {
		return err
	}
	var seen [len(subtypes)]int
	for i := range count {
		err := d.withAnnot(page, i, func(a references.FPDF_ANNOTATION) error {
			t, err := d.engine.FPDFAnnot_GetSubtype(&requests.FPDFAnnot_GetSubtype{Annotation: a})
			if err != nil {
				return nil
			}
			for kind, subtype := range subtypes {
				if t.Subtype == subtype {
					seen[kind]++
					return visit(a, i, MarkKind(kind), seen[kind])
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func corners(q structs.FPDF_FS_QUADPOINTSF) [4]Point {
	return [4]Point{{float64(q.X1), float64(q.Y1)}, {float64(q.X2), float64(q.Y2)}, {float64(q.X3), float64(q.Y3)}, {float64(q.X4), float64(q.Y4)}}
}

func (d pdfiumFile) color(a references.FPDF_ANNOTATION) (c Color, alpha uint, ok bool) {
	r, err := d.engine.FPDFAnnot_GetColor(&requests.FPDFAnnot_GetColor{Annotation: a, ColorType: enums.FPDFANNOT_COLORTYPE_Color})
	if err != nil {
		return Color{}, 255, false
	}
	return Color{uint8(r.R), uint8(r.G), uint8(r.B)}, r.A, true
}

// PDFium hides the color of an annotation that has its own appearance, so
// read it from a document nobody renders or saves.
func (d pdfiumFile) scratchColor(m Mark) (c Color, ok bool) {
	d.eachMark(m.Page, func(a references.FPDF_ANNOTATION, _ int, kind MarkKind, ref int) error {
		if kind == m.Kind && ref == m.Ref {
			d.engine.FPDFAnnot_SetAP(&requests.FPDFAnnot_SetAP{Annotation: a, AppearanceMode: enums.FPDF_ANNOT_APPEARANCEMODE_NORMAL})
			c, _, ok = d.color(a)
		}
		return nil
	})
	return c, ok
}

// Without a scratch document, the color of some marks stays unknown.
func (d pdfiumFile) visibleMarks(index int, withText bool, scratch func() *pdfiumFile) ([]Mark, error) {
	page := d.page(index)
	var text *references.FPDF_TEXTPAGE
	defer func() {
		if text != nil {
			d.engine.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: *text})
		}
	}()
	var marks []Mark
	unknown := map[int]bool{}
	err := d.eachMark(index, func(a references.FPDF_ANNOTATION, _ int, kind MarkKind, ref int) error {
		n, err := d.engine.FPDFAnnot_CountAttachmentPoints(&requests.FPDFAnnot_CountAttachmentPoints{Annotation: a})
		if err != nil || n.Count < 1 || n.Count > MaxSelectionBoxes {
			return nil
		}
		flags, err := d.engine.FPDFAnnot_GetFlags(&requests.FPDFAnnot_GetFlags{Annotation: a})
		if err != nil || flags.Flags&concealed != 0 {
			return nil
		}
		m := Mark{Kind: kind, Ref: ref}
		var known bool
		if m.Color, _, known = d.color(a); !known {
			unknown[len(marks)] = true
		}
		if s, err := d.engine.FPDFAnnot_GetStringValue(&requests.FPDFAnnot_GetStringValue{Annotation: a, Key: "Contents"}); err == nil {
			m.Note = s.Value
		}
		if withText && text == nil {
			if t, err := d.engine.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: page}); err == nil {
				text = &t.TextPage
			}
		}
		var parts []string
		for i := range n.Count {
			points, err := d.engine.FPDFAnnot_GetAttachmentPoints(&requests.FPDFAnnot_GetAttachmentPoints{Annotation: a, Index: i})
			if err != nil {
				return ErrPage
			}
			var q Quad
			low, high := Point{math.Inf(1), math.Inf(1)}, Point{math.Inf(-1), math.Inf(-1)}
			for j, p := range corners(points.QuadPoints) {
				low, high = Point{min(low.X, p.X), min(low.Y, p.Y)}, Point{max(high.X, p.X), max(high.Y, p.Y)}
				if q[j], err = d.display(page, p.X, p.Y); err != nil {
					return err
				}
			}
			m.Quads = append(m.Quads, q)
			if text == nil {
				continue
			}
			if high.X-low.X > high.Y-low.Y {
				low.Y, high.Y = inset(low.Y, high.Y)
			} else {
				low.X, high.X = inset(low.X, high.X)
			}
			s, err := d.engine.FPDFText_GetBoundedText(&requests.FPDFText_GetBoundedText{TextPage: *text, Left: low.X, Right: high.X, Top: high.Y, Bottom: low.Y})
			if err == nil && strings.TrimSpace(s.Text) != "" {
				parts = append(parts, strings.TrimSpace(s.Text))
			}
		}
		m.Text = strings.Join(parts, "\n")
		marks = append(marks, m)
		return nil
	})
	for i := range marks {
		marks[i].Page = index
		if unknown[i] && scratch != nil {
			if s := scratch(); s != nil {
				marks[i].Color, _ = s.scratchColor(marks[i])
			}
		}
	}
	return marks, err
}
