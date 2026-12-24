//go:build !darwin

package pages

import (
	"errors"
	"image"
	"image/draw"
	"slices"
	"strings"

	"github.com/klippa-app/go-pdfium/enums"
	pdferr "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
)

type pdfDocument struct {
	pdfiumFile
	count     int
	scratch   *pdfiumFile
	noScratch bool
}

func open(data []byte, password string) (*Document, error) {
	engine, err := readerEngine()
	if err != nil {
		return nil, err
	}
	result, err := engine.OpenDocument(&requests.OpenDocument{File: &data, Password: &password})
	if err != nil {
		closeReader(engine)
		if errors.Is(err, pdferr.ErrPassword) {
			return nil, ErrLocked
		}
		return nil, ErrInvalid
	}
	d := &pdfDocument{pdfiumFile: pdfiumFile{engine: engine, doc: result.Document}}
	count, err := engine.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: d.doc})
	if err != nil || count.PageCount < 1 {
		d.close()
		return nil, ErrInvalid
	}
	if count.PageCount > 100000 {
		d.close()
		return nil, ErrLimit
	}
	d.count = count.PageCount
	rights, err := engine.FPDF_GetDocPermissions(&requests.FPDF_GetDocPermissions{Document: d.doc})
	return &Document{pdf: d, count: d.count, canCopy: err == nil && rights.CopyOrExtractText, canMark: err == nil && rights.AddOrModifyTextAnnotations}, nil
}

func (d *pdfDocument) close() {
	if d.scratch != nil {
		d.scratch.closeFile()
	}
	d.engine.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: d.doc})
	closeReader(d.engine)
}

func (d *pdfDocument) render(index, width int) (*image.RGBA, error) {
	page := d.page(index)
	size, err := d.engine.GetPageSize(&requests.GetPageSize{Page: page})
	if err != nil || !(size.Width > 0 && size.Height > 0 && size.Width <= 1e6 && size.Height <= 1e6) {
		return nil, ErrPage
	}
	// PDFium reports the rotated crop box in display order.
	b := box{rect: rect{Width: size.Width, Height: size.Height}}
	w, h, _, err := b.raster(width)
	if err != nil {
		return nil, err
	}
	rendered, err := d.engine.RenderPageInPixels(&requests.RenderPageInPixels{Page: page, Width: w, Height: h, RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT})
	if err != nil {
		return nil, ErrRender
	}
	defer rendered.Cleanup()
	src := rendered.Result.RenderedImage
	if src == nil {
		return nil, ErrRender
	}
	if rgba, ok := src.(*image.RGBA); ok {
		return &image.RGBA{
			Pix:    slices.Clone(rgba.Pix),
			Stride: rgba.Stride,
			Rect:   rgba.Rect,
		}, nil
	}
	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	return dst, nil
}

func (d *pdfDocument) text(index int, pick *pick) (Selection, error) {
	page := d.page(index)
	text, err := d.engine.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: page})
	if err != nil {
		return Selection{}, ErrPage
	}
	defer d.engine.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: text.TextPage})
	n, err := d.engine.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: text.TextPage})
	if err != nil || n.Count < 0 {
		return Selection{}, ErrPage
	}
	if n.Count > MaxSelectionBytes {
		return Selection{}, ErrLimit
	}
	if n.Count == 0 {
		return Selection{}, nil
	}
	r, err := d.engine.FPDFText_GetText(&requests.FPDFText_GetText{TextPage: text.TextPage, Count: n.Count})
	if err != nil {
		return Selection{}, ErrPage
	}
	if len(r.Text) > MaxSelectionBytes {
		return Selection{}, ErrLimit
	}
	if pick == nil || r.Text == "" {
		return Selection{Text: r.Text}, nil
	}
	// PDFium separates internal character indices from exported text indices.
	tp := text.TextPage
	start, end := 0, n.Count-1
	if pick.end > 0 {
		a, b, err := pick.offsets(r.Text)
		if err != nil {
			return Selection{}, err
		}
		first, err := d.engine.FPDFText_GetCharIndexFromTextIndex(&requests.FPDFText_GetCharIndexFromTextIndex{TextPage: tp, NTextIndex: a})
		if err != nil {
			return Selection{}, ErrPage
		}
		last, err := d.engine.FPDFText_GetCharIndexFromTextIndex(&requests.FPDFText_GetCharIndexFromTextIndex{TextPage: tp, NTextIndex: b - 1})
		if err != nil {
			return Selection{}, ErrPage
		}
		start, end = first.CharIndex, last.CharIndex
	} else {
		charAt := func(p Point) int {
			pos, err := d.position(page, p)
			if err != nil {
				return -1
			}
			hit, err := d.engine.FPDFText_GetCharIndexAtPos(&requests.FPDFText_GetCharIndexAtPos{
				TextPage: text.TextPage, X: pos.X, Y: pos.Y, XTolerance: 16, YTolerance: 8,
			})
			if err != nil {
				return -1
			}
			return hit.CharIndex
		}
		if pick.from != nil {
			start = charAt(*pick.from)
		}
		if pick.to != nil {
			end = charAt(*pick.to)
		}
		if start < 0 || end < 0 {
			return Selection{}, nil
		}
		if start > end {
			start, end = end, start
		}
	}
	if start < 0 || end < start || end >= n.Count {
		return Selection{}, ErrPage
	}
	first, err := d.engine.FPDFText_GetTextIndexFromCharIndex(&requests.FPDFText_GetTextIndexFromCharIndex{TextPage: tp, NCharIndex: start})
	if err != nil {
		return Selection{}, ErrPage
	}
	last, err := d.engine.FPDFText_GetTextIndexFromCharIndex(&requests.FPDFText_GetTextIndexFromCharIndex{TextPage: tp, NCharIndex: end})
	if err != nil {
		return Selection{}, ErrPage
	}
	s, err := fragment(r.Text, first.TextIndex, last.TextIndex+1)
	if err != nil || pick.end > 0 && (s.Start != pick.start || s.End != pick.end) {
		return Selection{}, ErrPage
	}
	boxes, err := d.engine.FPDFText_CountRects(&requests.FPDFText_CountRects{TextPage: tp, StartIndex: start, Count: end - start + 1})
	if err != nil || boxes.Count < 0 {
		return Selection{}, ErrPage
	}
	if boxes.Count > MaxSelectionBoxes {
		return Selection{}, ErrLimit
	}
	for i := 0; i < boxes.Count; i++ {
		box, err := d.engine.FPDFText_GetRect(&requests.FPDFText_GetRect{TextPage: tp, Index: i})
		if err != nil {
			return Selection{}, ErrPage
		}
		a, err := d.display(page, box.Left, box.Top)
		if err != nil {
			return Selection{}, err
		}
		b, err := d.display(page, box.Right, box.Bottom)
		if err != nil {
			return Selection{}, err
		}
		s.add(a, b)
	}
	return s, nil
}

