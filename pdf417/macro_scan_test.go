//go:build go1.26

package pdf417

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// macroScanTest drives one Macro PDF417 symbol through an external scanner.
type macroScanTest struct {
	name   string
	data   string
	level  byte
	macro  MacroConfig
	index  int
	size   int
	last   bool
	fileID string
}

func macroScanCases(t *testing.T) []macroScanTest {
	t.Helper()

	const fileID = "1234"
	return []macroScanTest{
		{
			name:   "macro/segment-0",
			data:   "first label payload 01234567890123",
			level:  2,
			macro:  MacroConfig{FileID: fileID, SegmentIndex: 0, SegmentCount: 2, IsLastSegment: false},
			index:  0,
			size:   2,
			last:   false,
			fileID: "001234",
		},
		{
			name:   "macro/segment-1",
			data:   "second label payload with \x80 byte",
			level:  2,
			macro:  MacroConfig{FileID: fileID, SegmentIndex: 1, SegmentCount: 2, IsLastSegment: true},
			index:  1,
			size:   2,
			last:   true,
			fileID: "001234",
		},
		{
			name:   "macro/single-segment",
			data:   "a one-symbol macro file",
			level:  1,
			macro:  MacroConfig{FileID: "7", SegmentIndex: 0, SegmentCount: 1, IsLastSegment: true},
			index:  0,
			size:   1,
			last:   true,
			fileID: "007",
		},
	}
}

// macroZXingResult holds the structured-append fields that ZXingReader -json
// emits for a Macro PDF417 symbol.
type macroZXingResult struct {
	Text             string   `json:"Text"`
	Bytes            hexBytes `json:"Bytes"`
	IsPartOfSequence bool     `json:"IsPartOfSequence"`
	SequenceSize     int      `json:"SequenceSize"`
	SequenceIndex    int      `json:"SequenceIndex"`
	SequenceID       string   `json:"SequenceId"`
	IsLastInSequence bool     `json:"IsLastInSequence"`
	FileID           string   `json:"FileId"`
	Error            string   `json:"Error"`
}

// TestScanZXingMacro renders every segment of a Macro PDF417 sequence and
// confirms an independent scanner recovers the grouping: shared file ID,
// per-segment index and count, and the last-segment marker on the final
// symbol only.
func TestScanZXingMacro(t *testing.T) {
	reader := lookupZXing(t)
	artifacts := t.ArtifactDir()

	for _, tt := range macroScanCases(t) {
		t.Run(tt.name, func(t *testing.T) {
			bc, err := EncodeMacro(tt.data, tt.level, tt.macro)
			if err != nil {
				t.Fatalf("EncodeMacro: %v", err)
			}

			pngData, err := encodeScanPNG(bc)
			if err != nil {
				t.Fatalf("encodeScanPNG: %v", err)
			}
			pngPath := filepath.Join(artifacts, "macro_"+filepath.Base(tt.name)+".png")
			if err := os.WriteFile(pngPath, pngData, 0o644); err != nil {
				t.Fatal(err)
			}

			got := scanMacroZXing(t, reader, pngPath)
			if got.Error != "" {
				t.Fatalf("ZXingReader: %s", got.Error)
			}
			if string(got.Bytes) != tt.data {
				t.Errorf("bytes = %q, want %q", string(got.Bytes), tt.data)
			}
			if !got.IsPartOfSequence {
				t.Errorf("IsPartOfSequence = false, want true")
			}
			if got.SequenceIndex != tt.index {
				t.Errorf("SequenceIndex = %d, want %d", got.SequenceIndex, tt.index)
			}
			if got.SequenceSize != tt.size {
				t.Errorf("SequenceSize = %d, want %d", got.SequenceSize, tt.size)
			}
			if got.FileID != tt.fileID || got.SequenceID != tt.fileID {
				t.Errorf("file id = FileID %q / SequenceId %q, want %q", got.FileID, got.SequenceID, tt.fileID)
			}
			if got.IsLastInSequence != tt.last {
				t.Errorf("IsLastInSequence = %v, want %v", got.IsLastInSequence, tt.last)
			}
		})
	}
}

// TestScanZXingMacroGrouping renders the two segments of one file and
// checks that the scanner reports the same shared file ID for both, with
// consecutive indices and exactly one last-segment marker — the grouping a
// reassembly step would rely on.
func TestScanZXingMacroGrouping(t *testing.T) {
	reader := lookupZXing(t)
	artifacts := t.ArtifactDir()

	cases := macroScanCases(t)[:2] // the two-segment sequence
	results := make([]macroZXingResult, 0, len(cases))

	for _, tt := range cases {
		bc, err := EncodeMacro(tt.data, tt.level, tt.macro)
		if err != nil {
			t.Fatalf("EncodeMacro: %v", err)
		}
		pngData, err := encodeScanPNG(bc)
		if err != nil {
			t.Fatalf("encodeScanPNG: %v", err)
		}
		pngPath := filepath.Join(artifacts, "group_"+filepath.Base(tt.name)+".png")
		if err := os.WriteFile(pngPath, pngData, 0o644); err != nil {
			t.Fatal(err)
		}
		results = append(results, scanMacroZXing(t, reader, pngPath))
	}

	if results[0].FileID != results[1].FileID || results[0].FileID == "" {
		t.Errorf("segments do not share a non-empty file ID: %q vs %q", results[0].FileID, results[1].FileID)
	}
	if results[0].SequenceIndex != 0 || results[1].SequenceIndex != 1 {
		t.Errorf("indices = %d, %d, want 0, 1", results[0].SequenceIndex, results[1].SequenceIndex)
	}
	if results[0].IsLastInSequence || !results[1].IsLastInSequence {
		t.Errorf("last-segment markers = %v, %v, want false, true", results[0].IsLastInSequence, results[1].IsLastInSequence)
	}
	if results[0].SequenceSize != 2 || results[1].SequenceSize != 2 {
		t.Errorf("sequence sizes = %d, %d, want 2, 2", results[0].SequenceSize, results[1].SequenceSize)
	}
}

// scanMacroZXing invokes ZXingReader on one symbol and parses its first
// JSON record. The reader can emit more than one record for a symbol when
// it re-detects it at a different scale; the first one is authoritative.
func scanMacroZXing(t *testing.T, reader, path string) macroZXingResult {
	t.Helper()

	out, err := readZXingOutput(reader, path)
	if err != nil {
		t.Fatalf("ZXingReader: %v", err)
	}
	var res macroZXingResult
	dec := json.NewDecoder(strings.NewReader(string(out)))
	if err := dec.Decode(&res); err != nil {
		t.Fatalf("parsing output: %v\n%s", err, out)
	}
	return res
}

// readZXingOutput runs ZXingReader in single-symbol JSON mode.
func readZXingOutput(reader, path string) ([]byte, error) {
	cmd := exec.Command(reader, "-formats", "pdf417", "-single", "-errors", "-json", path)
	return cmd.Output()
}
