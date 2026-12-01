package datamatrix

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/internal/imagetest"
)

func TestImage(t *testing.T) {
	imagetest.Run(t, imagetest.Encoder{
		Encode: func() (barcode.Barcode, error) {
			return Encode("1234567890")
		},
		EncodeWithColor: func(s barcode.ColorScheme) (barcode.Barcode, error) {
			return EncodeWithColor("1234567890", s)
		},
	})
}

// TestC40Codewords checks the first C40 triplet of "ABCDEF": each upper case
// letter is a single C40 value, and three values are stored in two codewords.
func TestC40Codewords(t *testing.T) {
	got, err := encodeTextC40("ABCDEF")
	if err != nil {
		t.Fatal(err)
	}
	// Latch to C40, then 1600*14+40*15+16+1 = 23017 = 89*256+233,
	// then 1600*17+40*18+19+1 = 27940 = 109*256+36, then unlatch.
	if first := got[:3]; !bytes.Equal(first, []byte{230, 89, 233}) {
		t.Errorf("first C40 triplet of ABC: got %v, want [230 89 233]", first)
	}
	want := []byte{230, 89, 233, 109, 36, 254}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// TestC40GroupEndings checks the two ways a C40 segment can end.
func TestC40GroupEndings(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []byte
	}{
		// 4 values: the last character is moved to ASCII after the unlatch.
		{"ABCD", []byte{230, 89, 233, 254, 'D' + 1}},
		// 2 values: completed with a Shift 1 value, 1600*14+40*15+0+1 = 23001.
		{"AB", []byte{230, 89, 217, 254}},
		// 1 value: no C40 segment at all.
		{"A", []byte{'A' + 1}},
	} {
		got, err := encodeTextC40(tc.text)
		if err != nil {
			t.Errorf("encode %q: %v", tc.text, err)
			continue
		}
		if !bytes.Equal(got, tc.want) {
			t.Errorf("encode %q: got %v, want %v", tc.text, got, tc.want)
		}
	}
}

var c40BasicChars = []byte("*** 0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ")
var c40Shift2Chars = []byte("!\"#$%&'()*+,-./:;<=>?@[\\]^_")

// decodeC40 decodes the codeword stream produced by encodeTextC40. It follows
// the C40 segment decoder of ISO/IEC 16022 so that the encoder is checked
// against the specification rather than against itself.
func decodeC40(data []byte) (string, error) {
	var out []byte
	appendUpperShift := func(upperShift *bool, ch byte, add byte) {
		if *upperShift {
			out = append(out, ch+128)
			*upperShift = false
		} else {
			out = append(out, ch+add)
		}
	}
	for i := 0; i < len(data); {
		cw := data[i]
		i++
		switch {
		case cw == 129: // Pad
			return string(out), nil
		case cw <= 128: // ASCII value + 1
			out = append(out, cw-1)
		case cw <= 229: // Two digits
			v := cw - 130
			out = append(out, '0'+v/10, '0'+v%10)
		case cw == latchC40:
			shift := 0
			upperShift := false
			for i < len(data) {
				if data[i] == unlatchC40 {
					i++
					break
				}
				if i+1 >= len(data) {
					// Only the C40 triplet without its unlatch ends here; the
					// decoder returns because the last value completes the
					// segment at the data capacity of the symbol.
					break
				}
				v := int(data[i])*256 + int(data[i+1])
				i += 2
				v--
				cValues := [3]int{v / 1600, v / 40 % 40, v % 40}
				for _, c := range cValues {
					switch shift {
					case 0:
						switch {
						case c < 3:
							shift = c + 1
						case c < len(c40BasicChars):
							appendUpperShift(&upperShift, c40BasicChars[c], 0)
						default:
							return "", fmt.Errorf("invalid C40 value %d", c)
						}
					case 1:
						if upperShift {
							out = append(out, byte(c+128))
							upperShift = false
						} else {
							out = append(out, byte(c))
						}
						shift = 0
					case 2:
						switch {
						case c < len(c40Shift2Chars):
							appendUpperShift(&upperShift, c40Shift2Chars[c], 0)
						case c == 27: // FNC1
							out = append(out, FNC1)
						case c == 30:
							upperShift = true
						default:
							return "", fmt.Errorf("invalid C40 shift 2 value %d", c)
						}
						shift = 0
					case 3:
						if upperShift {
							out = append(out, byte(c+224))
							upperShift = false
						} else {
							out = append(out, byte(c+96))
						}
						shift = 0
					}
				}
			}
		case cw == FNC1:
			out = append(out, FNC1)
		default:
			return "", fmt.Errorf("unexpected codeword %d", cw)
		}
	}
	return string(out), nil
}

