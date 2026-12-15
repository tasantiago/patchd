package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// TestRoboAprovaEmLote (docs/telegram.md, "Aprovar em lote"): o /pendencias tem "Aprovar
// todas as correções", "Aprovar só as graves" e "Aprovar todas de terceiros"; a confirmação
// mostra a lista fechada do botão; com um código, o lote inteiro é aprovado como no painel
// (só o que ainda está pendente; o que outra pessoa aprovou antes fica com ela) e vai para a
// trilha "via Telegram".
func TestRoboAprovaEmLote(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("K", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	m, _ := thirdparty.Default()
	// 3 pacotes do Linux (curl explorado e alto; bluez e rsync médios) e 2+3 CVEs do Windows
	// (uma crítica explorada, uma importante, 3 moderadas): 8 correções, 3 graves.
	_, st, _ := ambienteLote(t, 3, api.WithThirdPartyManifest(thirdparty.NewLive(m)),
		api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("LOTLOTLOT2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("LOTLOTLOT2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []store.ThirdPartyPackage{
		{AppID: "7zip", Version: "26.04", Type: "exe", Architecture: "x64", SHA256: strings.Repeat("a", 64), Size: 1, Arguments: "/S"},
		{AppID: "notepad-plus-plus", WingetID: "Notepad++.Notepad++", Version: "8.9.8.1", Type: "nullsoft", Architecture: "x64", SHA256: strings.Repeat("b", 64), Size: 1, Arguments: "/S"},
	} {
		if _, err := st.SaveThirdPartyPackage(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	lista := func(upd int64) []tgChamada { return f.passo(t, msgPriv(upd, upd, 81, "/pendencias")) }
	texto := func(cs []tgChamada) map[string]string { // o texto de cada botão, pelo callback
		out := map[string]string{}
		for _, ch := range cs {
			kb, _ := ch.P["reply_markup"].(map[string]any)
			linhas, _ := kb["inline_keyboard"].([]any)
			for _, l := range linhas {
				for _, b := range l.([]any) {
					bm := b.(map[string]any)
					out[bm["text"].(string)] = bm["callback_data"].(string)
				}
			}
		}
		return out
	}
	aprova := func(upd int64, btn string, delta int64, quer ...string) string {
		t.Helper()
		cs := f.passo(t, botao(upd, 81, btn, 50, true))
		for _, q := range append([]string{"Aprovar como thyago?"}, quer...) {
			if !strings.Contains(tgTexto(cs), q) {
				t.Fatalf("confirmação sem %q:\n%s", q, tgTexto(cs))
			}
		}
		f.passo(t, botao(upd+1, 81, "c:"+strings.TrimPrefix(btn, "a:"), 51, true))
		return tgTexto(f.passo(t, msgPriv(upd+2, upd+2, 81, codigoAgora(segredo, delta))))
	}

	bs := texto(lista(1))
	todas, graves, terceiros := bs["Aprovar todas as correções (8)"], bs["Aprovar só as graves (3)"], bs["Aprovar todas de terceiros (2)"]
	if todas == "" || graves == "" || terceiros == "" {
		t.Fatalf("botões do lote: %v", bs)
	}

	// Outra pessoa aprova o bluez pelo painel antes; o lote mantém a aprovação dela.
	if _, err := st.ApprovePatch(ctx, store.PatchApproval{Item: "bluez", FixedIn: "5.80-1ubuntu0.2", ApprovedBy: "ana"}); err != nil {
		t.Fatal(err)
	}
	// Só as graves primeiro: 3 aprovadas.
	if s := aprova(2, graves, -1, "Lote: 3 correção(ões) do sistema, 2 EXPLORADA(S)", "• curl 8.18.0-1ubuntu2.10", "• CVE-2026-1002"); !strings.Contains(s, "Lote aprovado por thyago: 3 aprovada(s).") {
		t.Fatalf("graves:\n%s", s)
	}
	// Todas (a lista do botão, aberta antes): 4 novas, 4 já aprovadas (as 3 graves e o bluez).
	if s := aprova(5, todas, 0, "Lote: 8 correção(ões) do sistema", "• CVE-2026-5002"); !strings.Contains(s, "Lote aprovado por thyago: 4 aprovada(s), 4 já estava(m) aprovada(s)") {
		t.Fatalf("todas:\n%s", s)
	}
	ap, _ := st.PatchApprovals(ctx)
	quem := map[string]string{}
	for _, a := range ap {
		quem[a.Item] = a.ApprovedBy + "|" + a.Note
	}
	if len(ap) != 8 || quem["bluez"] != "ana|" || quem["CVE-2026-5000"] != "thyago|via Telegram" || quem["curl"] != "thyago|via Telegram" {
		t.Errorf("aprovações: %v", quem)
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "patch.aprovar_lote"})
	if len(ev) != 2 || ev[0].Remote != "telegram" || !strings.Contains(ev[0].Detail, "4 aprovado(s), 4 já aprovado(s), 0 fora · via Telegram") {
		t.Errorf("trilha do lote: %+v", ev)
	}

	// Terceiros: as duas versões guardadas, de uma vez.
	if s := aprova(8, terceiros, 1, "Lote: 2 atualização(ões) de terceiros", "• 7-Zip 26.04", "• Notepad++ 8.9.8.1"); !strings.Contains(s, "Lote aprovado por thyago: 2 aprovada(s).") {
		t.Fatalf("terceiros:\n%s", s)
	}
	if l, _ := st.ThirdPartyApprovals(ctx); len(l) != 2 {
		t.Errorf("aprovações de terceiros: %+v", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "terceiros.aprovar"}); len(ev) != 2 || !strings.Contains(ev[0].Detail, "lote · via Telegram") {
		t.Errorf("trilha de terceiros: %+v", ev)
	}
	// Nada mais esperando: sem botões de lote.
	if bs := texto(lista(11)); len(bs) != 0 {
		t.Errorf("sobrou botão: %v", bs)
	}
}
