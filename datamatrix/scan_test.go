package datamatrix

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boombuler/barcode"
)

// The scan tests render binary barcodes to PNG and decode them with an
// external scanner, so the bytes are checked end to end rather than against
// this package's own encoding.
//
// ZXingReader from the zxing-cpp project is used, as in the pdf417 scan
// tests. The tests skip when it is not installed. Set BARCODE_SCANNERS=none to
// skip them unconditionally.
const scannersEnv = "BARCODE_SCANNERS"

var scanTests = []struct {
	name string
	data []byte
}{
	// Fixed short strings with bytes that have to survive unchanged.
	{name: "fixed/one", data: []byte{0x00}},
	{name: "fixed/two", data: []byte{0xFF, 0x00}},
	{name: "fixed/high-bytes", data: []byte{0x00, 0x80, 0xFF}},
	{name: "fixed/mixed", data: []byte{0x00, 0x01, 0x7F, 0x80, 0xFE, 0xFF, 0x42, 0x00}},
	{name: "fixed/ascii", data: []byte("hello")},
	// Bytes which are control codewords in ASCII encodation (231 latch,
	// 129 pad, 254 unlatch) must stay data inside the Base 256 segment.
	{name: "fixed/control-bytes", data: []byte{0xE7, 0x81, 0xFE, 0x00}},

	// The length field is one codeword up to 249 bytes and two codewords from
	// 250 bytes, so sample both sides of that boundary.
	{name: "length/249", data: sequence(249)},
	{name: "length/250", data: sequence(250)},
	{name: "length/251", data: sequence(251)},

	// A longer segment that still fits in one symbol.
	{name: "long/1000", data: sequence(1000)},

	// The largest single segment fills the 144x144 symbol exactly, without
	// padding.
	{name: "long/1555", data: sequence(1555)},
}

func sequence(n int) []byte {
	out := make([]byte, n)
	for i := range out {
		// Cover the whole byte range, including 0x00 and 0xFF.
		out[i] = byte(i * 7 % 256)
	}
	return out
}

func TestScanZXing(t *testing.T) {
	reader := lookupZXing(t)
	dir := t.TempDir()

	for _, tt := range scanTests {
		t.Run(tt.name, func(t *testing.T) {
			code, err := EncodeBinary(tt.data)
			if err != nil {
				t.Fatalf("EncodeBinary: %v", err)
			}
			if content := code.Content(); content != string(tt.data) {
				t.Errorf("Content() = %q, want %q", content, tt.data)
			}

			path := filepath.Join(dir, strings.ReplaceAll(tt.name, "/", "_")+".png")
			pngData, err := encodeScanPNG(code)
			if err != nil {
				t.Fatalf("encodeScanPNG: %v", err)
			}
			if err := os.WriteFile(path, pngData, 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := scanZXing(t, reader, path)
			if err == nil && !bytes.Equal(got, tt.data) {
				err = fmt.Errorf("decoded % x, want % x", got, tt.data)
			}
			if err != nil {
				t.Errorf("ZXingReader: %v (image: %s)", err, path)
			}
		})
	}
}

// encodeScanPNG scales code up by the given number of pixels per module, adds
// a quiet zone and returns it as a PNG. barcode.Scale centers the code in the
// target without growing it, so the quiet zone is added through the target
// size instead.
func encodeScanPNG(code barcode.Barcode) ([]byte, error) {
	const moduleWidth = 8
	const quietZone = 2 * moduleWidth

	b := code.Bounds()
	width := b.Dx()*moduleWidth + 2*quietZone
	height := b.Dy()*moduleWidth + 2*quietZone
	var background color.Color = color.White
	if c, ok := code.(barcode.BarcodeColor); ok {
		background = c.ColorScheme().Background
	}
	scaled, err := barcode.ScaleWithFill(code, width, height, background)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, scaled); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// scanZXing returns the raw bytes of the single Data Matrix symbol in path.
func scanZXing(t *testing.T, reader, path string) ([]byte, error) {
	t.Helper()

	// ZXingReader prints JSON for a symbol it finds, with Error set when the
	// symbol fails to decode.
	cmd := exec.Command(reader, "-formats", "DataMatrix", "-single", "-errors", "-json", path)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if s := strings.TrimSpace(stderr.String()); s != "" {
		t.Logf("ZXingReader: stderr: %s", s)
	}
	if len(stdout) == 0 && err != nil {
		return nil, err
	}
	if len(stdout) == 0 {
		return nil, errors.New("no symbol found")
	}

	var res struct {
		Format string   `json:"Format"`
		Bytes  hexBytes `json:"Bytes"`
		Error  string   `json:"Error"`
	}
	if err := json.Unmarshal(stdout, &res); err != nil {
		return nil, fmt.Errorf("parsing output: %v\n%s", err, stdout)
	}
	if res.Error != "" {
		return nil, errors.New(res.Error)
	}
	if res.Format != "Data Matrix" {
		return nil, fmt.Errorf("format = %q, want Data Matrix", res.Format)
	}
	return res.Bytes, nil
}

// hexBytes decodes space-separated hex, such as "50 44 46".
type hexBytes []byte

func (b *hexBytes) UnmarshalText(text []byte) error {
	decoded, err := hex.DecodeString(strings.ReplaceAll(string(text), " ", ""))
	if err != nil {
		return err
	}
	*b = decoded
	return nil
}

func lookupZXing(t *testing.T) string {
	t.Helper()
	if os.Getenv(scannersEnv) == "none" {
		t.Skipf("%s=none: scanner tests disabled", scannersEnv)
	}
	path, err := exec.LookPath("ZXingReader")
	if err != nil {
		t.Skipf("ZXingReader: not found in $PATH; install zxing-cpp to run this test")
	}
	t.Logf("ZXingReader: using %s", path)
	return path
}
