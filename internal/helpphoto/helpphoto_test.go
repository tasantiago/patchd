package helpphoto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func ruido(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(r.Uint32())
	}
	return img
}

// O pior caso (só ruído) cabe no limite, e o servidor aceita o que a Central prepara.
func TestFotoCabeEPassa(t *testing.T) {
	for _, c := range []struct{ w, h, quer int }{{3840, 2160, maxSide}, {1080, 2400, 720}, {1280, 720, 1280}, {40, 30, 40}} {
		b, err := FromImage(ruido(c.w, c.h))
		if err != nil || len(b) > protocol.MaxHelpPhoto {
			t.Fatalf("%dx%d: %d bytes %v", c.w, c.h, len(b), err)
		}
		p, err := Check(b)
		if err != nil || p.W > c.quer || p.W < 40 || len(p.JPEG) == 0 {
			t.Errorf("%dx%d virou %dx%d: %v", c.w, c.h, p.W, p.H, err)
		}
		if got, want := float64(p.W)/float64(p.H), float64(c.w)/float64(c.h); got/want > 1.05 || got/want < 0.95 {
			t.Errorf("%dx%d perdeu a proporção: %dx%d", c.w, c.h, p.W, p.H)
		}
	}
}

func TestArquivoDaPessoa(t *testing.T) {
	var b bytes.Buffer
	img := image.NewNRGBA(image.Rect(5, 5, 105, 55)) // transparente, e fora da origem
	img.Set(5, 5, color.NRGBA{A: 255})
	_ = png.Encode(&b, img)
	out, err := FromFile(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	j, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil || j.Bounds().Dx() != 100 || j.Bounds().Dy() != 50 {
		t.Fatalf("%v %v", j.Bounds(), err)
	}
	if r, _, _, _ := j.At(80, 40).RGBA(); r < 0xf000 {
		t.Error("o transparente vira branco, não preto")
	}
	for _, ruim := range [][]byte{nil, []byte("GIF89a"), []byte("<svg/>"), b.Bytes()[:40]} {
		if _, err := FromFile(ruim); !errors.Is(err, ErrNotImage) {
			t.Errorf("%q: %v", ruim, err)
		}
	}
	// Uma imagem minúscula que diz ter 60000 x 60000 pontos não é aberta.
	bomba := bytes.Clone(b.Bytes())
	binary.BigEndian.PutUint32(bomba[16:], 60000)
	binary.BigEndian.PutUint32(bomba[20:], 60000)
	if _, err := FromFile(bomba); err == nil {
		t.Error("imagem enorme")
	}
}

// O servidor grava outra imagem: o que vier escondido no arquivo não passa.
func TestServidorRefazAImagem(t *testing.T) {
	b, err := FromImage(ruido(64, 64))
	if err != nil {
		t.Fatal(err)
	}
	com := append(append(bytes.Clone(b[:2]), 0xff, 0xfe, 0, 9), append([]byte("segredo"), b[2:]...)...) // um comentário no JPEG
	com = append(com, "<script>alert(1)</script>"...)
	p, err := Check(com)
	if err != nil || bytes.Contains(p.JPEG, []byte("segredo")) || bytes.Contains(p.JPEG, []byte("script")) {
		t.Errorf("sobrou algo do arquivo: %v", err)
	}
	var g bytes.Buffer
	_ = jpeg.Encode(&g, image.NewGray(image.Rect(0, 0, 3000, 10)), nil)
	if _, err := Check(g.Bytes()); !errors.Is(err, ErrTooLarge) {
		t.Errorf("larga demais: %v", err)
	}
	if _, err := Check(make([]byte, protocol.MaxHelpPhoto+1)); !errors.Is(err, ErrTooLarge) {
		t.Error("pesada demais")
	}
	if _, err := Check(b[:len(b)/2]); err == nil {
		t.Error("cortada no meio")
	}
}

func FuzzCheck(f *testing.F) {
	b, _ := FromImage(ruido(16, 16))
	f.Add(b)
	f.Add([]byte("\xff\xd8\xff"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if p, err := Check(b); err == nil {
			if _, err := jpeg.Decode(bytes.NewReader(p.JPEG)); err != nil {
				t.Fatal(err)
			}
		}
	})
}
