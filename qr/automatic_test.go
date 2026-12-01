package qr

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func Test_AutomaticEncoding(t *testing.T) {
	tests := map[string]encodeFn{
		"0123456789":      Numeric.getEncoder(),
		"ALPHA NUMERIC":   AlphaNumeric.getEncoder(),
		"unicode encoing": Unicode.getEncoder(),
		// Exceeds the capacity of version 40 even with optimal mixed mode
		// segmentation.
		"very long unicode encoding" + strings.Repeat("a", 3000): nil,
	}

	for str, enc := range tests {
		testValue, _, _ := Auto.getEncoder()(str, M)
		if enc != nil {
			correctValue, _, _ := enc(str, M)
			if testValue == nil || !bytes.Equal(correctValue.GetBytes(), testValue.GetBytes()) {
				t.Errorf("wrong encoding used for '%s'", str)
			}
		} else {
			if testValue != nil {
				t.Errorf("wrong encoding used for '%s'", str)
			}

		}
	}
}

func Test_AutomaticMixedModeVersion(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		ecl        ErrorCorrectionLevel
		wantDim    int // expected symbol width in modules ((version-1)*4+21)
		wantBigger Encoding
	}{
		{
			name:       "digits around single lowercase",
			content:    strings.Repeat("1234567890", 2) + "x" + strings.Repeat("1234567890", 2),
			ecl:        M,
			wantDim:    25, // version 2; pure byte mode needs version 3
			wantBigger: Unicode,
		},
		{
			name:       "long numeric sandwich",
			content:    strings.Repeat("0", 300) + "z" + strings.Repeat("1", 300),
			ecl:        L,
			wantDim:    57, // version 10; pure byte mode needs version 17
			wantBigger: Unicode,
		},
		{
			name:    "numeric v9 boundary",
			content: strings.Repeat("7", 456) + "q",
			ecl:     L,
			wantDim: 53, // version 9
		},
		{
			name:    "numeric v10 boundary",
			content: strings.Repeat("7", 547) + "q",
			ecl:     L,
			wantDim: 57, // version 10 (wider character count fields)
		},
		{
			name:    "alphanumeric v26 boundary",
			content: strings.Repeat("Z", 924) + "q" + strings.Repeat("Z", 924),
			ecl:     L,
			wantDim: 121, // version 26
		},
		{
			name:    "alphanumeric v27 boundary",
			content: strings.Repeat("Z", 992) + "q" + strings.Repeat("Z", 993),
			ecl:     L,
			wantDim: 125, // version 27 (wider character count fields)
		},
	}

	for _, tst := range tests {
		code, err := Encode(tst.content, tst.ecl, Auto)
		if err != nil {
			t.Errorf("%s: auto encoding failed: %v", tst.name, err)
			continue
		}
		if dim := code.Bounds().Dx(); dim != tst.wantDim {
			t.Errorf("%s: expected symbol width %d, got %d", tst.name, tst.wantDim, dim)
		}
		if tst.wantBigger != 0 {
			other, err := Encode(tst.content, tst.ecl, tst.wantBigger)
			if err != nil {
				t.Errorf("%s: %s encoding failed: %v", tst.name, tst.wantBigger, err)
				continue
			}
			if other.Bounds().Dx() <= code.Bounds().Dx() {
				t.Errorf("%s: auto mode should produce a smaller symbol than %s", tst.name, tst.wantBigger)
			}
		}
	}
}

func Test_AutomaticMixedModeContent(t *testing.T) {
	// The bit stream of a mixed mode symbol must decode back to the original
	// content. Decode the segments by hand to make sure mode switches, counts
	// and payloads line up.
	content := strings.Repeat("9", 50) + "aB" + strings.Repeat("8", 41) + "CD EF" + strings.Repeat("7", 60)
	bits, vi, err := encodeAuto(content, M)
	if err != nil {
		t.Fatalf("auto encoding failed: %v", err)
	}

	pos := 0
	read := func(n int) int {
		val := 0
		for i := 0; i < n; i++ {
			val <<= 1
			if bits.GetBit(pos) {
				val |= 1
			}
			pos++
		}
		return val
	}

	var decoded strings.Builder
	for {
		if vi.totalDataBytes()*8-pos < 4 {
			break // truncated terminator
		}
		mode := read(4)
		if mode == 0 { // terminator
			break
		}
		switch encodingMode(mode) {
		case numericMode:
			count := read(int(vi.charCountBits(numericMode)))
			for count > 0 {
				var n, width int
				switch {
				case count >= 3:
					n, width = 3, 10
				case count == 2:
					n, width = 2, 7
				default:
					n, width = 1, 4
				}
				val := read(width)
				s := strconv.Itoa(val)
				for len(s) < n {
					s = "0" + s
				}
				decoded.WriteString(s)
				count -= n
			}
		case alphaNumericMode:
			count := read(int(vi.charCountBits(alphaNumericMode)))
			for count > 0 {
				if count >= 2 {
					val := read(11)
					decoded.WriteByte(charSet[val/45])
					decoded.WriteByte(charSet[val%45])
					count -= 2
				} else {
					decoded.WriteByte(charSet[read(6)])
					count--
				}
			}
		case byteMode:
			count := read(int(vi.charCountBits(byteMode)))
			for i := 0; i < count; i++ {
				decoded.WriteByte(byte(read(8)))
			}
		default:
			t.Fatalf("unexpected mode %d", mode)
		}
	}

	if decoded.String() != content {
		t.Errorf("decoded content does not match:\n want %q\n got  %q", content, decoded.String())
	}
}
