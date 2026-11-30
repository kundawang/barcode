package ean

import (
	"image/color"
	"strings"
	"testing"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/internal/imagetest"
)

const mainCode = "5901234123457"

// mainBits is the EAN-13 bit pattern of mainCode, identical to the one
// checked in Test_EncodeEAN.
const mainBits = "10100010110100111011001100100110111101001110101010110011011011001000010101110010011101000100101"

// expected add-on bit patterns, including the 9 module standard spacing.
const (
	gap12Bits = "000000000" + "1011" + "0011001" + "01" + "0010011"
	// 07 mod 4 = 3 -> parities G, G.
	gap07Bits = "000000000" + "1011" + "0100111" + "01" + "0010001"
	// 12345: weighted check digit 1 -> parities G, L, G, L, L.
	gap12345Bits = "000000000" + "10110110011010010011010100001010100011010110001"
	// 90000: weighted check digit 7 -> parities L, G, L, G, L.
	gap90000Bits = "000000000" + "10110001011010100111010001101010100111010001101"
)

func bitsOf(t *testing.T, code barcode.Barcode) string {
	t.Helper()
	var sb strings.Builder
	for x := 0; x < code.Bounds().Max.X; x++ {
		if code.At(x, 0) == color.Black {
			sb.WriteByte('1')
		} else {
			sb.WriteByte('0')
		}
	}
	return sb.String()
}

func Test_EncodeAddOn2(t *testing.T) {
	code, err := EncodeEAN13WithAddOn(mainCode, "12")
	if err != nil {
		t.Fatal(err)
	}
	if got := bitsOf(t, code); got != mainBits+gap12Bits {
		t.Fatalf("add-on 2 bit pattern mismatch:\n got %s\nwant %s", got, mainBits+gap12Bits)
	}
	// 95 main modules + 9 spacing + 20 add-on modules.
	if w := code.Bounds().Max.X; w != 95+9+20 {
		t.Errorf("width = %d, want %d", w, 95+9+20)
	}
	if code.Content() != mainCode {
		t.Errorf("content = %q, want %q", code.Content(), mainCode)
	}
	if code.CheckSum() != 7 {
		t.Errorf("checksum = %d, want 7", code.CheckSum())
	}
	if code.Metadata().CodeKind != barcode.TypeEAN13 || code.Metadata().Dimensions != 1 {
		t.Errorf("metadata = %+v, want EAN 13 / 1 dimension", code.Metadata())
	}
	if withAddOn, ok := code.(BarcodeWithAddOn); !ok || withAddOn.AddOn() != "12" {
		t.Errorf("AddOn() = %q, want %q", withAddOn.AddOn(), "12")
	}

	// The main symbol itself must be rendered unchanged.
	plain, err := Encode(mainCode)
	if err != nil {
		t.Fatal(err)
	}
	for x := 0; x < plain.Bounds().Max.X; x++ {
		if code.At(x, 0) != plain.At(x, 0) {
			t.Fatalf("main symbol changed at module %d", x)
		}
	}
	// The spacing must be empty.
	for x := 95; x < 104; x++ {
		if code.At(x, 0) != color.White {
			t.Fatalf("spacing module %d is not empty", x)
		}
	}
}

func Test_EncodeAddOn2OtherParity(t *testing.T) {
	// 07 mod 4 = 3 -> parities G, G.
	code, err := EncodeEAN13WithAddOn(mainCode, "07")
	if err != nil {
		t.Fatal(err)
	}
	if got := bitsOf(t, code); got != mainBits+gap07Bits {
		t.Fatalf("add-on 2 (GG parity) bit pattern mismatch:\n got %s\nwant %s", got, mainBits+gap07Bits)
	}
	if code.Bounds().Max.X != 95+9+20 {
		t.Errorf("width = %d, want %d", code.Bounds().Max.X, 95+9+20)
	}
}

func Test_EncodeAddOn5(t *testing.T) {
	cases := []struct {
		addOn    string
		wantBits string
	}{
		{"12345", mainBits + gap12345Bits},
		{"90000", mainBits + gap90000Bits},
	}
	for _, tc := range cases {
		t.Run(tc.addOn, func(t *testing.T) {
			code, err := EncodeEAN13WithAddOn(mainCode, tc.addOn)
			if err != nil {
				t.Fatal(err)
			}
			if got := bitsOf(t, code); got != tc.wantBits {
				t.Fatalf("add-on 5 bit pattern mismatch:\n got %s\nwant %s", got, tc.wantBits)
			}
			// 95 main modules + 9 spacing + 47 add-on modules.
			if w := code.Bounds().Max.X; w != 95+9+47 {
				t.Errorf("width = %d, want %d", w, 95+9+47)
			}
			if code.Content() != mainCode || code.CheckSum() != 7 {
				t.Errorf("content = %q checksum = %d, want %q / 7", code.Content(), code.CheckSum(), mainCode)
			}
			if withAddOn, ok := code.(BarcodeWithAddOn); !ok || withAddOn.AddOn() != tc.addOn {
				t.Errorf("AddOn() = %q, want %q", withAddOn.AddOn(), tc.addOn)
			}
		})
	}
}

func Test_EncodeAddOnShortMainCode(t *testing.T) {
	// The main code without its check digit is accepted and the check digit
	// is appended, exactly as Encode does.
	withAddOn, err := EncodeEAN13WithAddOn("590123412345", "12")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Encode("590123412345")
	if err != nil {
		t.Fatal(err)
	}
	if withAddOn.Content() != plain.Content() {
		t.Errorf("content = %q, want %q", withAddOn.Content(), plain.Content())
	}
	for x := 0; x < plain.Bounds().Max.X; x++ {
		if withAddOn.At(x, 0) != plain.At(x, 0) {
			t.Fatalf("main symbol changed at module %d", x)
		}
	}
}

func Test_EncodeAddOnErrors(t *testing.T) {
	cases := []struct {
		name  string
		code  string
		addOn string
	}{
		{"invalid main checksum", "5901234123450", "12"},
		{"non numeric main", "invalid", "12"},
		{"ean 8 main", "55123457", "12"},
		{"empty add-on", mainCode, ""},
		{"one digit add-on", mainCode, "1"},
		{"three digit add-on", mainCode, "123"},
		{"four digit add-on", mainCode, "1234"},
		{"six digit add-on", mainCode, "123456"},
		{"non numeric 2 digit add-on", mainCode, "1a"},
		{"non numeric 5 digit add-on", mainCode, "1234x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := EncodeEAN13WithAddOn(tc.code, tc.addOn); err == nil {
				t.Fatalf("EncodeEAN13WithAddOn(%q, %q) expected an error", tc.code, tc.addOn)
			}
			if _, err := EncodeEAN13WithAddOnColor(tc.code, tc.addOn, barcode.ColorScheme16); err == nil {
				t.Fatalf("EncodeEAN13WithAddOnColor(%q, %q) expected an error", tc.code, tc.addOn)
			}
		})
	}
}

func Test_EncodeAddOnColor(t *testing.T) {
	imagetest.Run(t, imagetest.Encoder{
		Encode: func() (barcode.Barcode, error) {
			return EncodeEAN13WithAddOn(mainCode, "12")
		},
		EncodeWithColor: func(s barcode.ColorScheme) (barcode.Barcode, error) {
			return EncodeEAN13WithAddOnColor(mainCode, "12", s)
		},
	})
}
