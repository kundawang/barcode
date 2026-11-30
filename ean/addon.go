package ean

import (
	"errors"
	"image"
	"image/color"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/utils"
)

// moduleGap is the standard number of empty modules between the EAN-13 main
// symbol and a 2 or 5 digit add-on (supplement) symbol.
const moduleGap = 9

// ean5ParityPatterns maps the EAN-5 check digit to the parity of the five
// encoded digits: true selects the even (G) pattern, false the odd (L) one.
var ean5ParityPatterns = [10][5]bool{
	{true, true, false, false, false}, // 0: GGLLL
	{true, false, true, false, false}, // 1: GLGLL
	{true, false, false, true, false}, // 2: GLLGL
	{true, false, false, false, true}, // 3: GLLLG
	{false, true, true, false, false}, // 4: LGGLL
	{false, false, true, true, false}, // 5: LLGGL
	{false, false, false, true, true}, // 6: LLLGG
	{false, true, false, true, false}, // 7: LGLGL
	{false, true, false, false, true}, // 8: LGLLG
	{false, false, true, false, true}, // 9: LLGLG
}

// eanAddOnCode wraps an EAN-13 barcode and appends a 2 or 5 digit add-on
// (supplement) symbol. The main symbol's content, checksum, kind and colors
// are kept; only the rendered bars gain the add-on and the standard spacing.
type eanAddOnCode struct {
	barcode.BarcodeIntCS
	bars  *utils.BitList
	addOn string
	color barcode.ColorScheme
}

var (
	_ image.PalettedImage  = (*eanAddOnCode)(nil)
	_ barcode.BarcodeColor = (*eanAddOnCode)(nil)
	_ BarcodeWithAddOn     = (*eanAddOnCode)(nil)
)

func (c *eanAddOnCode) Bounds() image.Rectangle {
	return image.Rect(0, 0, c.bars.Len(), 1)
}

func (c *eanAddOnCode) At(x, y int) color.Color {
	if c.bars.GetBit(x) {
		return c.color.Foreground
	}
	return c.color.Background
}

// ColorIndexAt implements [image.PalettedImage].
func (c *eanAddOnCode) ColorIndexAt(x, y int) uint8 {
	p, _ := c.color.Model.(color.Palette)
	return uint8(p.Index(c.At(x, y)))
}

func (c *eanAddOnCode) ColorScheme() barcode.ColorScheme {
	return c.color
}

// AddOn returns the 2 or 5 digit add-on content carried next to the EAN-13
// main symbol.
func (c *eanAddOnCode) AddOn() string {
	return c.addOn
}

// BarcodeWithAddOn is implemented by barcodes that carry an EAN add-on
// (supplement) next to their main symbol.
type BarcodeWithAddOn interface {
	barcode.Barcode
	// AddOn returns the 2 or 5 digit add-on content.
	AddOn() string
}

// encodeAddOn encodes a 2 or 5 digit add-on into its own bit list, starting
// with the add-on start pattern and applying the required parity rules.
func encodeAddOn(addOn string) (*utils.BitList, error) {
	for _, r := range addOn {
		if utils.RuneToInt(r) < 0 {
			return nil, errors.New("ean add-on must contain digits only")
		}
	}

	var parity []bool
	switch len(addOn) {
	case 2:
		// The two digit value modulo 4 selects the parity pattern, which is
		// encoded bit by bit in the parity of the two digits.
		value := utils.RuneToInt(rune(addOn[0]))*10 + utils.RuneToInt(rune(addOn[1]))
		pattern := value % 4
		parity = []bool{pattern&2 != 0, pattern&1 != 0}
	case 5:
		// GS1 weighted check digit: the five digits carry alternating
		// weights 3, 9, 3, 9, 3. The result selects the parity pattern.
		sum := 0
		for i, r := range addOn {
			weight := 3
			if i%2 == 1 {
				weight = 9
			}
			sum += utils.RuneToInt(r) * weight
		}
		parity = ean5ParityPatterns[sum%10][:]
	default:
		return nil, errors.New("ean add-on must be 2 or 5 digits long")
	}

	result := new(utils.BitList)
	// Add-on start guard pattern: bar, space, bar, bar.
	result.AddBit(true, false, true, true)

	for i, r := range addOn {
		if i > 0 {
			// Inter-character separator (space, bar, space). Its final space
			// overlaps the leading space of the next digit's L/G pattern, so
			// only two modules are emitted here.
			result.AddBit(false, true)
		}
		num := encoderTable[r]
		if parity[i] {
			result.AddBit(num.LeftEven...)
		} else {
			result.AddBit(num.LeftOdd...)
		}
	}
	return result, nil
}

// EncodeEAN13WithAddOn returns an EAN-13 barcode carrying a 2 or 5 digit
// add-on (supplement) to the right of the main symbol. The main code may be
// passed with or without its check digit, exactly as for Encode. The main
// symbol's checksum, content, kind, colors and the standard spacing are
// preserved.
func EncodeEAN13WithAddOn(code, addOn string) (barcode.BarcodeIntCS, error) {
	return EncodeEAN13WithAddOnColor(code, addOn, barcode.ColorScheme16)
}

// EncodeEAN13WithAddOnColor is the color-aware variant of
// EncodeEAN13WithAddOn.
func EncodeEAN13WithAddOnColor(code, addOn string, color barcode.ColorScheme) (barcode.BarcodeIntCS, error) {
	main, err := EncodeWithColor(code, color)
	if err != nil {
		return nil, err
	}
	if main.Metadata().CodeKind != barcode.TypeEAN13 {
		return nil, errors.New("ean add-ons can only be attached to an EAN-13 code")
	}

	addOnBits, err := encodeAddOn(addOn)
	if err != nil {
		return nil, err
	}

	bars := new(utils.BitList)
	for x := 0; x < main.Bounds().Max.X; x++ {
		bars.AddBit(main.At(x, 0) == color.Foreground)
	}
	for i := 0; i < moduleGap; i++ {
		bars.AddBit(false)
	}
	for i := 0; i < addOnBits.Len(); i++ {
		bars.AddBit(addOnBits.GetBit(i))
	}

	return &eanAddOnCode{
		BarcodeIntCS: main,
		bars:         bars,
		addOn:        addOn,
		color:        color,
	}, nil
}
