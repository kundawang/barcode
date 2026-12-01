package aztec

import (
	"image/color"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/internal/imagetest"
)

// runeGolden holds the fixed 11x11 matrices of the four worked examples in
// ISO/IEC 24778:2008 Figure A.1, as produced by the reference Zint encoder.
// 'X' is a dark module and ' ' a light one. They pin down the value words, the
// check words and the orientation of the fixed bullseye at once.
var runeGolden = []struct {
	value int
	rows  []string
}{
	{0, []string{
		"XXX X X X X",
		"XXXXXXXXXXX",
		" X       X ",
		"XX XXXXX XX",
		" X X   X X ",
		"XX X X X XX",
		" X X   X X ",
		"XX XXXXX XX",
		" X       X ",
		" XXXXXXXXXX",
		"  X X X X  ",
	}},
	{25, []string{
		"XXX XX  X X",
		"XXXXXXXXXXX",
		" X       XX",
		" X XXXXX XX",
		" X X   X X ",
		"XX X X X XX",
		"XX X   X XX",
		"XX XXXXX X ",
		"XX       XX",
		" XXXXXXXXXX",
		"  X  X     ",
	}},
	{125, []string{
		"XXXX X XX X",
		"XXXXXXXXXXX",
		"XX       XX",
		"XX XXXXX XX",
		" X X   X X ",
		" X X X X X ",
		" X X   X XX",
		" X XXXXX XX",
		"XX       X ",
		" XXXXXXXXXX",
		"  XXXX X   ",
	}},
	{255, []string{
		"XX X X X  X",
		"XXXXXXXXXXX",
		" X       XX",
		"XX XXXXX XX",
		"XX X   X XX",
		" X X X X XX",
		" X X   X X ",
		"XX XXXXX XX",
		"XX       X ",
		" XXXXXXXXXX",
		"  XX  XXX  ",
	}},
}

// darkRows renders the modules of code as 'X' and ' ' using the scheme's
// foreground, so schemes with ink and paper swapped still read correctly.
func darkRows(t *testing.T, code barcode.Barcode, scheme barcode.ColorScheme) []string {
	t.Helper()
	b := code.Bounds()
	rows := make([]string, b.Dy())
	for y := range rows {
		var sb strings.Builder
		for x := 0; x < b.Dx(); x++ {
			if colorsEqual(code.At(x, y), scheme.Foreground) {
				sb.WriteByte('X')
			} else {
				sb.WriteByte(' ')
			}
		}
		rows[y] = sb.String()
	}
	return rows
}

func colorsEqual(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

// runeRows renders code as rows of 'X' (dark) and ' ' (light) modules.
func runeRows(t *testing.T, code barcode.Barcode) []string {
	t.Helper()
	b := code.Bounds()
	rows := make([]string, b.Dy())
	for y := range rows {
		var sb strings.Builder
		for x := 0; x < b.Dx(); x++ {
			r, g, bl, _ := code.At(x, y).RGBA()
			if r+g+bl < 0x8000 {
				sb.WriteByte('X')
			} else {
				sb.WriteByte(' ')
			}
		}
		rows[y] = sb.String()
	}
	return rows
}

func runeDiff(got, want []string) string {
	var sb strings.Builder
	for y := range want {
		sb.WriteString(got[y])
		sb.WriteByte('\n')
	}
	return sb.String()
}

func Test_EncodeRuneGolden(t *testing.T) {
	for _, test := range runeGolden {
		code, err := EncodeRune(test.value)
		if err != nil {
			t.Fatalf("EncodeRune(%d): %v", test.value, err)
		}
		if b := code.Bounds(); b.Dx() != RuneSize || b.Dy() != RuneSize {
			t.Errorf("EncodeRune(%d) bounds = %v, want %dx%d", test.value, b, RuneSize, RuneSize)
		}
		got := runeRows(t, code)
		if strings.Join(got, "\n") != strings.Join(test.rows, "\n") {
			t.Errorf("EncodeRune(%d) matrix mismatch:\n%s", test.value, runeDiff(got, test.rows))
		}
	}
}

// Test_EncodeRuneOrientation checks the fixed modules that make a Rune
// readable: the full-width top bar, the left bar, and the central bullseye of
// dark and light rings.
func Test_EncodeRuneOrientation(t *testing.T) {
	code, err := EncodeRune(125)
	if err != nil {
		t.Fatal(err)
	}
	dark := func(x, y int) bool {
		r, g, b, _ := code.At(x, y).RGBA()
		return r+g+b < 0x8000
	}
	// Row 1 is dark across the symbol and column 1 is dark from row 1 to row 9.
	for x := 0; x < RuneSize; x++ {
		if !dark(x, 1) {
			t.Errorf("(x=%d, y=1) is light, want the full dark orientation bar", x)
		}
	}
	for y := 1; y <= 9; y++ {
		if !dark(1, y) {
			t.Errorf("(x=1, y=%d) is light, want the dark orientation bar", y)
		}
	}
	// The bullseye is centred on module (5, 5): a dark core, then a light
	// ring, a dark ring and a light outer ring.
	for radius, want := range []bool{true, false, true, false} {
		for x := 5 - radius; x <= 5+radius; x++ {
			for y := 5 - radius; y <= 5+radius; y++ {
				if x != 5-radius && x != 5+radius && y != 5-radius && y != 5+radius {
					continue
				}
				if got := dark(x, y); got != want {
					t.Errorf("bullseye (%d, %d) at radius %d is dark=%t, want %t", x, y, radius, got, want)
				}
			}
		}
	}
}

func Test_EncodeRuneContentAndMetadata(t *testing.T) {
	for _, value := range []int{0, 125, 255} {
		code, err := EncodeRune(value)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := code.Content(), strconv.Itoa(value); got != want {
			t.Errorf("EncodeRune(%d) content = %q, want %q", value, got, want)
		}
		md := code.Metadata()
		if md.CodeKind != barcode.TypeAztec || md.Dimensions != 2 {
			t.Errorf("EncodeRune(%d) metadata = %+v, want %s / 2 dimensions", value, md, barcode.TypeAztec)
		}
	}
}

func Test_EncodeRuneRange(t *testing.T) {
	for _, value := range []int{-1, -256, 256, 1000} {
		if _, err := EncodeRune(value); err == nil {
			t.Errorf("EncodeRune(%d) = nil error, want an out of range error", value)
		}
	}
	for _, value := range []int{0, 1, 127, 254, 255} {
		if _, err := EncodeRune(value); err != nil {
			t.Errorf("EncodeRune(%d): %v", value, err)
		}
	}
}

// Test_EncodeRuneDeterministic encodes the same values repeatedly and checks
// that both the modules and the reported content are identical every time.
func Test_EncodeRuneDeterministic(t *testing.T) {
	for _, value := range []int{0, 1, 64, 125, 254, 255} {
		first, err := EncodeRune(value)
		if err != nil {
			t.Fatal(err)
		}
		want := runeRows(t, first)
		for i := 0; i < 5; i++ {
			code, err := EncodeRune(value)
			if err != nil {
				t.Fatal(err)
			}
			if got := runeRows(t, code); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("EncodeRune(%d) changed on repeat %d", value, i)
			}
			if code.Content() != first.Content() {
				t.Fatalf("EncodeRune(%d) content changed on repeat %d", value, i)
			}
		}
	}
}

