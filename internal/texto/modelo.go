package texto

import "strings"

// Model junta o fabricante e o modelo sem repetir o nome: a HP e outros já o põem no modelo ("HP ProDesk 600 G5"), e a tela mostrava "HP HP ProDesk 600 G5".
func Model(maker, model string) string {
	maker, model = strings.TrimSpace(maker), strings.TrimSpace(model)
	if maker == "" || model == "" {
		return maker + model
	}
	brand := strings.Fields(maker)[0]
	if strings.EqualFold(brand, "Hewlett-Packard") {
		brand = "HP"
	}
	if first := strings.Fields(model)[0]; strings.EqualFold(first, brand) {
		return model
	}
	return maker + " " + model
}
