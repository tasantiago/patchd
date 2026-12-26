package api_test

import (
	"context"
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/shield"
	"github.com/tasantiago/patchd/internal/store"
)

var (
	formRe     = regexp.MustCompile(`(?s)<form\b([^>]*)>(.*?)</form>`)
	campoRe    = regexp.MustCompile(`(?s)<input\b([^>]*)>|<select\b([^>]*)>(.*?)</select>|<textarea\b([^>]*)>(.*?)</textarea>`)
	opcaoRe    = regexp.MustCompile(`(?s)<option\b([^>]*)>`)
	atributoRe = regexp.MustCompile(`([a-z-]+)(?:="([^"]*)")?`)
)

func atributos(s string) map[string]string {
	m := map[string]string{}
	for _, a := range atributoRe.FindAllStringSubmatch(s, -1) {
		m[a[1]] = html.UnescapeString(a[2])
	}
	return m
}

// formulariosDe: os formulários POST da página, preenchidos como a pessoa os recebe; o campo vazio
// ganha um valor do tipo dele.
func formulariosDe(pagina, b string) map[string]url.Values {
	out := map[string]url.Values{}
	for _, f := range formRe.FindAllStringSubmatch(b, -1) {
		at := atributos(f[1])
		if !strings.EqualFold(at["method"], "post") || strings.Contains(at["enctype"], "multipart") {
			continue
		}
		acao := at["action"]
		if acao == "" {
			acao = pagina
		}
		v := url.Values{}
		for _, c := range campoRe.FindAllStringSubmatch(f[2], -1) {
			switch {
			case strings.HasPrefix(c[0], "<input"):
				a := atributos(c[1])
				val := a["value"]
				_, marcado := a["checked"]
				switch a["type"] {
				case "checkbox":
					if !marcado && v.Has(a["name"]) {
						continue
					}
				case "radio":
					if !marcado && v.Has(a["name"]) {
						continue
					}
					v.Del(a["name"])
				case "submit", "file":
					continue
				case "number":
					if val == "" {
						val = "5"
					}
				case "date":
					if val == "" {
						val = time.Now().Format(time.DateOnly)
					}
				case "time":
					if val == "" {
						val = "10:00"
					}
				case "url":
					if val == "" {
						val = "https://exemplo.invalid/x"
					}
				case "hidden":
				default:
					if val == "" {
						val = "teste"
					}
				}
				if a["name"] != "" {
					v.Add(a["name"], val)
				}
			case strings.HasPrefix(c[0], "<select"):
				val, achou := "", false
				for _, o := range opcaoRe.FindAllStringSubmatch(c[3], -1) {
					a := atributos(o[1])
					if _, sel := a["selected"]; sel || !achou || val == "" {
						val, achou = a["value"], true
						if sel {
							break
						}
					}
				}
				v.Add(atributos(c[2])["name"], val)
			default:
				t := html.UnescapeString(c[5])
				if strings.TrimSpace(t) == "" {
					t = "texto de teste"
				}
				v.Add(atributos(c[4])["name"], t)
			}
		}
		out[html.UnescapeString(acao)+" "+strings.Join(nomes(v), ",")] = v
	}
	return out
}

