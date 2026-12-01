// Package datamatrix can create Datamatrix barcodes
package datamatrix

import (
	"errors"
	"fmt"

	"github.com/boombuler/barcode"
)

// FNC1 is the codeword for the Function 1 Symbol Character to
// differentiate a GS1 DataMatrix from other Data Matrix symbols.
//
// It is used as both a start character and a separator of GS1 element
// strings.
const FNC1 byte = 232

// Encoding selects how the content is turned into data codewords.
type Encoding byte

const (
	// ASCII encodes the content character by character and combines pairs of
	// digits into a single codeword. It is the default of Encode and
	// EncodeWithColor.
	ASCII Encoding = iota
	// C40 packs characters of the C40 character sets into groups of three
	// values and stores each group in two codewords, as defined by the
	// ECC 200 encodation of ISO/IEC 16022.
	C40
)

// Codewords used by the C40 encodation.
const (
	latchC40   byte = 230
	unlatchC40 byte = 254
)

// EncodeWithColorAndEncoding returns a Datamatrix barcode for the given
// content, encodation and color scheme.
func EncodeWithColorAndEncoding(content string, enc Encoding, color barcode.ColorScheme) (barcode.Barcode, error) {
	data, size, err := encodeWithSize(content, enc)
	if err != nil {
		return nil, err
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

// EncodeWithEncoding returns a Datamatrix barcode for the given content using
// the given encodation and the default color scheme.
func EncodeWithEncoding(content string, enc Encoding) (barcode.Barcode, error) {
	return EncodeWithColorAndEncoding(content, enc, barcode.ColorScheme16)
}

// EncodeWithColor returns a Datamatrix barcode for the given content and color
// scheme.
//
// ASCII encodation is used unless a different encodation is given as last
// argument.
func EncodeWithColor(content string, color barcode.ColorScheme, enc ...Encoding) (barcode.Barcode, error) {
	e, err := encodation(enc)
	if err != nil {
		return nil, err
	}
	return EncodeWithColorAndEncoding(content, e, color)
}

// Encode returns a Datamatrix barcode for the given content.
//
// ASCII encodation is used unless a different encodation is given as last
// argument.
func Encode(content string, enc ...Encoding) (barcode.Barcode, error) {
	e, err := encodation(enc)
	if err != nil {
		return nil, err
	}
	return EncodeWithColorAndEncoding(content, e, barcode.ColorScheme16)
}

func encodation(enc []Encoding) (Encoding, error) {
	switch len(enc) {
	case 0:
		return ASCII, nil
	case 1:
		if enc[0] != ASCII && enc[0] != C40 {
			return ASCII, fmt.Errorf("unknown encoding %d", enc[0])
		}
		return enc[0], nil
	}
	return ASCII, fmt.Errorf("at most one encoding can be given, got %d", len(enc))
}

func encodeWithSize(content string, enc Encoding) ([]byte, *dmCodeSize, error) {
	switch enc {
	case ASCII:
		data := encodeText(content)
		size := smallestSize(len(data))
		return data, size, sizeError(size)
	case C40:
		encoded, err := encodeC40(content)
		if err != nil {
			return nil, nil, err
		}
		// The unlatch may be omitted when the C40 segment ends exactly at the
		// data capacity of the symbol, because no padding follows. Otherwise a
		// decoder would read the padding codewords as C40 values.
		withoutUnlatch := encoded.codewords(false)
		if size := smallestSize(len(withoutUnlatch)); size != nil && len(withoutUnlatch) == size.DataCodewords() {
			return withoutUnlatch, size, nil
		}
		withUnlatch := encoded.codewords(true)
		size := smallestSize(len(withUnlatch))
		return withUnlatch, size, sizeError(size)
	}
	return nil, nil, fmt.Errorf("unknown encoding %d", enc)
}

func smallestSize(dataCodewords int) *dmCodeSize {
	for _, s := range codeSizes {
		if s.DataCodewords() >= dataCodewords {
			return s
		}
	}
	return nil
}

func sizeError(size *dmCodeSize) error {
	if size == nil {
		return errors.New("too much data to encode")
	}
	return nil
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

// c40Encoding holds the codewords of a C40 segment together with the option to
// omit the unlatch codeword.
type c40Encoding struct {
	prefix    []byte
	triplets  []byte
	suffix    byte
	hasSuffix bool
}

// hasSegment reports whether any C40 triplet is written.
func (e *c40Encoding) hasSegment() bool {
	return len(e.triplets) > 0
}

// codewords returns the complete codeword stream, with the unlatch included
// when there is a C40 segment and unlatch is set.
func (e *c40Encoding) codewords(unlatch bool) []byte {
	result := make([]byte, 0, len(e.prefix)+len(e.triplets)+2)
	result = append(result, e.prefix...)
	result = append(result, e.triplets...)
	if unlatch && e.hasSegment() {
		result = append(result, unlatchC40)
	}
	if e.hasSuffix {
		result = append(result, e.suffix)
	}
	return result
}

// encodeC40 encodes content using the ECC 200 C40 encodation.
//
// Every character contributes one or two C40 values, and every group of three
// values is stored in two codewords. Characters outside the C40 character sets
// (bytes above 127 other than FNC1) cannot be represented and are rejected
// instead of producing a symbol that decoders would read as other characters.
//
// A leading FNC1 is kept in ASCII encodation so that decoders still recognise
// a GS1 DataMatrix, and a single trailing value is moved to ASCII encodation as
// required by ISO/IEC 16022:2006, section 5.2.5. The unlatch codeword is
// included unless the caller knows that the segment ends at the data capacity,
// in which case no padding follows and a decoder returns from C40 on its own.
func encodeC40(content string) (*c40Encoding, error) {
	input := []byte(content)
	result := &c40Encoding{}

	start := 0
	if len(input) > 0 && input[0] == FNC1 {
		result.prefix = append(result.prefix, FNC1)
		start = 1
	}

	values := make([]byte, 0, 2*(len(input)-start))
	counts := make([]int, 0, len(input)-start)
	for i := start; i < len(input); i++ {
		n := len(values)
		var ok bool
		values, ok = appendC40Values(values, input[i])
		if !ok {
			return nil, fmt.Errorf("character %q (0x%02x) cannot be encoded in C40", input[i], input[i])
		}
		counts = append(counts, len(values)-n)
	}

	// When a single value would be left over, the character providing it is
	// encoded in ASCII after the C40 segment instead.
	if len(values)%3 == 1 && len(counts) > 0 {
		last := counts[len(counts)-1]
		values = values[:len(values)-last]
		counts = counts[:len(counts)-1]
		result.suffix = input[start+len(counts)]
		if result.suffix != FNC1 {
			result.suffix++
		}
		result.hasSuffix = true
	}

	if len(values) > 0 {
		result.prefix = append(result.prefix, latchC40)
		// A remainder of two values is completed with a Shift 1 value.
		if len(values)%3 == 2 {
			values = append(values, 0)
		}
		for i := 0; i < len(values); i += 3 {
			v := 1600*int(values[i]) + 40*int(values[i+1]) + int(values[i+2]) + 1
			result.triplets = append(result.triplets, byte(v/256), byte(v%256))
		}
	}

	return result, nil
}

// encodeTextC40 returns the C40 codewords including the unlatch.
func encodeTextC40(content string) ([]byte, error) {
	encoded, err := encodeC40(content)
	if err != nil {
		return nil, err
	}
	return encoded.codewords(true), nil
}

// appendC40Values appends the one or two C40 values of c to values. It reports
// whether c belongs to a C40 character set.
func appendC40Values(values []byte, c byte) ([]byte, bool) {
	switch {
	case c == ' ':
		return append(values, 3), true
	case c >= '0' && c <= '9':
		return append(values, c-'0'+4), true
	case c >= 'A' && c <= 'Z':
		return append(values, c-'A'+14), true
	case c < ' ':
		// Shift 1: control characters.
		return append(values, 0, c), true
	case c <= '/':
		// Shift 2: ! " # $ % & ' ( ) * + , - . /
		return append(values, 1, c-33), true
	case c <= '@':
		// Shift 2: : ; < = > ? @
		return append(values, 1, c-58+15), true
	case c <= '_':
		// Shift 2: [ \ ] ^ _
		return append(values, 1, c-91+22), true
	case c <= 127:
		// Shift 3: ` to DEL, including lower case letters.
		return append(values, 2, c-96), true
	case c == FNC1:
		// Shift 2: FNC1.
		return append(values, 1, 27), true
	}
	return values, false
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
