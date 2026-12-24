package pages

import (
	"bytes"
	"errors"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Ask PDFKit to encrypt a fresh document. Resolve its constant pointers from the framework instead of guessing the strings behind the option keys.
func restrictedSample(t *testing.T) []byte {
	d := openSample(t)
	defer pool()()
	lib, err := purego.Dlopen("/System/Library/Frameworks/PDFKit.framework/PDFKit", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(lib)
	var lookup func(uintptr, string) *objc.ID
	purego.RegisterLibFunc(&lookup, purego.RTLD_DEFAULT, "dlsym")
	options := class("NSMutableDictionary").Send(sel("dictionary"))
	set := func(key string, value objc.ID) {
		p := lookup(lib, key)
		if p == nil || *p == 0 {
			t.Fatalf("missing PDFKit option %s", key)
		}
		options.Send(sel("setObject:forKey:"), value, *p)
	}
	set("PDFDocumentOwnerPasswordOption", class("NSString").Send(sel("stringWithUTF8String:"), "sample-owner"))
	set("PDFDocumentUserPasswordOption", class("NSString").Send(sel("stringWithUTF8String:"), "sample-user"))
	set("PDFDocumentAccessPermissionsOption", class("NSNumber").Send(sel("numberWithUnsignedInteger:"), uintptr(1)))
	data := objc.ID(d.pdf.(pdfDocument)).Send(sel("dataRepresentationWithOptions:"), options)
	size := int(data.Send(sel("length")))
	if size == 0 {
		t.Fatal("empty encrypted fixture")
	}
	return bytes.Clone(unsafe.Slice(objc.Send[*byte](data, sel("bytes")), size))
}

func TestLockedAndRestricted(t *testing.T) {
	data := restrictedSample(t)
	for _, password := range []string{"", "wrong"} {
		if d, err := Open(data, password); !errors.Is(err, ErrLocked) || d != nil {
			t.Fatalf("locked: %v, %v", d, err)
		}
	}
	d, err := Open(data, "sample-user")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if d.CanCopy() {
		t.Fatal("restricted document allowed copy")
	}
	if _, err := d.Render(0, 240); err != nil {
		t.Fatal(err)
	}
	if s, err := d.Text(0); !errors.Is(err, ErrCopyDenied) || s != "" {
		t.Fatalf("text=%q err=%v", s, err)
	}
	if s, err := d.Select(0, 0, 0, 1, 1); !errors.Is(err, ErrCopyDenied) || s != "" {
		t.Fatalf("selection=%q err=%v", s, err)
	}
}

func TestAnnotateEncrypted(t *testing.T) {
	data := restrictedSample(t)
	d := openBytes(t, data, "sample-user")
	if d.CanMark() {
		t.Fatal("restricted document allowed annotations")
	}
	m := Mark{Color: Color{255, 227, 92}, Note: "secret note", Quads: []Quad{Box{.1, .2, .3, .1}.Quad()}}
	out, err := Annotate(data, "sample-owner", []Edit{{After: &m}})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("secret note")) {
		t.Fatal("note stored in the clear")
	}
	if _, err := Open(out, ""); !errors.Is(err, ErrLocked) {
		t.Fatal("lost the password", err)
	}
	if again := openBytes(t, out, "sample-user"); again.CanCopy() || again.Count() != 5 {
		t.Fatal("changed permissions or pages")
	}
}
