package datamatrix

import (
	"bytes"
	"fmt"
	"image"
	"testing"

	"github.com/boombuler/barcode"
)

func repeatByte(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

// unrandomize255State reverses randomize255State, as a decoder does.
func unrandomize255State(c byte, codewordPosition int) byte {
	pseudoRandom := ((149 * codewordPosition) % 255) + 1
	tmp := int(c) - pseudoRandom
	if tmp >= 0 {
		return byte(tmp)
	}
	return byte(tmp + 256)
}

func TestEncodeBase256Codewords(t *testing.T) {
	// The latch comes first and is not randomized. The length field and the
	// data are then randomized by their 1-based codeword position, as
	// ISO/IEC 16022:2006 Annex B.2 defines. These values are reproduced by
	// ZXing's Base256Encoder and libdmtx's EncodeNextChunkBase256.
	tests := []struct {
		name string
		data []byte
		want []byte
	}{
		{
			name: "three",
			data: []byte{0x00, 0x80, 0xFF},
			want: []byte{231, 47, 193, 215, 235},
		},
		{
			name: "ascii",
			data: []byte("hello"),
			want: []byte{231, 49, 41, 188, 88, 238, 135},
		},
		{
			name: "upper",
			data: []byte("HELLO"),
			want: []byte{231, 49, 9, 156, 56, 206, 103},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := encodeBase256(tt.data)
			if err != nil {
				t.Fatalf("encodeBase256: %v", err)
			}
			if !bytes.Equal(got, tt.want) {
				t.Errorf("encodeBase256(% x) = % x, want % x", tt.data, got, tt.want)
			}
		})
	}
}

func TestEncodeBase256LengthField(t *testing.T) {
	// The length field is one codeword up to 249 bytes and two codewords up
	// to 1555 bytes, so 249 is the length boundary a single byte covers.
	tests := []struct {
		name    string
		n       int
		wantLen int // codewords used by the length field
	}{
		{"one", 1, 1},
		{"249", 249, 1},
		{"250", 250, 2},
		{"251", 251, 2},
		{"1555", 1555, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := encodeBase256(repeatByte(0x00, tt.n))
			if err != nil {
				t.Fatalf("encodeBase256(%d bytes): %v", tt.n, err)
			}
			// One latch codeword, the length field and the data.
			if want := 1 + tt.wantLen + tt.n; len(got) != want {
				t.Errorf("got %d codewords, want %d", len(got), want)
			}

			// Decode the length field the way ISO/IEC 16022 Annex B.2 does.
			var count int
			d1 := int(unrandomize255State(got[1], 2))
			if d1 < 250 {
				count = d1
			} else {
				d2 := int(unrandomize255State(got[2], 3))
				count = 250*(d1-249) + d2
			}
			if count != tt.n {
				t.Errorf("decoded length = %d, want %d", count, tt.n)
			}
		})
	}
}

func TestEncodeBase256Errors(t *testing.T) {
	for _, data := range [][]byte{nil, {}} {
		_, err := EncodeBinary(data)
		if err == nil {
			t.Errorf("EncodeBinary(%#v) = nil error, want an error", data)
		} else if err.Error() != "no data to encode" {
			t.Errorf("EncodeBinary(%#v) error = %q, want %q", data, err, "no data to encode")
		}
	}

	// The largest segment is 1555 bytes; one more does not fit in any symbol.
	tooLong := repeatByte(0x00, maxBase256Length+1)
	if _, err := EncodeBinary(tooLong); err == nil {
		t.Errorf("EncodeBinary(%d bytes) = nil error, want an error", len(tooLong))
	} else if err.Error() != "too much data to encode" {
		t.Errorf("EncodeBinary(%d bytes) error = %q, want %q", len(tooLong), err, "too much data to encode")
	}

	// The text path is unchanged and still rejects content over capacity.
	if _, err := Encode(string(repeatByte('A', 4000))); err == nil {
		t.Error("Encode(4000 bytes) = nil error, want too much data to encode")
	}
}

