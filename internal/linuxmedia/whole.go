package linuxmedia

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
)

// A conferência dos arquivos do pen drive: uma cópia pela metade, ou uma resposta mudada à mão, só apareceria com o disco já apagado. A lista vai no pacote, com o
// SHA-256 de cada arquivo. Ela protege do engano, e não de quem trocasse os arquivos e também a lista.

const (
	wholeScript = "inteiro.sh"
	wholeList   = "conferencia.txt"
)

const checkWhole = `#!/bin/sh
# Confere se os arquivos deste pacote chegaram inteiros ao pen drive, antes de tocar no disco.
{{COMUM}}A=$(dirname "$0"); RUIM=
command -v sha256sum >/dev/null 2>&1 || exit 0
[ -s "$A/` + wholeList + `" ] || RUIM=` + folder + `/` + wholeList + `
while read -r H F; do
  [ -z "$F" ] || [ "$(sha256sum < "$A/../$F" 2>/dev/null | cut -d' ' -f1)" = "$H" ] || RUIM="$RUIM $F"
done < "$A/` + wholeList + `"
[ -n "$RUIM" ] || exit 0
RUIM=$(echo $RUIM | cut -c1-150)
MOTIVO="arquivos do pen drive: $RUIM" sh "$A/sinal.sh" parou "$(cat /sys/class/dmi/id/product_serial 2>/dev/null)" >/dev/null 2>&1
para "O PEN DRIVE NAO ESTA COMO SAIU DO PAINEL." "Falta, ou mudou: $RUIM. Copie os arquivos de novo. O que se quer diferente muda-se na imagem, no painel."
`

// list é a dos arquivos do pacote. O LEIA-ME fica de fora: ele é para as pessoas.
func list(files []file) string {
	var l []string
	for _, f := range files {
		if f.name != folder+"/LEIA-ME.txt" {
			l = append(l, fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(f.data)), f.name))
		}
	}
	slices.Sort(l)
	return strings.Join(l, "")
}
