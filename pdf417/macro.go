package pdf417

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Macro PDF417 control block tag codewords.
//
// See ISO/IEC 15438:2015 Annex H (Macro PDF417).
const (
	// beginMacroControlBlock opens every Macro PDF417 control block.
	beginMacroControlBlock = 928
	// beginMacroOptionalField opens one optional field, immediately
	// followed by the field tag codeword.
	beginMacroOptionalField = 923
	// macroTerminator closes the control block and is present on the
	// last segment of the sequence only.
	macroTerminator = 922

	// Optional field tags, ISO/IEC 15438:2015 Annex H.6.
	macroFieldSegmentCount = 1

	// maxMacroSegmentIndex is the largest value the standard assigns to
	// a segment index (segments are numbered 0 through 99 998).
	maxMacroSegmentIndex = 99998
	// macroIndexDigits is the fixed decimal width of a segment index.
	macroIndexDigits = 5
)

// MacroConfig configures an optional Macro PDF417 control block.
//
// A payload that does not fit a single symbol can be split across several
// symbols that share a FileID. Each symbol records its zero-based
// SegmentIndex, the total SegmentCount and, on the final symbol,
// IsLastSegment. A scanner groups symbols with the same FileID and orders
// them by SegmentIndex.
type MacroConfig struct {
	// FileID identifies the file the segment belongs to. Every symbol of
	// the same file must carry the same value.
	//
	// FileID is encoded as decimal codewords, one codeword per group of
	// three digits, so it must be a non-empty string of decimal digits in
	// which every three-digit group is between 000 and 899. A value whose
	// length is not a multiple of three is padded on the left with zeros.
	FileID string
	// SegmentIndex is the zero-based position of this symbol in the
	// sequence. It must be smaller than SegmentCount and at most 99998.
	SegmentIndex int
	// SegmentCount is the total number of symbols in the sequence. It is
	// emitted as the segment count optional field and must be at least 1.
	SegmentCount int
	// IsLastSegment marks the symbol as the final one of the sequence.
	// Exactly one symbol, the one with SegmentIndex == SegmentCount-1,
	// may carry the terminator.
	IsLastSegment bool
}

// validate checks the Macro PDF417 parameters against ISO/IEC 15438
// Annex H, including the consistency of the last-segment marker.
func (m MacroConfig) validate() error {
	if m.SegmentIndex < 0 || m.SegmentIndex > maxMacroSegmentIndex {
		return fmt.Errorf("pdf417: macro segment index %d is out of range 0-%d", m.SegmentIndex, maxMacroSegmentIndex)
	}
	if m.SegmentCount < 1 {
		return fmt.Errorf("pdf417: macro segment count must be at least 1, got %d", m.SegmentCount)
	}
	if m.SegmentCount > maxMacroSegmentIndex+1 {
		return fmt.Errorf("pdf417: macro segment count %d exceeds the maximum %d", m.SegmentCount, maxMacroSegmentIndex+1)
	}
	if m.SegmentIndex >= m.SegmentCount {
		return fmt.Errorf("pdf417: macro segment index %d is out of range for a sequence of %d segments", m.SegmentIndex, m.SegmentCount)
	}

	lastByIndex := m.SegmentIndex == m.SegmentCount-1
	if m.IsLastSegment != lastByIndex {
		if m.IsLastSegment {
			return fmt.Errorf("pdf417: contradictory last-segment marker: segment %d of %d cannot be the last segment", m.SegmentIndex, m.SegmentCount)
		}
		return fmt.Errorf("pdf417: contradictory last-segment marker: the final segment %d must be marked as the last segment", m.SegmentIndex)
	}

	if err := validateMacroFileID(m.FileID); err != nil {
		return err
	}
	return nil
}

