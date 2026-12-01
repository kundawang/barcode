package pdf417

import (
	"strings"
	"testing"

	"github.com/boombuler/barcode"
)

// dataCodewords renders the full symbol codewords (descriptor, data, pads,
// macro block and error correction) for a macro configuration and returns
// the region covered by the symbol length descriptor.
func dataCodewords(t *testing.T, data string, level byte, macro MacroConfig) []int {
	t.Helper()

	dataWords, err := highlevelEncode(data)
	if err != nil {
		t.Fatalf("highlevelEncode: %v", err)
	}
	block := macroControlBlock(macro)
	sl := securitylevel(level)
	columns, rows := calcDimensions(len(dataWords)+len(block), sl.ErrorCorrectionWordCount())
	all := encodeData(dataWords, block, columns, rows, sl)

	n := all[0] // symbol length descriptor: number of data codewords
	return all[:1+n]
}

func TestMacroControlBlockStructure(t *testing.T) {
	const fileID = "1234"
	seg0 := MacroConfig{FileID: fileID, SegmentIndex: 0, SegmentCount: 2, IsLastSegment: false}
	seg1 := MacroConfig{FileID: fileID, SegmentIndex: 1, SegmentCount: 2, IsLastSegment: true}

	block0 := macroControlBlock(seg0)
	block1 := macroControlBlock(seg1)

	// Both blocks open with the macro control block marker 928.
	if block0[0] != 928 || block1[0] != 928 {
		t.Fatalf("both segments must start with 928, got %v and %v", block0, block1)
	}

	// Segment index is exactly two base-900 codewords: numeric compaction
	// of the five-digit, zero-padded index.
	//   index 0 -> int("100000") -> 111,100
	//   index 1 -> int("100001") -> 111,101
	if got := block0[1:3]; !equalInts(got, []int{111, 100}) {
		t.Errorf("segment 0 index codewords = %v, want [111 100]", got)
	}
	if got := block1[1:3]; !equalInts(got, []int{111, 101}) {
		t.Errorf("segment 1 index codewords = %v, want [111 101]", got)
	}

	// File ID "1234" is left-padded to "001234" -> codewords 0001,0234.
	wantFileID := []int{1, 234}
	if got := block0[3:5]; !equalInts(got, wantFileID) {
		t.Errorf("file ID codewords = %v, want %v", got, wantFileID)
	}

	// The segment count travels as optional field 923, tag 1, then the
	// bare numeric compaction of 2 -> 12.
	wantCount := []int{923, 1, 12}
	if got := block0[5:8]; !equalInts(got, wantCount) {
		t.Errorf("segment count field = %v, want %v", got, wantCount)
	}

	// The terminator 922 occurs on the last segment only.
	if containsInt(block0, 922) {
		t.Errorf("non-last segment must not contain 922: %v", block0)
	}
	if got := block1[len(block1)-1]; got != 922 {
		t.Errorf("last segment must end with 922, got %d in %v", got, block1)
	}
}

func TestMacroControlBlockInSymbol(t *testing.T) {
	const data = "PART-data"
	const fileID = "1234"

	seg0 := dataCodewords(t, data, 2, MacroConfig{FileID: fileID, SegmentIndex: 0, SegmentCount: 2, IsLastSegment: false})
	seg1 := dataCodewords(t, data, 2, MacroConfig{FileID: fileID, SegmentIndex: 1, SegmentCount: 2, IsLastSegment: true})

	// Both symbols carry the macro start marker 928 in their data region.
	if countInt(seg0, 928) != 1 || countInt(seg1, 928) != 1 {
		t.Errorf("each symbol must contain exactly one 928: seg0=%d seg1=%d", countInt(seg0, 928), countInt(seg1, 928))
	}

	// 922 appears only on the last segment, and it is the last data
	// codeword (the block ends at the symbol length descriptor boundary)
	// because padding is inserted before the control block; error
	// correction follows it.
	if containsInt(seg0, 922) {
		t.Errorf("segment 0 must not contain the terminator 922")
	}
	if last := seg1[seg1[0]-1]; last != 922 {
		t.Errorf("last data codeword = %d, want 922", last)
	}

	// The data region spans the descriptor at index 0 plus n data words.
	n := seg1[0]
	if len(seg1) != n+1 {
		t.Errorf("data region length = %d, want descriptor+1 = %d", len(seg1), n+1)
	}
}

