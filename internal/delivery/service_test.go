package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/window"
)

// planejador decide os programas de terceiros nos testes.
type planejador struct {
	pronto  string            // por que nenhum está pronto
	fora    map[string]string // máquina → por que fica fora
	prontas int
}

func (p *planejador) Ready(context.Context, string, string) (string, error) {
	p.prontas++
	return p.pronto, nil
}

func (p *planejador) Job(_ context.Context, id, app, version string) (*jobs.ThirdPartyParams, string, error) {
	if why := p.fora[id]; why != "" {
		return nil, why, nil
	}
	app, _, _ = strings.Cut(app, "/")
	return &jobs.ThirdPartyParams{App: app, Version: version, SHA256: strings.Repeat("a", 64), Size: 10, Installer: "msi", Args: []string{"/quiet"}, Signer: "Google LLC"}, "", nil
}

// parque: a entrega com o banco na memória, o motor das campanhas de verdade e uma avaliação por computador.
type parque struct {
	t        *testing.T
	st       *store.Memory
	s        *Service
	plan     *planejador
	agora    time.Time
	aval     map[string]protocol.ComplianceDetail
	estacoes string
	serv     string
	janela   *window.Window
	erro     error
}

var estacao = &protocol.LinuxState{Desktop: "GNOME"}

func novoParque(t *testing.T) *parque {
	t.Helper()
	p := &parque{t: t, st: store.NewMemory(), agora: time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC), aval: map[string]protocol.ComplianceDetail{},
		plan: &planejador{fora: map[string]string{}}, estacoes: ModeContact, serv: ModeWindow}
	p.st.SetClock(func() time.Time { return p.agora })
	_, key, _ := jobs.GenerateKey()
	p.s = &Service{Store: p.st, Engine: &campaign.Engine{Store: p.st, Key: key, ThirdParty: p.plan}, Now: func() time.Time { return p.agora },
		Mode: func() (string, string) { return p.estacoes, p.serv },
		Window: func(context.Context, string) (window.Window, bool, error) {
			if p.janela == nil {
				return window.Window{}, false, nil
			}
			return *p.janela, true, nil
		},
		Detail: func(_ context.Context, id string) (protocol.ComplianceDetail, bool, error) {
			d, ok := p.aval[id]
			return d, ok, p.erro
		}}
	return p
}

// maquina põe um computador no parque, com o que falta nele.
func (p *parque) maquina(id, sistema string, l *protocol.LinuxState, itens ...protocol.PendingItem) {
	p.t.Helper()
	if _, err := p.st.SaveInventory(p.t.Context(), id, protocol.InventoryReport{SchemaVersion: 1, Hash: id}); err != nil {
		p.t.Fatal(err)
	}
	if l != nil {
		_ = p.st.SaveHostState(p.t.Context(), id, &protocol.MachineState{Linux: l}, "192.0.2.10")
	}
	p.aval[id] = protocol.ComplianceDetail{ComplianceStatus: protocol.ComplianceStatus{MachineID: id, OS: sistema}, Items: itens}
}

// semEstado: o agente desse computador é de antes de o Linux dizer se tem área de trabalho.
func (p *parque) semEstado(id string) {
	_ = p.st.SaveHostState(p.t.Context(), id, &protocol.MachineState{}, "192.0.2.10")
}

func pendente(id, versao string) protocol.PendingItem {
	return protocol.PendingItem{ID: id, FixedIn: versao, Packages: []string{id}}
}

func (p *parque) aprova(id, versao string, entrega bool) {
	p.t.Helper()
	a := store.PatchApproval{Item: id, FixedIn: versao, ApprovedBy: "rui.lima"}
	if entrega {
		quando := p.agora
		a.DeliverSince = &quando
	}
	if ok, err := p.st.ApprovePatch(p.t.Context(), a); err != nil || !ok {
		p.t.Fatal(ok, err)
	}
	p.s.Reset()
}

// contato: o computador fala com o servidor; devolve o que a entrega criou ("" se nada) e o que ela diz.
func (p *parque) contato(id string) (levou, diz string) {
	p.t.Helper()
	var l []string
	if err := p.s.Contact(p.t.Context(), id, false, func(r jobs.Record, what string) { l = append(l, what) }); err != nil {
		p.t.Fatal(err)
	}
	n, _ := p.s.Status(id, SystemScope)
	return strings.Join(l, "; "), n.Why
}

// recebe entrega ao agente o job que o contato criou; encerra grava o resultado dele. termina faz os dois.
func (p *parque) recebe(id string) int64 {
	p.t.Helper()
	env, err := p.st.DeliverJobs(p.t.Context(), id, p.agora)
	if err != nil || len(env) != 1 {
		p.t.Fatalf("%s: %d jobs entregues, %v", id, len(env), err)
	}
	return jobs.ID(env[0])
}

func (p *parque) encerra(job int64, estado, detalhe string) {
	p.t.Helper()
	if ok, err := p.st.FinishJob(p.t.Context(), job, estado, detalhe, p.agora); !ok || err != nil {
		p.t.Fatal(ok, err)
	}
}

