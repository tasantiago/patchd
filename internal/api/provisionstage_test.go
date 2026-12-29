package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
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

// sinal dá o sinal do pen drive e devolve a resposta.
func sinal(h http.Handler, token, etapa, serie string) (int, string) {
	r := httptest.NewRequest("POST", provision.StagePath, strings.NewReader(url.Values{"etapa": {etapa}, "serie": {serie}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, strings.TrimSpace(w.Body.String())
}

// As etapas da instalação: o pen drive pergunta, conta, e a ficha e o canal mostram.
func TestEtapasDaInstalacao(t *testing.T) {
	ctx := context.Background()
	defer api.SetTelegramResultsEvery(0)()
	const canal = "@alertas_exemplo"
	r := novoRoboNoCanal(t, canal)
	n := navegador{t, r.h}
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := r.st.CreateProvisionToken(ctx, 1, hash, "ficha 1", time.Now().Add(48*time.Hour), 3); err != nil {
		t.Fatal(err)
	}
	for nome, c := range map[string]struct {
		token, etapa string
		quer         int
	}{
		"sem token": {"", provision.StageStarted, http.StatusUnauthorized}, "credencial de máquina": {"patchd_mch_x", provision.StageStarted, http.StatusUnauthorized},
		"token inventado": {identity.EnrollmentPrefix + "inventado", provision.StageStarted, http.StatusUnauthorized}, "etapa inventada": {tok, "explodiu", http.StatusUnprocessableEntity},
	} {
		if code, _ := sinal(r.h, c.token, c.etapa, "X"); code != c.quer {
			t.Errorf("%s: %d, quero %d", nome, code, c.quer)
		}
	}
	// Um token de registro comum não é de ficha nenhuma.
	comum, h2 := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := r.st.CreateEnrollmentToken(ctx, h2, "comum", time.Now().Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	if code, _ := sinal(r.h, comum, provision.StageStarted, "X"); code != http.StatusUnauthorized {
		t.Errorf("token comum: %d", code)
	}
	// Sem autorização, o pen drive ouve que não.
	if code, s := sinal(r.h, tok, provision.StageStarted, "ABC1200"); code != http.StatusOK || s != provision.StageMayNot {
		t.Errorf("sem autorização: %d %q", code, s)
	}
	if c, loc := n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"1"}, "ciente": {"sim"}}); c != http.StatusSeeOther || !strings.Contains(loc, "feito") {
		t.Fatalf("autorizar: %d %s", c, loc)
	}
	r.diz(t, "/ajuda") // o canal fica em dia

	passo := func(etapa, serie string) (novas, mudadas []tgChamada) {
		t.Helper()
		if code, s := sinal(r.h, tok, etapa, serie); code != http.StatusOK || s != provision.StageMay {
			t.Fatalf("%s: %d %q", etapa, code, s)
		}
		antes := len(r.todas())
		r.diz(t, "/ajuda")
		return doCanal(r.todas()[antes:], canal)
	}
	// O computador errado: sai outra mensagem, porque alguém precisa agir.
	novas, _ := passo(provision.StageWrong, "XYZ<9>")
	if len(novas) != 1 || !strings.Contains(tgTexto(novas), "ligado em outro computador") {
		t.Errorf("computador errado, no canal: %d %s", len(novas), tgTexto(novas))
	}
	n.tem("computador errado", n.ver(sessaoAdmin, p), "ligado em outro computador", "Nada foi apagado", "série XYZ&lt;9&gt;", "Pode formatar")
	// O certo: a mesma mensagem muda no lugar.
	novas, mudadas := passo(provision.StageStarted, "ABC1200")
	if len(novas) != 0 || !strings.Contains(tgTexto(mudadas), "Instalando desde") {
		t.Errorf("começou: %d novas, %s", len(novas), tgTexto(mudadas))
	}
	n.tem("começou", n.ver(sessaoAdmin, p), "<h2>Instalando</h2>", "A instalação começou", "Desfazer a autorização")
	n.tem("a lista", n.ver(sessaoTeste, "/painel/provisionamento"), "instalando")
	if _, mudadas = passo(provision.StageCopied, ""); !strings.Contains(tgTexto(mudadas), "falta a primeira partida") {
		t.Errorf("copiado: %s", tgTexto(mudadas))
	}
	n.tem("copiado", n.ver(sessaoAdmin, p), "O sistema está no disco", "Falta a primeira partida")

	// Horas sem sinal: o canal avisa uma vez, numa mensagem nova; o próximo sinal volta a mudar no lugar.
	if _, _, _, err := r.st.StageProvisionOrder(ctx, hash, provision.Signal{Stage: provision.StageStarted}, time.Now().Add(-4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	antes := len(r.todas())
	r.diz(t, "/ajuda")
	r.diz(t, "/ajuda")
	if novas, _ = doCanal(r.todas()[antes:], canal); len(novas) != 1 || !strings.Contains(tgTexto(novas), "Sem sinal desde") {
		t.Errorf("sem sinal: %d mensagens novas, %s", len(novas), tgTexto(novas))
	}
	if novas, mudadas = passo(provision.StageCopied, ""); len(novas) != 0 || !strings.Contains(tgTexto(mudadas), "falta a primeira partida") {
		t.Errorf("voltou a dar sinal: %d novas, %s", len(novas), tgTexto(mudadas))
	}

	// Desfazer no meio: o pen drive, ligado de novo, ouve que não.
	if _, loc, _ := n.manda(sessaoAdmin, p+"/desautorizar", url.Values{"nota": {"era outro"}}); !strings.Contains(loc, "feito") {
		t.Fatalf("desfazer: %s", loc)
	}
	if code, s := sinal(r.h, tok, provision.StageStarted, "ABC1200"); code != http.StatusOK || s != provision.StageMayNot {
		t.Errorf("depois de desfazer: %d %q", code, s)
	}
	l, _ := r.st.ProvisionOrders(ctx, store.ProvisionFilter{})
	if len(l) != 1 || l[0].State != provision.Prepared || l[0].Stage != "" {
		t.Errorf("a ficha: %+v", l)
	}
}

// Vencida a autorização, a ficha pode mudar de computador: o pen drive de antes não ouve "pode" quando ela é autorizada de novo, nem registra ninguém.
func TestFichaAlteradaDerrubaOPenDrive(t *testing.T) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Second)
	h, st, _ := ambientePaginas(t, api.WithClock(func() time.Time { return agora }))
	n := navegador{t, h}
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	autoriza := func(tombo string) {
		t.Helper()
		if _, loc := n.autoriza(sessaoAdmin, p, url.Values{"confirma": {tombo}, "prazo": {"1"}}); !strings.HasSuffix(loc, "feito=autorizada") {
			t.Fatal(loc)
		}
	}
	autoriza("41200")
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if id, err := st.CreateProvisionToken(ctx, 1, hash, "ficha 1", agora.Add(96*time.Hour), 3); id == 0 || err != nil {
		t.Fatal(id, err)
	}
	if _, r := sinal(h, tok, provision.StageStarted, "ABC1200"); r != provision.StageMay {
		t.Fatalf("autorizada: %q", r)
	}
	if ok, err := st.RevokeProvisionOrder(ctx, 1, "teste", "volta ao começo sem passar pelo painel", agora); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, loc, b := n.manda(sessaoAdmin, p, url.Values{"imagem": {"1"}, "tombo": {"50300"}, "serie": {"SN50300"}, "nome": {"PC-050300"}}); !strings.HasSuffix(loc, "feito=alterada") {
		t.Fatal(loc, b)
	}
	autoriza("50300")
	if _, r := sinal(h, tok, provision.StageStarted, "ABC1200"); r != provision.StageMayNot {
		t.Errorf("o pen drive do computador de antes ouve %q", r)
	}
}

// O pen drive de apagar sem perguntar, ligado de novo: o servidor diz que já foi, a ficha e o canal mostram, e alguém libera.
func TestPenDriveApagaUmaVez(t *testing.T) {
	ctx := context.Background()
	defer api.SetTelegramResultsEvery(0)()
	const canal = "@alertas_exemplo"
	r := novoRoboNoCanal(t, canal)
	abreSessaoDe(t, r.st, sessaoN1, "ana.souza", panel.RoleSupport)
	n := navegador{t, r.h}
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := r.st.CreateProvisionToken(ctx, 1, hash, "ficha 1", time.Now().Add(48*time.Hour), 3); err != nil {
		t.Fatal(err)
	}
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"1"}, "ciente": {"sim"}})
	pede := func(partida string) string {
		t.Helper()
		req := httptest.NewRequest("POST", provision.StagePath, strings.NewReader(url.Values{"etapa": {provision.StageStarted}, "serie": {"ABC1200"}, "apaga": {"sim"}, "partida": {partida}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		r.h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("sinal: %d", w.Code)
		}
		return strings.TrimSpace(w.Body.String())
	}
	const uma, outra = "11111111-2222-4333-8444-555555555555", "99999999-2222-4333-8444-555555555555"
	if s := pede(uma); s != provision.StageMay {
		t.Fatalf("a primeira vez: %q", s)
	}
	if s := pede(uma); s != provision.StageMay {
		t.Errorf("o mesmo pedido, repetido: %q", s)
	}
	r.diz(t, "/ajuda")
	if s := pede(outra); s != provision.StageMayOnce {
		t.Fatalf("a segunda partida: %q", s)
	}
	antes := len(r.todas())
	r.diz(t, "/ajuda")
	if novas, _ := doCanal(r.todas()[antes:], canal); len(novas) != 1 || !strings.Contains(tgTexto(novas), "ia apagar o computador outra vez") {
		t.Errorf("no canal: %s", tgTexto(novas))
	}
	n.tem("a ficha", n.ver(sessaoN1, p), "O pen drive ia apagar o computador outra vez", "tire-o e ligue de novo", "Liberar para apagar outra vez", "Desta vez, nada foi apagado")
	if b := n.ver(sessaoTeste, p); strings.Contains(b, "Liberar para apagar") {
		t.Error("a leitura vê o botão de liberar")
	}
	n.tem("a bancada", n.ver(sessaoAdmin, "/painel/provisionamento/bancada"), "ia apagar outra vez")
	if c, _, _ := n.manda(sessaoTeste, p+"/liberar", url.Values{"confirma": {"41200"}}); c != http.StatusForbidden {
		t.Errorf("a leitura liberou: %d", c)
	}
	if _, loc, _ := n.manda(sessaoN1, p+"/liberar", url.Values{"confirma": {"99999"}}); !strings.Contains(loc, "erro") {
		t.Errorf("liberou com o tombo errado: %s", loc)
	}
	if s := pede(outra); s != provision.StageMayOnce {
		t.Errorf("antes de liberar: %q", s)
	}
	if _, loc, _ := n.manda(sessaoN1, p+"/liberar", url.Values{"confirma": {"41200"}}); !strings.Contains(loc, "feito=liberada") {
		t.Fatalf("liberar: %s", loc)
	}
	if b := n.ver(sessaoN1, p); strings.Contains(b, `id="liberar"`) {
		t.Error("a ficha ainda pede para liberar")
	}
	if _, loc, _ := n.manda(sessaoN1, p+"/liberar", url.Values{"confirma": {"41200"}}); !strings.Contains(loc, "erro") {
		t.Errorf("liberou duas vezes: %s", loc)
	}
	if s := pede(outra); s != provision.StageMay {
		t.Errorf("liberado: %q", s)
	}
	if l, _ := r.st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.liberar"}); len(l) != 1 || l[0].Username != "ana.souza" {
		t.Errorf("auditoria: %+v", l)
	}
}

