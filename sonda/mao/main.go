// mao: fala com o tela-auxiliar como o agente fala, para testar à mão. mao [-modo ver|controlar] [-largura N] passo...
// passos: foto:arq, clique:x,y, direito:x,y, duplo:x,y, rola:n, texto:…, tecla:…, espera:ms, ritmo:segundos
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/telaremota"
)

func main() {
	modo := flag.String("modo", "controlar", "")
	largura := flag.Int("largura", 1280, "")
	exe := flag.String("exe", "/root/patchd-agent", "")
	flag.Parse()
	cmd := exec.Command(*exe, "tela-auxiliar", "-por", "Rui Lima", "-modo", *modo, "-ate", time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	cmd.Stderr = os.Stderr
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	t0 := time.Now()
	if err := cmd.Start(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	h := telaremota.NewHelperSource(in, out, func() error { _ = in.Close(); return cmd.Wait() })
	ctx := context.Background()
	diz := func(p string, err error) {
		if err != nil {
			fmt.Printf("%6d ms %s: ERRO %v\n", time.Since(t0).Milliseconds(), p, err)
			return
		}
		fmt.Printf("%6d ms %s\n", time.Since(t0).Milliseconds(), p)
	}
	var ultimo telaremota.Frame
	for _, p := range flag.Args() {
		tipo, arg, _ := strings.Cut(p, ":")
		xy := func() (x, y int) { a, b, _ := strings.Cut(arg, ","); x, _ = strconv.Atoi(a); y, _ = strconv.Atoi(b); return }
		switch tipo {
		case "foto":
			f, err := h.Frame(ctx, *largura)
			if err == nil && f.Changed {
				ultimo = f
			}
			if err == nil {
				err = os.WriteFile(arg, ultimo.JPEG, 0o644)
			}
			diz(fmt.Sprintf("%s mudou=%v %dx%d de %dx%d %d bytes", p, f.Changed, ultimo.W, ultimo.H, f.ScreenW, f.ScreenH, len(ultimo.JPEG)), err)
		case "clique", "direito", "duplo":
			x, y := xy()
			b := map[string]string{"clique": protocol.ScreenLeft, "direito": protocol.ScreenRight, "duplo": protocol.ScreenDouble}[tipo]
			diz(p, h.Input(ctx, protocol.ScreenInput{Kind: protocol.ScreenClick, X: x, Y: y, Button: b}))
		case "aviso": // clica no botão vermelho do aviso
			x, y, err := botaoVermelho(ultimo.JPEG)
			if err == nil {
				err = h.Input(ctx, protocol.ScreenInput{Kind: protocol.ScreenClick, X: x * ultimo.ScreenW / ultimo.W, Y: y * ultimo.ScreenH / ultimo.H, Button: protocol.ScreenLeft})
			}
			diz(fmt.Sprintf("aviso em %d,%d", x, y), err)
		case "rola":
			n, _ := strconv.Atoi(arg)
			diz(p, h.Input(ctx, protocol.ScreenInput{Kind: protocol.ScreenScroll, Delta: n}))
		case "texto":
			diz(p, h.Input(ctx, protocol.ScreenInput{Kind: protocol.ScreenText, Text: arg}))
		case "tecla":
			diz(p, h.Input(ctx, protocol.ScreenInput{Kind: protocol.ScreenKey, Key: arg}))
		case "espera":
			n, _ := strconv.Atoi(arg)
			time.Sleep(time.Duration(n) * time.Millisecond)
		case "ritmo":
			n, _ := strconv.Atoi(arg)
			var quadros, mudou int
			var pior time.Duration
			for fim := time.Now().Add(time.Duration(n) * time.Second); time.Now().Before(fim); {
				a := time.Now()
				f, err := h.Frame(ctx, *largura)
				if err != nil {
					diz(p, err)
					break
				}
				quadros++
				if f.Changed {
					mudou++
				}
				pior = max(pior, time.Since(a))
				time.Sleep(250*time.Millisecond - min(time.Since(a), 249*time.Millisecond))
			}
			diz(fmt.Sprintf("%s: %d capturas, %d mudaram, pior %d ms", p, quadros, mudou, pior.Milliseconds()), nil)
		}
	}
	diz("fim", h.Close())
}

func botaoVermelho(b []byte) (int, int, error) {
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return 0, 0, err
	}
	var x, y, n int
	for j := range img.Bounds().Dy() / 4 {
		for i := range img.Bounds().Dx() {
			if r, g, b, _ := img.At(i, j).RGBA(); r>>8 > 0x90 && r>>8 < 0xc8 && g>>8 < 0x50 && b>>8 < 0x60 && b>>8 > 0x20 {
				x, y, n = x+i, y+j, n+1
			}
		}
	}
	if n < 100 {
		return 0, 0, fmt.Errorf("o aviso não aparece (%d pontos)", n)
	}
	return x / n, y / n, nil
}
