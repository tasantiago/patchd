package api_test

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// contasFalsas: a situação das contas, como o AD responderia.
type contasFalsas struct {
	mu   sync.Mutex
	sit  map[string]panel.AccountState
	erro error
}

func (f *contasFalsas) poe(nome string, s panel.AccountState) {
	f.mu.Lock()
	f.sit[nome] = s
	f.mu.Unlock()
}
func (f *contasFalsas) falha(err error) { f.mu.Lock(); f.erro = err; f.mu.Unlock() }
func (f *contasFalsas) confere(_ context.Context, nomes []string) (map[string]panel.AccountState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.sit), f.erro
}

// O pedido de 01/01/2027: desativada no AD, a pessoa fica sem o robô e sem o painel; reativada (foi engano), volta sozinha.
func TestContaDesativadaNoAD(t *testing.T) {
	f := &contasFalsas{sit: map[string]panel.AccountState{"thyago": panel.AccountActive, "bruno": panel.AccountActive}}
	r := novoRobo(t, api.WithADInfo(api.ADInfo{}), api.WithAccountCheck(f.confere))
	ctx := t.Context()
	_ = r.st.NewTelegramCode(ctx, panel.SourceAD, "bruno", api.TelegramCodeHash("BRUNOBRUN2"), time.Now().Add(time.Minute), time.Now())
	if _, err := r.st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("BRUNOBRUN2"), 82, "Bruno", time.Now()); err != nil {
		t.Fatal(err)
	}
	autenticadorDeTeste(t, r.st, chaveDeTeste(t), panel.SourceAD, "bruno")
	agora := time.Now().UTC()
	sessaoDoBruno := func() { // e uma pelo RHBK, com o mesmo nome
		for s, origem := range map[string]string{"pts_bruno-ad": panel.SourceAD, "pts_bruno-rhbk": panel.SourceOIDC} {
			if err := r.st.CreatePanelSession(ctx, identity.Hash(s), panel.Session{Username: "bruno", Role: panel.RoleAdmin, Source: origem,
				CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
				t.Fatal(err)
			}
		}
	}
	sessoes := func() (n int) {
		l, _ := r.st.PanelSessions(ctx)
		for _, s := range l {
			if s.Username == "bruno" {
				n++
			}
		}
		return n
	}
	confere := func() string {
		t.Helper()
		x := pagina(r.h, "POST", "/painel/configuracao/acesso/conferir-contas", sessaoAdmin, url.Values{})
		if x.Code != http.StatusSeeOther {
			t.Fatalf("conferir: %d", x.Code)
		}
		return x.Header().Get("Location")
	}
	robo := func() string {
		r.upd++
		return tgTexto(r.passo(t, msgPriv(r.upd, r.upd, 82, "/pendencias")))
	}
	vinculo := func() store.TelegramLink { l, _, _ := r.st.TelegramLinkByID(ctx, 82); return l }
	eventos := func(acao string) int {
		ev, _ := r.st.AuditEvents(ctx, store.AuditFilter{Action: acao})
		return len(ev)
	}

	sessaoDoBruno()
	if l := confere(); !strings.Contains(l, "contas=ok") || strings.Contains(robo(), "🔒") || sessoes() != 2 {
		t.Fatalf("ativa: %s, %d sessões", l, sessoes())
	}

	// Desativada: o robô recusa, as sessões acabam, e o vínculo fica.
	f.poe("bruno", panel.AccountDisabled)
	confere()
	if s := robo(); !strings.Contains(s, "Sua conta está desativada no AD") || !strings.Contains(s, "volta sozinho") {
		t.Errorf("robô com a conta desativada:\n%s", s)
	}
	antes := vinculo()
	if antes.TelegramID != 82 || antes.Blocked != "desativada" || antes.BlockedAt == nil || sessoes() != 0 {
		t.Errorf("bloqueada: %+v, %d sessões", antes, sessoes())
	}
	if b := pagina(r.h, "GET", "/painel/configuracao?aba=telegram", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "bloqueado: conta desativada no AD desde") || !strings.Contains(b, "1 bloqueada(s)") {
		t.Error("a aba do Telegram não mostra o bloqueio")
	}
	// Quem não foi desativado segue.
	if s, _, _ := r.st.TelegramLinkByID(ctx, 81); s.Blocked != "" {
		t.Errorf("outra conta: %+v", s)
	}

	// O AD fora do ar, ou sem dizer a situação, não muda nada: nem solta quem está bloqueado, nem bloqueia os outros.
	f.falha(errors.New("AD indisponível: tempo esgotado"))
	if l := confere(); !strings.Contains(l, "contas=falhou") || vinculo().Blocked == "" {
		t.Errorf("AD fora: %s %+v", l, vinculo())
	}
	if b := pagina(r.h, "GET", "/painel/configuracao?aba=acesso", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "A conferência está falhando.") || !strings.Contains(b, "tempo esgotado") {
		t.Error("a aba Acesso não mostra a falha")
	}
	f.falha(nil)
	f.poe("bruno", panel.AccountUnknown)
	f.poe("thyago", panel.AccountUnknown)
	confere()
	if l, _, _ := r.st.TelegramLinkByID(ctx, 81); vinculo().Blocked == "" || l.Blocked != "" {
		t.Errorf("sem dados: %+v %+v", vinculo(), l)
	}
	if b := pagina(r.h, "GET", "/painel/configuracao?aba=acesso", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "não enxerga a situação de: bruno, thyago") {
		t.Error("a aba Acesso não diz quem a conta de leitura não enxerga")
	}

	// Reativada: volta sozinha, com o mesmo vínculo e o mesmo autenticador.
	f.poe("thyago", panel.AccountActive)
	f.poe("bruno", panel.AccountActive)
	confere()
	confere()
	if s := robo(); strings.Contains(s, "🔒") {
		t.Errorf("reativada:\n%s", s)
	}
	if d := vinculo(); d.Blocked != "" || d.BlockedAt != nil || string(d.TOTPSecret) != string(antes.TOTPSecret) || !d.LinkedAt.Equal(*antes.LinkedAt) {
		t.Errorf("reativada: %+v", d)
	}
	if b, l := eventos("conta.bloqueada"), eventos("conta.liberada"); b != 1 || l != 1 {
		t.Errorf("auditoria: %d bloqueios, %d liberações", b, l)
	}

	// Vencida e apagada também bloqueiam.
	for _, s := range []panel.AccountState{panel.AccountExpired, panel.AccountMissing} {
		sessaoDoBruno()
		f.poe("bruno", s)
		confere()
		if v := vinculo(); v.Blocked != string(s) || !strings.Contains(robo(), "Sua conta está "+string(s)) {
			t.Errorf("%s: %+v", s, v)
		}
		f.poe("bruno", panel.AccountActive)
		confere()
	}
}

