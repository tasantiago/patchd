package api_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/pkgcache"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

// TestRoboInstalar (docs/telegram.md, "Suporte pelo robô"): o detalhe da máquina oferece
// instalar ou atualizar; a lista traz só o que a TI liberou (a atualização aprovada do plano
// e a instalação nova oferecida no autoatendimento, com o instalador guardado); o pedido
// passa pela confirmação e pelo código, cria o job thirdparty do painel (um por vez) e vai
// para a trilha. Máquina sem inventário: nada liberado.
func TestRoboInstalar(t *testing.T) {
	ctx := context.Background()
	f := novoTGServidor(t)
	c, _ := telegram.New("123456789:"+strings.Repeat("F", 35), telegram.Options{HTTP: f.srv.Client(), BaseURL: f.srv.URL})
	var run func(context.Context) error
	chave := chaveDeTeste(t)
	_, priv, _ := jobs.GenerateKey()
	dir := t.TempDir()
	m, _ := thirdparty.Default()
	_, st, _ := ambientePaginas(t, api.WithJobKey(priv), api.WithContent(dir, nil), api.WithThirdPartyManifest(thirdparty.NewLive(m)),
		api.WithTelegram(&tgFalso{c: c}, chave, "", func(r func(context.Context) error) { run = r }))
	segredo := autenticadorDeTeste(t, st, chave, panel.SourceAD, "thyago")
	_ = st.NewTelegramCode(ctx, panel.SourceAD, "thyago", api.TelegramCodeHash("INSINSINS2"), time.Now().Add(time.Minute), time.Now())
	if _, err := st.ConsumeTelegramCode(ctx, api.TelegramCodeHash("INSINSINS2"), 81, "Ana", time.Now()); err != nil {
		t.Fatal(err)
	}

	const id = "60ef97e4-0001"
	if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "w",
		OS:       protocol.OSInfo{ID: "windows", Name: "Windows 11 Pro", Arch: "amd64"},
		Software: []protocol.Software{{Name: "7-Zip 26.01 (x64)", Version: "26.01", Publisher: "Igor Pavlov", Scope: "machine"}}}); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(dir, "pacotes"), 0o750)
	guarda := func(p store.ThirdPartyPackage, conteudo string, aprova bool) {
		t.Helper()
		sum := sha256.Sum256([]byte(conteudo))
		p.SHA256, p.Size, p.Architecture = hex.EncodeToString(sum[:]), int64(len(conteudo)), "x64"
		if err := os.WriteFile(filepath.Join(dir, "pacotes", pkgcache.FileName(p.SHA256, false)), []byte(conteudo), 0o640); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveThirdPartyPackage(ctx, p); err != nil {
			t.Fatal(err)
		}
		if aprova {
			if _, err := st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: p.AppID, Version: p.Version, ApprovedBy: "ana", ApprovedAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// 7-Zip: atualização aprovada (sem oferta: vale o plano, como no painel).
	guarda(store.ThirdPartyPackage{AppID: "7zip", Version: "26.04", Type: "exe", Arguments: "/S"}, strings.Repeat("7z", 100), true)
	// Notepad++: instalação nova, oferecida no autoatendimento.
	guarda(store.ThirdPartyPackage{AppID: "notepad-plus-plus", WingetID: "Notepad++.Notepad++", Version: "8.9.8.1", Type: "nullsoft", Arguments: "/S"},
		"MZ instalador do notepad++", true)
	_ = st.SetSelfServiceOffer(ctx, store.SelfServiceOffer{AppID: "notepad-plus-plus", CanInstall: true, Groups: []string{"GG-Exemplo"}, UpdatedBy: "ana"})
	// Firefox: aprovado mas sem oferta (instalação nova não liberada). VLC: oferecido sem versão aprovada.
	guarda(store.ThirdPartyPackage{AppID: "mozilla-firefox", WingetID: "Mozilla.Firefox.pt-BR", Version: "157.0.1", Type: "nullsoft", Arguments: "/S"}, "MZ ff", true)
	guarda(store.ThirdPartyPackage{AppID: "videolan-vlc", WingetID: "VideoLAN.VLC", Version: "3.0.23", Type: "nullsoft", Arguments: "/S"}, "MZ vlc", false)
	_ = st.SetSelfServiceOffer(ctx, store.SelfServiceOffer{AppID: "videolan-vlc", CanInstall: true, UpdatedBy: "ana"})

	rctx, cancel := context.WithCancel(ctx)
	fim := make(chan error, 1)
	go func() { fim <- run(rctx) }()
	defer func() { cancel(); <-fim }()

	cs := f.passo(t, msgPriv(1, 1, 81, "/maquina 60ef97e4"))
	bs := tgBotoes(cs)
	if len(bs) != 2 || !strings.HasPrefix(bs[1], "m:") {
		t.Fatalf("detalhe sem o botão de instalar: %v\n%s", bs, tgTexto(cs))
	}
	cs = f.passo(t, botao(2, 81, bs[1], 40, true))
	txt, bs := tgTexto(cs), tgBotoes(cs)
	if !strings.Contains(txt, "Programas liberados para 60ef97e4 (2)") || len(bs) != 2 {
		t.Fatalf("lista:\n%s %v", txt, bs)
	}
	if strings.Contains(txt, "Firefox") || strings.Contains(txt, "VLC") {
		t.Errorf("fora do liberado na lista:\n%s", txt)
	}
	// A ordem é por nome: 7-Zip (atualizar), Notepad++ (instalar).
	pede := func(upd int64, btn, quer string, delta int64) string {
		t.Helper()
		if cs := f.passo(t, botao(upd, 81, btn, 50, true)); !strings.Contains(tgTexto(cs), "Pedir como thyago?") || !strings.Contains(tgTexto(cs), quer) {
			t.Fatalf("confirmação:\n%s", tgTexto(cs))
		}
		tok := strings.TrimPrefix(btn, "a:")
		f.passo(t, botao(upd+1, 81, "c:"+tok, 51, true))
		return tgTexto(f.passo(t, msgPriv(upd+2, upd+2, 81, codigoAgora(segredo, delta))))
	}
	sete, npp := bs[0], bs[1]
	if s := pede(3, npp, "Instalar Notepad++ 8.9.8.1 em 60ef97e4", 0); !strings.Contains(s, "Pedido por thyago: job 1 (notepad-plus-plus 8.9.8.1)") {
		t.Fatalf("instalar:\n%s", s)
	}
	l, _ := st.Jobs(ctx, id, 10)
	if len(l) != 1 || l[0].Type != jobs.TypeThirdParty || l[0].CreatedBy != "thyago" {
		t.Fatalf("job: %+v", l)
	}
	if s := pede(6, sete, "Atualizar 7-Zip 26.01 → 26.04 em 60ef97e4", 1); !strings.Contains(s, "Já existe uma instalação em aberto nesta máquina (job 1)") {
		t.Errorf("segunda:\n%s", s)
	}
	if l, _ := st.Jobs(ctx, id, 10); len(l) != 1 {
		t.Errorf("job repetido: %d", len(l))
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "job.criar"})
	if len(ev) != 1 || ev[0].Remote != "telegram" || !strings.Contains(ev[0].Detail, "notepad-plus-plus 8.9.8.1 · via Telegram") {
		t.Errorf("trilha: %+v", ev)
	}

	// A outra "vm", sem inventário: nada liberado.
	cs = f.passo(t, msgPriv(9, 9, 81, "/maquina 7aa604f7"))
	if bs := tgBotoes(cs); len(bs) != 2 {
		t.Fatalf("detalhe da outra: %v", bs)
	} else if s := tgTexto(f.passo(t, botao(10, 81, bs[1], 41, true))); !strings.Contains(s, "Nada liberado para instalar ou atualizar em vm") {
		t.Errorf("sem inventário:\n%s", s)
	}
}
