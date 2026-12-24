//go:build !ios

package pages

import (
	"bytes"
	"cmp"
	"html"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"
)

const Writable = true

// Prepare compiles the writer ahead of the first save.
func Prepare() { _, _ = pdfPool() }

var writing sync.Mutex

// Annotate returns a copy of a PDF with the edits applied. PDFium writes on
// every platform: PDFKit rewrites the whole file and drops reply threads,
// opacity, attachments, page labels and metadata, and adds the account name.
//
// The edits are appended, so the original bytes stay intact at the start of
// the result. Only a file whose structure needed repair is written afresh,
// and never a signed one.
func Annotate(data []byte, password string, edits []Edit) ([]byte, error) {
	writing.Lock()
	defer writing.Unlock()
	engine, err := newEngine()
	if err != nil {
		return nil, err
	}
	defer engine.Close()
	out, err := annotate(engine, data, password, edits, requests.SaveFlagIncremental)
	if err != nil && !Signed(data) {
		out, err = annotate(engine, data, password, edits, requests.SaveFlagNoIncremental)
	}
	return out, err
}

func openFile(engine pdfium.Pdfium, data []byte, password string) (pdfiumFile, int, error) {
	r, err := engine.OpenDocument(&requests.OpenDocument{File: &data, Password: &password})
	if err != nil {
		return pdfiumFile{}, 0, ErrInvalid
	}
	d := pdfiumFile{engine, r.Document}
	n, err := engine.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: d.doc})
	if err != nil {
		d.closeFile()
		return pdfiumFile{}, 0, ErrInvalid
	}
	return d, n.PageCount, nil
}

func (d pdfiumFile) closeFile() {
	d.engine.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: d.doc})
}

func annotate(engine pdfium.Pdfium, data []byte, password string, edits []Edit, mode requests.SaveFlags) ([]byte, error) {
	d, pageCount, err := openFile(engine, data, password)
	if err != nil {
		return nil, err
	}
	defer d.closeFile()
	byPage := map[int][]Edit{}
	for _, e := range edits {
		m := e.After
		if m == nil {
			m = e.Before
		}
		if m == nil || m.Page < 0 || m.Page >= pageCount || e.Before != nil && e.After != nil && !e.Before.Same(*e.After) {
			return nil, ErrPage
		}
		byPage[m.Page] = append(byPage[m.Page], e)
	}
	want := map[int]int{}
	for page, list := range byPage {
		if want[page], err = d.apply(page, list); err != nil {
			return nil, err
		}
	}
	saved, err := engine.FPDF_SaveAsCopy(&requests.FPDF_SaveAsCopy{Document: d.doc, Flags: mode})
	if err != nil || saved.FileBytes == nil {
		return nil, ErrWrite
	}
	out := *saved.FileBytes
	if mode == requests.SaveFlagIncremental && !bytes.HasPrefix(out, data) {
		return nil, ErrWrite
	}
	if len(out) > MaxFileSize {
		return nil, ErrLimit
	}
	return out, verify(engine, out, password, pageCount, byPage, want)
}

// Read the result back before anything reaches the disk.
func verify(engine pdfium.Pdfium, out []byte, password string, pageCount int, edits map[int][]Edit, want map[int]int) error {
	d, n, err := openFile(engine, out, password)
	if err != nil || n != pageCount {
		if err == nil {
			d.closeFile()
		}
		return ErrWrite
	}
	defer d.closeFile()
	for page, list := range edits {
		count, err := d.annotCount(page)
		if err != nil || count != want[page] {
			return ErrWrite
		}
		marks, err := d.visibleMarks(page, false, func() *pdfiumFile { return &d })
		if err != nil {
			return ErrWrite
		}
		for _, e := range list {
			if e.After != nil && !slices.ContainsFunc(marks, func(m Mark) bool { return m.equal(*e.After) }) {
				return ErrWrite
			}
		}
	}
	return nil
}

func (d pdfiumFile) apply(page int, edits []Edit) (count int, err error) {
	type key struct {
		kind MarkKind
		ref  int
	}
	known := map[key]Mark{}
	marks, err := d.visibleMarks(page, false, nil)
	if err != nil {
		return 0, err
	}
	for _, m := range marks {
		known[key{m.Kind, m.Ref}] = m
	}
	changes := map[key]Edit{}
	for _, e := range edits {
		if e.Before == nil {
			continue
		}
		// Reader and writer number marks separately. Refuse to touch anything else than the mark on screen.
		k := key{e.Before.Kind, e.Before.Ref}
		if m, ok := known[k]; !ok || !m.Same(*e.Before) {
			return 0, ErrWrite
		}
		changes[k] = e
	}
	var doomed []int
	err = d.eachMark(page, func(a references.FPDF_ANNOTATION, i int, kind MarkKind, ref int) error {
		e, ok := changes[key{kind, ref}]
		if !ok {
			return nil
		}
		if e.After == nil {
			doomed = append(doomed, i)
			return nil
		}
		return d.change(a, *e.Before, *e.After)
	})
	if err != nil {
		return 0, err
	}
	if err := d.remove(page, doomed); err != nil {
		return 0, err
	}
	for _, e := range edits {
		if e.Before == nil {
			if err := d.add(page, *e.After); err != nil {
				return 0, err
			}
		}
	}
	return d.annotCount(page)
}