// Test_EncodeRuneUnique checks that every value produces a distinct symbol,
// so a reader can tell the values apart.
func Test_EncodeRuneUnique(t *testing.T) {
	seen := make(map[string]int, 256)
	for value := 0; value <= 255; value++ {
		code, err := EncodeRune(value)
		if err != nil {
			t.Fatalf("EncodeRune(%d): %v", value, err)
		}
		key := strings.Join(runeRows(t, code), "\n")
		if other, ok := seen[key]; ok {
			t.Errorf("EncodeRune(%d) and EncodeRune(%d) produce the same symbol", value, other)
		}
		seen[key] = value
	}
}

// Test_EncodeRuneColors checks that a colour scheme is honoured and that the
// modules themselves do not depend on it. A scheme may put light ink on dark
// paper, so the modules are read through the scheme's foreground.
func Test_EncodeRuneColors(t *testing.T) {
	schemes := []barcode.ColorScheme{
		barcode.ColorScheme1,
		barcode.NewPalettedColorScheme(color.Black, color.White),
		barcode.ColorScheme24,
	}
	plain, err := EncodeRune(125)
	if err != nil {
		t.Fatal(err)
	}
	want := runeRows(t, plain)
	for _, scheme := range schemes {
		code, err := EncodeRuneWithColor(125, scheme)
		if err != nil {
			t.Fatal(err)
		}
		got := darkRows(t, code, scheme)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("EncodeRuneWithColor(125, %#v) changed the modules:\n%s", scheme.Model, runeDiff(got, want))
		}
		if !reflect.DeepEqual(code.ColorModel(), scheme.Model) {
			t.Errorf("ColorModel() = %#v, want %#v", code.ColorModel(), scheme.Model)
		}
		if cs, ok := code.(barcode.BarcodeColor); !ok || !reflect.DeepEqual(cs.ColorScheme(), scheme) {
			t.Errorf("ColorScheme() = %#v, want %#v", code, scheme)
		}
	}
}

// Test_EncodeRuneDoesNotAffectAztec checks that adding Runes leaves the
// ordinary Aztec encoder untouched.
func Test_EncodeRuneDoesNotAffectAztec(t *testing.T) {
	encodeTest(t, "This is an example Aztec symbol for Wikipedia.",
		"X     X X       X     X X     X     X         \n"+
			"X         X     X X     X   X X   X X       X \n"+
			"X X   X X X X X   X X X                 X     \n"+
			"X X                 X X   X       X X X X X X \n"+
			"    X X X   X   X     X X X X         X X     \n"+
			"  X X X   X X X X   X     X   X     X X   X   \n"+
			"        X X X X X     X X X X   X   X     X   \n"+
			"X       X   X X X X X X X X X X X     X   X X \n"+
			"X   X     X X X               X X X X   X X   \n"+
			"X     X X   X X   X X X X X   X X   X   X X X \n"+
			"X   X         X   X       X   X X X X       X \n"+
			"X       X     X   X   X   X   X   X X   X     \n"+
			"      X   X X X   X       X   X     X X X     \n"+
			"    X X X X X X   X X X X X   X X X X X X   X \n"+
			"  X X   X   X X               X X X   X X X X \n"+
			"  X   X       X X X X X X X X X X X X   X X   \n"+
			"  X X   X       X X X   X X X       X X       \n"+
			"  X               X   X X     X     X X X     \n"+
			"  X   X X X   X X   X   X X X X   X   X X X X \n"+
			"    X   X   X X X   X   X   X X X X     X     \n"+
			"        X               X                 X   \n"+
			"        X X     X   X X   X   X   X       X X \n"+
			"  X   X   X X       X   X         X X X     X \n")
}

func Test_EncodeRuneImage(t *testing.T) {
	imagetest.Run(t, imagetest.Encoder{
		Encode: func() (barcode.Barcode, error) {
			return EncodeRune(125)
		},
		EncodeWithColor: func(s barcode.ColorScheme) (barcode.Barcode, error) {
			return EncodeRuneWithColor(125, s)
		},
	})
}
