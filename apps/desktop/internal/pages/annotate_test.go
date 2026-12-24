package pages

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"strings"
	"testing"
)

// One page with a colleague's marks: a translucent highlight with its own
// appearance, a note window and a reply, a hidden highlight and an underline.
// Other parts of the file must survive a save untouched.
func reviewed(rotation int) []byte {
	stream := func(dict, s string) string {
		return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(s), s)
	}
	return pdfBytes([]string{
		"<< /Type /Catalog /Pages 2 0 R /Lang (zh-Hans) /PageLabels << /Nums [0 << /S /r >>] >> /Metadata 12 0 R >>",
		"<< /Type /Pages /Count 1 /Kids [3 0 R] /MediaBox [0 0 300 400] /CropBox [20 30 220 330] >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /Rotate %d /Contents 5 0 R /Resources << /Font << /F1 4 0 R >> >> /Annots [6 0 R 7 0 R 8 0 R 9 0 R 10 0 R] >>", rotation),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		stream("", "BT /F1 20 Tf 40 260 Td (Alpha) Tj 0 -110 Td (Bravo) Tj ET"),
		"<< /Type /Annot /Subtype /Highlight /Rect [40 255 95 278] /QuadPoints [40 278 95 278 40 255 95 255] /C [0.2 0.8 0.4] /CA 0.4 /F 4 /NM (foreign-1) /T (Ann) /Contents (first) /RC (<body><p>first</p></body>) /Popup 7 0 R /XCustom (keepme) /AP << /N 11 0 R >> >>",
		"<< /Type /Annot /Subtype /Popup /Rect [150 150 200 200] /Parent 6 0 R /Open false >>",
		"<< /Type /Annot /Subtype /Text /Rect [40 280 60 300] /IRT 6 0 R /RT /R /T (Bob) /Contents (a reply) /F 30 >>",
		"<< /Type /Annot /Subtype /Highlight /Rect [40 200 95 220] /QuadPoints [40 220 95 220 40 200 95 200] /C [1 0 0] /F 2 >>",
		"<< /Type /Annot /Subtype /Underline /Rect [40 145 95 168] /QuadPoints [40 168 95 168 40 145 95 145] /C [1 0 0] /F 4 >>",
		stream("/Type /XObject /Subtype /Form /BBox [40 255 95 278]", "0.2 0.8 0.4 rg 40 255 55 23 re f"),
		stream("/Type /Metadata /Subtype /XML", "<x>meta</x>"),
	})
}

