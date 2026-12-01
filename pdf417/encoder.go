// Package pdf417 can create PDF-417 barcodes
package pdf417

import (
	"fmt"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/utils"
)

const (
	padding_codeword = 900
)

// Encodes the given data and color scheme as PDF417 barcode.
// securityLevel should be between 0 and 8. The higher the number, the more
// additional error-correction codes are added.
func EncodeWithColor(data string, securityLevel byte, color barcode.ColorScheme) (barcode.Barcode, error) {
	return encode(data, securityLevel, color, false)
}

// Encodes the given data as PDF417 barcode.
// securityLevel should be between 0 and 8. The higher the number, the more
// additional error-correction codes are added.
func Encode(data string, securityLevel byte) (barcode.Barcode, error) {
	return EncodeWithColor(data, securityLevel, barcode.ColorScheme16)
}

// EncodeCompactWithColor encodes the given data and color scheme as a Compact
// (Truncated) PDF417 barcode. Compact symbols omit the right row indicator
// column and use the single-module stop pattern, making each row 34 modules
// narrower than a standard symbol. The data codewords, left row indicator and
// error correction stay valid, so readers supporting Compact PDF417 can
// decode it. securityLevel should be between 0 and 8.
func EncodeCompactWithColor(data string, securityLevel byte, color barcode.ColorScheme) (barcode.Barcode, error) {
	return encode(data, securityLevel, color, true)
}

// EncodeCompact encodes the given data as a Compact (Truncated) PDF417 barcode
// using the default color scheme. See EncodeCompactWithColor for details.
// securityLevel should be between 0 and 8.
func EncodeCompact(data string, securityLevel byte) (barcode.Barcode, error) {
	return EncodeCompactWithColor(data, securityLevel, barcode.ColorScheme16)
}

// encode builds either a standard or Compact (Truncated) PDF417 symbol.
func encode(data string, securityLevel byte, color barcode.ColorScheme, compact bool) (barcode.Barcode, error) {
	if securityLevel >= 9 {
		return nil, fmt.Errorf("invalid security level %d", securityLevel)
	}

	sl := securitylevel(securityLevel)

	dataWords, err := highlevelEncode(data)
	if err != nil {
		return nil, err
	}

	columns, rows := calcDimensions(len(dataWords), sl.ErrorCorrectionWordCount())
	if columns < minCols || columns > maxCols || rows < minRows || rows > maxRows {
		return nil, fmt.Errorf("unable to fit data in barcode")
	}

	codeWords := encodeData(dataWords, columns, rows, sl)

	grid := [][]int{}
	for i := 0; i < len(codeWords); i += columns {
		grid = append(grid, codeWords[i:min(i+columns, len(codeWords))])
	}

	codes := [][]int{}

	for rowNum, row := range grid {
		table := rowNum % 3
		rowCodes := make([]int, 0, columns+4)

		rowCodes = append(rowCodes, start_word)
		rowCodes = append(rowCodes, getCodeword(table, getLeftCodeWord(rowNum, rows, columns, securityLevel)))

		for _, word := range row {
			rowCodes = append(rowCodes, getCodeword(table, word))
		}

		if compact {
			// Compact PDF417: no right row indicator; single-module stop.
			rowCodes = append(rowCodes, compact_stop_word)
		} else {
			rowCodes = append(rowCodes, getCodeword(table, getRightCodeWord(rowNum, rows, columns, securityLevel)))
			rowCodes = append(rowCodes, stop_word)
		}

		codes = append(codes, rowCodes)
	}

	result := new(pdfBarcode)
	result.data = data
	result.color = color
	result.code = renderBarcode(codes)

	if compact {
		// start + left indicator + data columns, each 17 modules, plus the
		// single-module stop.
		result.width = (columns+2)*17 + 1
	} else {
		result.width = (columns+4)*17 + 1
	}

	return result, nil
}

// encodeData returns the codewords of the PDF417 symbol matrix ready
// for low-level encodation: padded data codewords for source data,
// followed by error correction codewords.
func encodeData(sourceData []int, columns int, rows int, sl securitylevel) []int {
	// number of error correction codewords
	k := sl.ErrorCorrectionWordCount()
	// number of data codewords excluding padding and symbol length descriptor
	m := len(sourceData)
	// number of data codewords including padding and symbol length descriptor
	// (c * r) = (n + k), so n = (c * r) - k
	n := columns*rows - k

	// Allocate data including error correction:
	// <Symbol Length Descriptor> <Data Codewords> [Pad Codewords] <EC Codewords>
	data := make([]int, 0, n+k)
	data = append(data, n)             // Symbol Length Descriptor
	data = append(data, sourceData...) // Data Codewords

	// §5.9.2: pad codewords = (n - m) - 1
	padCount := (n - m) - 1
	if padCount < 0 {
		panic(fmt.Sprintf("pdf417: %d data codewords do not fit %d columns, %d rows at level %d", m, columns, rows, sl))
	}
	for i := 0; i < padCount; i++ {
		data = append(data, padding_codeword)
	}

	// §5.10: error correction codewords calculated from Symbol Length Descriptor, data, and pad.
	return append(data, sl.Compute(data)...)
}

func getLeftCodeWord(rowNum int, rows int, columns int, securityLevel byte) int {
	tableId := rowNum % 3

	var x int

	switch tableId {
	case 0:
		x = (rows - 1) / 3
	case 1:
		x = int(securityLevel) * 3
		x += (rows - 1) % 3
	case 2:
		x = columns - 1
	}

	return 30*(rowNum/3) + x
}

func getRightCodeWord(rowNum int, rows int, columns int, securityLevel byte) int {
	tableId := rowNum % 3

	var x int

	switch tableId {
	case 0:
		x = columns - 1
	case 1:
		x = (rows - 1) / 3
	case 2:
		x = int(securityLevel) * 3
		x += (rows - 1) % 3
	}

	return 30*(rowNum/3) + x
}

func min(a, b int) int {
	if a <= b {
		return a
	}
	return b
}

func renderBarcode(codes [][]int) *utils.BitList {
	bl := new(utils.BitList)
	for _, row := range codes {
		lastIdx := len(row) - 1
		for i, col := range row {
			switch {
			case i == lastIdx && col == compact_stop_word:
				// Compact PDF417 stop: a single black module.
				bl.AddBits(col, 1)
			case i == lastIdx:
				bl.AddBits(col, 18)
			default:
				bl.AddBits(col, 17)
			}
		}
	}
	return bl
}
