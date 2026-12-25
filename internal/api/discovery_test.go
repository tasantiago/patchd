package api_test

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// espera a varredura em segundo plano terminar (o dialer falso é instantâneo).
func esperaVarredura(t *testing.T, st *store.Memory) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if runs, _ := st.DiscoveryRuns(context.Background(), 1); len(runs) > 0 && runs[0].FinishedAt != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a varredura não terminou")
}

// Aula 23.7: cadastrar faixas, varrer (dialer falso) e ver os hosts sem agente com o comando
// de instalação; o que casa com o inventário (por IP ou por nome) fica de fora. Dados fictícios.
func TestDescoberta(t *testing.T) {
	// Falso: .10 é Windows (445/3389), .20 Windows, .30 SSH; .50 também Windows mas é o IP de
	// uma máquina do inventário; .60 era de uma que se calou há dez dias; o resto (.40) morto.
	dial := func(_ context.Context, ip netip.Addr, port int) bool {
		switch ip.As4()[3] {
		case 10, 20, 50, 60:
			return port == 445 || port == 3389
		case 30:
			return port == 22
		}
		return false
	}
	// Reverse-DNS falso: .20 resolve para um nome que existe no inventário (casa por nome);
	// os outros não resolvem.
	lookup := func(_ context.Context, ip string) string {
		if strings.HasSuffix(ip, ".20") {
			return "nb-exemplo.orgao.exemplo"
		}
		return ""
	}
	h, st, log := ambientePaginas(t, api.WithNetDial(dial), api.WithNetLookup(lookup),
		api.WithPublicURL("https://patchd.exemplo"))
	ctx := context.Background()

	// Inventário: uma máquina com o IP 192.0.2.50 (casa por IP) e outra com o hostname
	// nb-exemplo (casa por nome com o reverse-DNS do .20).
	mustInv := func(id, host, ip string) {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, CollectedAt: time.Now().UTC(),
			OS: protocol.OSInfo{Family: "windows", Hostname: host}}); err != nil {
			t.Fatal(err)
		}
		if ip != "" {
			if err := st.SaveHostState(ctx, id, &protocol.MachineState{CollectedAt: time.Now().UTC(),
				Interfaces: []protocol.NetInterface{{Name: "eth0", Up: true, IPv4: []string{ip + "/24"}}}}, "198.51.100.9"); err != nil {
				t.Fatal(err)
			}
		}
	}
	mustInv("maq-50", "pc-com-agente", "192.0.2.50")
	mustInv("maq-nb", "nb-exemplo", "")
	st.SetClock(func() time.Time { return time.Now().UTC().AddDate(0, 0, -10) })
	mustInv("maq-60", "pc-desligado", "192.0.2.60")
	st.SetClock(time.Now)

	// Só admin.
	if r := pagina(h, "POST", "/painel/descoberta/faixas", sessaoTeste, url.Values{"faixa": {"192.0.2.0/24"}}); r.Code != http.StatusForbidden {
		t.Fatalf("leitura cadastra faixa: %d", r.Code)
	}
	// Faixa inválida é recusada.
	if l := local(pagina(h, "POST", "/painel/descoberta/faixas", sessaoAdmin, url.Values{"faixa": {"10.0.0.0/8"}})); !strings.Contains(l, "erro=faixa") {
		t.Errorf("faixa grande: %s", l)
	}
	// Cadastra duas; uma fica desligada e não é varrida.
	if l := local(pagina(h, "POST", "/painel/descoberta/faixas", sessaoAdmin, url.Values{"faixa": {"192.0.2.0/24"}, "nota": {"prédio-exemplo"}})); !strings.Contains(l, "faixa=") {
		t.Fatalf("cadastro: %s", l)
	}
	pagina(h, "POST", "/painel/descoberta/faixas", sessaoAdmin, url.Values{"faixa": {"203.0.113.0/24"}})
	// Repetida é recusada.
	if l := local(pagina(h, "POST", "/painel/descoberta/faixas", sessaoAdmin, url.Values{"faixa": {"192.0.2.0/24"}})); !strings.Contains(l, "erro=repetida") {
		t.Errorf("repetida: %s", l)
	}
	rngs, _ := st.DiscoveryRanges(ctx)
	if len(rngs) != 2 {
		t.Fatalf("faixas: %+v", rngs)
	}
	// Desliga a 203.0.113.0/24 (lá o .50 morreria de toda forma, mas garante que desligada não varre).
	var id203 int64
	for _, d := range rngs {
		if d.Spec == "203.0.113.0/24" {
			id203 = d.ID
		}
	}
	pagina(h, "POST", "/painel/descoberta/faixas/"+itoa(id203)+"/desligar", sessaoAdmin, url.Values{})

	// Varre. Em segundo plano; espera terminar.
	if l := local(pagina(h, "POST", "/painel/descoberta/varrer", sessaoAdmin, url.Values{})); !strings.Contains(l, "iniciada=1") {
		t.Fatalf("varrer: %s", l)
	}
	esperaVarredura(t, st)
	// A execução é gravada um instante antes de a varredura sair de "em andamento" na memória;
	// nesse intervalo, a página ainda mostra o progresso com o último endereço sondado (que pode
	// ser o .50). Espera a página sair do modo de varredura (no macOS com -race, o intervalo
	// apareceu na CI).
	for i := 0; i < 200 && strings.Contains(pagina(h, "GET", "/painel/descoberta", sessaoAdmin, nil).Body.String(), `id="descoberta-progresso"`); i++ {
		time.Sleep(10 * time.Millisecond)
	}

	// Cinco vivos (.10, .20, .30, .50, .60); dois casam (.50 por IP, .20 por nome); três sem agente, um deles no endereço que era de outro.
	runs, _ := st.DiscoveryRuns(ctx, 1)
	if runs[0].Alive != 5 || runs[0].WithoutAgent != 3 || runs[0].Scanned != 256 || runs[0].Partial {
		t.Fatalf("varredura: %+v", runs[0])
	}
	hosts, _ := st.DiscoveryHosts(ctx)
	byIP := map[string]store.DiscoveryHost{}
	for _, hh := range hosts {
		byIP[hh.IP] = hh
	}
	if byIP["192.0.2.50"].MatchKind != "ip" || byIP["192.0.2.20"].MatchKind != "nome" {
		t.Errorf("casamento: %+v", hosts)
	}
	if byIP["192.0.2.10"].MatchID != "" || byIP["192.0.2.60"].MatchID != "" || byIP["192.0.2.30"].OSGuess != "ssh" {
		t.Errorf("sem agente: %+v", hosts)
	}

	// A página mostra os três sem agente, com o comando, e esconde os casados.
	b := pagina(h, "GET", "/painel/descoberta", sessaoAdmin, nil).Body.String()
	for _, want := range []string{"<code>192.0.2.10</code>", "<code>192.0.2.30</code>", "<code>192.0.2.60</code>", "PowerShell remoto (WinRM)", "SSH",
		"$pc = &#39;192.0.2.10&#39;", "ip=192.0.2.30", "2 com agente de 5 vivos"} {
		if !strings.Contains(b, want) {
			t.Errorf("página: faltou %q", want)
		}
	}
	if strings.Contains(b, "192.0.2.50") || strings.Contains(b, "192.0.2.20") {
		t.Error("um host com agente apareceu na lista de sem agente")
	}
	// O .30 (SSH) tem o instalador do Linux e do Mac; o .10, o do Windows.
	if !strings.Contains(b, "ls patchd-*.deb patchd-*.rpm patchd-*.pkg") || !strings.Contains(b, "patchd-agente-*.msi") || !strings.Contains(b, "DOMINIO\\SEU_USUARIO") {
		t.Error("comandos de instalação incompletos")
	}

	// Remover uma faixa.
	if l := local(pagina(h, "POST", "/painel/descoberta/faixas/"+itoa(id203)+"/remover", sessaoAdmin, url.Values{})); !strings.Contains(l, "removida=1") {
		t.Errorf("remover: %s", l)
	}
	if rngs, _ := st.DiscoveryRanges(ctx); len(rngs) != 1 {
		t.Errorf("depois de remover: %+v", rngs)
	}

	// Auditoria: faixas e a varredura.
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "descoberta."})
	var temVarrer, temFaixa bool
	for _, e := range ev {
		switch e.Action {
		case "descoberta.varrer":
			temVarrer = true
		case "descoberta.faixa":
			temFaixa = true
		}
	}
	if !temVarrer || !temFaixa {
		t.Errorf("auditoria: %+v", ev)
	}
	_ = log
}
