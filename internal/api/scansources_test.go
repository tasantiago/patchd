package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Aula 16.2: a fonte de busca que falha aparece na máquina (em qualquer aba) e na visão
// geral, com o nome do HRESULT e a última resposta.
func TestFontesDeBuscaFalhando(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	ontem := time.Now().UTC().Add(-26 * time.Hour)
	_, _ = st.SaveInventory(ctx, "92fc3b93-0003", protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{Hostname: `<script>alert(1)</script>`}})
	busca := func(em time.Time, wsus bool) {
		def := protocol.ScanResult{Source: "wua-default", Missing: []protocol.MissingUpdate{}}
		if !wsus {
			def = protocol.ScanResult{Source: "wua-default", Error: "busca no WUA: Search: HRESULT 0x80244007"}
		}
		_ = st.SaveScan(ctx, "92fc3b93-0003", protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: em,
			Scans: []protocol.ScanResult{def, {Source: "wua-offline", Missing: []protocol.MissingUpdate{}}}})
	}
	busca(ontem, true)
	busca(time.Now().UTC(), false)

	aviso := "A busca no Windows Update da política (WSUS ou Microsoft) falha: última resposta em "
	erro := "HRESULT 0x80244007 (WU_E_PT_SOAPCLIENT_SOAPFAULT: o servidor (WSUS) recusou a sincronização"
	for _, aba := range []string{"", "?aba=pendencias", "?aba=tarefas"} {
		b := pagina(h, "GET", "/painel/maquinas/92fc3b93-0003"+aba, sessaoTeste, nil).Body.String()
		if !strings.Contains(b, `<p class="aviso erro" role="alert">`+aviso) || !strings.Contains(b, "(há 26 h)") || !strings.Contains(b, erro) {
			t.Errorf("máquina%s: faltou o aviso", aba)
		}
	}
	if b := pagina(h, "GET", "/painel/maquinas/60ef97e4-0001", sessaoTeste, nil).Body.String(); strings.Contains(b, aviso) {
		t.Error("a outra máquina não tem fonte falhando")
	}
	b := pagina(h, "GET", "/painel/patch?aba=geral", sessaoTeste, nil).Body.String()
	if !strings.Contains(b, `<li class="erro"><a href="/painel/maquinas/92fc3b93-0003">&lt;script&gt;alert(1)&lt;/script&gt;: `+aviso) || !strings.Contains(b, erro) {
		t.Error("visão geral: faltou a fonte falhando")
	}

	// Voltou a responder: o aviso some.
	busca(time.Now().UTC(), true)
	if b := pagina(h, "GET", "/painel/maquinas/92fc3b93-0003", sessaoTeste, nil).Body.String(); strings.Contains(b, aviso) {
		t.Error("voltou a responder, o aviso continua")
	}
}

func TestFalhasNaBuscaPorComputador(t *testing.T) {
	h, st, _ := ambientePaginas(t, api.WithCompliance(nil))
	n := navegador{t, h}
	const path = "/painel/patch?aba=fontes"
	if r := pagina(h, "GET", path, "", nil); r.Code != http.StatusSeeOther {
		t.Fatalf("sem sessão: HTTP %d", r.Code)
	}
	save := func(id string, scans ...protocol.ScanResult) {
		t.Helper()
		if err := st.SaveScan(t.Context(), id, protocol.PatchScanReport{
			SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: time.Now().UTC(), Scans: scans,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Duas máquinas com o mesmo hostname. Só a primeira falha nas fontes principais.
	save("60ef97e4-0001", protocol.ScanResult{Source: "apt", Error: "Conexão interrompida <teste>"},
		protocol.ScanResult{Source: "dnf", Error: "não foi possível consultar o repositório"},
		protocol.ScanResult{Source: "wua-offline", Error: "falha auxiliar"})
	save("7aa604f7-0002", protocol.ScanResult{Source: "wua-microsoft", Error: "falha reserva"})
	const one = `href="/painel/maquinas/60ef97e4-0001"`
	const two = `href="/painel/maquinas/7aa604f7-0002"`
	b := n.ver(sessaoTeste, path)
	n.tem("principais", b, "1–1 de 1", "Conexão interrompida &lt;teste&gt;", "consultar o repositório",
		`class="kpi-val v-vermelho">1</span>`, `class="kpi-val v-laranja">2</span>`)
	if strings.Count(b, one) != 1 || strings.Contains(b, two) || strings.Contains(b, "falha auxiliar") {
		t.Error("as principais devem mostrar a primeira máquina uma vez e somente suas falhas principais")
	}
	n.tem("filtro de erro conserva o grupo", n.ver(sessaoTeste, path+"&q=CONEXAO"), one, "consultar o repositório")
	n.tem("filtro por ID", n.ver(sessaoTeste, path+"&q=7aa604f7"), "Nenhum computador corresponde")
	b = n.ver(sessaoTeste, path+"&auxiliares=1")
	n.tem("auxiliares", b, "1–2 de 2", one, two, "falha auxiliar", "falha reserva")
	if strings.Contains(b, "Conexão interrompida") {
		t.Error("falha principal entre as auxiliares")
	}
	save("60ef97e4-0001", protocol.ScanResult{Source: "apt", Missing: []protocol.MissingUpdate{}})
	n.tem("recuperação", n.ver(sessaoTeste, path), "Nenhum computador com falha neste grupo.")
}

func TestFalhasNaBuscaPaginacaoEAtalhos(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	n := navegador{t, h}
	for i := 1; i <= 51; i++ {
		if err := st.SaveScan(t.Context(), fmt.Sprintf("eeeeeeee-%04d", i), protocol.PatchScanReport{
			SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: time.Now().UTC(),
			Scans: []protocol.ScanResult{{Source: "wua-default", Error: "HRESULT 0x80244007"}, {Source: "wua-offline", Error: "offline"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	n.tem("links da visão geral", n.ver(sessaoTeste, "/painel/patch?aba=geral"),
		`href="/painel/patch?aba=fontes">Ver todas as falhas nas fontes principais`,
		`href="/painel/patch?aba=fontes&amp;auxiliares=1">Ver todas as falhas nas fontes auxiliares`)
	const path = "/painel/patch?aba=fontes&auxiliares=1&q=wua-offline"
	const href = "/painel/patch?aba=fontes&amp;auxiliares=1&amp;q=wua-offline&amp;pagina="
	b := n.ver(sessaoTeste, path)
	n.tem("primeira página", b, "1–50 de 51", href+"2", "/painel/maquinas/eeeeeeee-0050")
	if strings.Contains(b, "/painel/maquinas/eeeeeeee-0051") {
		t.Error("máquina da segunda página vazou para a primeira")
	}
	n.tem("última página", n.ver(sessaoTeste, path+"&pagina=2"), "51–51 de 51", href+"1", "/painel/maquinas/eeeeeeee-0051")
}
