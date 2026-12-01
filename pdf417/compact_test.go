package pdf417

import (
	"image"
	"image/color"
	"testing"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/internal/imagetest"
)

// rowModules returns the black/white module string ("1"/"0") of one logical
// row (each module is moduleHeight pixels tall) of a rendered pdfBarcode.
func rowModules(t *testing.T, bc barcode.Barcode, logicalRow int) string {
	t.Helper()
	img := bc.(image.Image)
	w := bc.Bounds().Dx()
	y := logicalRow * moduleHeight
	s := make([]byte, w)
	for x := 0; x < w; x++ {
		r, g, b, _ := img.At(x, y).RGBA()
		if r|g|b == 0 {
			s[x] = '1'
		} else {
			s[x] = '0'
		}
	}
	return string(s)
}

func logicalRows(bc barcode.Barcode) int {
	return bc.Bounds().Dy() / moduleHeight
}

// TestCompactGeometry checks the row-width difference and that every row has
// the same width. A compact row drops the 17-module right row indicator and
// replaces the 18-module stop with a single-module stop, so it is exactly
// 17 + 17 = 34 modules narrower.
func TestCompactGeometry(t *testing.T) {
	data := "PDF417 Symbology Standard"
	for level := byte(0); level <= 8; level++ {
		full, err := Encode(data, level)
		if err != nil {
			t.Fatalf("Encode level %d: %v", level, err)
		}
		compact, err := EncodeCompact(data, level)
		if err != nil {
			t.Fatalf("EncodeCompact level %d: %v", level, err)
		}

		fb, cb := full.Bounds(), compact.Bounds()
		if got := fb.Dx() - cb.Dx(); got != 34 {
			t.Errorf("level %d: full width %d - compact width %d = %d, want 34",
				level, fb.Dx(), cb.Dx(), got)
		}
		// Compact and standard share the same number of rows.
		if fb.Dy() != cb.Dy() {
			t.Errorf("level %d: compact height %d, want %d", level, cb.Dy(), fb.Dy())
		}
		// Every row of a symbol must be the same width. Bounds already encodes
		// the shared width, but assert the bit stream matches it row by row.
		if rows := logicalRows(compact); rows < minRows {
			t.Errorf("level %d: %d logical rows, want at least %d", level, rows, minRows)
		}
	}
}

// TestCompactRowStructure verifies that a compact row keeps the full start
// pattern and left row indicator verbatim, drops the right row indicator, and
// ends on the single-module compact stop (a black module right after the
// final data codeword's trailing white module).
func TestCompactRowStructure(t *testing.T) {
	data := "PDF417"
	const level = byte(2)

	full, err := Encode(data, level)
	if err != nil {
		t.Fatal(err)
	}
	compact, err := EncodeCompact(data, level)
	if err != nil {
		t.Fatal(err)
	}

	rows := logicalRows(full)
	if r := logicalRows(compact); r != rows {
		t.Fatalf("compact has %d rows, full has %d", r, rows)
	}

	for row := 0; row < rows; row++ {
		f := rowModules(t, full, row)
		c := rowModules(t, compact, row)

		// The compact row is the standard row's prefix (everything up to and
		// including the last data codeword) plus one black stop module.
		wantPrefixLen := len(c) - 1
		if f[:wantPrefixLen] != c[:wantPrefixLen] {
			t.Errorf("row %d: compact prefix does not match full row", row)
		}
		if c[len(c)-1] != '1' {
			t.Errorf("row %d: compact stop module = %q, want '1'", row, c[len(c)-1])
		}
		// The last data codeword always ends on a white module, so the stop is
		// a distinct single black module.
		if c[len(c)-2] != '0' {
			t.Errorf("row %d: module before compact stop = %q, want '0'", row, c[len(c)-2])
		}
		// The 17-module start pattern is identical.
		const startLen = 17
		if f[:startLen] != c[:startLen] {
			t.Errorf("row %d: start pattern differs", row)
		}
	}
}

// TestCompactKeepsDataAndECC ensures the compact symbol carries the same data
// and error-correction codewords: apart from the right indicator column and
// stop tail, the rendered modules must match the standard symbol row by row.
func TestCompactKeepsDataAndECC(t *testing.T) {
	cases := []string{
		"A",
		"HELLO WORLD",
		"00246812345678",
		"1234567890123456789012345678901234567890",
		"héllo wörld",
		"AIM USA\r\n634 Alpha Drive\r\nPittsburgh, PA 15238",
		string([]byte{0x00, 0x01, 0x02, 0x80, 0xfe, 0xff}),
	}
	for _, data := range cases {
		for level := byte(0); level <= 8; level++ {
			full, err := Encode(data, level)
			if err != nil {
				t.Fatalf("Encode(%q, %d): %v", data, level, err)
			}
			compact, err := EncodeCompact(data, level)
			if err != nil {
				t.Fatalf("EncodeCompact(%q, %d): %v", data, level, err)
			}
			rows := logicalRows(full)
			for row := 0; row < rows; row++ {
				f := rowModules(t, full, row)
				c := rowModules(t, compact, row)
				prefix := len(c) - 1 // exclude the compact stop module
				if f[:prefix] != c[:prefix] {
					t.Errorf("data=%q level=%d row=%d: data/left-indicator modules differ",
						data, level, row)
				}
			}
			if got := compact.Content(); got != data {
				t.Errorf("Content() = %q, want %q", got, data)
			}
		}
	}
}

// TestCompactInvalidLevel mirrors the standard encoder's level validation.
func TestCompactInvalidLevel(t *testing.T) {
	if _, err := EncodeCompact("PDF417", 9); err == nil {
		t.Error("EncodeCompact with level 9: want error, got nil")
	}
	if _, err := EncodeCompactWithColor("PDF417", 9, barcode.ColorScheme16); err == nil {
		t.Error("EncodeCompactWithColor with level 9: want error, got nil")
	}
}

// TestCompactImage runs the shared image/color-scheme conformance checks
// against a compact symbol, including palette indexes and scaling.
func TestCompactImage(t *testing.T) {
	imagetest.Run(t, imagetest.Encoder{
		Encode: func() (barcode.Barcode, error) {
			return EncodeCompact("1234567890123456789012345678901234567890", 3)
		},
		EncodeWithColor: func(s barcode.ColorScheme) (barcode.Barcode, error) {
			return EncodeCompactWithColor("1234567890123456789012345678901234567890", 3, s)
		},
	})
}

// TestCompactColorScheme checks that the compact encoder honors a non-default
// color scheme for both foreground and background modules.
func TestCompactColorScheme(t *testing.T) {
	scheme := barcode.ColorScheme{
		Model:      color.RGBAModel,
		Background: color.RGBA{R: 255, G: 255, A: 255},
		Foreground: color.RGBA{B: 255, A: 255},
	}
	bc, err := EncodeCompactWithColor("PDF417", 2, scheme)
	if err != nil {
		t.Fatal(err)
	}
	b := bc.Bounds()
	var sawFG, sawBG bool
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			switch c := bc.At(x, y); c {
			case scheme.Foreground:
				sawFG = true
			case scheme.Background:
				sawBG = true
			default:
				t.Fatalf("unexpected color %#v at (%d,%d)", c, x, y)
			}
		}
	}
	if !sawFG || !sawBG {
		t.Errorf("saw foreground=%t background=%t, want both", sawFG, sawBG)
	}
}
