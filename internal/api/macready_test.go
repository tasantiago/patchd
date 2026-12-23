package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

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
		"O agente ainda não disse se: O FileVault está ligado, com a chave na guarda; O agente tem o Acesso Total ao Disco; As proteções automáticas da Apple estão ligadas; O Mac não está preso a uma Conta Apple; O Mac não está em outro MDM."}, []string{"token seguro", "A conta de suporte abre o disco", "Feito:"})

	quer("no parque, o que ele não disse não conta como falta", deTodos(""), []string{"O agente é anterior", "Sem a conta de suporte na guarda"}, []string{"FileVault desligado", "Acesso Total", "da Apple desligadas", "preso à Conta", "outro MDM"})

	// Com a conta escolhida, falta o agente dizer se ela abre o disco.
	m.par[api.LocalAdminMacKey] = "suporte"
	m.estado = protocol.MacState{}
	m.contata(protocol.CapabilityFileVault)
	quer("conta escolhida, sem resposta", deUm(), []string{"<b>Sem a conta de suporte na guarda</b>", "ainda não disse se: A conta de suporte abre o disco;"}, []string{"token seguro", "Escolha antes a conta"})

	// O agente atual conta tudo, e tudo falta.
	m.ligado = new(false)
	m.estado = protocol.MacState{Owners: []string{"ana.souza"}, FullDisk: new(false), MDM: new("mdm.exemplo.local"), ActivationLock: new(true), Auto: &protocol.MacAuto{Check: new(true), Security: new(false)}}
	tudo := []string{protocol.CapabilityFileVault, protocol.CapabilityLocalAdminMac, protocol.CapabilityMacTakeOver, protocol.CapabilityMacAlone}
	m.contata(tudo...)
	quer("tudo falta", deUm(), []string{"<b>Sem a conta de suporte na guarda</b>", `?aba=seguranca#admin-local">Abrir</a>`, "<b>A conta de suporte não abre o disco</b>", "sudo sysadminctl -secureTokenOn suporte -password - -adminUser OUTRA_CONTA",
		"<b>FileVault desligado, ou sem a chave na guarda</b>", "/usr/local/sbin/patchd-agent", "<b>Proteções automáticas da Apple desligadas</b>", `?aba=diagnostico#correcoes`, "<b>O Mac está preso à Conta Apple de alguém</b>", "Buscar Mac › Desativar", "<b>O Mac ainda está em outro MDM: mdm.exemplo.local</b>",
		"Feito: O agente é o atual."}, []string{"ainda não disse", "Escolha antes a conta"})
	quer("no parque", deTodos(""), []string{"0 de 1 Mac pronto", `falta=conta#lista">Sem a conta de suporte na guarda</a></td><td class="num v-laranja">1</td>`, `falta=mdm#lista"`}, []string{"O agente é anterior"})
	if b := pagina(m.h, "GET", "/painel/macs?falta=acesso", sessaoTeste, nil).Body.String(); !strings.Contains(b, "Macs · falta: Acesso Total ao Disco") || !strings.Contains(b, "Para cuidar de longe, falta: conta de suporte na guarda, conta de suporte que abra o disco, FileVault com a chave na guarda, Acesso Total ao Disco, proteções automáticas da Apple, soltar o Bloqueio de Ativação, sair do outro MDM") ||
		!strings.Contains(b, `/painel/macs.csv?falta=acesso`) || !strings.Contains(b, `name="falta" value="acesso"`) {
		t.Error("o filtro do que falta")
	}
	if b := pagina(m.h, "GET", "/painel/macs?falta=agente", sessaoTeste, nil).Body.String(); !strings.Contains(b, "Nenhum Mac aqui") || !strings.Contains(b, `<tr class="seg-ativo"><td>O agente é anterior</td><td class="num v-zero">0</td>`) {
		t.Error("o filtro sem ninguém")
	}

	// As proteções da Apple são duas: procurar e instalar. Desligar uma já deixa o Mac sem as correções.
	m.estado.Auto = &protocol.MacAuto{Check: new(false), Security: new(true)}
	m.contata(tudo...)
	quer("não procura sozinho", deUm(), []string{"<b>Proteções automáticas da Apple desligadas</b>"}, nil)

	// Um Mac antigo não tem o Bloqueio de Ativação: o quadro não fica esperando a resposta.
	m.estado.ActivationLock = nil
	m.contata(tudo...)
	quer("modelo sem o bloqueio", deUm(), []string{"Feito: O agente é o atual."}, []string{"Conta Apple", "ainda não disse"})

	// Uma senha que o Mac não confirmou não vale: a conta pode estar com a de antes.
	m.guardaSenha("suporte", adminpw.Generate(), store.BIOSUncertain, m.guardaPub)
	quer("senha incerta", deUm(), []string{"<b>Sem a conta de suporte na guarda</b>"}, nil)

	// Pronto: nada falta.
	m.guardaSenha("suporte", adminpw.Generate(), store.BIOSActive, m.guardaPub)
	env, _ := diskkey.Seal(m.guardaPub, maqWin, chaveUm)
	if _, err := m.st.AddDiskKey(ctx, store.DiskKey{MachineID: maqWin, Escrow: env, EscrowKeyID: machinebox.KeyID(m.guardaPub), JobID: 1}); err != nil {
		t.Fatal(err)
	}
	m.ligado = new(true)
	m.estado = protocol.MacState{Owners: []string{"ana.souza", "suporte"}, FullDisk: new(true), MDM: new(""), ActivationLock: new(false), Auto: &protocol.MacAuto{}}
	m.contata(tudo...)
	quer("pronto", deUm(), []string{"Nada falta: a TI cuida dele sem ir até lá.", "O FileVault está ligado, com a chave na guarda;"}, []string{"<ul", "ainda não disse"})
	quer("todos prontos", deTodos(""), []string{"1 de 1 Mac pronto", "Nada falta em nenhum"}, []string{"<table>"})
	if b := pagina(m.h, "GET", "/painel/macs", sessaoTeste, nil).Body.String(); strings.Contains(b, "Para cuidar de longe, falta") {
		t.Error("o Mac pronto ainda aparece com algo faltando")
	}
	// A senha guardada é de outra conta: a de agora não está na guarda.
	m.par[api.LocalAdminMacKey] = "ti"
	quer("a conta mudou", deUm(), []string{"<b>Sem a conta de suporte na guarda</b>", "<b>A conta de suporte não abre o disco</b>"}, []string{"<b>FileVault"})

	// Num computador que não é um Mac, o quadro não existe, nem depois de ele contar o estado dele.
	outro := "aaaa0000-0004"
	corpo, _ := json.Marshal(protocol.CheckinRequest{AgentVersion: "v1", SentAt: time.Now(), State: estadoFora("rui.lima")})
	if r := envia(m.h, "POST", "/api/v1/agent/checkin", credencialDe(t, m.st, outro), corpo); r.Code != http.StatusOK {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	_, _ = m.st.SaveInventory(ctx, outro, protocol.InventoryReport{SchemaVersion: 1, Hash: "y", OS: protocol.OSInfo{ID: "windows", Name: "Windows 11", Hostname: "pc-rui"}})
	if b := pedaco("/painel/maquinas/"+outro+"?aba=seguranca", "</ul>"); b != "" {
		t.Errorf("fora do Mac: %s", b)
	}
}