// A note window and replies mean nothing without the mark they belong to.
func (d pdfiumFile) remove(page int, doomed []int) error {
	if len(doomed) == 0 {
		return nil
	}
	count, err := d.annotCount(page)
	if err != nil {
		return err
	}
	owner := make([]int, count)
	for i := range count {
		owner[i] = -1
		err := d.withAnnot(page, i, func(a references.FPDF_ANNOTATION) error {
			for _, key := range []string{"IRT", "Parent"} {
				linked, err := d.engine.FPDFAnnot_GetLinkedAnnot(&requests.FPDFAnnot_GetLinkedAnnot{Annotation: a, Key: key})
				if err != nil {
					continue
				}
				at, err := d.engine.FPDFPage_GetAnnotIndex(&requests.FPDFPage_GetAnnotIndex{Page: d.page(page), Annotation: linked.LinkedAnnotation})
				d.engine.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: linked.LinkedAnnotation})
				if err == nil && at.Index >= 0 {
					owner[i] = at.Index
					break
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	for changed := true; changed; {
		changed = false
		for i, o := range owner {
			if o >= 0 && slices.Contains(doomed, o) && !slices.Contains(doomed, i) {
				doomed = append(doomed, i)
				changed = true
			}
		}
	}
	slices.SortFunc(doomed, func(a, b int) int { return cmp.Compare(b, a) })
	for _, i := range doomed {
		if _, err := d.engine.FPDFPage_RemoveAnnot(&requests.FPDFPage_RemoveAnnot{Page: d.page(page), Index: i}); err != nil {
			return ErrWrite
		}
	}
	return nil
}

func (d pdfiumFile) set(a references.FPDF_ANNOTATION, key, value string) error {
	if _, err := d.engine.FPDFAnnot_SetStringValue(&requests.FPDFAnnot_SetStringValue{Annotation: a, Key: key, Value: value}); err != nil {
		return ErrWrite
	}
	return nil
}

func (d pdfiumFile) note(a references.FPDF_ANNOTATION, note string) error {
	if err := d.set(a, "Contents", note); err != nil {
		return err
	}
	// Other apps prefer the rich text version when there is one.
	if has, err := d.engine.FPDFAnnot_HasKey(&requests.FPDFAnnot_HasKey{Annotation: a, Key: "RC"}); err != nil || !has.HasKey {
		return nil
	}
	text := strings.ReplaceAll(html.EscapeString(note), "\n", "<br/>")
	return d.set(a, "RC", `<?xml version="1.0"?><body xmlns="http://www.w3.org/1999/xhtml"><p>`+text+`</p></body>`)
}

func (d pdfiumFile) paint(a references.FPDF_ANNOTATION, c Color, alpha uint) error {
	_, err := d.engine.FPDFAnnot_SetColor(&requests.FPDFAnnot_SetColor{Annotation: a, ColorType: enums.FPDFANNOT_COLORTYPE_Color,
		R: uint(c.R), G: uint(c.G), B: uint(c.B), A: alpha})
	if err != nil {
		return ErrWrite
	}
	return nil
}

func (d pdfiumFile) touched(a references.FPDF_ANNOTATION) error {
	return d.set(a, "M", time.Now().UTC().Format("D:20060102150405Z"))
}

func (d pdfiumFile) change(a references.FPDF_ANNOTATION, before, after Mark) error {
	if before.Color != after.Color {
		// A stored appearance would keep showing the old color.
		if _, err := d.engine.FPDFAnnot_SetAP(&requests.FPDFAnnot_SetAP{Annotation: a, AppearanceMode: enums.FPDF_ANNOT_APPEARANCEMODE_NORMAL}); err != nil {
			return ErrWrite
		}
		_, alpha, _ := d.color(a)
		if err := d.paint(a, after.Color, alpha); err != nil {
			return err
		}
	}
	if before.Note != after.Note {
		if err := d.note(a, after.Note); err != nil {
			return err
		}
	}
	return d.touched(a)
}

func (d pdfiumFile) add(index int, m Mark) error {
	page := d.page(index)
	created, err := d.engine.FPDFPage_CreateAnnot(&requests.FPDFPage_CreateAnnot{Page: page, Subtype: subtypes[m.Kind]})
	if err != nil {
		return ErrWrite
	}
	a := created.Annotation
	defer d.engine.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: a})
	if err := d.paint(a, m.Color, 255); err != nil {
		return err
	}
	var area structs.FPDF_FS_RECTF
	for i, q := range m.Quads {
		var p [4]Point
		for j := range q {
			if p[j], err = d.position(page, q[j]); err != nil {
				return err
			}
			x, y := float32(p[j].X), float32(p[j].Y)
			if i == 0 && j == 0 {
				area = structs.FPDF_FS_RECTF{Left: x, Right: x, Top: y, Bottom: y}
			}
			area.Left, area.Right = min(area.Left, x), max(area.Right, x)
			area.Bottom, area.Top = min(area.Bottom, y), max(area.Top, y)
		}
		_, err := d.engine.FPDFAnnot_AppendAttachmentPoints(&requests.FPDFAnnot_AppendAttachmentPoints{Annotation: a, AttachmentPoints: structs.FPDF_FS_QUADPOINTSF{
			X1: float32(p[0].X), Y1: float32(p[0].Y), X2: float32(p[1].X), Y2: float32(p[1].Y),
			X3: float32(p[2].X), Y3: float32(p[2].Y), X4: float32(p[3].X), Y4: float32(p[3].Y),
		}})
		if err != nil {
			return ErrWrite
		}
	}
	if _, err := d.engine.FPDFAnnot_SetRect(&requests.FPDFAnnot_SetRect{Annotation: a, Rect: area}); err != nil {
		return ErrWrite
	}
	if _, err := d.engine.FPDFAnnot_SetFlags(&requests.FPDFAnnot_SetFlags{Annotation: a, Flags: enums.FPDF_ANNOT_FLAG_PRINT}); err != nil {
		return ErrWrite
	}
	if m.Note != "" {
		if err := d.set(a, "Contents", m.Note); err != nil {
			return err
		}
	}
	return d.touched(a)
}
