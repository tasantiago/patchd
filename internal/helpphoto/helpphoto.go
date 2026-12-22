// Package helpphoto prepara e confere a foto da tela de um pedido de ajuda (docs/pedir-ajuda.md).
// A Central reduz a imagem antes de mandar; o servidor não confia nisso: abre a imagem inteira e
// grava outra, feita por ele, sem nada do arquivo que chegou além dos pontos.
package helpphoto

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // a pessoa pode escolher um PNG

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/telaremota"
)

const (
	// maxSide: o maior lado da foto que vai ao servidor (texto de uma tela inteira ainda legível).
	maxSide = 1600
	// maxPixels: o arquivo escolhido pela pessoa; acima disso, abrir a imagem pesaria na máquina.
	maxPixels = 24_000_000
	// serverSide: o servidor não abre imagem maior que isto.
	serverSide = 2000
)

// Erros para a pessoa ler.
var (
	ErrNotImage = errors.New("o arquivo não é uma imagem PNG ou JPEG")
	ErrTooLarge = errors.New("a imagem é grande demais")
)

// FromFile reduz a imagem que a pessoa escolheu.
func FromFile(b []byte) ([]byte, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	switch {
	case err != nil || c.Width <= 0 || c.Height <= 0:
		return nil, ErrNotImage
	case c.Width > maxPixels/c.Height:
		return nil, ErrTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, ErrNotImage
	}
	return FromImage(img)
}

// FromImage reduz a captura e devolve o JPEG, até protocol.MaxHelpPhoto.
func FromImage(img image.Image) ([]byte, error) {
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil, ErrNotImage
	}
	src, ok := img.(*image.RGBA)
	if !ok || b.Min != (image.Point{}) {
		src = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(src, src.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src) // o transparente vira branco
		draw.Draw(src, src.Bounds(), img, b.Min, draw.Over)
	}
	w := b.Dx()
	if m := max(b.Dx(), b.Dy()); m > maxSide {
		w = max(b.Dx()*maxSide/m, 1)
	}
	src = telaremota.Scale(src, w)
	for {
		for q := 80; q >= 40; q -= 20 {
			out, err := encode(src, q)
			if err != nil || len(out) <= protocol.MaxHelpPhoto {
				return out, err
			}
		}
		if w = w * 3 / 4; w < 100 {
			return nil, ErrTooLarge
		}
		src = telaremota.Scale(src, w)
	}
}

func encode(img image.Image, q int) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q})
	return buf.Bytes(), err
}

// Photo é a imagem que o servidor grava.
type Photo struct {
	JPEG []byte
	W, H int
}

// Check abre a imagem que chegou e devolve a que o servidor grava.
func Check(b []byte) (Photo, error) {
	if len(b) > protocol.MaxHelpPhoto {
		return Photo{}, ErrTooLarge
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	switch {
	case err != nil || c.Width <= 0 || c.Height <= 0:
		return Photo{}, ErrNotImage
	case c.Width > serverSide || c.Height > serverSide:
		return Photo{}, ErrTooLarge
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return Photo{}, ErrNotImage
	}
	out, err := encode(img, 80)
	return Photo{JPEG: out, W: c.Width, H: c.Height}, err
}
