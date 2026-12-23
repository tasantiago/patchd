// Sonda temporária: quantos programas do Installomator se acham no Homebrew pelo nome do aplicativo.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tasantiago/patchd/internal/installomator"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

func main() {
	fs, _ := filepath.Glob(os.Args[1] + "/*.sh")
	b, err := os.ReadFile(fs[0])
	if err != nil {
		panic(err)
	}
	c := thirdparty.NewClient("patchd-sonda")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	labels := installomator.Labels(b)
	seen := map[string]bool{}
	n, same, other, none, bad := 0, 0, 0, 0, 0
	for i, l := range labels {
		if i%14 != 3 || seen[l.App] {
			continue
		}
		seen[l.App] = true
		n++
		res := "nenhum"
		for _, t := range thirdparty.CaskTokens(l.App, l.ID) {
			k, err := c.Cask(ctx, t)
			if errors.Is(err, thirdparty.ErrNoCask) {
				continue
			}
			if err != nil {
				res = "ERRO " + err.Error()
				bad++
				break
			}
			if k.Installs(l.App) {
				res = "certo " + t + " " + k.Version
				break
			}
			res = fmt.Sprintf("outro %s %v", t, k.Apps)
		}
		switch res[:5] {
		case "certo":
			same++
		case "outro":
			other++
		case "nenhu":
			none++
		}
		fmt.Printf("  %-34s %-26s %s\n", l.App, l.ID, res)
	}
	fmt.Printf("amostra %d de %d rótulos: %d certos, %d sem certeza, %d não achados, %d com erro\n", n, len(labels), same, other, none, bad)
}