// validateMacroFileID checks that the file ID can be encoded as decimal
// codewords in the range 0-899.
func validateMacroFileID(fileID string) error {
	if len(fileID) == 0 {
		return errors.New("pdf417: macro file ID must not be empty")
	}
	for _, ch := range fileID {
		if ch < '0' || ch > '9' {
			return fmt.Errorf("pdf417: macro file ID %q must contain decimal digits only", fileID)
		}
	}
	padded := fileID
	if rem := len(fileID) % 3; rem != 0 {
		padded = strings.Repeat("0", 3-rem) + padded
	}
	for i := 0; i < len(padded); i += 3 {
		group := int(padded[i]-'0')*100 + int(padded[i+1]-'0')*10 + int(padded[i+2]-'0')
		if group > 899 {
			return fmt.Errorf("pdf417: macro file ID %q has a three-digit group %d exceeding 899", fileID, group)
		}
	}
	return nil
}

// macroControlBlock builds the codewords of the Macro PDF417 control
// block, in the order ISO/IEC 15438 Annex H.6 defines:
//
//	928 <segment index: 2 codewords> <file ID: n codewords>
//	[923 1 <segment count>] [922]
//
// The block follows the data codewords of the symbol. The terminator is
// added for the last segment only.
func macroControlBlock(m MacroConfig) []int {
	block := []int{beginMacroControlBlock}
	block = append(block, macroIndexCodewords(m.SegmentIndex)...)
	block = append(block, macroFileIDCodewords(m.FileID)...)

	// Segment count is carried by the optional field tagged 1. The value
	// uses bare numeric compaction, so the 902 latch is not emitted.
	block = append(block, beginMacroOptionalField, macroFieldSegmentCount)
	block = append(block, macroNumericCodewords(m.SegmentCount)...)

	if m.IsLastSegment {
		block = append(block, macroTerminator)
	}
	return block
}

// macroIndexCodewords encodes a segment index as its zero-padded
// five-digit decimal value in numeric (base 900) compaction.
//
// Numeric compaction of a five-digit number always yields exactly two
// codewords (100 000 <= "1"+xxxxx < 810 000, so it spans two base-900
// digits), which is the fixed sequence length readers expect.
func macroIndexCodewords(index int) []int {
	digits := fmt.Sprintf("%0*d", macroIndexDigits, index)
	return macroNumericCodewordsString(digits)
}

// macroNumericCodewords encodes a non-negative integer with bare numeric
// (base 900) compaction, without the 902 mode latch.
func macroNumericCodewords(value int) []int {
	return macroNumericCodewordsString(strconv.Itoa(value))
}

// macroNumericCodewordsString converts a string of decimal digits to base
// 900 codewords. Numeric compaction prefixes the digit run with "1": the
// converted value is int("1" + digits). A five-digit run therefore spans
// exactly two base-900 codewords.
func macroNumericCodewordsString(digits string) []int {
	// int("1" + digits): start from the leading one and append the digits.
	value := 1
	for _, ch := range digits {
		value = value*10 + int(ch-'0')
	}

	return base900(value)
}

// base900 returns the base-900 digits of value, most significant first.
func base900(value int) []int {
	var reversed []int
	for value > 0 {
		reversed = append(reversed, value%900)
		value /= 900
	}
	codewords := make([]int, len(reversed))
	for i, v := range reversed {
		codewords[len(reversed)-1-i] = v
	}
	return codewords
}

// macroFileIDCodewords encodes the file ID as one codeword for each group
// of three decimal digits, left-padding to a multiple of three digits.
func macroFileIDCodewords(fileID string) []int {
	padded := fileID
	if rem := len(fileID) % 3; rem != 0 {
		padded = strings.Repeat("0", 3-rem) + padded
	}
	codewords := make([]int, 0, (len(padded)+2)/3)
	for i := 0; i < len(padded); i += 3 {
		group := int(padded[i]-'0')*100 + int(padded[i+1]-'0')*10 + int(padded[i+2]-'0')
		codewords = append(codewords, group)
	}
	return codewords
}
