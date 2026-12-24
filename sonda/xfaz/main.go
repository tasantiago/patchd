// xfaz: faz na tela o que a pessoa faria. xfaz foto ARQ | clica X Y | digita TEXTO | tecla NOME
package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"strconv"

	"github.com/tasantiago/patchd/internal/x11"
)

func main() {
	x, err := x11.Dial(os.Getenv("DISPLAY"), os.Getenv("XAUTHORITY"))
	if err == nil {
		switch a := os.Args; a[1] {
		case "foto":
			var m image.Rectangle
			if m, err = x.Primary(); err == nil {
				var img *image.RGBA
				if img, err = x.Capture(m); err == nil {
					f, _ := os.Create(a[2])
					err = png.Encode(f, img)
					f.Close()
				}
			}
		case "clica":
			px, _ := strconv.Atoi(a[2])
			py, _ := strconv.Atoi(a[3])
			err = x.Click(image.Pt(px, py), x11.ButtonLeft, 1)
		case "digita":
			k := x.Keys()
			err = k.Type(a[2])
			_ = k.Restore()
		case "tecla":
			err = x.Keys().Press(map[string]x11.Keysym{"enter": x11.KeyReturn, "tab": x11.KeyTab, "left": x11.KeyLeft}[a[2]])
		}
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