// Quem a conta de leitura nunca achou não é bloqueado: ela pode não enxergar a unidade da pessoa. E quem entra no painel
// com a senha do AD está ativo, mesmo que a conferência tenha sido desligada com o bloqueio de pé.
func TestContaNuncaAchadaNaoBloqueia(t *testing.T) {
	f := &contasFalsas{sit: map[string]panel.AccountState{"thyago": panel.AccountMissing}}
	r := novoRobo(t, api.WithADInfo(api.ADInfo{}), api.WithAccountCheck(f.confere))
	link := func() store.TelegramLink { l, _, _ := r.st.TelegramLinkByID(t.Context(), 81); return l }
	confere := func() {
		if x := pagina(r.h, "POST", "/painel/configuracao/acesso/conferir-contas", sessaoAdmin, url.Values{}); x.Code != http.StatusSeeOther {
			t.Fatalf("conferir: %d", x.Code)
		}
	}
	confere()
	if link().Blocked != "" {
		t.Fatalf("nunca achada: %+v", link())
	}
	if b := pagina(r.h, "GET", "/painel/configuracao?aba=acesso", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "não bloqueadas: thyago") {
		t.Error("a tela não diz quem não foi achado")
	}
	if _, err := r.st.SetTelegramBlocked(t.Context(), panel.SourceAD, "thyago", "desativada", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetTelegramRole(t.Context(), panel.SourceAD, "thyago", panel.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if l := link(); l.Blocked != "" || l.BlockedAt != nil || l.ADSeen {
		t.Errorf("depois de entrar no painel: %+v", l)
	}
	if x := pagina(r.h, "POST", "/painel/configuracao/acesso/conferir-contas", sessaoTeste, url.Values{}); x.Code != http.StatusForbidden {
		t.Errorf("leitura confere: %d", x.Code)
	}
}

// Sem a conta de leitura, nada muda, e a tela diz o que falta.
func TestContasDesligada(t *testing.T) {
	h, _, _ := ambientePaginas(t, api.WithADInfo(api.ADInfo{}), api.WithAccountCheck(func(context.Context, []string) (map[string]panel.AccountState, error) {
		return nil, panel.ErrAccountsOff
	}))
	if x := pagina(h, "POST", "/painel/configuracao/acesso/conferir-contas", sessaoAdmin, url.Values{}); !strings.Contains(x.Header().Get("Location"), "contas=desligada") {
		t.Errorf("desligada: %s", x.Header().Get("Location"))
	}
	if b := pagina(h, "GET", "/painel/configuracao?aba=acesso", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "continua com o robô do Telegram até alguém desvincular") {
		t.Error("a tela não diz o que falta")
	}
}
