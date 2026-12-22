package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/pkgcache"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// TestRoboAprovaTerceirosEPedido: pelo robô, o pedido do autoatendimento vira job (como no
// painel) e a versão guardada de terceiros fica aprovada; os dois na trilha "via Telegram".
func TestRoboAprovaTerceirosEPedido(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("C", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	m, _ := thirdparty.Default()
	_, priv, _ := jobs.GenerateKey()
	dir := t.TempDir()
	h, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithContent(dir, nil), api.WithThirdPartyManifest(thirdparty.NewLive(m)),
		api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))

	// O pedido do autoatendimento (como em TestAutoatendimentoComAprovacao).
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)
	_, _ = st.SaveInventory(ctx, maq.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "w",
		OS:       protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Arch: "amd64", Hostname: "pc-lab-01"},
		Software: []protocol.Software{{Name: "7-Zip 26.01 (x64)", Version: "26.01", Publisher: "Igor Pavlov", Scope: "machine"}}})
	inst := []byte(strings.Repeat("7z", 100))
	sum := sha256.Sum256(inst)
	sha := hex.EncodeToString(sum[:])
	_ = os.MkdirAll(filepath.Join(dir, "pacotes"), 0o750)
	_ = os.WriteFile(filepath.Join(dir, "pacotes", pkgcache.FileName(sha, false)), inst, 0o640)
	_, _ = st.SaveThirdPartyPackage(ctx, store.ThirdPartyPackage{AppID: "7zip", Version: "26.04", Type: "exe", Architecture: "x64",
		SHA256: sha, Size: int64(len(inst)), Arguments: "/S"})
	_, _ = st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "7zip", Version: "26.04", ApprovedBy: "thyago", ApprovedAt: time.Now().UTC()})
	if r := pagina(h, "POST", "/painel/configuracao/autoatendimento", sessaoAdmin, url.Values{"app": {"7zip"}, "atualizar": {"1"}, "aprovacao": {"1"}}); r.Code != 303 {
		t.Fatalf("oferta: %d", r.Code)
	}
	body, _ := json.Marshal(protocol.SelfServiceRequest{SelfServiceUser: protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`}, App: "7zip", Action: "atualizar"})
	var pr protocol.SelfServiceResponse
	_ = json.Unmarshal(envia(h, "POST", protocol.SelfServiceRequestPath, maq.Credential, body).Body.Bytes(), &pr)
	if pr.Status != protocol.SelfServiceApproval {
		t.Fatalf("pedido: %+v", pr)
	}
	// Uma versão nova guardada, sem aprovação.
	_, _ = st.SaveThirdPartyPackage(ctx, store.ThirdPartyPackage{AppID: "7zip", Version: "26.05", Type: "exe", Architecture: "x64",
		SHA256: strings.Repeat("b", 64), Size: 10, Arguments: "/S"})

	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("QQQQQQQQ33"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("QQQQQQQQ33"), 55, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	cs := f.passo(t, msgPriv(1, 1, 55, "/pendencias"))
	lista := tgTexto(cs)
	if !strings.Contains(lista, "Atualizações de terceiros (1)") || !strings.Contains(lista, "7-Zip 26.05") ||
		!strings.Contains(lista, "Pedidos do autoatendimento (1)") || !strings.Contains(lista, `EXEMPLO\ana.souza em pc-lab-01`) {
		t.Fatalf("lista:\n%s", lista)
	}
	bs := tgBotoes(cs)
	if len(bs) != 3 { // o curl do ambiente, o 7-Zip e o pedido
		t.Fatalf("botões: %v", bs)
	}
	var u, delta int64 = 2, 0
	aprova := func(data string) string {
		t.Helper()
		f.passo(t, botao(u, 55, data, 10, true))
		f.passo(t, botao(u+1, 55, "c:"+strings.TrimPrefix(data, "a:"), 11, true))
		cs := f.passo(t, msgPriv(u+2, u+2, 55, codigoAgora(segredo, delta)))
		u, delta = u+3, delta+1 // cada aprovação, um código novo
		return tgTexto(cs)
	}
	if s := aprova(bs[2]); !strings.Contains(s, "Aprovado por thyago: job") {
		t.Fatalf("pedido:\n%s", s)
	}
	if l, _ := st.Jobs(ctx, maq.MachineID, 10); len(l) != 1 {
		t.Fatalf("jobs: %+v", l)
	}
	if s := aprova(bs[1]); !strings.Contains(s, "Aprovada por thyago.") {
		t.Fatalf("terceiros:\n%s", s)
	}
	if ap, _ := st.ThirdPartyApprovals(ctx); len(ap) != 2 {
		t.Fatalf("aprovações de terceiros: %+v", ap)
	}
	for _, acao := range []string{"autoatendimento.aprovar", "terceiros.aprovar"} {
		ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: acao})
		if len(ev) != 1 || ev[0].Remote != "telegram" || !strings.Contains(ev[0].Detail, "via Telegram") || ev[0].Username != "thyago" {
			t.Errorf("trilha %s: %+v", acao, ev)
		}
	}
	if cs := f.passo(t, msgPriv(u, u, 55, "/pendencias")); strings.Contains(tgTexto(cs), "7-Zip") || strings.Contains(tgTexto(cs), "pc-lab-01") {
		t.Errorf("depois:\n%s", tgTexto(cs))
	}
}

// TestRoboContaLocalRemovida: a conta local que sai do painel (ou deixa de ser admin) perde o
// robô na hora, mesmo com o vínculo dentro do prazo.
func TestRoboContaLocalRemovida(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("D", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, st, _ := ambientePaginas(t, api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	hash, _ := panel.HashPassword("Senha-de-teste-1")
	_ = st.CreatePanelUser(ctx, panel.User{Name: "maria", Role: panel.RoleAdmin, PasswordHash: hash})
	autenticadorDeTeste(t, st, chave, panel.SourceLocal, "maria")
	_ = st.NewTelegramCode(ctx, panel.SourceLocal, "maria", api.TelegramCodeHash("MMMMMMMM44"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("MMMMMMMM44"), 66, "Maria", time.Now()); err != nil {
		t.Fatal(err)
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()
	if cs := f.passo(t, msgPriv(1, 1, 66, "/pendencias")); !strings.Contains(tgTexto(cs), "Correções do sistema") {
		t.Fatalf("admin local:\n%s", tgTexto(cs))
	}
	if _, err := st.DeletePanelUser(ctx, "maria"); err != nil {
		t.Fatal(err)
	}
	if cs := f.passo(t, msgPriv(2, 2, 66, "/pendencias")); !strings.Contains(tgTexto(cs), "não está vinculado") {
		t.Errorf("removida:\n%s", tgTexto(cs))
	}
	// Um vínculo que sobrasse (feito por fora) também não basta: a conta é conferida a cada pedido.
	autenticadorDeTeste(t, st, chave, panel.SourceLocal, "maria")
	_ = st.NewTelegramCode(ctx, panel.SourceLocal, "maria", api.TelegramCodeHash("MMMMMMMM55"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("MMMMMMMM55"), 66, "Maria", time.Now()); err != nil {
		t.Fatal(err)
	}
	if cs := f.passo(t, msgPriv(3, 3, 66, "/pendencias")); !strings.Contains(tgTexto(cs), "não é admin no painel") {
		t.Errorf("vínculo de conta que não existe:\n%s", tgTexto(cs))
	}
}
