package datamatrix

import (
	"testing"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/internal/imagetest"
)

func TestImage(t *testing.T) {
	imagetest.Run(t, imagetest.Encoder{
		Encode: func() (barcode.Barcode, error) {
			return Encode("1234567890")
		},
		EncodeWithColor: func(s barcode.ColorScheme) (barcode.Barcode, error) {
			return EncodeWithColor("1234567890", s)
		},
	})
}

func TestBinaryImage(t *testing.T) {
	// Bytes above 127 and a zero byte, which the text path does not produce
	// from ASCII input.
	data := []byte{0x00, 0x80, 0xFF, 0x01, 0x7F}
	imagetest.Run(t, imagetest.Encoder{
		Encode: func() (barcode.Barcode, error) {
			return EncodeBinary(data)
		},
		EncodeWithColor: func(s barcode.ColorScheme) (barcode.Barcode, error) {
			return EncodeBinaryWithColor(data, s)
		},
	})
}