// O disco que o patchd conhecia aparece antes de autorizar; o pen drive que acha outro para, e o que se libera é aquele.
func TestPenDriveComOutroDisco(t *testing.T) {
	ctx := context.Background()
	r := novoRobo(t)
	st, h := r.st, r.h
	n := navegador{t, h}
	pc := n.registraComo(st, "inst-disco", "uuid-disco", "ABC1200", "PC-041200")
	n.inventario(pc, "Windows 11 Pro", "PC-041200", "ABC1200")
	const gb = 1000 * 1000 * 1000
	if err := st.SaveHostState(ctx, pc.id, &protocol.MachineState{Disks: []protocol.Disk{
		{Mount: "C:", Model: "NVMe SAMSUNG MZVLB512HBJQ-000L7", Bus: "NVMe", TotalBytes: 500 * gb}, {Mount: "E:", Model: "Cruzer", Bus: "USB", TotalBytes: 16 * gb}}}, "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	b := n.ver(sessaoAdmin, p)
	n.tem("antes de autorizar", b, "NVMe SAMSUNG MZVLB512HBJQ-000L7 (ao menos 500 GB)")
	if strings.Contains(b, "Cruzer") {
		t.Error("o pen drive da pessoa entrou como disco do computador")
	}
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"1"}, "ciente": {"sim"}})
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateProvisionToken(ctx, 1, hash, "ficha 1", time.Now().Add(48*time.Hour), 3); err != nil {
		t.Fatal(err)
	}
	pede := func(modelo, id string) string {
		t.Helper()
		req := httptest.NewRequest("POST", provision.StagePath, strings.NewReader(url.Values{"etapa": {provision.StageStarted}, "serie": {"ABC1200"}, "apaga": {"sim"}, "partida": {"11111111-2222-4333-8444-555555555555"},
			"disco": {id}, "modelo": {modelo}, "tamanho": {"512000000000"}, "vazio": {"nao"}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return strings.TrimSpace(w.Body.String())
	}
	if s := pede("KINGSTON <b>SA400", "naa.2"); s != provision.StageMayDisk {
		t.Fatalf("outro disco: %q", s)
	}
	b = n.ver(sessaoAdmin, p)
	n.tem("a ficha", b, "O disco não é o que se esperava", "KINGSTON &lt;b&gt;SA400, 512 GB, identificador naa.2", "conhecia neste computador", "Liberar para apagar este disco")
	n.tem("a bancada", n.ver(sessaoAdmin, "/painel/provisionamento/bancada"), "o disco não é o que se esperava")
	if _, loc, _ := n.manda(sessaoAdmin, p+"/liberar", url.Values{"confirma": {"41200"}}); !strings.Contains(loc, "feito=liberada") {
		t.Fatalf("liberar: %s", loc)
	}
	if l, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "provisionamento.liberar"}); len(l) != 1 || !strings.Contains(l[0].Detail, "naa.2") {
		t.Errorf("a auditoria não diz qual disco: %+v", l)
	}
	if s := pede("SAMSUNG MZVLB512HBJQ-000L7", "eui.9"); s != provision.StageMayDisk {
		t.Errorf("liberou um disco, e outro passou: %q", s)
	}
}