func openBytes(t *testing.T, data []byte, password string) *Document {
	t.Helper()
	d, err := Open(data, password)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func readMarks(t *testing.T, data []byte, password string, want int) []Mark {
	t.Helper()
	marks, err := openBytes(t, data, password).Marks(0)
	if err != nil || len(marks) != want {
		t.Fatalf("want %d marks, got %+v %v", want, marks, err)
	}
	return marks
}

func TestReadMarks(t *testing.T) {
	marks := readMarks(t, reviewed(0), "", 2)
	h, u := marks[0], marks[1]
	if h.Kind != Highlight || h.Text != "Alpha" || h.Note != "first" || h.Ref != 1 || h.Color != (Color{51, 204, 102}) {
		t.Errorf("highlight %+v", h)
	}
	// The hidden highlight is counted but never reported.
	if u.Kind != Underline || u.Text != "Bravo" || u.Ref != 1 {
		t.Errorf("underline %+v", u)
	}
	if b := h.Quads[0].Bounds(); b.X < .099 || b.X > .101 || b.Y < .172 || b.Y > .175 {
		t.Errorf("quad %+v", b)
	}
}

func TestAnnotate(t *testing.T) {
	for _, rotation := range []int{0, 90, 180, 270} {
		t.Run(fmt.Sprint(rotation), func(t *testing.T) {
			data := reviewed(rotation)
			marks := readMarks(t, data, "", 2)
			s, err := openBytes(t, data, "").Drag(0, nil, nil)
			if err != nil || len(s.Boxes) != 2 {
				t.Fatal(s, err)
			}
			fresh := Mark{Kind: StrikeOut, Color: Color{224, 36, 94}, Note: "中文批注 <b>\n第二行", Quads: []Quad{s.Boxes[0].Quad(), s.Boxes[1].Quad()}}
			recolored := marks[1]
			recolored.Color, recolored.Note = Color{25, 113, 194}, "why"
			out, err := Annotate(data, "", []Edit{{After: &fresh}, {&marks[1], &recolored}})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(out, data) {
				t.Error("the original bytes changed")
			}
			got := readMarks(t, out, "", 3)
			if got[0].Color != marks[0].Color || got[0].Note != "first" || !got[0].Same(marks[0]) {
				t.Errorf("a colleague's mark changed: %+v", got[0])
			}
			if !got[1].equal(recolored) || !got[2].equal(fresh) {
				t.Errorf("read back %+v", got)
			}
			if !strings.Contains(got[2].Text, "Alpha") || !strings.Contains(got[2].Text, "Bravo") {
				t.Errorf("text %q", got[2].Text)
			}
		})
	}
}

func TestAnnotateDelete(t *testing.T) {
	data := reviewed(0)
	marks := readMarks(t, data, "", 2)
	note := marks[0]
	note.Note = "a < b"
	out, err := Annotate(data, "", []Edit{{&marks[0], &note}})
	if err != nil {
		t.Fatal(err)
	}
	if tail := string(out[len(data):]); !strings.Contains(tail, "a &lt; b") || !strings.Contains(tail, "keepme") || !strings.Contains(tail, "foreign-1") {
		t.Errorf("rich note or foreign keys lost: %q", tail)
	}
	out, err = Annotate(data, "", []Edit{{Before: &marks[0]}})
	if err != nil {
		t.Fatal(err)
	}
	if left := readMarks(t, out, "", 1); left[0].Kind != Underline {
		t.Fatal(left)
	}
	// The last page dictionary keeps only the hidden mark and the underline.
	tail := string(out[len(data):])
	at := strings.Index(tail, "/Annots")
	if at < 0 || strings.Count(tail[at:at+strings.IndexByte(tail[at:], ']')], " R") != 2 {
		t.Fatalf("orphaned replies: %q", tail)
	}
}

func TestAnnotateRefuses(t *testing.T) {
	data := reviewed(0)
	marks := readMarks(t, data, "", 2)
	moved := marks[0]
	moved.Quads = []Quad{Box{.5, .5, .1, .1}.Quad()}
	hidden := marks[0]
	hidden.Ref = 2
	beyond := marks[0]
	beyond.Page = 7
	for _, e := range []Edit{{Before: &moved}, {Before: &hidden}, {&marks[0], &moved}, {After: &beyond}, {}} {
		if out, err := Annotate(data, "", []Edit{e}); err == nil || out != nil {
			t.Errorf("accepted %+v", e)
		}
	}
	if _, err := Annotate([]byte("plain"), "", nil); !errors.Is(err, ErrInvalid) {
		t.Error(err)
	}
}

func TestConceal(t *testing.T) {
	d := openBytes(t, reviewed(0), "")
	marks, err := d.Marks(0)
	if err != nil {
		t.Fatal(err)
	}
	green := func() bool {
		raw, err := d.Render(0, 400)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		r, _, _, _ := img.At(145, 106).RGBA()
		return r < 0xe000
	}
	if !green() {
		t.Fatal("missing highlight")
	}
	if err := d.Conceal(marks[0], true); err != nil || green() {
		t.Fatal("still drawn", err)
	}
	if err := d.Conceal(marks[0], false); err != nil || !green() {
		t.Fatal("not restored", err)
	}
}

func TestSigned(t *testing.T) {
	if Signed(reviewed(0)) || !Signed([]byte("<< /Type /Sig /ByteRange [0 1 2 3] >>")) {
		t.Fatal("signature detection")
	}
}

func TestAnnotateReaders(t *testing.T) {
	// Four open documents must not keep a fifth from being saved.
	data := reviewed(0)
	for range 4 {
		openBytes(t, data, "")
	}
	m := Mark{Color: Color{1, 2, 3}, Quads: []Quad{Box{.1, .1, .2, .1}.Quad()}}
	if _, err := Annotate(data, "", []Edit{{After: &m}}); err != nil {
		t.Fatal(err)
	}
}
