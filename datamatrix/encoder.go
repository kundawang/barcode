// Package datamatrix can create Datamatrix barcodes
package datamatrix

import (
	"errors"

	"github.com/boombuler/barcode"
)

// FNC1 is the codeword for the Function 1 Symbol Character to
// differentiate a GS1 DataMatrix from other Data Matrix symbols.
//
// It is used as both a start character and a separator of GS1 element
// strings.
const FNC1 byte = 232

// Encode returns a Datamatrix barcode for the given content and color scheme
func EncodeWithColor(content string, color barcode.ColorScheme) (barcode.Barcode, error) {
	return encodeCodewords(encodeText(content), content, color)
}

// Encode returns a Datamatrix barcode for the given content
func Encode(content string) (barcode.Barcode, error) {
	return EncodeWithColor(content, barcode.ColorScheme16)
}

// EncodeBinaryWithColor returns a Datamatrix barcode for the given bytes and
// color scheme.
//
// The bytes are encoded as a single Base 256 segment, so every byte is stored
// unchanged instead of going through the ASCII encodation of Encode, which
// doubles the size of bytes above 127. This makes the barcode suitable for
// binary payloads such as sensor readings.
//
// The content of the returned barcode is string(data), so it round-trips to
// the given bytes.
//
// It returns an error if data is empty or too long for the largest symbol.
func EncodeBinaryWithColor(data []byte, color barcode.ColorScheme) (barcode.Barcode, error) {
	codewords, err := encodeBase256(data)
	if err != nil {
		return nil, err
	}
	return encodeCodewords(codewords, string(data), color)
}

// EncodeBinary returns a Datamatrix barcode for the given bytes.
//
// It returns an error if data is empty or too long for the largest symbol.
func EncodeBinary(data []byte) (barcode.Barcode, error) {
	return EncodeBinaryWithColor(data, barcode.ColorScheme16)
}

// encodeCodewords builds a barcode from already encoded data codewords. The
// codewords are padded to the smallest symbol that holds them, extended with
// error correction codewords and rendered. content is reported by the barcode.
func encodeCodewords(data []byte, content string, color barcode.ColorScheme) (barcode.Barcode, error) {
	var size *dmCodeSize
	for _, s := range codeSizes {
		if s.DataCodewords() >= len(data) {
			size = s
			break
		}
	}
	if size == nil {
		return nil, errors.New("too much data to encode")
	}
	data = addPadding(data, size.DataCodewords())
	data = ec.calcECC(data, size)
	code := render(data, size, color)
	if code != nil {
		code.content = content
		return code, nil
	}
	return nil, errors.New("unable to render barcode")
}

// maxBase256Length is the number of bytes the largest symbol holds in a single
// Base 256 segment: 1558 data codewords less the latch and the two codewords
// of the length field.
const maxBase256Length = 1555

// encodeBase256 encodes data as a single Base 256 segment, starting at the
// beginning of the symbol.
//
// See ISO/IEC 16022:2006 §5.2.9 and Annex B, B.2.
func encodeBase256(data []byte) ([]byte, error) {
	if len(data) == 0 {
		// A zero length field means "to the end of the symbol" and would make
		// the segment indistinguishable from padding, so empty data can not be
		// encoded this way.
		return nil, errors.New("no data to encode")
	}
	if len(data) > maxBase256Length {
		return nil, errors.New("too much data to encode")
	}

	codewords := make([]byte, 0, len(data)+4)
	codewords = append(codewords, 231) // latch to Base 256
	if len(data) <= 249 {
		codewords = append(codewords, byte(len(data)))
	} else {
		codewords = append(codewords, byte(len(data)/250+249), byte(len(data)%250))
	}
	codewords = append(codewords, data...)

	// The length field and the data are randomized by their 1-based position
	// in the symbol. The latch is not randomized.
	for i := 1; i < len(codewords); i++ {
		codewords[i] = randomize255State(codewords[i], i+1)
	}
	return codewords, nil
}

// randomize255State randomizes a Base 256 codeword for its 1-based position
// in the symbol, as ISO/IEC 16022:2006 §5.2.9 defines.
func randomize255State(c byte, codewordPosition int) byte {
	pseudoRandom := ((149 * codewordPosition) % 255) + 1
	tmp := int(c) + pseudoRandom
	if tmp <= 255 {
		return byte(tmp)
	}
	return byte(tmp - 256)
}

func render(data []byte, size *dmCodeSize, color barcode.ColorScheme) *datamatrixCode {
	cl := newCodeLayout(size, color)

	cl.SetValues(data)

	return cl.Merge()
}

func encodeText(content string) []byte {
	var result []byte
	input := []byte(content)

	isGS1 := len(input) > 0 && input[0] == FNC1

	for i := 0; i < len(input); {
		c := input[i]
		i++

		if c >= '0' && c <= '9' && i < len(input) && input[i] >= '0' && input[i] <= '9' {
			// two numbers...
			c2 := input[i]
			i++
			cw := byte(((c-'0')*10 + (c2 - '0')) + 130)
			result = append(result, cw)
		} else if isGS1 && c == FNC1 {
			result = append(result, c)
		} else if c > 127 {
			// not correct... needs to be redone later...
			result = append(result, 235, c-127)
		} else {
			result = append(result, c+1)
		}
	}
	return result
}

func addPadding(data []byte, toCount int) []byte {
	if len(data) < toCount {
		data = append(data, 129)
	}
	for len(data) < toCount {
		R := ((149 * (len(data) + 1)) % 253) + 1
		tmp := 129 + R
		if tmp > 254 {
			tmp = tmp - 254
		}

		data = append(data, byte(tmp))
	}
	return data
}