// O instalador que para com erro: a ficha, a bancada e o canal dizem, com o que ele escreveu e sem o que pareça senha; o pen drive de apagar é liberado dali, e
// cancelar depois disso diz que o disco pode ter ficado pela metade.
func TestInstaladorParouComErro(t *testing.T) {
	ctx := context.Background()
	defer api.SetTelegramResultsEvery(0)()
	const canal = "@alertas_exemplo"
	r := novoRoboNoCanal(t, canal)
	n := navegador{t, r.h}
	p := n.fichaPronta(url.Values{"tombo": {"41200"}, "serie": {"ABC1200"}, "nome": {"PC-041200"}})
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := r.st.CreateProvisionToken(ctx, 1, hash, "ficha 1", time.Now().Add(48*time.Hour), 3); err != nil {
		t.Fatal(err)
	}
	n.autoriza(sessaoAdmin, p, url.Values{"confirma": {"41200"}, "prazo": {"1"}, "ciente": {"sim"}})
	manda := func(f url.Values) string {
		t.Helper()
		req := httptest.NewRequest("POST", provision.StagePath, strings.NewReader(f.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		r.h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("sinal: %d", w.Code)
		}
		return strings.TrimSpace(w.Body.String())
	}
	comeca := url.Values{"etapa": {provision.StageStarted}, "serie": {"ABC1200"}, "apaga": {"sim"}, "partida": {"11111111-2222-4333-8444-555555555555"}}
	if s := manda(comeca); s != provision.StageMay {
		t.Fatalf("começar: %q", s)
	}
	r.diz(t, "/ajuda")
	antes := len(r.todas())
	manda(url.Values{"etapa": {provision.StageFailed}, "serie": {"ABC1200"}, "motivo": {"mkfs failed: No space left; <b>x</b>; password=Segredo1 ; $6$sal$resumo; patchd_enr_abc" + strings.Repeat(" e", 900)}})
	r.diz(t, "/ajuda")
	if novas, _ := doCanal(r.todas()[antes:], canal); len(novas) != 1 || !strings.Contains(tgTexto(novas), "O instalador parou com erro") {
		t.Errorf("no canal: %s", tgTexto(novas))
	}
	b := n.ver(sessaoAdmin, p)
	n.tem("a ficha", b, "O instalador parou com erro", "mkfs failed: No space left", "&lt;b&gt;x", "pela metade", "Liberar para apagar outra vez")
	for _, segredo := range []string{"Segredo1", "resumo;", "patchd_enr_abc", "<b>x"} {
		if strings.Contains(b, segredo) {
			t.Errorf("a ficha mostra %q", segredo)
		}
	}
	n.tem("a bancada", n.ver(sessaoAdmin, "/painel/provisionamento/bancada"), "o instalador parou com erro")
	// O mesmo pen drive começa de novo depois de alguém liberar.
	comeca.Set("partida", "99999999-2222-4333-8444-555555555555")
	if s := manda(comeca); s != provision.StageMayOnce {
		t.Errorf("sem liberar: %q", s)
	}
	n.manda(sessaoAdmin, p+"/liberar", url.Values{"confirma": {"41200"}})
	if s := manda(comeca); s != provision.StageMay {
		t.Errorf("liberada: %q", s)
	}
	n.manda(sessaoAdmin, p+"/cancelar", url.Values{"nota": {"não vai mais ser usado aqui"}})
	n.tem("cancelada no meio", n.ver(sessaoAdmin, p), "A instalação já tinha começado")

	q := n.fichaPronta(url.Values{"tombo": {"41201"}, "serie": {"ABC1201"}, "nome": {"PC-041201"}})
	n.autoriza(sessaoAdmin, q, url.Values{"confirma": {"41201"}, "prazo": {"1"}, "ciente": {"sim"}})
	n.manda(sessaoAdmin, q+"/cancelar", url.Values{"nota": {"não vai mais ser formatado"}})
	n.tem("cancelada antes", n.ver(sessaoAdmin, q), "Nenhum sinal de que a instalação tenha começado")
}
