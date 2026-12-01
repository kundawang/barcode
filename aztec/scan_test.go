//go:build go1.26

package aztec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boombuler/barcode"
)

// Scan tests render each fixture to a PNG and decode it with an external
// scanner to check that a reader recovers the value from the symbol.
//
// The BARCODE_SCANNERS environment variable configures which scanners are
// used by tests.
//
//   - auto (default): uses all scanners; skips uninstalled or old versions
//   - all: uses all known scanners; fails on uninstalled or old versions
//   - none: use no scanners; skips all scanner tests
//
// Alternatively, a comma-separated list of scanners can be provided from the
// following list:
//
//   - zxing: scans with ZXingReader from the zxing-cpp project.
//
// Skipped scanners report the reason when running tests with verbose output.
const scannersEnv = "BARCODE_SCANNERS"

// knownScanners lists the names accepted in BARCODE_SCANNERS.
var knownScanners = []string{"zxing"}

var runeScanTests = []int{
	// The four worked examples of ISO/IEC 24778:2008 Figure A.1.
	0, 25, 125, 255,
	// Values around each 4-bit word boundary and the extremes.
	1, 15, 16, 31, 32, 63, 64, 127, 128, 191, 192, 224, 254,
}

func TestScanZXing(t *testing.T) {
	reader := lookupZXing(t)
	artifacts := t.ArtifactDir()

	for _, value := range runeScanTests {
		t.Run(fmt.Sprintf("%03d", value), func(t *testing.T) {
			code, err := EncodeRune(value)
			if err != nil {
				t.Fatalf("EncodeRune(%d): %v", value, err)
			}

			pngData, err := encodeScanPNG(code)
			if err != nil {
				t.Fatalf("encodeScanPNG: %v", err)
			}
			pngPath := filepath.Join(artifacts, fmt.Sprintf("%03d.png", value))
			if err := os.WriteFile(pngPath, pngData, 0o644); err != nil {
				t.Fatal(err)
			}

			got, err := scanZXing(t, reader, pngPath)
			if want := fmt.Sprintf("%03d", value); err == nil && got != want {
				err = fmt.Errorf("decoded %q, want %q", got, want)
			}
			if err != nil {
				t.Errorf("ZXingReader: %v (image: %s)", err, pngPath)
			}
		})
	}
}

// encodeScanPNG scales code up to the given pixels per module, adds a quiet
// zone and returns it as a PNG. barcode.Scale centers the code in the target
// without growing it, so the quiet zone is added through the target size.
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

// scanZXing returns the text of the single Aztec Rune in path.
func scanZXing(t *testing.T, reader, path string) (string, error) {
	t.Helper()

	// ZXingReader prints JSON for a symbol it finds, with Error set when the
	// symbol fails to decode. Otherwise stdout is empty, and the exit status
	// and stderr say why.
	cmd := exec.Command(reader, "-formats", "AztecRune", "-single", "-errors", "-json", path)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	if s := strings.TrimSpace(stderr.String()); s != "" {
		t.Logf("ZXingReader: stderr: %s", s)
	}
	if len(stdout) == 0 && err != nil {
		return "", err
	}
	if len(stdout) == 0 {
		return "", errors.New("no symbol found")
	}

	var res zxingResult
	if err := json.Unmarshal(stdout, &res); err != nil {
		return "", fmt.Errorf("parsing output: %v\n%s", err, stdout)
	}
	if res.Error != "" {
		return "", errors.New(res.Error)
	}
	if res.Format != "Aztec" {
		return "", fmt.Errorf("format = %q, want Aztec", res.Format)
	}
	return res.Text, nil
}

// zxingResult holds the fields of ZXingReader -json output.
type zxingResult struct {
	Format string `json:"Format"`
	Text   string `json:"Text"`
	Error  string `json:"Error"`
}

func lookupZXing(t *testing.T) string {
	t.Helper()
	scanner := barcodeScanners(t)["zxing"]
	if !scanner.Enabled {
		t.Skipf("%s: zxing not listed", scannersEnv)
	}
	unavailable := t.Skipf
	if scanner.Required {
		unavailable = t.Fatalf
	}

	path, err := exec.LookPath("ZXingReader")
	if err != nil {
		unavailable("ZXingReader: not found in $PATH")
	}
	out, err := exec.Command(path, "-version").Output()
	if err != nil {
		unavailable("ZXingReader: -version: %v", err)
	}
	version, err := parseZXingVersion(string(out))
	if err != nil {
		unavailable("ZXingReader: -version: %v", err)
	}
	t.Logf("ZXingReader: using %s, version %v", path, version)

	// Aztec Rune reading needs zxing-cpp 3.2.0 or later.
	minVersion := scannerVersion{3, 2, 0}
	if compareVersions(version, minVersion) < 0 {
		unavailable("ZXingReader: version %v is older than the minimum %v", version, minVersion)
	}
	return path
}

type scannerOptions struct {
	Enabled  bool
	Required bool
}

type scannerSet map[string]scannerOptions

var scannerUsage = "want auto, all, none or a comma-separated list of: " +
	strings.Join(knownScanners, ", ")

func barcodeScanners(t *testing.T) scannerSet {
	t.Helper()
	v, set := os.LookupEnv(scannersEnv)
	if !set {
		v = "auto"
	}

	scanners := make(scannerSet)
	switch v {
	case "auto", "all":
		for _, name := range knownScanners {
			scanners[name] = scannerOptions{Enabled: true, Required: v == "all"}
		}
		return scanners
	case "none":
		return nil
	}

	for name := range strings.SplitSeq(v, ",") {
		name = strings.TrimSpace(name)
		if len(name) == 0 {
			t.Fatalf("%s: empty scanner name in %q; %s", scannersEnv, v, scannerUsage)
		}
		if !slices.Contains(knownScanners, name) {
			t.Fatalf("%s: unknown scanner %q in %q; %s", scannersEnv, name, v, scannerUsage)
		}
		scanners[name] = scannerOptions{Enabled: true, Required: true}
	}
	return scanners
}

// scannerVersion is a major.minor.patch version.
type scannerVersion [3]int

func (v scannerVersion) String() string {
	return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
}

func parseZXingVersion(s string) (scannerVersion, error) {
	var v scannerVersion
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "ZXingReader version %d.%d.%d", &v[0], &v[1], &v[2]); err != nil {
		return scannerVersion{}, fmt.Errorf("want \"ZXingReader version X.Y.Z\", got %q", strings.TrimSpace(s))
	}
	return v, nil
}

func compareVersions(a, b scannerVersion) int {
	for i := range a {
		switch {
		case a[i] < b[i]:
			return -1
		case a[i] > b[i]:
			return 1
		}
	}
	return 0
}
