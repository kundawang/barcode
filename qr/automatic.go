package qr

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/boombuler/barcode/utils"
)

// segment describes one run of the content that is encoded in a single mode.
type segment struct {
	mode  encodingMode
	start int // byte offset into the content
	len   int // number of bytes covered by the segment
}

// charCountBitsForGroup returns the width of the character count indicator
// for the given mode within a version group (0: version 1-9, 1: 10-26,
// 2: 27-40) as defined by the QR specification.
func charCountBitsForGroup(mode encodingMode, group int) int {
	switch mode {
	case numericMode:
		return [...]int{10, 12, 14}[group]
	case alphaNumericMode:
		return [...]int{9, 11, 13}[group]
	case byteMode:
		return [...]int{8, 16, 16}[group]
	}
	return 0
}

func versionGroup(version byte) int {
	switch {
	case version < 10:
		return 0
	case version < 27:
		return 1
	default:
		return 2
	}
}

func isNumericByte(b byte) bool {
	return b >= '0' && b <= '9'
}

func isAlphaNumByte(b byte) bool {
	return strings.IndexByte(charSet, b) >= 0
}

// optimizeSegments splits data into mode segments whose total encoded size is
// minimal. The cost accounts for the mode indicator and the character count
// field of every segment, using the field widths of the given version group.
// It returns the segments and the total number of bits they occupy.
func optimizeSegments(data []byte, group int) ([]segment, int) {
	n := len(data)
	const modeIndicatorBits = 4

	// cost[i] is the minimal number of bits needed to encode data[i:].
	cost := make([]int, n+1)
	bestMode := make([]encodingMode, n)
	bestLen := make([]int, n)

	for i := n - 1; i >= 0; i-- {
		best := -1
		consider := func(mode encodingMode, total int, length int) {
			if best < 0 || total < best {
				best = total
				bestMode[i] = mode
				bestLen[i] = length
			}
		}

		// Numeric run: 10 bits per 3 digits, +4/+7 for a 1/2 digit tail.
		header := modeIndicatorBits + charCountBitsForGroup(numericMode, group)
		runBits := 0
		for j := i; j < n && isNumericByte(data[j]); j++ {
			if (j-i+1)%3 == 1 {
				runBits += 4
			} else {
				runBits += 3
			}
			consider(numericMode, header+runBits+cost[j+1], j-i+1)
		}

		// AlphaNumeric run: 11 bits per pair, 6 bits for a trailing char.
		header = modeIndicatorBits + charCountBitsForGroup(alphaNumericMode, group)
		runBits = 0
		for j := i; j < n && isAlphaNumByte(data[j]); j++ {
			if (j-i+1)%2 == 1 {
				runBits += 6
			} else {
				runBits += 5
			}
			consider(alphaNumericMode, header+runBits+cost[j+1], j-i+1)
		}

		// Byte run: 8 bits per byte, every byte is eligible.
		header = modeIndicatorBits + charCountBitsForGroup(byteMode, group)
		runBits = 0
		for j := i; j < n; j++ {
			runBits += 8
			consider(byteMode, header+runBits+cost[j+1], j-i+1)
		}

		cost[i] = best
	}

	segs := make([]segment, 0, 4)
	for i := 0; i < n; {
		l := bestLen[i]
		segs = append(segs, segment{mode: bestMode[i], start: i, len: l})
		i += l
	}
	return segs, cost[0]
}

// encodeSegments writes the mode indicator, character count and data bits of
// every segment to a new bit list.
func encodeSegments(data []byte, segs []segment, vi *versionInfo) *utils.BitList {
	res := new(utils.BitList)
	for _, s := range segs {
		chunk := data[s.start : s.start+s.len]
		res.AddBits(int(s.mode), 4)
		res.AddBits(s.len, vi.charCountBits(s.mode))
		switch s.mode {
		case numericMode:
			for pos := 0; pos < len(chunk); pos += 3 {
				end := pos + 3
				if end > len(chunk) {
					end = len(chunk)
				}
				// chunk only contains digits, so this never fails.
				i, _ := strconv.Atoi(string(chunk[pos:end]))
				var bitCnt byte
				switch (end - pos) % 3 {
				case 0:
					bitCnt = 10
				case 1:
					bitCnt = 4
				case 2:
					bitCnt = 7
				}
				res.AddBits(i, bitCnt)
			}
		case alphaNumericMode:
			idx := 0
			for ; idx+1 < len(chunk); idx += 2 {
				c1 := strings.IndexByte(charSet, chunk[idx])
				c2 := strings.IndexByte(charSet, chunk[idx+1])
				res.AddBits(c1*45+c2, 11)
			}
			if idx < len(chunk) {
				res.AddBits(strings.IndexByte(charSet, chunk[idx]), 6)
			}
		default: // byteMode
			for _, b := range chunk {
				res.AddByte(b)
			}
		}
	}
	return res
}

func encodeAuto(content string, ecl ErrorCorrectionLevel) (*utils.BitList, *versionInfo, error) {
	data := []byte(content)
	if len(data) == 0 {
		// Keep the historic behaviour for empty content.
		return encodeNumeric(content, ecl)
	}

	// Nothing beats an all-numeric encoding; if even that exceeds the largest
	// symbol, fail fast instead of running the quadratic segment optimizer.
	maxBits := 0
	for _, vi := range versionInfos {
		if vi.Level == ecl && vi.totalDataBytes()*8 > maxBits {
			maxBits = vi.totalDataBytes() * 8
		}
	}
	minPossibleBits := 4 + 10 + (len(data)/3)*10
	switch len(data) % 3 {
	case 1:
		minPossibleBits += 4
	case 2:
		minPossibleBits += 7
	}
	if minPossibleBits > maxBits {
		return nil, nil, errors.New("too much data to encode")
	}

	// The character count field widths depend on the version, so the optimal
	// segmentation is computed per version group and the smallest version
	// whose group-optimal bit count fits is used.
	var segCache [3][]segment
	var bitCache [3]int
	var cached [3]bool
	optimalForGroup := func(group int) ([]segment, int) {
		if !cached[group] {
			segCache[group], bitCache[group] = optimizeSegments(data, group)
			cached[group] = true
		}
		return segCache[group], bitCache[group]
	}

	for _, vi := range versionInfos {
		if vi.Level != ecl {
			continue
		}
		segs, bits := optimalForGroup(versionGroup(vi.Version))
		if bits <= vi.totalDataBytes()*8 {
			res := encodeSegments(data, segs, vi)
			addPaddingAndTerminator(res, vi)
			return res, vi, nil
		}
	}
	return nil, nil, fmt.Errorf("no encoding found to encode %q", content)
}
