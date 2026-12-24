package userapp

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

func TestAtualizacoesDoSistemaNaCentral(t *testing.T) {
	busca := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	loja := lojaDeTeste(0)
	loja.Catalog.OS = &protocol.SelfServiceOSState{ScanAt: &busca, Total: 60, Waiting: 1, Updates: []protocol.SelfServiceOSUpdate{
		{Name: "firefox", Installed: "145.0", Target: "146.0", Exploited: true}, {Name: "<curl>", Target: "8.5.0-2ubuntu10.7"}}}
	c := &canal{loja: loja, pedido: localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: "criado", JobID: 77, Message: "Pedido aceito: 60 pacotes do sistema."}}}
	a := appDeTeste(c)
	pagina := func() string { t.Helper(); return get(a, a.base()).Body.String() }
	b := pagina()
	for _, quer := range []string{"<h2>Sistema</h2>", "Instalar atualizações do sistema (60)", `name="action" value="sistema"`, "60 atualizações aprovadas pela TI", "Uma corrige falha com exploração conhecida",
		"145.0 → <b>146.0</b>", "&lt;curl&gt;", "E mais 58.", "não reinicia sozinho",
		`<span class="cont" title="atualizações disponíveis">2</span>`} { // um programa, e as do sistema contam como uma
		if !strings.Contains(b, quer) {
			t.Errorf("faltou %q", quer)
		}
	}
	if r := post(a, a.base()+"pedir", url.Values{"action": {"sistema"}}, "http://127.0.0.1:5555"); r.Code != 303 || len(c.pedidos) != 1 || c.pedidos[0].Action != protocol.SelfServiceOS || c.pedidos[0].App != "" {
		t.Fatalf("pedido: %d %+v", r.Code, c.pedidos)
	}
	for nome, x := range map[string]struct {
		estado     protocol.SelfServiceOSState
		tem, falta string
	}{
		"em andamento": {protocol.SelfServiceOSState{Total: 3, JobID: 77}, "estão sendo instaladas", "Instalar atualizações"},
		"quebrado":     {protocol.SelfServiceOSState{Total: 3, Problem: "quebrado"}, "precisa de um conserto", "Instalar atualizações"},
		"esperam a TI": {protocol.SelfServiceOSState{Waiting: 2}, "2 atualizações do sistema aguardam", "O sistema está em dia"},
		"uma espera":   {protocol.SelfServiceOSState{Waiting: 1}, "Uma atualização do sistema aguarda", "O sistema está em dia"},
		"em dia":       {protocol.SelfServiceOSState{ScanAt: &busca}, "O sistema está em dia (busca de 24/12", "Instalar atualizações"},
	} {
		c.loja.Catalog.OS = &x.estado
		if b := pagina(); !strings.Contains(b, x.tem) || strings.Contains(b, x.falta) {
			t.Errorf("%s: faltou %q ou sobrou %q", nome, x.tem, x.falta)
		}
	}
	c.loja.Catalog.OS = nil // o Windows, o Mac, o servidor anterior
	if strings.Contains(pagina(), "<h2>Sistema</h2>") {
		t.Error("sem a seção")
	}
	if ti, tx := noticeText(Notice{Updates: []string{"Atualizações do sistema (60)"}}); ti != "Atualizações do sistema" || !strings.Contains(tx, "liberadas pela TI") {
		t.Errorf("aviso: %s / %s", ti, tx)
	}
}