func (p *parque) termina(id, estado, detalhe string) {
	p.t.Helper()
	p.encerra(p.recebe(id), estado, detalhe)
}

func (p *parque) passa(d time.Duration) { p.agora = p.agora.Add(d) }

// paradas: as entregas que o painel mostra paradas.
func (p *parque) paradas() []Stopped {
	p.t.Helper()
	patches, err := p.st.PatchApprovals(p.t.Context())
	if err != nil {
		p.t.Fatal(err)
	}
	apps, err := p.st.ThirdPartyApprovals(p.t.Context())
	if err != nil {
		p.t.Fatal(err)
	}
	return Stops(patches, apps)
}

// O pedido de 24/12: aprovou, o computador recebe no próximo contato, sem ninguém pedir nele.
func TestAprovouVaiNoProximoContato(t *testing.T) {
	p := novoParque(t)
	p.maquina("m1", "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"), pendente("bash", "5.2-3"), protocol.PendingItem{ID: "firefox", FixedIn: "146.0", Exploited: true, Packages: []string{"firefox"}})
	if l, diz := p.contato("m1"); l != "" || diz != "" {
		t.Fatalf("nada aprovado: %q %q", l, diz)
	}
	p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	p.aprova("firefox", "146.0", true)
	p.aprova("bash", "5.2-3", false) // só aprovar: espera a campanha
	if l, _ := p.contato("m1"); l != "firefox 146.0, curl 8.5.0-2ubuntu10.7" {
		t.Fatalf("o primeiro contato: %q", l)
	}
	if l, diz := p.contato("m1"); l != "" {
		t.Errorf("de novo, com o job aberto: %q %q", l, diz)
	}
	p.passa(contactGap)
	if l, diz := p.contato("m1"); l != "" || !strings.Contains(diz, "está em andamento") {
		t.Errorf("mais tarde, com o job aberto: %q %q", l, diz)
	}
	// Terminou; a avaliação nova só mostra o que não foi.
	p.termina("m1", jobs.StateDone, "ok")
	p.maquina("m1", "Ubuntu 24.04", estacao, pendente("bash", "5.2-3"))
	p.passa(contactGap)
	if l, diz := p.contato("m1"); l != "" || diz != "" {
		t.Errorf("em dia com a entrega: %q %q", l, diz)
	}
	// Um computador que chega depois, com a mesma pendência, também recebe.
	p.maquina("m2", "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
	if l, _ := p.contato("m2"); l != "curl 8.5.0-2ubuntu10.7" {
		t.Errorf("o que chegou depois: %q", l)
	}
	// Revogada, não vai mais a ninguém.
	if ok, _ := p.st.RevokePatch(t.Context(), "curl", "8.5.0-2ubuntu10.7"); !ok {
		t.Fatal("revogar")
	}
	p.s.Reset()
	p.maquina("m3", "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
	if l, _ := p.contato("m3"); l != "" {
		t.Errorf("revogada: %q", l)
	}
}

func TestQuemNaoRecebeEPorQue(t *testing.T) {
	falta := pendente("curl", "8.5.0-2ubuntu10.7")
	caso := func(muda func(*parque)) (string, string) {
		p := novoParque(t)
		p.maquina("m1", "Ubuntu 24.04", estacao, falta)
		p.aprova("curl", "8.5.0-2ubuntu10.7", true)
		muda(p)
		return p.contato("m1")
	}
	for nome, c := range map[string]struct {
		muda func(*parque)
		diz  string
	}{
		"desligada":                     {func(p *parque) { p.estacoes, p.serv = ModeManual, ModeManual }, ""},
		"desligada só para as estações": {func(p *parque) { p.estacoes = ModeManual }, "desligada para as estações"},
		"servidor sem janela":           {func(p *parque) { p.maquina("m1", "Ubuntu 24.04", &protocol.LinuxState{}, falta) }, "é um servidor, e o prédio dele não tem janela"},
		"agente que ainda não diz o que é": {func(p *parque) {
			p.maquina("m2", "Ubuntu 24.04", nil, falta)
			p.aval["m1"] = p.aval["m2"]
			p.semEstado("m1")
		}, "ainda não diz se é estação ou servidor"},
		"estação sem janela":    {func(p *parque) { p.estacoes = ModeWindow }, "o prédio dele não tem janela"},
		"servidores desligados": {func(p *parque) { p.serv = ModeManual; p.maquina("m1", "Ubuntu 24.04", &protocol.LinuxState{}, falta) }, "desligada para eles"},
		"gerenciador de pacotes quebrado": {func(p *parque) {
			p.maquina("m1", "Ubuntu 24.04", &protocol.LinuxState{Desktop: "GNOME", Packages: &protocol.LinuxPackageTrouble{Broken: []string{"antigo"}}}, falta)
		}, "precisa de conserto"},
		"isolado da rede": {func(p *parque) {
			_, _, _ = p.st.SaveIsolation(p.t.Context(), store.Isolation{MachineID: "m1", Reason: "vírus", RequestedAt: p.agora, RequestedBy: "rui.lima", Until: p.agora.Add(time.Hour)})
		}, "isolado da rede"},
	} {
		if l, diz := caso(c.muda); l != "" || !strings.Contains(diz, c.diz) || (c.diz == "") != (diz == "") {
			t.Errorf("%s: %q %q", nome, l, diz)
		}
	}
	// O servidor com janela: o job sai já, e só vale quando ela começar.
	p := novoParque(t)
	p.janela = &window.Window{Days: window.AllDays, Start: 22 * time.Hour, Duration: 2 * time.Hour, Location: time.UTC}
	p.maquina("srv", "Debian GNU/Linux 13", &protocol.LinuxState{}, falta)
	p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	if l, diz := p.contato("srv"); l == "" {
		t.Fatalf("servidor com janela: %q", diz)
	}
	j, _ := p.st.Jobs(t.Context(), "srv", 1)
	if j[0].NotBefore == nil || !j[0].NotBefore.Equal(time.Date(2026, 12, 24, 22, 0, 0, 0, time.UTC)) || !j[0].NotAfter.Equal(time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("a janela: %+v", j[0])
	}
	if env, _ := p.st.DeliverJobs(t.Context(), "srv", p.agora); len(env) != 0 {
		t.Error("entregue antes da janela")
	}
	// A aprovação mudou antes da janela: cancela, e o próximo contato refaz, sem contar como tentativa nem como cancelado por alguém.
	if n, _ := p.st.CancelDeliveryJobs(t.Context(), SystemTypes, "", p.agora); n != 1 {
		t.Fatal(n)
	}
	p.passa(contactGap)
	if l, diz := p.contato("srv"); l == "" {
		t.Errorf("depois de a aprovação mudar: %q", diz)
	}
}

// No Windows, a correção instalada continua pendente até o computador reiniciar: a entrega não pede de novo, e diz o que falta. A que
// aparecer nesse meio-tempo vai sem a que já está lá.
func TestWindowsInstaladoSoFaltaReiniciar(t *testing.T) {
	const antiga, nova = "26300.9711 (KB5127648)", "4.8.9300 (KB5128900)"
	p := novoParque(t)
	ligou, sim, nao := p.agora.Add(-48*time.Hour), true, false
	falta := func(id, kb string) protocol.MissingUpdate {
		return protocol.MissingUpdate{ID: id, KBs: []string{kb}, Source: "wua-default"}
	}
	busca := protocol.PatchScanReport{ScannedAt: p.agora, Reboot: &protocol.RebootStatus{Pending: &nao, LastBoot: &ligou}, Scans: []protocol.ScanResult{{Source: "wua-default",
		Missing: []protocol.MissingUpdate{falta("0b9b6f0c-1d2e-4f3a-9b8c-7d6e5f4a3b2c", "5127648"), falta("1c9b6f0c-1d2e-4f3a-9b8c-7d6e5f4a3b2d", "5128900")}}}}
	p.s.Engine.Scan = func(context.Context, string) (protocol.PatchScanReport, bool, error) { return busca, true, nil }
	cumulativa, dotnet := protocol.PendingItem{ID: "CVE-2026-1", FixedIn: antiga}, protocol.PendingItem{ID: "CVE-2026-2", FixedIn: nova}
	p.maquina("w1", "Windows 11 25H2", nil, cumulativa)
	p.aprova("CVE-2026-1", antiga, true)
	if l, diz := p.contato("w1"); l != "KB5127648" {
		t.Fatalf("%q %q", l, diz)
	}
	p.termina("w1", jobs.StateDone, "instalada(s): KB5127648; o Windows pede reinício para concluir")
	busca.Reboot.Pending = &sim
	for range 3 { // dias sem reiniciar
		p.passa(RetryAfter + time.Hour)
		l, diz := p.contato("w1")
		if n, _ := p.s.Status("w1", SystemScope); l != "" || !n.Restart || !strings.Contains(diz, "falta o computador reiniciar") {
			t.Fatalf("esperando o reinício: %q %q %+v", l, diz, n)
		}
	}
	p.maquina("w1", "Windows 11 25H2", nil, cumulativa, dotnet)
	p.aprova("CVE-2026-2", nova, true)
	if l, diz := p.contato("w1"); l != "KB5128900" {
		t.Errorf("a nova vai sozinha: %q %q", l, diz)
	}
	p.termina("w1", jobs.StateDone, "")

	// Outra pessoa instalou (a Central, o WSUS): o histórico do Windows conta. A instalação de antes de ligar, não: ela não vingou.
	historico := func(quando time.Time, resultado, codigo string) protocol.UpdateHistoryEntry {
		return protocol.UpdateHistoryEntry{Date: quando, Operation: "install", Result: resultado, HResult: codigo, KBs: []string{"5127648"}}
	}
	for nome, c := range map[string]struct {
		h    protocol.UpdateHistoryEntry
		pede bool // ainda pede a instalação
	}{
		"instalada depois de ligar":    {historico(ligou.Add(time.Hour), "succeeded", ""), false},
		"espera o reinício":            {historico(ligou.Add(time.Hour), "in_progress", "0x00240005"), false},
		"instalada antes de ligar":     {historico(ligou.Add(-time.Hour), "succeeded", ""), true},
		"não deu certo":                {historico(ligou.Add(time.Hour), "failed", "0x800F0922"), true},
		"desinstalada depois de ligar": {protocol.UpdateHistoryEntry{Date: ligou.Add(time.Hour), Operation: "uninstall", Result: "succeeded", KBs: []string{"5127648"}}, true},
	} {
		busca.History = []protocol.UpdateHistoryEntry{c.h}
		p.maquina("w2-"+nome, "Windows 11 25H2", nil, cumulativa)
		if l, diz := p.contato("w2-" + nome); (l != "") != c.pede {
			t.Errorf("%s: %q %q", nome, l, diz)
		}
	}
}

// No Mac, o pedido termina quando ele aceita a encomenda, e daí em diante o Mac cuida dela. Enquanto cuida, outra encomenda recomeçaria o
// prazo e os lembretes da pessoa: a entrega só manda de novo se a de lá falhou, ou se saiu uma versão mais nova.
func TestMacComEncomendaNaoRecebeOutra(t *testing.T) {
	const versao, maisNova = "26.7.5", "26.7.6"
	p := novoParque(t)
	oferta := versao
	p.s.Engine.MacUpdates = func(context.Context, string) ([]jobs.MacUpdate, string, error) {
		return []jobs.MacUpdate{{Label: "macOS Tahoe " + oferta + "-25H100", Version: oferta}}, "", nil
	}
	mac := func(fase string, itens ...protocol.PendingItem) {
		p.maquina("mac-1", "macOS 26.7.3", nil, itens...)
		st := &protocol.MachineState{Mac: &protocol.MacState{}}
		if fase != "" {
			st.Mac.Update = &protocol.MacUpdate{JobID: 1, Title: "macOS Tahoe " + versao, Version: versao, Restart: true, Phase: fase}
		}
		_ = p.st.SaveHostState(t.Context(), "mac-1", st, "192.0.2.10")
	}
	velha, nova := protocol.PendingItem{ID: "CVE-2026-3", FixedIn: versao}, protocol.PendingItem{ID: "CVE-2026-4", FixedIn: maisNova}
	mac("", velha)
	p.aprova("CVE-2026-3", versao, true)
	if l, diz := p.contato("mac-1"); l != "macOS Tahoe 26.7.5-25H100" {
		t.Fatalf("a primeira: %q %q", l, diz)
	}
	p.termina("mac-1", jobs.StateDone, "encomenda aceita: cuida de macOS Tahoe 26.7.5; o andamento aparece na página do Mac")
	for _, c := range []struct{ fase, diz string }{
		{protocol.MacWaiting, "já está cuidando"}, {protocol.MacDownloading, "já está cuidando"}, {protocol.MacPerson, "é a vez de quem o usa escolher a hora"}, {protocol.MacInstalling, "já está cuidando"},
	} {
		mac(c.fase, velha)
		p.passa(RetryAfter + time.Hour)
		l, diz := p.contato("mac-1")
		if n, _ := p.s.Status("mac-1", SystemScope); l != "" || !strings.Contains(diz, c.diz) || !n.WithMac {
			t.Errorf("%s: %q %q", c.fase, l, diz)
		}
	}
	// A de lá falhou: a entrega tenta de novo.
	mac(protocol.MacFailed, velha)
	p.passa(contactGap)
	if l, diz := p.contato("mac-1"); l == "" {
		t.Errorf("depois de falhar no Mac: %q", diz)
	}
	p.termina("mac-1", jobs.StateDone, "encomenda aceita")
	// Saiu uma versão mais nova, e foi aprovada: troca a encomenda.
	oferta = maisNova
	mac(protocol.MacPerson, velha, nova)
	p.aprova("CVE-2026-4", maisNova, true)
	if l, diz := p.contato("mac-1"); l != "macOS Tahoe 26.7.6-25H100" {
		t.Errorf("a mais nova: %q %q", l, diz)
	}
}

// Aprovaram enquanto outro contato lia as aprovações do banco: a leitura velha não segura a entrega.
func TestAprovarNoMeioDaLeitura(t *testing.T) {
	p := novoParque(t)
	p.maquina("m1", "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
	p.maquina("m2", "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
	lento := &leituraLenta{Memory: p.st}
	lento.depois = func() {
		lento.depois = nil
		p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	}
	p.s.Store = lento
	if l, _ := p.contato("m1"); l != "" {
		t.Fatalf("a leitura é de antes da aprovação: %q", l)
	}
	if l, diz := p.contato("m2"); l == "" {
		t.Errorf("o contato seguinte já leva: %q", diz)
	}
	if l, diz := p.contato("m1"); l == "" {
		t.Errorf("o primeiro também, no contato seguinte dele: %q", diz)
	}
}

// leituraLenta: algo acontece logo depois de as aprovações serem lidas.
type leituraLenta struct {
	*store.Memory
	depois func()
}

func (l *leituraLenta) PatchApprovals(ctx context.Context) ([]store.PatchApproval, error) {
	r, err := l.Memory.PatchApprovals(ctx)
	if l.depois != nil {
		l.depois()
	}
	return r, err
}

func TestEntregaTentaDeNovoEDesiste(t *testing.T) {
	p := novoParque(t)
	p.maquina("m1", "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
	p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	for i := range MaxFailures {
		if l, diz := p.contato("m1"); l == "" {
			t.Fatalf("tentativa %d: %q", i+1, diz)
		}
		p.termina("m1", jobs.StateFailed, "sem espaço no disco")
		p.passa(contactGap)
		if l, diz := p.contato("m1"); l != "" || !strings.Contains(diz, "sem espaço no disco") {
			t.Errorf("logo depois da falha %d: %q %q", i+1, l, diz)
		}
		p.passa(RetryAfter)
	}
	l, diz := p.contato("m1")
	if n, ok := p.s.Status("m1", SystemScope); l != "" || !ok || !n.Stop || !strings.Contains(diz, "não deu certo 3 vezes") {
		t.Fatalf("desistiu: %q %q %+v", l, diz, n)
	}
	// Retomar recomeça a conta.
	if n, _ := p.st.SetPatchDelivery(t.Context(), []store.PatchApproval{{Item: "curl", FixedIn: "8.5.0-2ubuntu10.7"}}, &p.agora, true); n != 1 {
		t.Fatal("retomar")
	}
	p.s.Reset()
	if l, diz := p.contato("m1"); l == "" {
		t.Errorf("retomada: %q", diz)
	}
}

// O freio: cinco computadores não conseguem, e a mesma correção não vai aos outros; as outras correções vão.
func TestEntregaParaQuandoMuitosFalham(t *testing.T) {
	p := novoParque(t)
	p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	for i := range 6 {
		id := fmt.Sprintf("m%d", i)
		p.maquina(id, "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
		p.passa(reviewEvery)
		l, diz := p.contato(id)
		if i == 5 {
			if l != "" || !strings.Contains(diz, "a entrega parou sozinha: 5 dos últimos 5 computadores não conseguiram (dependência quebrada)") {
				t.Errorf("o sexto: %q %q", l, diz)
			}
			break
		}
		if l == "" {
			t.Fatalf("%s: %q", id, diz)
		}
		p.termina(id, jobs.StateFailed, "dependência quebrada")
	}
	if l := p.paradas(); len(l) != 1 || l[0].Label != "curl 8.5.0-2ubuntu10.7" || l[0].Item != "curl" || l[0].Failed != 5 {
		t.Errorf("paradas: %+v", l)
	}
	p.maquina("m9", "Ubuntu 24.04", estacao, pendente("bash", "5.2-3"))
	p.aprova("bash", "5.2-3", true)
	if l, diz := p.contato("m9"); l == "" {
		t.Errorf("outra correção: %q", diz)
	}
}

func TestProgramasAprovadosTambemVao(t *testing.T) {
	p := novoParque(t)
	windows := func(id string, itens ...protocol.ThirdPartyItem) {
		p.maquina(id, "Windows 11 Pro 25H2", nil)
		d := p.aval[id]
		d.ThirdParty = itens
		p.aval[id] = d
	}
	aprova := func(app, versao string) {
		quando := p.agora
		if ok, err := p.st.ApproveThirdParty(t.Context(), store.ThirdPartyApproval{AppID: app, Version: versao, ApprovedBy: "rui.lima", DeliverSince: &quando}); !ok || err != nil {
			t.Fatal(ok, err)
		}
		p.s.Reset()
	}
	aprova("google-chrome", "141.0")
	aprova("google-chrome", "142.0") // vai a mais nova
	aprova("7zip", "26.04")
	aprova("zoom/macos", "6.5")
	windows("w1", protocol.ThirdPartyItem{AppID: "google-chrome", Installed: "140.0"}, protocol.ThirdPartyItem{AppID: "7zip", Installed: "26.04"}, protocol.ThirdPartyItem{AppID: "zoom", Installed: "6.0"})
	if l, _ := p.contato("w1"); l != "google-chrome 142.0" {
		t.Fatalf("só o desatualizado, e o que é dos Macs fica fora: %q", l)
	}
	p.maquina("mac1", "macOS 26.1", nil)
	d := p.aval["mac1"]
	d.ThirdParty = []protocol.ThirdPartyItem{{AppID: "zoom", Installed: "6.0"}}
	p.aval["mac1"] = d
	if l, _ := p.contato("mac1"); l != "zoom 6.5" {
		t.Errorf("no Mac: %q", l)
	}
	windows("w2", protocol.ThirdPartyItem{AppID: "7zip", Installed: "25.00"})
	p.plan.fora["w2"] = "instalado por outro tipo de instalador"
	if l, _ := p.contato("w2"); l != "" {
		t.Errorf("o plano deixou de fora: %q", l)
	}
	if n, ok := p.s.Status("w2", "7zip"); !ok || n.Why != "instalado por outro tipo de instalador" {
		t.Errorf("por quê: %+v", n)
	}
	// O programa estava aberto; o agente avisa que fechou, e o contato seguinte leva de novo, sem esperar.
	p.termina("w1", jobs.StatePostponed, "programa aberto (chrome)")
	if l, _ := p.contato("w1"); l != "" {
		t.Errorf("ainda aberto: %q", l)
	}
	p.passa(3 * time.Minute)
	j, _ := p.st.Jobs(t.Context(), "w1", 1)
	if n, _ := p.st.MarkJobsUnblocked(t.Context(), "w1", []int64{j[0].ID}, p.agora); n != 1 {
		t.Fatal("liberar")
	}
	var l []string
	if err := p.s.Contact(t.Context(), "w1", true, func(_ jobs.Record, what string) { l = append(l, what) }); err != nil || len(l) != 1 {
		t.Errorf("fechou: %q %v", l, err)
	}
	// Conferir o instalador é ler o arquivo inteiro: uma vez por versão, e não por computador.
	if p.plan.prontas > 3 {
		t.Errorf("conferiu %d vezes", p.plan.prontas)
	}
	p.plan.pronto = "nenhum instalador guardado"
	aprova("vlc", "3.0.21")
	windows("w3", protocol.ThirdPartyItem{AppID: "vlc", Installed: "3.0.20"})
	if l, _ := p.contato("w3"); l != "" {
		t.Errorf("sem instalador: %q", l)
	}
	if n, _ := p.s.Status("w3", "vlc"); n.Why != "nenhum instalador guardado" {
		t.Errorf("por quê: %+v", n)
	}
}

func TestEntregaComErroNaoEsqueceOComputador(t *testing.T) {
	p := novoParque(t)
	p.maquina("m1", "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
	p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	p.erro = errors.New("o banco caiu")
	if err := p.s.Contact(t.Context(), "m1", false, nil); err == nil {
		t.Fatal("o erro sumiu")
	}
	p.erro = nil
	if l, diz := p.contato("m1"); l == "" {
		t.Errorf("no contato seguinte: %q", diz)
	}
	var nenhum *Service
	nenhum.Reset()
	if err := nenhum.Contact(t.Context(), "m1", false, nil); err != nil {
		t.Error(err)
	}
	if _, ok := nenhum.Status("m1", SystemScope); ok {
		t.Error("sem o serviço, sem resposta")
	}
}

// Uma correção parada não segura as outras do mesmo computador.
func TestParadaNaoSeguraAsOutras(t *testing.T) {
	p := novoParque(t)
	p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	for i := range 5 {
		id := fmt.Sprintf("m%d", i)
		p.maquina(id, "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
		if l, diz := p.contato(id); l == "" {
			t.Fatalf("%s: %q", id, diz)
		}
		p.termina(id, jobs.StateFailed, "dependência quebrada")
	}
	p.passa(reviewEvery)
	p.aprova("bash", "5.2-3", true)
	p.maquina("m9", "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"), pendente("bash", "5.2-3"))
	if l, diz := p.contato("m9"); l != "bash 5.2-3" {
		t.Errorf("só a que não parou: %q %q", l, diz)
	}
}

// A parada dura até alguém retomar: nem os resultados das outras correções, nem o tempo, a desfazem.
func TestParadaDuraAteRetomar(t *testing.T) {
	p := novoParque(t)
	p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	p.aprova("bash", "5.2-3", true)
	vai := func(id string, it protocol.PendingItem, estado, detalhe string) {
		t.Helper()
		p.maquina(id, "Ubuntu 24.04", estacao, it)
		if l, diz := p.contato(id); l == "" {
			t.Fatalf("%s: %q", id, diz)
		}
		p.termina(id, estado, detalhe)
	}
	for i := range 5 {
		vai(fmt.Sprintf("m%d", i), pendente("curl", "8.5.0-2ubuntu10.7"), jobs.StateFailed, "dependência quebrada")
	}
	parada := func(quando string) {
		t.Helper()
		p.passa(reviewEvery)
		id := "novo " + quando
		p.maquina(id, "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
		if l, diz := p.contato(id); l != "" || !strings.Contains(diz, "a entrega parou sozinha") {
			t.Errorf("%s: %q %q", quando, l, diz)
		}
		if l := p.paradas(); len(l) != 1 || l[0].Item != "curl" || l[0].Failed != 5 {
			t.Errorf("%s, no painel: %+v", quando, l)
		}
	}
	parada("logo depois")
	for i := range 600 {
		vai(fmt.Sprintf("b%d", i), pendente("bash", "5.2-3"), jobs.StateDone, "ok")
	}
	parada("depois de 600 resultados de outra")
	p.passa(90 * 24 * time.Hour)
	parada("três meses depois")
}

// Quem falha termina antes de quem instala. Se os que já estavam com a correção conseguirem, a entrega volta sozinha.
func TestParadaVoltaSeOsOutrosConseguem(t *testing.T) {
	p := novoParque(t)
	p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	var comEles []int64
	for i := range 12 {
		id := fmt.Sprintf("m%02d", i)
		p.maquina(id, "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
		if l, diz := p.contato(id); l == "" {
			t.Fatalf("%s: %q", id, diz)
		}
		comEles = append(comEles, p.recebe(id))
	}
	for _, job := range comEles[:5] {
		p.encerra(job, jobs.StateFailed, "repositório fora do ar")
	}
	p.maquina("novo", "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
	p.passa(reviewEvery)
	if l, diz := p.contato("novo"); l != "" || !strings.Contains(diz, "5 dos últimos 5 computadores não conseguiram") {
		t.Errorf("cinco falhas e sete a caminho: %q %q", l, diz)
	}
	for _, job := range comEles[5:9] {
		p.encerra(job, jobs.StateDone, "ok")
	}
	p.passa(reviewEvery)
	if l, diz := p.contato("novo"); l != "" || len(p.paradas()) != 1 || p.paradas()[0].Total != 9 {
		t.Errorf("a maioria ainda falha: %q %q %+v", l, diz, p.paradas())
	}
	for _, job := range comEles[9:] {
		p.encerra(job, jobs.StateDone, "ok")
	}
	p.passa(reviewEvery)
	if l, diz := p.contato("novo"); l != "curl 8.5.0-2ubuntu10.7" || len(p.paradas()) != 0 {
		t.Errorf("a maioria conseguiu: %q %q %+v", l, diz, p.paradas())
	}
}

// resultado grava um job da entrega já encerrado.
func (p *parque) resultado(maq, tipo, estado, detalhe string, params any) {
	p.t.Helper()
	ctx := p.t.Context()
	_, _ = p.st.SaveInventory(ctx, maq, protocol.InventoryReport{SchemaVersion: 1, Hash: maq})
	id, _ := p.st.NextJobID(ctx)
	raw, _ := json.Marshal(params)
	payload, _ := json.Marshal(jobs.Job{ID: id, MachineID: maq, Type: tipo, Params: raw})
	if err := p.st.CreateJob(ctx, store.NewJob{ID: id, MachineID: maq, Type: tipo, Signed: protocol.SignedJob{Payload: string(payload)}, CreatedBy: store.DeliveryAuthor, NotAfter: p.agora.Add(time.Hour)}); err != nil {
		p.t.Fatal(err)
	}
	if ok, err := p.st.FinishJob(ctx, id, estado, detalhe, p.agora); !ok || err != nil {
		p.t.Fatal(ok, err)
	}
}

func (p *parque) revisa() []Stopped {
	p.t.Helper()
	patches, apps, err := Review(p.t.Context(), p.st, p.agora)
	if err != nil {
		p.t.Fatal(err)
	}
	l := p.paradas()
	if fmt.Sprint(Stops(patches, apps)) != fmt.Sprint(l) {
		p.t.Errorf("o que a revisão devolve não é o que ficou gravado: %+v e %+v", Stops(patches, apps), l)
	}
	return l
}

// No Windows, um KB fecha muitas CVEs: a parada é dele inteiro, e aprovar mais uma CVE não a desfaz.
func TestParadaValeParaOKBInteiro(t *testing.T) {
	p := novoParque(t)
	kb := jobs.WinUpdateParams{Updates: []jobs.WinUpdate{{ID: "0b9b6f0c-1d2e-4f3a-9b8c-7d6e5f4a3b2c", KB: "5127648"}}}
	p.aprova("CVE-2026-1", "26200.7462 (KB5127648)", true)
	p.aprova("CVE-2026-2", "26100.7462 (KB5127648)", true) // a mesma atualização, no Windows 11 24H2
	p.aprova("CVE-2026-3", "26200.7500 (KB5130001)", true)
	p.passa(time.Minute)
	for i := range 5 {
		p.resultado(fmt.Sprintf("m%d", i), jobs.TypeWinUpdate, jobs.StateFailed, "0x80070643", kb)
	}
	quer := func(quando string, falhas, total int) {
		t.Helper()
		if l := p.revisa(); len(l) != 1 || l[0].Label != "KB5127648" || l[0].Failed != falhas || l[0].Total != total || l[0].Reason != "0x80070643" {
			t.Errorf("%s: %+v", quando, l)
		}
	}
	quer("parou", 5, 5)
	p.passa(time.Hour)
	p.aprova("CVE-2026-4", "26200.7462 (KB5127648)", true)
	quer("mais uma CVE dela aprovada", 5, 5)
	l, _ := p.st.PatchApprovals(t.Context())
	for _, a := range l {
		if parada := strings.Contains(a.FixedIn, "KB5127648"); (a.Stop != nil) != parada {
			t.Errorf("%s: %+v", a.Item, a.Stop)
		}
	}
	p.resultado("m5", jobs.TypeWinUpdate, jobs.StateFailed, "0x80070643", kb)
	quer("o que estava a caminho também falhou", 6, 6)
	// Retomada: as falhas de antes não contam.
	agora := p.agora.Add(time.Minute)
	if n, _ := p.st.SetPatchDelivery(t.Context(), l, &agora, true); n != 4 {
		t.Fatal(n)
	}
	if l := p.revisa(); len(l) != 0 {
		t.Errorf("retomada: %+v", l)
	}
}

// semResultados: os jobs antigos já foram apagados do banco.
type semResultados struct{ *store.Memory }

func (semResultados) DeliveryResults(context.Context, []string, time.Time, int) ([]store.DeliveryJob, error) {
	return nil, nil
}

func TestParadaFicaSemOsJobsAntigos(t *testing.T) {
	p := novoParque(t)
	p.aprova("curl", "8.5", true)
	stop := &store.DeliveryStop{Failed: 5, Total: 5, Reason: "sem espaço"}
	l, _ := p.st.PatchApprovals(t.Context())
	if err := p.st.StopPatchDelivery(t.Context(), l, stop); err != nil {
		t.Fatal(err)
	}
	if l, _, err := Review(t.Context(), semResultados{p.st}, p.agora); err != nil || len(l) != 1 || l[0].Stop == nil || *l[0].Stop != *stop {
		t.Errorf("%+v %v", l, err)
	}
}

// Um programa que falha em muitos para só ele, e a versão anterior não vai no lugar.
func TestProgramaParadoNaoSeguraOsOutros(t *testing.T) {
	p := novoParque(t)
	for _, a := range []store.ThirdPartyApproval{{AppID: "google-chrome", Version: "141.0"}, {AppID: "google-chrome", Version: "142.0"}, {AppID: "7zip", Version: "24.09"}} {
		quando := p.agora
		a.DeliverSince = &quando
		_, _ = p.st.ApproveThirdParty(t.Context(), a)
	}
	for i := range 5 {
		job, _, _ := p.plan.Job(t.Context(), "", "google-chrome", "142.0")
		p.resultado(fmt.Sprintf("m%d", i), jobs.TypeThirdParty, jobs.StateFailed, "1603", job)
	}
	p.maquina("pc", "Windows 11 Pro 25H2", nil)
	d := p.aval["pc"]
	d.ThirdParty = []protocol.ThirdPartyItem{{AppID: "google-chrome", Installed: "140.0"}, {AppID: "7zip", Installed: "23.01"}}
	p.aval["pc"] = d
	if l, _ := p.contato("pc"); l != "7zip 24.09" {
		t.Errorf("só o outro: %q", l)
	}
	if n, _ := p.s.Status("pc", "google-chrome"); !n.Stop || !strings.Contains(n.Why, "5 dos últimos 5 computadores não conseguiram (1603)") {
		t.Errorf("o que parou: %+v", n)
	}
	if l := p.paradas(); len(l) != 1 || l[0].Label != "google-chrome 142.0" || l[0].App != "google-chrome" {
		t.Errorf("paradas: %+v", l)
	}
}

// O servidor que esperava a janela não recebe de madrugada o que parou durante o dia; o resto do pedido dele é refeito.
func TestParadaCancelaOQueEsperavaAJanela(t *testing.T) {
	p := novoParque(t)
	p.janela = &window.Window{Days: window.AllDays, Start: 22 * time.Hour, Duration: 4 * time.Hour, Location: time.UTC}
	p.aprova("curl", "8.5.0-2ubuntu10.7", true)
	p.aprova("bash", "5.2-3", true)
	p.maquina("srv", "Ubuntu 24.04", &protocol.LinuxState{}, pendente("curl", "8.5.0-2ubuntu10.7"), pendente("bash", "5.2-3"))
	if l, _ := p.contato("srv"); l != "curl 8.5.0-2ubuntu10.7, bash 5.2-3" {
		t.Fatalf("esperando a janela: %q", l)
	}
	for i := range 5 {
		id := fmt.Sprintf("m%d", i)
		p.maquina(id, "Ubuntu 24.04", estacao, pendente("curl", "8.5.0-2ubuntu10.7"))
		if l, diz := p.contato(id); l == "" {
			t.Fatalf("%s: %q", id, diz)
		}
		p.termina(id, jobs.StateFailed, "dependência quebrada")
	}
	p.passa(contactGap)
	if l, diz := p.contato("srv"); l != "bash 5.2-3" {
		t.Errorf("refeito sem a que parou: %q %q", l, diz)
	}
	l, _ := p.st.Jobs(t.Context(), "srv", 5)
	if len(l) != 2 || l[0].State != jobs.StatePending || l[1].State != jobs.StateCanceled || l[1].Detail != store.DeliveryChanged {
		t.Errorf("os pedidos do servidor: %+v", l)
	}
}
