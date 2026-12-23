package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/diskkey"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// docs/macos.md: o painel diz o que falta em cada Mac para a TI cuidar dele sem ir até lá, na página dele e na de todos.
func TestCuidarDeLonge(t *testing.T) {
	ctx := context.Background()
	m := novoMacDoFV(t)
	_, _ = m.st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{ID: "macos", Name: "macOS", Version: "26.7.5", Hostname: "mac-ana"}})
	pedaco := func(url, fim string) string {
		r := pagina(m.h, "GET", url, sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", url, r.Code)
		}
		_, b, _ := strings.Cut(r.Body.String(), `id="cuidar-de-longe"`)
		b, _, _ = strings.Cut(b, fim)
		return b
	}
	deUm := func() string { return pedaco("/painel/maquinas/"+maqWin+"?aba=seguranca", `<div class="card"`) }
	deTodos := func(q string) string { return pedaco("/painel/macs"+q, "<h2>Disco dos Macs</h2>") }
	quer := func(onde, b string, tem, nao []string) {
		t.Helper()
		for _, q := range tem {
			if !strings.Contains(b, q) {
				t.Errorf("%s: faltou %q em %s", onde, q, b)
			}
		}
		for _, q := range nao {
			if strings.Contains(b, q) {
				t.Errorf("%s: sobrou %q em %s", onde, q, b)
			}
		}
	}

	// Um Mac que acabou de chegar, com o agente anterior: do que ele não disse, a tela não inventa.
	m.contata(protocol.CapabilityFileVault)
	quer("agente anterior", deUm(), []string{"<b>O agente é anterior</b>", "<b>Sem a conta de suporte na guarda</b>", "Escolha antes a conta", `href="/painel/configuracao?aba=parametros"`,
		"O agente ainda não disse se: O FileVault está ligado, com a chave na guarda; O agente tem o Acesso Total ao Disco; As proteções automáticas da Apple estão ligadas; O Mac não está em outro MDM."}, []string{"token seguro", "Feito:"})

	// O agente atual conta tudo, e tudo falta.
	m.par[api.LocalAdminMacKey] = "suporte"
	m.ligado = new(false)
	m.estado = protocol.MacState{Owners: []string{"ana.souza"}, FullDisk: new(false), MDM: new("mdm.exemplo.local"), Auto: &protocol.MacAuto{Check: new(true), Security: new(false)}}
	tudo := []string{protocol.CapabilityFileVault, protocol.CapabilityLocalAdminMac, protocol.CapabilityMacTakeOver, protocol.CapabilityMacAlone}
	m.contata(tudo...)
	quer("tudo falta", deUm(), []string{"<b>Sem a conta de suporte na guarda</b>", `?aba=seguranca#admin-local">Abrir</a>`, "<b>A conta de suporte não abre o disco</b>", "sudo sysadminctl -secureTokenOn suporte -password - -adminUser OUTRA_CONTA",
		"<b>FileVault desligado, ou sem a chave na guarda</b>", "/usr/local/sbin/patchd-agent", "<b>Proteções automáticas da Apple desligadas</b>", `?aba=diagnostico#correcoes`, "<b>O Mac ainda está em outro MDM: mdm.exemplo.local</b>",
		"Feito: O agente é o atual."}, []string{"ainda não disse", "Escolha antes a conta"})
	quer("no parque", deTodos(""), []string{"0 de 1 Mac pronto", `falta=conta#lista">Sem a conta de suporte na guarda</a></td><td class="num v-laranja">1</td>`, `falta=mdm#lista"`}, []string{"O agente é anterior"})
	if b := pagina(m.h, "GET", "/painel/macs?falta=acesso", sessaoTeste, nil).Body.String(); !strings.Contains(b, "Macs · falta: Acesso Total ao Disco") || !strings.Contains(b, "Para cuidar de longe, falta: conta de suporte na guarda, conta de suporte que abra o disco, FileVault com a chave na guarda, Acesso Total ao Disco, proteções automáticas da Apple, sair do outro MDM") ||
		!strings.Contains(b, `/painel/macs.csv?falta=acesso`) || !strings.Contains(b, `name="falta" value="acesso"`) {
		t.Error("o filtro do que falta")
	}
	if b := pagina(m.h, "GET", "/painel/macs?falta=agente", sessaoTeste, nil).Body.String(); !strings.Contains(b, "Nenhum Mac aqui") || !strings.Contains(b, `<tr class="seg-ativo"><td>O agente é anterior</td><td class="num v-zero">0</td>`) {
		t.Error("o filtro sem ninguém")
	}

	// Pronto: nada falta.
	m.guardaSenha("suporte", adminpw.Generate(), store.BIOSActive, m.guardaPub)
	env, _ := diskkey.Seal(m.guardaPub, maqWin, chaveUm)
	if _, err := m.st.AddDiskKey(ctx, store.DiskKey{MachineID: maqWin, Escrow: env, EscrowKeyID: machinebox.KeyID(m.guardaPub), JobID: 1}); err != nil {
		t.Fatal(err)
	}
	m.ligado = new(true)
	m.estado = protocol.MacState{Owners: []string{"ana.souza", "suporte"}, FullDisk: new(true), MDM: new(""), Auto: &protocol.MacAuto{}}
	m.contata(tudo...)
	quer("pronto", deUm(), []string{"Nada falta: a TI cuida dele sem ir até lá.", "O FileVault está ligado, com a chave na guarda;"}, []string{"<ul", "ainda não disse"})
	quer("todos prontos", deTodos(""), []string{"1 de 1 Mac pronto", "Nada falta em nenhum"}, []string{"<table>"})
	if b := pagina(m.h, "GET", "/painel/macs", sessaoTeste, nil).Body.String(); strings.Contains(b, "Para cuidar de longe, falta") {
		t.Error("o Mac pronto ainda aparece com algo faltando")
	}
	// A senha guardada é de outra conta: a de agora não está na guarda.
	m.par[api.LocalAdminMacKey] = "ti"
	quer("a conta mudou", deUm(), []string{"<b>Sem a conta de suporte na guarda</b>", "<b>A conta de suporte não abre o disco</b>"}, []string{"<b>FileVault"})

	// Num computador que não é um Mac, o quadro não existe.
	if b := pedaco("/painel/maquinas/60ef97e4-0001?aba=seguranca", "</ul>"); b != "" {
		t.Errorf("fora do Mac: %s", b)
	}
}
