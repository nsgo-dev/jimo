//go:build !darwin

package pages

import (
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
)

var readers = make(chan struct{}, maxReaders)

func readerEngine() (pdfium.Pdfium, error) {
	select {
	case readers <- struct{}{}:
	case <-time.After(5 * time.Second):
		return nil, ErrLimit
	}
	engine, err := newEngine()
	if err != nil {
		<-readers
	}
	return engine, err
}

func closeReader(engine pdfium.Pdfium) {
	engine.Close()
	<-readers
}

func (d *pdfDocument) marks(index int) ([]Mark, error) {
	return d.visibleMarks(index, true, func() *pdfiumFile {
		if d.scratch == nil && !d.noScratch {
			d.noScratch = true
			// The caller's bytes are gone by now. PDFium can write its own copy.
			saved, err := d.engine.FPDF_SaveAsCopy(&requests.FPDF_SaveAsCopy{Document: d.doc, Flags: requests.SaveFlagRemoveSecurity})
			if err == nil && saved.FileBytes != nil {
				if f, _, err := openFile(d.engine, *saved.FileBytes, ""); err == nil {
					d.scratch = &f
				}
			}
		}
		return d.scratch
	})
}

func (d *pdfDocument) conceal(m Mark, hide bool) error {
	found := false
	err := d.eachMark(m.Page, func(a references.FPDF_ANNOTATION, _ int, kind MarkKind, ref int) error {
		if kind != m.Kind || ref != m.Ref {
			return nil
		}
		found = true
		flags, err := d.engine.FPDFAnnot_GetFlags(&requests.FPDFAnnot_GetFlags{Annotation: a})
		if err != nil {
			return ErrPage
		}
		f := flags.Flags &^ enums.FPDF_ANNOT_FLAG_HIDDEN
		if hide {
			f |= enums.FPDF_ANNOT_FLAG_HIDDEN
		}
		if _, err := d.engine.FPDFAnnot_SetFlags(&requests.FPDFAnnot_SetFlags{Annotation: a, Flags: f}); err != nil {
			return ErrPage
		}
		return nil
	})
	if err == nil && !found {
		err = ErrPage
	}
	return err
}
