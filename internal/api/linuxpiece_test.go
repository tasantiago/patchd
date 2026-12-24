package api_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Sem o nftables ou o sudo, o cartão do Linux diz o que falta e traz o botão que instala, só para quem pode apertar.
func TestFaltaUmProgramaNoLinux(t *testing.T) {
	h, st := ambienteLinux(t)
	const maq = "/painel/maquinas/" + linuxTeste
	cartao := func(sessao, id string) string {
		_, b, ok := strings.Cut(pagina(h, "GET", maq+"?aba=seguranca", sessao, nil).Body.String(), `<div class="card" id="`+id+`">`)
		if !ok {
			return ""
		}
		b, _, _ = strings.Cut(b, `<div class="card"`)
		return b
	}
	for id, programa := range map[string]string{"isolar": "nftables", "admin-tempo": "sudo"} {
		b := cartao(sessaoAdmin, id)
		for _, quer := range []string{"falta o " + programa + ", o programa que", `name="origem" value="apt"`, `name="pacote" value="` + programa + `"`, "Instalar o " + programa + "</button>"} {
			if !strings.Contains(b, quer) {
				t.Errorf("%s: faltou %q em %s", id, quer, b)
			}
		}
		if b := cartao(sessaoN1, id) + cartao(sessaoTeste, id); b != "" {
			t.Errorf("%s: aparece para quem não pode: %s", id, b)
		}
		p := pedidoDoJob(t, st, local(pagina(h, "POST", maq+"/software/instalar", sessaoAdmin, url.Values{"origem": {"apt"}, "pacote": {programa}})))
		if len(p.Apt) != 1 || p.Apt[0] != programa {
			t.Errorf("%s: %+v", id, p)
		}
		if b := cartao(sessaoAdmin, id); !strings.Contains(b, "A instalação já foi pedida") || strings.Contains(b, "<button") {
			t.Errorf("%s, já pedido: %s", id, b)
		}
	}
	// Com o programa, o cartão de sempre; com o agente anterior, que não diz, nenhum.
	for _, caps := range [][]string{{protocol.CapabilityJobs, protocol.CapabilityLinuxInstall, protocol.CapabilityIsolate, protocol.CapabilityTempAdmin}, {protocol.CapabilityJobs}} {
		if err := st.SetMachineCapabilities(t.Context(), linuxTeste, caps); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"isolar", "admin-tempo"} {
			if b := cartao(sessaoAdmin, id); strings.Contains(b, "Indisponível") || (b != "") != (len(caps) > 1) {
				t.Errorf("%v, %s: %s", caps, id, b)
			}
		}
	}
}