func nomes(v url.Values) []string {
	out := make([]string, 0, len(v))
	for k := range v {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Cada formulário das páginas do painel, enviado com cada consulta ao banco falhando: a resposta
// não mostra o erro do banco (que leva o endereço e o usuário da conexão).
func TestFormulariosComOBancoFalhando(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := t.Context()
	agora := time.Now().UTC()
	_, th := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, th, "t", agora.Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	_, ch := identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.Enroll(ctx, th, identity.NewMachine{ID: maqWin, CredentialHash: ch}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, Hash: "sha256:" + strings.Repeat("0", 64), CollectedAt: agora,
		OS: protocol.OSInfo{Family: "windows", Hostname: "PC900001"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: "ANEXO TESTE"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	// Um segundo computador, com um caso aberto: a página do caso traz o formulário de encerrar.
	_, th = identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, th, "t", agora.Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	_, ch = identity.NewSecret(identity.CredentialPrefix)
	if _, err := st.Enroll(ctx, th, identity.NewMachine{ID: "sumida-0001", CredentialHash: ch}); err != nil {
		t.Fatal(err)
	}
	if id, ok, err := st.OpenMissingCase(ctx, store.MissingCase{MachineID: "sumida-0001", Kind: store.MissingLost, OpenedAt: agora, OpenedBy: "t"}); id != 1 || !ok || err != nil {
		t.Fatal(id, ok, err)
	}
	// Uma imagem de instalação e uma ficha aberta: os formulários do provisionamento.
	if id, ok, err := st.SaveProvisionImage(ctx, provision.Image{Name: "Imagem", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Active: true, UpdatedAt: agora, UpdatedBy: "t"}); id != 1 || !ok || err != nil {
		t.Fatal(id, ok, err)
	}
	if id, err := st.CreateProvisionOrder(ctx, provision.Order{Tombo: "900001", MachineID: maqWin, ImageID: 1, ImageName: "Imagem", Hostname: "PC900001", CreatedAt: agora, CreatedBy: "t"}, ""); id != 1 || err != nil {
		t.Fatal(id, err)
	}
	if id, err := st.CreateProvisionOrder(ctx, provision.Order{Tombo: "900002", ImageID: 1, ImageName: "Imagem", Hostname: "PC900002", CreatedAt: agora, CreatedBy: "t"}, ""); id != 2 || err != nil {
		t.Fatal(id, err)
	}
	if ok, err := st.ArriveProvisionOrder(ctx, 2, maqWin, "", "", agora); !ok || err != nil { // esta já voltou: a página dela tem o formulário da entrega
		t.Fatal(ok, err)
	}
	_, priv, _ := jobs.GenerateKey()
	log := &syncBuffer{}
	master, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	src := &complianceFalso{fleet: protocol.ComplianceFleet{EvaluatedAt: agora, Counts: map[string]int{"faltando": 1},
		Machines: []protocol.ComplianceStatus{{MachineID: maqWin, Hostname: "PC900001", OS: "Windows 11 Pro", State: "faltando", Reasons: []string{"1 correção"}, Pending: 1, PendingUnit: "atualizações", LastSeenAt: agora, EvaluatedAt: agora}}}}
	h := api.New(st, slog.New(slog.NewTextHandler(log, nil)), api.WithJobKey(priv), api.WithCompliance(src),
		api.WithSettings(&parametrosVivos{parametrosFixos: parametrosFixos{api.HelpKey: api.HelpNoDiag}}),
		api.WithAppleBusiness(ab.NewService(st, master)), api.WithVisionOne(&visionone.Service{Store: st, Master: master, HTTP: http.DefaultClient,
			Machines: func(ctx context.Context) ([]visionone.Machine, error) { return api.FleetMachines(ctx, st) }}))
	entra := func() {
		if err := st.CreatePanelSession(ctx, identity.Hash(sessaoAdmin), panel.Session{Username: "u-admin", Role: panel.RoleAdmin, Source: panel.SourceLocal,
			CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
			t.Fatal(err)
		}
	}
	entra()

	forms := map[string]url.Values{}
	paginas := []string{}
	for _, r := range lerRotas(t) {
		if r.Metodo == "GET" && strings.HasPrefix(r.Caminho, "/painel") && r.Caminho != "/painel/entrar" {
			paginas = append(paginas, strings.ReplaceAll(caminhoDeTeste(r.Caminho), "m-1", maqWin))
		}
	}
	for _, aba := range []string{"politica", "missoes", "ranking", "excecoes", "pessoas"} {
		paginas = append(paginas, "/painel/shield?aba="+aba)
	}
	for _, aba := range []string{"diagnostico", "tempo", "seguranca", "hardware", "programas", "acoes"} {
		paginas = append(paginas, "/painel/maquinas/"+maqWin+"?aba="+aba)
	}
	vistas := map[string]bool{}
	abaRe := regexp.MustCompile(`href="((?:/painel|\?)[^"#]*)`)
	for i := 0; i < len(paginas) && len(vistas) < 2000; i++ {
		p := paginas[i]
		if vistas[p] {
			continue
		}
		vistas[p] = true
		w := pagina(h, "GET", p, sessaoAdmin, nil)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			continue
		}
		b := w.Body.String()
		for k, v := range formulariosDe(p, b) {
			forms[k] = v
		}
		for _, l := range abaRe.FindAllStringSubmatch(b, -1) { // as abas e as páginas de dentro
			alvo := html.UnescapeString(l[1])
			if strings.HasPrefix(alvo, "?") {
				alvo = strings.Split(p, "?")[0] + alvo
			}
			if strings.ContainsAny(alvo, " ;") || strings.Contains(alvo, "dir=desc") || strings.Contains(alvo, "ordem=") {
				continue
			}
			paginas = append(paginas, alvo)
		}
	}
	// A política do Shield que grava: o formulário da tela vem com os campos de texto preenchidos.
	forms["/painel/shield/politica da casa"] = formPolitica(shield.Default())
	total, chaves := 0, make([]string, 0, len(forms))
	for k := range forms {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	for _, k := range chaves {
		acao, _, _ := strings.Cut(k, " ")
		if strings.HasPrefix(acao, "/painel/sair") || strings.HasPrefix(acao, "/painel/visionone/testar") || !strings.HasPrefix(acao, "/painel") {
			continue
		}
		novo := func() *http.Request {
			r := httptest.NewRequest("POST", "http://patchd.exemplo"+acao, strings.NewReader(forms[k].Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
			return r
		}
		n := comFalhas(func() http.Handler { return h }, novo, func(w *httptest.ResponseRecorder, sql string) {
			loc, _ := url.QueryUnescape(w.Header().Get("Location"))
			for _, ruim := range []string{"context canceled", "SQLSTATE", "failed to connect"} {
				if strings.Contains(loc, ruim) || strings.Contains(w.Body.String(), ruim) {
					t.Errorf("%s: %d mostra %q quando falha %.120s\n   %.300s", k, w.Code, ruim, sql, loc)
					break
				}
			}
		})
		total += n
		if w := pagina(h, "GET", "/painel/parque", sessaoAdmin, nil); strings.Contains(w.Header().Get("Location"), "/painel/entrar") {
			entra() // a ação encerrou a sessão
		}
	}
	if s := log.String(); strings.Contains(s, "pânico") {
		t.Errorf("pânico: %.2000s", s[strings.Index(s, "pânico"):])
	}
	t.Logf("%d páginas, %d formulários, %d falhas", len(vistas), len(chaves), total)
	if len(chaves) < 45 || total < 220 {
		t.Errorf("formulários demais ficaram de fora: %d com %d falhas", len(chaves), total)
	}
}
