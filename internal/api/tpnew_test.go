package api_test

import (
	"context"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

func TestPendenciasDeTerceirosSemInstalacao(t *testing.T) {
	src := &complianceFalso{
		fleet: protocol.ComplianceFleet{EvaluatedAt: time.Now().UTC(), Machines: []protocol.ComplianceStatus{{MachineID: "w1", Hostname: "pc-a"}}},
		terceiros: map[string][]protocol.ThirdPartyItem{"w1": {
			{AppID: "vscode", Program: "Visual Studio Code", State: "em dia", Installed: "1.99", Reference: "1.99"},
			{AppID: "notepad-plus-plus", Program: "Notepad++", State: "em dia", Installed: "8.9", Reference: "8.9"},
		}},
	}
	m, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithThirdPartyManifest(thirdparty.NewLive(m)))
	n := navegador{t, h}
	// 7-Zip, fora do parque, tem duas pendências. VS Code está em dia, mas
	// aguarda aprovação do instalador. Notepad++ não tem pendência.
	for app, ver := range map[string]string{"7zip": "26.04", "vscode": "1.99"} {
		if _, err := st.SaveThirdPartyPackage(t.Context(), store.ThirdPartyPackage{AppID: app, WingetID: app, Version: ver,
			Architecture: "x64", Type: "exe", URL: "https://x", SHA256: strings.Repeat("a", 64), Size: 1 << 20, Arguments: "/S"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SaveThirdPartyVersion(t.Context(), "7zip", "windows", "26.06", "winget:7zip.7zip"); err != nil {
		t.Fatal(err)
	}
	const aba = "/painel/patch?aba=terceiros"
	const pendentes = aba + "&todos=1&instalador=pendentes"
	b := n.ver(sessaoAdmin, pendentes)
	n.tem("pendentes", b, "1–2 de 2", ">7-Zip</a>", "Sem instalações no parque", `aria-label="Ver instalador de 7-Zip"`, "aguardando 26.04", "baixar 26.06", `aria-label="marcar Visual Studio Code"`)
	if strings.Contains(b, `aria-label="marcar 7-Zip"`) || strings.Contains(b, ">Notepad&#43;&#43;</a>") {
		t.Error("programa fora do parque selecionável ou sem pendência na lista")
	}
	for _, filtro := range []string{"todos=1", "instalador=aguardando", "instalador=baixar", "instalador=pendentes&q=7zip"} {
		n.tem(filtro, n.ver(sessaoAdmin, aba+"&"+filtro), ">7-Zip</a>")
	}
	n.tem("programa sem instalações", n.ver(sessaoAdmin, "/painel/patch/programa?app=7zip"),
		"<dt>Referência</dt><dd><code>26.06</code>", "<dt>Instalações</dt><dd>0 ", "Versão nova para baixar")
	if strings.Contains(n.ver(sessaoAdmin, pendentes+"&q=7zip"), "aprovar-lote") || strings.Contains(n.ver(sessaoTeste, pendentes), "aprovar-lote") {
		t.Error("lote oferecido sem instalações ou sem permissão")
	}
	const lote = "/painel/patch/terceiros/aprovar-lote"
	_, _, b = n.manda(sessaoAdmin, lote, url.Values{"filtro": {"1"}, "todos": {"1"}, "instalador": {"pendentes"}})
	n.tem("conferência", b, "1 versão será aprovada", "Visual Studio Code")
	if strings.Contains(b, "7-Zip") {
		t.Error("lote incluiu um programa fora do parque")
	}
	n.manda(sessaoAdmin, lote, url.Values{"sel": {"app=7zip&versao=26.04"}, "confirmar": {"1"}})
	if aps, err := st.ThirdPartyApprovals(t.Context()); err != nil || len(aps) != 0 {
		t.Fatalf("aprovações após seleção forjada: %v, erro: %v", aps, err)
	}
}

// O aviso de versão nova: a referência passou a guardada mais nova (para baixar), ou a guardada
// mais nova espera aprovação. Aparece no menu (Terceiros), na lista (indicador, aviso, filtro e
// a marca na linha), na página do programa e na Visão geral. O programa sem nada guardado (não
// usado) e a referência que não se compara não avisam.
func TestAvisoDeVersaoNova(t *testing.T) {
	agora := time.Now().UTC()
	src := &complianceFalso{
		fleet: protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{{MachineID: "w1", Hostname: "pc-a"}}},
		terceiros: map[string][]protocol.ThirdPartyItem{"w1": {
			{AppID: "7zip", Program: "7-Zip", Name: "7-Zip", State: "DESATUALIZADO", Installed: "24.01", Reference: "26.06"},
			{AppID: "notepad-plus-plus", Program: "Notepad++", Name: "Notepad++", State: "DESATUALIZADO", Installed: "8.1", Reference: "8.9"},
			{AppID: "vscode", Program: "Visual Studio Code", Name: "VS Code", State: "DESATUALIZADO", Installed: "1.80", Reference: "1.99"},
		}},
	}
	st := store.NewMemory()
	ctx := context.Background()
	st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "thyago", Role: panel.RoleAdmin,
		Source: panel.SourceAD, CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora})
	guarda := func(app, v string) {
		st.SaveThirdPartyPackage(ctx, store.ThirdPartyPackage{AppID: app, WingetID: app, Version: v, Architecture: "x64",
			Type: "exe", URL: "https://x", SHA256: strings.Repeat("a", 64), Size: 1 << 20, Arguments: "/S"})
	}
	// 7-Zip: guardada e aprovada a 26.04, referência 26.06 (baixar). Notepad++: guardada 8.9
	// sem aprovar, referência 8.9 (aprovar). VS Code: nada guardado (não avisa).
	guarda("7zip", "26.04")
	st.ApproveThirdParty(ctx, store.ThirdPartyApproval{AppID: "7zip", Version: "26.04", ApprovedBy: "ana"})
	guarda("notepad-plus-plus", "8.9")
	st.SaveThirdPartyVersion(ctx, "7zip", "windows", "26.06", "winget:7zip.7zip")
	st.SaveThirdPartyVersion(ctx, "notepad-plus-plus", "windows", "8.9", "winget:Notepad++.Notepad++")
	st.SaveThirdPartyVersion(ctx, "vscode", "windows", "1.99", "winget:Microsoft.VisualStudioCode")
	m, _ := thirdparty.Default()
	h := api.New(st, slog.New(slog.NewTextHandler(&syncBuffer{}, nil)), api.WithCompliance(src), api.WithThirdPartyManifest(thirdparty.NewLive(m)))

	b := pagina(h, "GET", "/painel/patch?aba=terceiros", sessaoAdmin, nil).Body.String()
	for _, tr := range []string{
		`<span class="cont" title="2 programas com versão nova para baixar ou aguardando aprovação">2</span>`,
		`Versões novas para baixar</span><span class="kpi-val v-laranja">1</span>`,
		`<a href="/painel/patch?aba=terceiros&amp;instalador=pendentes&amp;todos=1">Instaladores<span class="cont"`,
		"Instaladores pendentes (2)", ">1 para baixar</a>", ">1 aguardando aprovação</a>",
		`href="/painel/patch/programa?app=7zip#instaladores" title="a versão de referência é mais nova que a guardada">baixar 26.06</a>`,
	} {
		if !strings.Contains(b, tr) {
			t.Errorf("lista: faltou %q", tr)
		}
	}
	if strings.Count(b, ">baixar ") != 1 {
		t.Errorf("marcas de baixar: %d", strings.Count(b, ">baixar "))
	}
	// O filtro: só o 7-Zip.
	b = pagina(h, "GET", "/painel/patch?aba=terceiros&todos=1&instalador=baixar", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, ">7-Zip</a>") || strings.Contains(b, ">Notepad&#43;&#43;</a>") || strings.Contains(b, ">Visual Studio Code</a>") {
		t.Error("filtro baixar")
	}
	b = pagina(h, "GET", "/painel/patch/programa?app=7zip", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "<b>Versão nova para baixar:</b> a de referência é <code>26.06</code>, e a guardada mais nova é <code>26.04</code>") {
		t.Error("página do programa")
	}
	if b := pagina(h, "GET", "/painel/patch/programa?app=notepad-plus-plus", sessaoAdmin, nil).Body.String(); strings.Contains(b, "Versão nova para baixar") {
		t.Error("aviso de baixar no programa em dia")
	}
	b = pagina(h, "GET", "/painel/patch?aba=geral", sessaoAdmin, nil).Body.String()
	for _, tr := range []string{"1 programa(s) de terceiros com versão nova para baixar", "1 programa(s) de terceiros com instalador guardado aguardando aprovação",
		"instalador=baixar"} {
		if !strings.Contains(b, tr) {
			t.Errorf("visão geral: faltou %q", tr)
		}
	}

	// O menu de outra página deve refletir a aprovação imediatamente, mesmo
	// antes de vencer o cache dos contadores.
	form := url.Values{"app": {"notepad-plus-plus"}, "version": {"8.9"}, "nota": {"piloto ok"}}
	if r := pagina(h, "POST", "/painel/patch/terceiros/aprovar", sessaoAdmin, form); !strings.Contains(r.Header().Get("Location"), "aprovado=1") {
		t.Fatalf("aprovação: %d %s", r.Code, r.Header().Get("Location"))
	}
	b = pagina(h, "GET", "/painel/inventario", sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, `Instaladores<span class="cont" title="1 programa com versão nova para baixar ou aguardando aprovação">1</span>`) {
		t.Error("o menu não refletiu a aprovação do Notepad++")
	}
}
