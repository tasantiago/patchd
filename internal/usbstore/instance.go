package usbstore

import "strings"

// O que o Registro do Windows diz de cada disco ligado, lido em todo sistema para testar.

// splitInstance separa "USBSTOR\Disk&Ven_Kingston&Prod_DataTraveler_3.0&Rev_PMAP\E0D55EA5&0" em modelo e
// número de série.
func splitInstance(path string) (enum, model, serial string, ok bool) {
	p := strings.Split(path, `\`)
	if len(p) != 3 || p[1] == "" || p[2] == "" {
		return "", "", "", false
	}
	return strings.ToUpper(p[0]), p[1], cleanSerial(p[2]), true
}

// cleanSerial tira o que o Windows põe em volta do número de série. Com um & na segunda posição, o
// número é inventado pelo Windows (o aparelho não tem um): não serve para reconhecê-lo noutro computador.
func cleanSerial(s string) string {
	if len(s) > 1 && s[1] == '&' {
		return ""
	}
	if i := strings.LastIndexByte(s, '&'); i > 0 {
		s = s[:i]
	}
	return s
}

// modelName: "Disk&Ven_Kingston&Prod_DataTraveler_3.0&Rev_PMAP" vira "Kingston DataTraveler 3.0".
func modelName(model string) string {
	var ven, prod string
	for _, f := range strings.Split(model, "&") {
		if v, ok := strings.CutPrefix(f, "Ven_"); ok {
			ven = v
		}
		if v, ok := strings.CutPrefix(f, "Prod_"); ok {
			prod = v
		}
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(ven+" "+prod, "_", " ")), " ")
}

// friendly: o nome que o Windows mostra, sem o sufixo dele.
func friendly(s string) string {
	return strings.TrimSpace(strings.TrimSuffix(s, " USB Device"))
}
