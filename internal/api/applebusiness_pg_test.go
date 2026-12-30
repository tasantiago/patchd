package api_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// portalApple: o portal da Apple, com um Mac e um Blueprint de atualização.
func portalApple(t *testing.T) *httptest.Server {
	t.Helper()
	visto := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	bp := `{"type":"blueprints","id":"piloto","attributes":{"name":"macOS - Piloto","status":"ACTIVE"}}`
	respostas := map[string]string{
		"/token":                      `{"access_token":"token-de-teste","token_type":"Bearer","expires_in":3600,"scope":"business.api"}`,
		"/v1/orgDevices":              `{"data":[{"type":"orgDevices","id":"org1","attributes":{"serialNumber":"MACEXEMPLO1","deviceModel":"MacBook Air","productFamily":"Mac","productType":"Mac14,2"}}]}`,
		"/v1/mdmDevices":              `{"data":[{"type":"mdmDevices","id":"mdm1","attributes":{"serialNumber":"MACEXEMPLO1","deviceName":"MAC900001","productFamily":"Mac"}}]}`,
		"/v1/blueprints":              `{"data":[` + bp + `]}`,
		"/v1/configurations":          `{"data":[{"type":"configurations","id":"prazo","attributes":{"type":"SOFTWARE_UPDATE","name":"Prazo","configuredForPlatforms":["PLATFORM_MACOS"]}}]}`,
		"/v1/mdmDevices/mdm1/details": `{"data":{"type":"mdmDeviceDetails","id":"mdm1","attributes":{"serialNumber":"MACEXEMPLO1","deviceName":"MAC900001","platform":"macOS","osVersion":"26.0","lastCheckInDateTime":"` + visto + `"}}}`,
		"/v1/blueprints/piloto":       `{"data":` + bp + `}`,
		"/v1/blueprints/piloto/relationships/configurations": `{"data":[{"type":"configurations","id":"prazo"}]}`,
		"/v1/blueprints/piloto/relationships/orgDevices":     `{"data":[]}`,
		"/v1/blueprints/piloto/relationships/apps":           `{"data":[]}`,
		"/v1/blueprints/piloto/relationships/packages":       `{"data":[]}`,
	}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := respostas[r.URL.Path]; ok && (r.Method == "GET" || r.URL.Path == "/token") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, b)
			return
		}
		w.WriteHeader(404)
	}))
	t.Cleanup(s.Close)
	return s
}

