//go:build ios

package pages

// Writable is false because iOS cannot run the PDFium writer at a usable speed.
const Writable = false

func Prepare() {}

func Annotate([]byte, string, []Edit) ([]byte, error) { return nil, ErrUnsupported }
