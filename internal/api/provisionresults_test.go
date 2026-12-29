package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// Que imagem deu certo em que modelo: a conta sai das fichas, e a autorização avisa quando a imagem já falhou naquele modelo, ou nunca foi entregue nele.
func TestResultadosPorModelo(t *testing.T) {
	ctx := context.Background()
	agora := time.Now().UTC()
	h, st, _ := ambientePaginas(t, api.WithClock(func() time.Time { return agora }))
	parqueDeProvisionamento(t, st)
	n := navegador{t, h}
	const res = "/painel/provisionamento/resultados"
	n.tem("vazio", n.ver(sessaoTeste, res), "Nenhuma instalação terminou ainda", "Nenhuma ficha neste período")

	ficha := func(maquina, tombo, serie string) (string, int64) {
		p := n.fichaPronta(url.Values{"maquina": {maquina}, "tombo": {tombo}, "serie": {serie}, "nome": {maquina}, "predio": {"PREDIO SEDE"}})
		l, _ := st.ProvisionOrders(ctx, store.ProvisionFilter{Hostname: maquina, Open: true})
		if len(l) != 1 {
			t.Fatalf("fichas abertas de %s: %d", maquina, len(l))
		}
		return p, l[0].ID
	}
	sinal := func(id int64, etapa string) {
		tok := identity.Hash("pen drive de teste")
		if _, err := st.CreateProvisionToken(ctx, id, tok, "t", agora.Add(time.Hour), 1); err != nil {
			t.Fatal(err)
		}
		if _, _, ok, err := st.StageProvisionOrder(ctx, tok, provision.Signal{Stage: etapa}, agora); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	libera := url.Values{"confirma": {"41200"}, "prazo": {"3"}, "ciente": {"sim"}}

	// Começou, falhou e foi cancelada: é falha. A cancelada sem começar fica fora da conta.
	p, id := ficha("PC-041200", "41200", "ABC1200")
	n.autoriza(sessaoAdmin, p, libera)
	sinal(id, provision.StageFailed)
	n.manda(sessaoAdmin, p+"/cancelar", url.Values{"nota": {"o instalador parou"}})
	p, _ = ficha("PC-041201", "41201", "ABC1201")
	n.tem("a autorização avisa", n.ver(sessaoAdmin, p), "Imagem neste modelo", "já falhou neste modelo (Fabricante Modelo 1)", res)
	n.manda(sessaoAdmin, p+"/cancelar", url.Values{"nota": {"desistiram"}})
	n.tem("só falha", n.ver(sessaoTeste, res), "0% deram certo", "1 cancelada e 0 em andamento", "só falhou", "Fabricante Modelo 1", "parou com erro 1 vez")

	// Entregue: a taxa vira metade, e a autorização seguinte não avisa mais.
	p, id = ficha("PC-041200", "41200", "ABC1200")
	n.autoriza(sessaoAdmin, p, libera)
	if ok, err := st.ArriveProvisionOrder(ctx, id, "PC-041200", "", "", agora); !ok || err != nil {
		t.Fatal(ok, err)
	}
	l, err := st.ProvisionOrders(ctx, store.ProvisionFilter{ID: id})
	if err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	if ok, err := st.DeliverProvisionOrder(ctx, l[0], provision.Delivery{At: agora, By: "ana", To: "bia", Model: "Fabricante Modelo 1"}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	n.tem("metade", n.ver(sessaoTeste, res), "50% deram certo", "nem sempre", "entregue com a revisão 1", "PREDIO SEDE")
	p, _ = ficha("PC-041201", "41201", "ABC1201")
	if b := n.ver(sessaoAdmin, p); strings.Contains(b, "Imagem neste modelo") {
		t.Error("já entregue neste modelo, e a autorização ainda avisa")
	}
	// Em outro modelo, a imagem já provada ainda não foi vista: diz, sem exigir nada.
	if _, err := st.SaveInventory(ctx, "PC-041209", protocol.InventoryReport{SchemaVersion: 1, Hash: "h9", OS: protocol.OSInfo{Family: "windows", Name: "Windows 10 Pro", Hostname: "PC-041209"},
		Hardware: &protocol.Hardware{Manufacturer: "Outro", Model: "Modelo 9", SerialNumber: "ABC1209"}}); err != nil {
		t.Fatal(err)
	}
	p, _ = ficha("PC-041209", "41209", "ABC1209")
	n.tem("primeira vez no modelo", n.ver(sessaoAdmin, p), "ainda não neste (Outro Modelo 9)")

	n.tem("outro prédio", n.ver(sessaoTeste, res+"?predio=FORUM"), "Nenhuma ficha neste período")
	agora = agora.Add(40 * 24 * time.Hour)
	if err := st.CreatePanelSession(ctx, identity.Hash(sessaoN1), panel.Session{Username: "ana.souza", Role: panel.RoleRead, Source: panel.SourceLocal, CreatedAt: agora, LastSeenAt: agora, ExpiresAt: agora.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	n.tem("fora do período, só as abertas", n.ver(sessaoN1, res+"?dias=30"), "Nenhuma instalação terminou ainda", "2 em andamento", "sem prova")
	r := pagina(h, "GET", res+".csv", sessaoN1, nil)
	if c := r.Body.String(); r.Code != http.StatusOK || !strings.Contains(c, "sucesso_por_cento") || !strings.Contains(c, "50") || !strings.Contains(c, "Fabricante Modelo 1") {
		t.Errorf("planilha: %d %s", r.Code, c)
	}
}
