package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEncodeDeterministicAndDecodable(t *testing.T) {
	t.Parallel()
	img := image.NewNRGBA(image.Rect(0, 0, 300, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 300; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), uint8(x ^ y), uint8(x + y)})
		}
	}
	a, b := encode(img), encode(img)
	require.True(t, bytes.Equal(a, b))

	got, err := png.Decode(bytes.NewReader(a))
	require.NoError(t, err)
	nrgba, ok := got.(*image.NRGBA)
	require.True(t, ok)
	require.Equal(t, img.Pix, nrgba.Pix)
}

func TestGuildIconScalesAndKeepsItsShape(t *testing.T) {
	t.Parallel()
	logo := loadLogo("../../branding/GuildIcon.png")
	for _, size := range []int{16, 32, 36} {
		img := scale(logo, size)
		require.Equal(t, image.Rect(0, 0, size, size), img.Bounds())
		center := img.NRGBAAt(size/2, size/2)
		require.NotZero(t, center.A, "the icon's middle is drawn at %d px", size)
	}
	mono := silhouette(scale(logo, 36), color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	opaque, clear := 0, 0
	for i := 3; i < len(mono.Pix); i += 4 {
		require.Equal(t, []uint8{255, 255, 255}, mono.Pix[i-3:i])
		switch mono.Pix[i] {
		case 255:
			opaque++
		case 0:
			clear++
		}
	}
	require.NotZero(t, opaque, "the silhouette has a body")
	require.NotZero(t, clear, "the silhouette keeps the round outline's transparent corners")
}