// O Apple Business pelo painel, com o PostgreSQL de verdade: a recusa diz o motivo, a falha do
// banco não vira culpa do formulário (nem de quem mandou a notificação), e a campanha por prédio
// acha os Macs do prédio.
func TestAppleBusinessPeloPainel(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := t.Context()
	agora := time.Now().UTC()
	for cookie, role := range map[string]string{sessaoAdmin: panel.RoleAdmin, sessaoTeste: panel.RoleRead} {
		if err := st.CreatePanelSession(ctx, identity.Hash(cookie), panel.Session{Username: "u-" + role, Role: role, Source: panel.SourceLocal,
			CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
			t.Fatal(err)
		}
	}
	master, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	portal := portalApple(t)
	svc := ab.NewService(st, master)
	svc.Factory = func(c ab.Credentials, o ab.Options) (*ab.Client, error) {
		o.HTTP, o.BaseURL, o.TokenURL = portal.Client(), portal.URL+"/v1/", portal.URL+"/token"
		return ab.NewClient(c, o)
	}
	log := &syncBuffer{}
	h := api.New(st, slog.New(slog.NewTextHandler(log, nil)), api.WithAppleBusiness(svc), api.WithCompliance(&complianceFalso{}))
	// manda devolve o código, para onde foi e o corpo (com as entidades do HTML desfeitas).
	mandaCtx := func(ctx context.Context, op string, form url.Values) (int, string, string) {
		t.Helper()
		r := httptest.NewRequest("POST", "http://patchd.exemplo/painel/apple/acoes/"+op, strings.NewReader(form.Encode())).WithContext(ctx)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Header().Get("Location"), html.UnescapeString(w.Body.String())
	}
	manda := func(op string, form url.Values) (int, string, string) { t.Helper(); return mandaCtx(ctx, op, form) }
	recusa := func(op string, form url.Values, motivo string) {
		t.Helper()
		if code, _, b := manda(op, form); code < 400 || code >= 500 || !strings.Contains(b, motivo) {
			t.Errorf("%s: %d sem %q", op, code, motivo)
		}
	}

	// A configuração, pelo formulário.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	const segredo = "segredo-de-teste-do-webhook-com-mais-de-32"
	conf := url.Values{"enabled": {"1"}, "name": {"Apple"}, "client_id": {"BUSINESSAPI.teste"}, "key_id": {"chave"}, "sync_minutes": {"60"}, "timeout_seconds": {"30"},
		"concurrent": {"2"}, "blueprints_enabled": {"1"}, "campaigns_enabled": {"1"}, "max_age_hours": {"48"}, "webhook_secret": {segredo},
		"private_key_pem": {string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))}}
	if c, err := st.Integration(ctx); err == nil {
		conf.Set("revision", strconv.FormatInt(c.Revision, 10))
	}
	if code, loc, b := manda("save", conf); code != http.StatusSeeOther || !strings.Contains(loc, "tab=settings") {
		t.Fatalf("salvar: %d %s %s", code, loc, erroDaPagina(b))
	}
	recusa("save", conf, "os dados mudaram") // o mesmo formulário de novo: a revisão andou
	if err := sincronizaApple(ctx, svc, "t"); err != nil {
		t.Fatal(err)
	}
	snap, err := st.Snapshot(ctx)
	if err != nil || len(snap.Devices) != 1 || snap.Devices[0].MachineID == "" {
		t.Fatalf("sincronização: %v %+v", err, snap.Devices)
	}
	mac := snap.Devices[0]

	// A exceção: o motivo da recusa aparece; a boa entra e sai.
	exc := func(motivo, ate string) url.Values {
		return url.Values{"id": {mac.ID}, "description": {motivo}, "until": {ate}}
	}
	dia := func(n int) string { return agora.AddDate(0, 0, n).Format("2006-01-02T15:04") }
	recusa("exception", exc("ok", dia(5)), "informe um motivo e uma validade futura de até 90 dias")
	recusa("exception", exc("em viagem", dia(200)), "informe um motivo e uma validade futura de até 90 dias")
	recusa("exception", url.Values{"id": {"nao-existe"}, "description": {"em viagem"}, "until": {dia(5)}}, "dispositivo não encontrado")
	excecao := func() *ab.Exception {
		t.Helper()
		s, err := st.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s.Devices[0].Exception
	}
	if code, _, _ := manda("exception", exc("em viagem", dia(5))); code != http.StatusSeeOther || excecao() == nil || excecao().By != "u-admin" {
		t.Errorf("exceção: %d %+v", code, excecao())
	}
	if code, _, _ := manda("exception", url.Values{"id": {mac.ID}, "state": {"remove"}}); code != http.StatusSeeOther || excecao() != nil {
		t.Errorf("tirar a exceção: %d %+v", code, excecao())
	}

	// O vínculo e as permissões.
	recusa("link", url.Values{"id": {"nao-existe"}, "machine_id": {mac.MachineID}}, "dispositivo não encontrado")
	recusa("link", url.Values{"id": {mac.ID}, "machine_id": {"nao-existe"}}, "equipamento não encontrado")
	recusa("permissions", url.Values{"username": {""}}, "usuário inválido")
	recusa("permissions", url.Values{"username": {"bia"}, "permission": {"apple.tudo"}}, "permissão inválida ou repetida")
	if code := pagina(h, "POST", "/painel/apple/acoes/campaign_preview", sessaoTeste, url.Values{}).Code; code != http.StatusForbidden {
		t.Errorf("prévia sem permissão: %d", code)
	}
	recusa("inexistente", nil, "operação desconhecida")

	// O Blueprint: 4000 caracteres com acento cabem, como no formulário.
	recusa("authorize", url.Values{"id": {"nao-existe"}, "authorized": {"1"}}, "Blueprint não encontrado")
	recusa("authorize", url.Values{"id": {"piloto"}, "authorized": {"1"}, "metadata": {strings.Repeat("é", 4001)}}, "até 4000 caracteres")

	// A campanha por prédio.
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: "ANEXO TESTE"}, {Tombo: "900002", Building: "PREDIO VAZIO"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	predios, err := st.Buildings(ctx)
	if err != nil || len(predios) != 2 {
		t.Fatal(err, predios)
	}
	predio := map[string]string{}
	for _, p := range predios {
		predio[p.Name] = strconv.FormatInt(p.ID, 10)
	}
	camp := func(mais ...string) url.Values {
		f := url.Values{"name": {"macOS 26.1"}, "blueprint_id": {"piloto"}, "minimum_version": {"26.1"}, "starts_at": {dia(0)}, "deadline": {dia(10)}, "batch_size": {"25"}, "observe_hours": {"0"}}
		for i := 0; i < len(mais); i += 2 {
			f.Set(mais[i], mais[i+1])
		}
		return f
	}
	recusa("campaign_preview", camp("predio", predio["ANEXO TESTE"]), "autorize este Blueprint")
	if code, _, b := manda("authorize", url.Values{"id": {"piloto"}, "authorized": {"1"}, "metadata": {strings.Repeat("é", 4000)}}); code != http.StatusSeeOther {
		t.Errorf("autorizar: %d %s", code, erroDaPagina(b))
	}
	recusa("campaign_preview", camp(), "selecione de 1 a 10000 dispositivos")
	recusa("campaign_preview", camp("starts_at", "ontem"), "início inválido")
	recusa("campaign_preview", camp("deadline", "amanhã"), "prazo inválido")
	recusa("campaign_preview", camp("predio", "999999"), "Prédio desconhecido no escopo")
	recusa("campaign_preview", camp("predio", predio["PREDIO VAZIO"]), "Nenhum equipamento no escopo escolhido")
	code, _, b := manda("campaign_preview", camp("predio", predio["ANEXO TESTE"]))
	spec, hash := campoOculto(b, "spec"), campoOculto(b, "preview_hash")
	if code != http.StatusOK || !strings.Contains(spec, mac.ID) || hash == "" {
		t.Fatalf("prévia por prédio: %d %s", code, erroDaPagina(b))
	}
	recusa("campaign_create", url.Values{"spec": {spec}, "preview_hash": {"outra"}}, "os dados mudaram")
	recusa("campaign_create", url.Values{"spec": {"{"}, "preview_hash": {hash}}, "prévia inválida")
	code, loc, b := manda("campaign_create", url.Values{"spec": {spec}, "preview_hash": {hash}})
	if code != http.StatusSeeOther || !strings.Contains(loc, "campaign=") {
		t.Fatalf("criar: %d %s", code, erroDaPagina(b))
	}
	id := loc[strings.LastIndex(loc, "=")+1:]
	recusa("campaign_change", url.Values{"campaign_id": {"999999"}, "state": {"pausada"}}, "campanha não encontrada")
	recusa("campaign_change", url.Values{"campaign_id": {id}, "state": {"concluida"}}, "os dados mudaram")
	if code, _, b := manda("campaign_change", url.Values{"campaign_id": {id}, "state": {"cancelada"}}); code != http.StatusSeeOther {
		t.Errorf("cancelar: %d %s", code, erroDaPagina(b))
	}
	recusa("campaign_change", url.Values{"campaign_id": {id}, "state": {"em_andamento"}}, "os dados mudaram")

	// As páginas falam como as outras do painel: nem o código do banco, nem a data do Go em UTC.
	for tab, want := range map[string]string{"sync": "<td>completa</td>", "audit": "<td>autorizar o Blueprint</td>", "campaigns": "· cancelada</li>", "devices&device=" + url.QueryEscape(mac.ID): "sincronização Apple"} {
		w := pagina(h, "GET", "/painel/apple?tab="+tab, sessaoAdmin, nil)
		if b := html.UnescapeString(w.Body.String()); w.Code != http.StatusOK || !strings.Contains(b, want) || strings.Contains(b, "+0000 UTC") {
			t.Errorf("aba %s: %d, sem %q ou com a data crua: %s", tab, w.Code, want, regexp.MustCompile(`.{60}\+0000 UTC`).FindString(b))
		}
	}

	// O banco falha no meio: 500, com a causa no log e fora da tela.
	falha := context.WithValue(ctx, chaveFalha{}, &falhaNaConsulta{alvoSQL: "UPDATE apple_business_devices SET local_exception"})
	if code, _, b := mandaCtx(falha, "exception", exc("em viagem", dia(5))); code != http.StatusInternalServerError || strings.Contains(b, "context canceled") ||
		!strings.Contains(log.String(), "operação do Apple Business falhou") {
		t.Errorf("o banco falhou na exceção: %d", code)
	}

	// A notificação da Apple: só com a assinatura do segredo; a falha do banco pede para mandar de novo.
	corpo := func(id string) string {
		return `{"data":{"type":"webhookDeliveries","id":"` + id + `","attributes":{"sentDateTime":"` + time.Now().UTC().Format(time.RFC3339) + `"}}}`
	}
	avisa := func(ctx context.Context, corpo, chave string) int {
		m := hmac.New(sha256.New, []byte(chave))
		m.Write([]byte(corpo))
		r := httptest.NewRequest("POST", "http://patchd.exemplo/api/v1/integrations/apple-business/webhook", strings.NewReader(corpo)).WithContext(ctx)
		r.Header.Set("X-Apple-Signature", "hmacsha256="+hex.EncodeToString(m.Sum(nil)))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	pediu := func() bool {
		t.Helper()
		ok, err := st.SyncRequested(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if c := avisa(ctx, corpo("a-1"), "outro segredo qualquer, com tamanho"); c != http.StatusUnauthorized || pediu() {
		t.Errorf("assinatura errada: %d", c)
	}
	if c := avisa(ctx, `{"data":{"type":"outra","id":"x"}}`, segredo); c != http.StatusBadRequest || pediu() {
		t.Errorf("corpo que não serve: %d", c)
	}
	for _, sql := range []string{"apple_business_integrations", "INSERT INTO apple_business_webhook_events"} {
		if c := avisa(context.WithValue(ctx, chaveFalha{}, &falhaNaConsulta{alvoSQL: sql}), corpo("a-2"), segredo); c != http.StatusServiceUnavailable || pediu() {
			t.Errorf("o banco falhou em %s: %d", sql, c)
		}
	}
	if c := avisa(ctx, corpo("a-2"), segredo); c != http.StatusNoContent || !pediu() {
		t.Errorf("a notificação boa: %d", c)
	}
	if s := log.String(); strings.Contains(s, segredo) || strings.Contains(s, "PRIVATE KEY") {
		t.Error("segredo no log")
	}
}

var avisoErroRe = regexp.MustCompile(`(?s)<p class="aviso[^"]*">(.*?)</p>`)

// erroDaPagina: o aviso da página, para a mensagem do teste.
func erroDaPagina(b string) string { return fmt.Sprintf("%.400q", avisoErroRe.FindAllString(b, 3)) }

// campoOculto: o valor do campo escondido, no corpo já sem as entidades do HTML.
func campoOculto(b, nome string) string {
	_, r, ok := strings.Cut(b, `name="`+nome+`" value="`)
	if !ok {
		return ""
	}
	if nome == "spec" { // o JSON tem aspas: vai até o fim do objeto
		v, _, _ := strings.Cut(r, `}">`)
		return v + "}"
	}
	v, _, _ := strings.Cut(r, `"`)
	return v
}
