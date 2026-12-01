package aztec

import (
	"fmt"
	"strconv"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/utils"
)

// RuneSize is the width and height in modules of an Aztec Rune, the smallest
// Aztec symbol. A Rune always has this size and carries a single value
// between 0 and 255, so unlike an ordinary Aztec Code it needs no layer
// selection.
const RuneSize = 11

// runeMinValue and runeMaxValue are the inclusive range of values a Rune can
// carry, being the range of a single byte.
const (
	runeMinValue = 0
	runeMaxValue = 255
)

// The message of a Rune is 28 bits: the value as two 4-bit words followed by
// five 4-bit Reed-Solomon check words.
const (
	runeValueWords = 2
	runeCheckWords = 5
	runeWordBits   = 4
	runeMessageLen = (runeValueWords + runeCheckWords) * runeWordBits
)

// runeLayout is the fixed module layout of a Rune, as specified in
// ISO/IEC 24778:2008 Annex A.1. Its bullseye and corner marks are the
// orientation marks of an ordinary Aztec symbol.
//
// A '1' is a dark module, a '0' a light one and a 'D' a message module whose
// position is listed in runeMessagePositions. The layout is stored row by
// row, so the module at column x and row y is runeLayout[y*RuneSize+x].
const runeLayout = "" +
	"11DDDDDDD01" +
	"11111111111" +
	"D100000001D" +
	"D101111101D" +
	"D101000101D" +
	"D101010101D" +
	"D101000101D" +
	"D101111101D" +
	"D100000001D" +
	"01111111111" +
	"00DDDDDDD00"

// runeMessagePositions holds the column and row of each message bit, in the
// bit order the Aztec specification numbers a compact symbol's mode message,
// which a Rune reuses. The positions run clockwise around the symbol, starting
// in the top message row and ending on the left edge.
var runeMessagePositions = [runeMessageLen][2]int{
	{2, 0}, {3, 0}, {4, 0}, {5, 0}, {6, 0}, {7, 0}, {8, 0},
	{10, 2}, {10, 3}, {10, 4}, {10, 5}, {10, 6}, {10, 7}, {10, 8},
	{8, 10}, {7, 10}, {6, 10}, {5, 10}, {4, 10}, {3, 10}, {2, 10},
	{0, 8}, {0, 7}, {0, 6}, {0, 5}, {0, 4}, {0, 3}, {0, 2},
}

// EncodeRune returns an Aztec Rune that carries the given value, which must
// be between 0 and 255.
//
// A Rune is a fixed 11 by 11 module symbol with a bullseye at its centre. It
// is smaller than the smallest ordinary Aztec Code and is meant for very
// small labels that only need to mark a single byte, such as a status code.
//
// The value is stored as two 4-bit words with five Reed-Solomon check words
// in the same field that Aztec Code uses for its own error correction. The
// returned barcode uses the same colour, scaling and image interfaces as an
// ordinary Aztec Code.
func EncodeRune(value int) (barcode.Barcode, error) {
	return EncodeRuneWithColor(value, barcode.ColorScheme16)
}

// EncodeRuneWithColor is the colour-aware variant of [EncodeRune].
func EncodeRuneWithColor(value int, color barcode.ColorScheme) (barcode.Barcode, error) {
	if value < runeMinValue || value > runeMaxValue {
		return nil, fmt.Errorf("aztec rune value %d is outside 0 to 255", value)
	}

	code := newAztecCode(RuneSize, color)
	code.content = []byte(strconv.Itoa(value))

	for i := 0; i < len(runeLayout); i++ {
		if runeLayout[i] == '1' {
			code.set(i%RuneSize, i/RuneSize)
		}
	}

	message := runeMessage(value)
	for bit, pos := range runeMessagePositions {
		if message[bit] {
			code.set(pos[0], pos[1])
		}
	}

	return code, nil
}

// runeMessage returns the 28 bits of a Rune's message for the given value:
// the value as two 4-bit words, then five Reed-Solomon check words.
//
// Every second bit, starting with the first, is inverted before it is placed
// in the symbol. ISO/IEC 24778:2008 Annex A.1 specifies the inversion as part
// of the Rune layout; the check words themselves are computed before it.
func runeMessage(value int) [runeMessageLen]bool {
	words := make([]int, runeValueWords+runeCheckWords)
	words[0] = value >> runeWordBits
	words[1] = value & ((1 << runeWordBits) - 1)

	// Rune check words use the 4-bit Aztec field, primitive polynomial 0x13,
	// with the generator polynomial taking the first five powers of α.
	rs := utils.NewReedSolomonEncoder(utils.NewGaloisField(0x13, 16, 1))
	copy(words[runeValueWords:], rs.Encode(words[:runeValueWords], runeCheckWords))

	var message [runeMessageLen]bool
	for i, word := range words {
		for j := 0; j < runeWordBits; j++ {
			bit := word&(1<<uint(runeWordBits-1-j)) != 0
			invert := (i*runeWordBits+j)%2 == 0
			message[i*runeWordBits+j] = bit != invert
		}
	}
	return message
}