func TestC40RoundTrip(t *testing.T) {
	inputs := []string{
		"",
		"A",
		"AB",
		"ABC",
		"ABCDEF",
		"INDUSTRIAL-42",
		"LOT 2026/06/01",
		"SN:ABC1234567890",
		"ABCDEF GHIJKL",
		"abcxyz",
		"`~!@#$%^&*()_+-={}[]|\\:;\"'<>,.?/",
		"\x00\x01\x02\x1f",
		"\xe8",       // FNC1 alone
		"\xe8ABC123", // GS1 start character
		"AB\xe8CD",   // FNC1 as a C40 shift 2 value
		"ABC\xe8",    // trailing FNC1
		"AB\xe8",     // two values left after moving FNC1 to ASCII
		"ABC\xe8DEF", // odd length with FNC1
		"A!",         // two values left after moving the last character to ASCII
		"AB!",        // single value, moved to ASCII
		"ABCD!",      // five values, remaining two completed with Shift 1
		"1234567890123",
		"ABC DEF GHI JKL",
	}
	for _, in := range inputs {
		enc, err := encodeTextC40(in)
		if err != nil {
			t.Errorf("encode %q: %v", in, err)
			continue
		}
		got, err := decodeC40(enc)
		if err != nil {
			t.Errorf("decode %q (%v): %v", in, enc, err)
			continue
		}
		if got != in {
			t.Errorf("round trip %q: got %q from %v", in, got, enc)
		}
	}
}

func TestC40UnsupportedCharacter(t *testing.T) {
	for _, in := range []string{"café", "ümlaut", "AB\xffCD", "中文"} {
		if _, err := encodeTextC40(in); err == nil {
			t.Errorf("encoding %q: got nil error, want unsupported character error", in)
		}
	}
}

func TestC40TooMuchData(t *testing.T) {
	content := bytes.Repeat([]byte("A"), 3000)
	_, err := EncodeWithEncoding(string(content), C40)
	if err == nil {
		t.Fatal("got nil error for content exceeding the largest symbol")
	}
}

func TestEncodingDefaults(t *testing.T) {
	content := "ABCDEF123456"

	ascii, err := Encode(content)
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := EncodeWithEncoding(content, ASCII)
	if err != nil {
		t.Fatal(err)
	}
	if !sameMatrix(ascii.(*datamatrixCode), explicit.(*datamatrixCode)) {
		t.Error("Encode and EncodeWithEncoding(ASCII) differ")
	}

	c40, err := EncodeWithEncoding(content, C40)
	if err != nil {
		t.Fatal(err)
	}
	if sameMatrix(ascii.(*datamatrixCode), c40.(*datamatrixCode)) {
		t.Error("C40 encoding produced the same symbol as ASCII")
	}
	if c40.Content() != content {
		t.Errorf("got content %q, want %q", c40.Content(), content)
	}
}

func TestUnknownEncoding(t *testing.T) {
	bad := Encoding(42)
	if _, err := EncodeWithEncoding("ABC", bad); err == nil {
		t.Error("got nil error for an unknown encoding")
	}
	if _, err := Encode("ABC", bad); err == nil {
		t.Error("got nil error for an unknown encoding")
	}
	if _, err := EncodeWithColor("ABC", barcode.ColorScheme16, bad); err == nil {
		t.Error("got nil error for an unknown encoding")
	}
	if _, err := Encode("ABC", C40, ASCII); err == nil {
		t.Error("got nil error for two encodings")
	}
}