func TestMacroValidation(t *testing.T) {
	valid := func(m MacroConfig) error { return m.validate() }

	tests := []struct {
		name   string
		macro  MacroConfig
		errSub string
	}{
		{
			name:   "negative index",
			macro:  MacroConfig{FileID: "1", SegmentIndex: -1, SegmentCount: 2, IsLastSegment: false},
			errSub: "out of range",
		},
		{
			name:   "index above maximum",
			macro:  MacroConfig{FileID: "1", SegmentIndex: 99999, SegmentCount: 100000, IsLastSegment: true},
			errSub: "out of range",
		},
		{
			name:   "index equals count",
			macro:  MacroConfig{FileID: "1", SegmentIndex: 2, SegmentCount: 2, IsLastSegment: true},
			errSub: "out of range for a sequence",
		},
		{
			name:   "index beyond count",
			macro:  MacroConfig{FileID: "1", SegmentIndex: 5, SegmentCount: 2, IsLastSegment: true},
			errSub: "out of range for a sequence",
		},
		{
			name:   "zero count",
			macro:  MacroConfig{FileID: "1", SegmentIndex: 0, SegmentCount: 0, IsLastSegment: true},
			errSub: "at least 1",
		},
		{
			name:   "last marker on a non-final index",
			macro:  MacroConfig{FileID: "1", SegmentIndex: 0, SegmentCount: 3, IsLastSegment: true},
			errSub: "contradictory last-segment marker",
		},
		{
			name:   "missing last marker on the final index",
			macro:  MacroConfig{FileID: "1", SegmentIndex: 2, SegmentCount: 3, IsLastSegment: false},
			errSub: "contradictory last-segment marker",
		},
		{
			name:   "empty file id",
			macro:  MacroConfig{FileID: "", SegmentIndex: 0, SegmentCount: 1, IsLastSegment: true},
			errSub: "must not be empty",
		},
		{
			name:   "non-numeric file id",
			macro:  MacroConfig{FileID: "AB12", SegmentIndex: 0, SegmentCount: 1, IsLastSegment: true},
			errSub: "decimal digits only",
		},
		{
			name:   "file id group above 899",
			macro:  MacroConfig{FileID: "900", SegmentIndex: 0, SegmentCount: 1, IsLastSegment: true},
			errSub: "exceeding 899",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := valid(tt.macro)
			if err == nil {
				t.Fatalf("validate() = nil, want error containing %q", tt.errSub)
			}
			if !strings.Contains(err.Error(), tt.errSub) {
				t.Errorf("validate() error = %q, want substring %q", err.Error(), tt.errSub)
			}
		})
	}
}

func TestMacroValidationAccepts(t *testing.T) {
	// A file ID whose group equals 899 is the largest legal value.
	m := MacroConfig{FileID: "899", SegmentIndex: 0, SegmentCount: 1, IsLastSegment: true}
	if err := m.validate(); err != nil {
		t.Fatalf("file ID 899 should be legal: %v", err)
	}

	// A longer multi-segment sequence with the last marker on the end.
	m = MacroConfig{FileID: "000123", SegmentIndex: 99998, SegmentCount: 99999, IsLastSegment: true}
	if err := m.validate(); err != nil {
		t.Fatalf("maximal legal configuration rejected: %v", err)
	}
}

func TestMacroSingleSegment(t *testing.T) {
	// A sequence of one segment is index 0, count 1 and carries both the
	// macro marker and the terminator.
	macro := MacroConfig{FileID: "7", SegmentIndex: 0, SegmentCount: 1, IsLastSegment: true}
	block := macroControlBlock(macro)

	if block[0] != 928 {
		t.Fatalf("single segment must open with 928: %v", block)
	}
	if block[len(block)-1] != 922 {
		t.Fatalf("single segment must close with 922: %v", block)
	}

	bc, err := EncodeMacro("single", 2, macro)
	if err != nil {
		t.Fatalf("EncodeMacro single segment: %v", err)
	}
	if bc.Content() != "single" {
		t.Errorf("Content() = %q, want %q", bc.Content(), "single")
	}

	region := dataCodewords(t, "single", 2, macro)
	if countInt(region, 928) != 1 {
		t.Errorf("single segment must contain one 928, got %d", countInt(region, 928))
	}
	if region[region[0]-1] != 922 {
		t.Errorf("single segment last data codeword = %d, want 922", region[region[0]-1])
	}
}