func TestEncodeBinarySize(t *testing.T) {
	// The symbol is the smallest one whose data codewords hold the latch, the
	// length field and the data. The data capacities of the small symbols are
	// 3 (10x10), 5 (12x12), 8 (14x14) and 12 (16x16); the largest symbol holds
	// 1558 data codewords.
	tests := []struct {
		n        int
		wantCols int
		wantRows int
	}{
		{1, 10, 10},      // 3 codewords: exact fit in 10x10
		{2, 12, 12},      // 4 codewords
		{3, 12, 12},      // 5 codewords: exact fit in 12x12
		{4, 14, 14},      // 6 codewords
		{6, 14, 14},      // 8 codewords: exact fit in 14x14
		{7, 16, 16},      // 9 codewords
		{249, 64, 64},    // 251 codewords
		{251, 64, 64},    // 254 codewords
		{1555, 144, 144}, // 1558 codewords: the largest symbol, no padding
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%d", tt.n), func(t *testing.T) {
			code, err := EncodeBinary(repeatByte(0xAA, tt.n))
			if err != nil {
				t.Fatalf("EncodeBinary: %v", err)
			}
			b := code.Bounds()
			if b.Dx() != tt.wantCols || b.Dy() != tt.wantRows {
				t.Errorf("got %dx%d, want %dx%d", b.Dx(), b.Dy(), tt.wantCols, tt.wantRows)
			}
		})
	}
}

func TestEncodeBinaryContent(t *testing.T) {
	data := []byte{0x00, 0x80, 0xFF, 'A', 0x01}
	code, err := EncodeBinary(data)
	if err != nil {
		t.Fatalf("EncodeBinary: %v", err)
	}
	if got := code.Content(); got != string(data) {
		t.Errorf("Content() = %q, want %q", got, string(data))
	}
	if got := code.Metadata().CodeKind; got != barcode.TypeDataMatrix {
		t.Errorf("CodeKind = %q, want %q", got, barcode.TypeDataMatrix)
	}
}

func TestEncodeBinaryWithColor(t *testing.T) {
	data := []byte{0x00, 0x80, 0xFF}

	plain, err := EncodeBinary(data)
	if err != nil {
		t.Fatalf("EncodeBinary: %v", err)
	}
	colored, err := EncodeBinaryWithColor(data, barcode.ColorScheme16)
	if err != nil {
		t.Fatalf("EncodeBinaryWithColor: %v", err)
	}

	// Same modules, same content: the default call only fixes the color
	// scheme.
	if plain.Content() != colored.Content() {
		t.Errorf("content = %q, want %q", colored.Content(), plain.Content())
	}
	b := plain.Bounds()
	if pb := colored.Bounds(); pb != b {
		t.Fatalf("bounds = %v, want %v", pb, b)
	}
	for x := 0; x < b.Dx(); x++ {
		for y := 0; y < b.Dy(); y++ {
			if plain.At(x, y) != colored.At(x, y) {
				t.Fatalf("module (%d, %d) differs: %v vs %v", x, y, plain.At(x, y), colored.At(x, y))
			}
		}
	}
}

// TestEncodeTextUnchanged guards the text and GS1 paths against regressions
// from adding the binary entry point.
func TestEncodeTextUnchanged(t *testing.T) {
	// Text, digits (which pair into codeword 130 and above), a byte above 127
	// (which goes through the upper shift 235) and GS1 FNC1 separators.
	tests := []struct {
		name string
		data string
	}{
		{"ascii", "Hello, world!"},
		{"digits", "0123456789"},
		{"mixed", "AB12cd\x80\xff"},
		{"empty", ""},
		{"gs1", string([]byte{FNC1}) + "0109501101020917"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, err := Encode(tt.data)
			if err != nil {
				t.Fatalf("Encode(%q): %v", tt.data, err)
			}
			if got := code.Content(); got != tt.data {
				t.Errorf("Content() = %q, want %q", got, tt.data)
			}
			// The text path still renders through encodeText: the binary
			// entry point must not have replaced it.
			if got, want := code.Bounds(), datamatrixBounds(encodeText(tt.data)); got != want {
				t.Errorf("bounds = %v, want %v for the text encoding", got, want)
			}
		})
	}
}

// datamatrixBounds returns the bounds of the smallest symbol that holds data.
func datamatrixBounds(data []byte) image.Rectangle {
	for _, s := range codeSizes {
		if s.DataCodewords() >= len(data) {
			return image.Rect(0, 0, s.Columns, s.Rows)
		}
	}
	return image.Rectangle{}
}

// TestEncodeBinaryDiffersFromText shows why EncodeBinary exists: the same
// bytes through the text path need more codewords.
func TestEncodeBinaryDiffersFromText(t *testing.T) {
	// 32 bytes above 127 become two codewords each in the text encoding but
	// one codeword each in Base 256.
	data := repeatByte(0xFF, 32)
	text := encodeText(string(data))
	binary, err := encodeBase256(data)
	if err != nil {
		t.Fatalf("encodeBase256: %v", err)
	}
	if len(binary) >= len(text) {
		t.Errorf("Base 256 used %d codewords, text encoding %d; want Base 256 smaller",
			len(binary), len(text))
	}
	if len(binary) != 1+1+len(data) {
		t.Errorf("Base 256 used %d codewords, want %d", len(binary), 1+1+len(data))
	}
}