func (d *pdfDocument) target(dest *references.FPDF_DEST) (int, bool) {
	if dest == nil {
		return 0, false
	}
	result, err := d.engine.FPDFDest_GetDestPageIndex(&requests.FPDFDest_GetDestPageIndex{Document: d.doc, Dest: *dest})
	if err != nil || result.Index < 0 || result.Index >= d.count {
		return 0, false
	}
	return result.Index, true
}

func (d *pdfDocument) destination(index int, p Point) (int, bool) {
	page := d.page(index)
	pos, err := d.position(page, p)
	if err != nil {
		return 0, false
	}
	hit, err := d.engine.FPDFLink_GetLinkAtPoint(&requests.FPDFLink_GetLinkAtPoint{Page: page, X: pos.X, Y: pos.Y})
	if err != nil || hit.Link == nil {
		return 0, false
	}
	link := *hit.Link
	annot, err := d.engine.FPDFLink_GetAnnot(&requests.FPDFLink_GetAnnot{Page: page, Link: link})
	if err != nil || annot.Annotation == nil {
		return 0, false
	}
	defer d.engine.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: *annot.Annotation})
	flags, err := d.engine.FPDFAnnot_GetFlags(&requests.FPDFAnnot_GetFlags{Annotation: *annot.Annotation})
	if err != nil || flags.Flags&(enums.FPDF_ANNOT_FLAG_HIDDEN|enums.FPDF_ANNOT_FLAG_NOVIEW|enums.FPDF_ANNOT_FLAG_INVISIBLE) != 0 {
		return 0, false
	}
	action, err := d.engine.FPDFLink_GetAction(&requests.FPDFLink_GetAction{Link: link})
	if err != nil {
		return 0, false
	}
	if action.Action != nil {
		kind, err := d.engine.FPDFAction_GetType(&requests.FPDFAction_GetType{Action: *action.Action})
		if err != nil || kind.Type != enums.FPDF_ACTION_ACTION_GOTO {
			return 0, false
		}
		dest, err := d.engine.FPDFAction_GetDest(&requests.FPDFAction_GetDest{Document: d.doc, Action: *action.Action})
		if err != nil {
			return 0, false
		}
		return d.target(dest.Dest)
	}
	dest, err := d.engine.FPDFLink_GetDest(&requests.FPDFLink_GetDest{Document: d.doc, Link: link})
	if err != nil {
		return 0, false
	}
	return d.target(dest.Dest)
}

func (d *pdfDocument) outline() []Bookmark {
	// Bound traversal even when the outline contains cycles or entries without destinations.
	var out []Bookmark
	budget := 4096
	var visit func(*references.FPDF_BOOKMARK, int)
	visit = func(parent *references.FPDF_BOOKMARK, level int) {
		if level >= 32 || budget == 0 {
			return
		}
		first, err := d.engine.FPDFBookmark_GetFirstChild(&requests.FPDFBookmark_GetFirstChild{Document: d.doc, Bookmark: parent})
		if err != nil {
			return
		}
		current := first.Bookmark
		for current != nil && budget > 0 {
			budget--
			dest, err := d.engine.FPDFBookmark_GetDest(&requests.FPDFBookmark_GetDest{Document: d.doc, Bookmark: *current})
			if err == nil {
				if page, ok := d.target(dest.Dest); ok {
					title, err := d.engine.FPDFBookmark_GetTitle(&requests.FPDFBookmark_GetTitle{Bookmark: *current})
					if err == nil && len(title.Title) <= 4096 && strings.TrimSpace(title.Title) != "" {
						out = append(out, Bookmark{Title: title.Title, Page: page, Level: level})
					}
				}
			}
			visit(current, level+1)
			next, err := d.engine.FPDFBookmark_GetNextSibling(&requests.FPDFBookmark_GetNextSibling{Document: d.doc, Bookmark: *current})
			if err != nil {
				return
			}
			current = next.Bookmark
		}
	}
	visit(nil, 0)
	return out
}
