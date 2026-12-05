// Command uploader-icon renders the Chain Reaction guild icon (cr.danpiel.net) into the committed tray assets: the
// colour icon at 16 and 32 px, and black and white silhouettes at 36 px for the macOS menu bar. The state dot is
// added at run time (icons.go).
//
// Output is deterministic so re-running the command is a no-op.
//
// Usage: go run ./scripts/uploader-icon <logo.png> <tray-dir>
package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
)

func loadLogo(path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		log.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != b.Dy() {
		log.Fatalf("tray artwork must be square, got %v", b)
	}
	return img
}

// scale resizes the logo to size×size.
func scale(src image.Image, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst
}

// silhouette keeps the logo's shape in one colour, for monochrome menu bars.
func silhouette(img *image.NRGBA, c color.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(img.Bounds())
	for i := 0; i < len(img.Pix); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = c.R, c.G, c.B, img.Pix[i+3]
	}
	return out
}

func encode(img image.Image) []byte {
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	if err := encoder.Encode(&out, img); err != nil {
		panic(err)
	}
	return out.Bytes()
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: uploader-icon <logo.png> <tray-dir>")
	}
	logo := loadLogo(os.Args[1])
	trayDir := os.Args[2]
	outputs := map[string][]byte{
		"logo_black_36.png": encode(silhouette(scale(logo, 36), color.NRGBA{A: 255})),
		"logo_white_36.png": encode(silhouette(scale(logo, 36), color.NRGBA{R: 255, G: 255, B: 255, A: 255})),
		"logo_color_16.png": encode(scale(logo, 16)),
		"logo_color_32.png": encode(scale(logo, 32)),
	}
	for name, data := range outputs {
		if err := os.WriteFile(filepath.Join(trayDir, name), data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