// TestEncodingVariadic checks that the optional encodation argument of Encode
// selects C40 while the default stays ASCII.
func TestEncodingVariadic(t *testing.T) {
	content := "ABCDEF123456"

	def, err := Encode(content)
	if err != nil {
		t.Fatal(err)
	}
	ascii, err := Encode(content, ASCII)
	if err != nil {
		t.Fatal(err)
	}
	if !sameMatrix(def.(*datamatrixCode), ascii.(*datamatrixCode)) {
		t.Error("Encode(content) and Encode(content, ASCII) differ")
	}

	c40, err := Encode(content, C40)
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := EncodeWithColor(content, barcode.ColorScheme16, C40)
	if err != nil {
		t.Fatal(err)
	}
	if !sameMatrix(c40.(*datamatrixCode), explicit.(*datamatrixCode)) {
		t.Error("Encode(content, C40) and EncodeWithColor(content, scheme, C40) differ")
	}
	if sameMatrix(def.(*datamatrixCode), c40.(*datamatrixCode)) {
		t.Error("C40 encoding produced the same symbol as the default ASCII encoding")
	}
}

// TestC40Capacity checks that the symbol size is chosen from the codewords that
// are actually written, including the latch and reversing the omission of the
// unlatch when the segment does not fill the symbol.
func TestC40Capacity(t *testing.T) {
	for _, tc := range []struct {
		content string
		rows    int
		cols    int
	}{
		// Five codewords without the unlatch exactly fill a 12x12 symbol.
		{"ABCDEF", 12, 12},
		// Eight codewords without the unlatch exactly fill a 14x14 symbol.
		{"ABCDEFGHIJ", 14, 14},
		// Seven codewords plus the unlatch fill a 14x14 symbol.
		{"ABCDEFGHI", 14, 14},
		// The unlatch is needed here because padding follows, and the symbol
		// stays at 12x12.
		{"ABCDE", 12, 12},
	} {
		data, size, err := encodeWithSize(tc.content, C40)
		if err != nil {
			t.Errorf("%q: %v", tc.content, err)
			continue
		}
		if size == nil {
			t.Errorf("%q: no symbol size", tc.content)
			continue
		}
		if got := len(addPadding(data, size.DataCodewords())); got != size.DataCodewords() {
			t.Errorf("%q: %d codewords do not fit in %d data codewords", tc.content, got, size.DataCodewords())
		}
		if size.Rows != tc.rows || size.Columns != tc.cols {
			t.Errorf("%q: got %dx%d, want %dx%d", tc.content, size.Rows, size.Columns, tc.rows, tc.cols)
		}
		got, err := decodeC40(data)
		if err != nil {
			t.Errorf("%q: %v", tc.content, err)
			continue
		}
		if got != tc.content {
			t.Errorf("%q decoded as %q from %v without padding", tc.content, got, data)
		}
	}
}

// TestC40OmittedUnlatch checks that the unlatch is omitted exactly when the
// C40 segment ends at the data capacity and the content still decodes.
func TestC40OmittedUnlatch(t *testing.T) {
	for _, tc := range []struct {
		content string
		want    []byte
	}{
		{"ABCDEF", []byte{230, 89, 233, 109, 36}},
		{"AB", []byte{230, 89, 217}},
		{"ABCDEFGHIJ", []byte{230, 89, 233, 109, 36, 128, 95, 'J' + 1}},
	} {
		data, size, err := encodeWithSize(tc.content, C40)
		if err != nil {
			t.Errorf("%q: %v", tc.content, err)
			continue
		}
		if !bytes.Equal(data, tc.want) {
			t.Errorf("%q: got %v, want %v", tc.content, data, tc.want)
		}
		if size == nil || len(data) != size.DataCodewords() {
			t.Errorf("%q: got %d codewords for %v, want exactly the data capacity", tc.content, len(data), size)
		}
	}
}

func sameMatrix(a, b *datamatrixCode) bool {
	if a.Rows != b.Rows || a.Columns != b.Columns {
		return false
	}
	for x := 0; x < a.Columns; x++ {
		for y := 0; y < a.Rows; y++ {
			if a.get(x, y) != b.get(x, y) {
				return false
			}
		}
	}
	return true
}