func TestMacroCapacityExceeded(t *testing.T) {
	block := macroControlBlock(MacroConfig{FileID: "1", SegmentIndex: 0, SegmentCount: 1, IsLastSegment: true})
	macroCfg := MacroConfig{FileID: "1", SegmentIndex: 0, SegmentCount: 1, IsLastSegment: true}

	// Find a payload that fits on its own but no longer fits once the
	// macro control block occupies codewords. The boundary is reachable at
	// the highest error-correction level, where data capacity is smallest.
	found := false
	for level := byte(0); level <= 8 && !found; level++ {
		sl := securitylevel(level)
		k := sl.ErrorCorrectionWordCount()
		for n := 1; n < 925; n++ {
			data := strings.Repeat("A", n)
			words, err := highlevelEncode(data)
			if err != nil {
				t.Fatalf("highlevelEncode: %v", err)
			}
			c0, r0 := calcDimensions(len(words), k)
			c1, r1 := calcDimensions(len(words)+len(block), k)
			plainFits := c0 >= minCols && c0 <= maxCols && r0 >= minRows && r0 <= maxRows
			macroFits := c1 >= minCols && c1 <= maxCols && r1 >= minRows && r1 <= maxRows
			if plainFits && !macroFits {
				if _, err := Encode(data, level); err != nil {
					t.Fatalf("plain payload should fit: %v", err)
				}
				if _, err := EncodeMacro(data, level, macroCfg); err == nil {
					t.Errorf("EncodeMacro over capacity returned nil error (level %d, %d bytes)", level, n)
				}
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("did not find a payload which fits plain but not with a macro block")
	}

	// A clearly oversized payload is rejected regardless of the block.
	huge := strings.Repeat("0", 5000)
	if _, err := EncodeMacro(huge, 8, macroCfg); err == nil {
		t.Error("oversized payload with macro returned nil error")
	}
}

func TestEncodeWithoutMacroUnchanged(t *testing.T) {
	// The macro feature is opt-in: a symbol produced through Encode must
	// contain none of the macro control codewords, and Encode's pixel
	// matrix must be identical to the internal no-macro path.
	data := "macro must not appear here 1234567890123"
	bc, err := Encode(data, 3)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}

	words, err := highlevelEncode(data)
	if err != nil {
		t.Fatalf("highlevelEncode: %v", err)
	}
	for _, w := range words {
		if w == 928 || w == 922 || w == 923 {
			t.Errorf("plain symbol data contains macro codeword %d", w)
		}
	}

	withMacroPath, err := encodeWithColor(data, 3, barcode.ColorScheme16, nil)
	if err != nil {
		t.Fatalf("encodeWithColor nil macro: %v", err)
	}
	if !barcodesEqual(bc, withMacroPath) {
		t.Error("Encode output differs from the no-macro path")
	}
}

func TestEncodeMacroPreservesCompactionAndEC(t *testing.T) {
	// The macro block is appended to the ordinary high-level encoding, so
	// the payload codewords and error correction stay byte-identical to
	// the plain symbol's.
	data := "Mixed TEXT 1234567890123 and \x80 bytes"
	level := byte(3)

	plainWords, err := highlevelEncode(data)
	if err != nil {
		t.Fatalf("highlevelEncode: %v", err)
	}
	macro := MacroConfig{FileID: "42", SegmentIndex: 0, SegmentCount: 2, IsLastSegment: false}
	block := macroControlBlock(macro)

	sl := securitylevel(level)
	columns, rows := calcDimensions(len(plainWords)+len(block), sl.ErrorCorrectionWordCount())
	all := encodeData(plainWords, block, columns, rows, sl)
	region := all[:all[0]+1]

	// Descriptor then the unchanged payload codewords.
	if got := region[1 : 1+len(plainWords)]; !equalInts(got, plainWords) {
		t.Errorf("payload codewords changed by macro encoding: got %v want %v", got, plainWords)
	}

	// Error correction still validates over the full symbol codewords.
	k := sl.ErrorCorrectionWordCount()
	checkErrorCorrection(t, all, k)
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func containsInt(xs []int, want int) bool {
	return countInt(xs, want) > 0
}

func countInt(xs []int, want int) int {
	n := 0
	for _, x := range xs {
		if x == want {
			n++
		}
	}
	return n
}

func barcodesEqual(a, b barcode.Barcode) bool {
	ba, bb := a.Bounds(), b.Bounds()
	if ba != bb {
		return false
	}
	for y := ba.Min.Y; y < ba.Max.Y; y++ {
		for x := ba.Min.X; x < ba.Max.X; x++ {
			if a.At(x, y) != b.At(x, y) {
				return false
			}
		}
	}
	return true
}
