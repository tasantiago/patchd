package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"net/http"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpphoto"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A foto da tela: só no pedido da própria pessoa, aberto, com a opção ligada, até o limite; só quem
// atende abre, e a primeira vez de cada um fica na auditoria.
func TestFotoDaTela(t *testing.T) {
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag, api.HelpPhotoKey: "1"}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	pedeAjuda(t, h, cred, contaAna, "programa", "aparece um erro")
	jpg, err := helpphoto.FromImage(image.NewRGBA(image.Rect(0, 0, 320, 200)))
	if err != nil {
		t.Fatal(err)
	}
	manda := func(conta string, id int64, b []byte) (int, protocol.SelfServiceResponse) {
		t.Helper()
		raw, _ := json.Marshal(protocol.SelfServiceHelpPhoto{SelfServiceUser: protocol.SelfServiceUser{Account: conta}, ID: id, JPEG: b})
		r := envia(h, "POST", protocol.SelfServiceHelpPhotoPath, cred, raw)
		var out protocol.SelfServiceResponse
		_ = json.Unmarshal(r.Body.Bytes(), &out)
		return r.Code, out
	}
	if s := ajudaNaCentral(t, h, cred, contaAna); !s.Tickets[0].CanPhoto {
		t.Fatal("ligada, num pedido aberto: a Central oferece")
	}
	par[api.HelpPhotoKey] = "0"
	if _, r := manda(contaAna, 1, jpg); r.Status != protocol.SelfServiceRefused || ajudaNaCentral(t, h, cred, contaAna).Tickets[0].CanPhoto {
		t.Errorf("desligada: %+v", r)
	}
	par[api.HelpPhotoKey] = "1"
	if _, r := manda(`EXEMPLO\bia`, 1, jpg); r.Status != protocol.SelfServiceRefused {
		t.Errorf("no pedido de outra pessoa: %+v", r)
	}
	for _, ruim := range [][]byte{nil, []byte("<svg onload=x>"), make([]byte, protocol.MaxHelpPhoto+1)} {
		if c, _ := manda(contaAna, 1, ruim); c != http.StatusBadRequest {
			t.Errorf("imagem ruim (%d bytes): %d", len(ruim), c)
		}
	}
	for i := range protocol.MaxHelpPhotos + 1 {
		if c, r := manda(contaAna, 1, jpg); c != 200 || (r.Status == protocol.SelfServiceHelpPhotoSent) != (i < protocol.MaxHelpPhotos) {
			t.Fatalf("foto %d: %d %+v", i+1, c, r)
		}
	}

	const foto = "/painel/atendimento/1/foto/1"
	if pg := pagina(h, "GET", "/painel/atendimento/1", sessaoAdmin, nil).Body.String(); !strings.Contains(pg, `src="`+foto+`"`) || !strings.Contains(pg, "mandou uma foto da tela") {
		t.Error("quem atende vê as fotos na página")
	}
	if pg := pagina(h, "GET", "/painel/atendimento/1", sessaoTeste, nil).Body.String(); strings.Contains(pg, foto) || !strings.Contains(pg, "3 foto(s) da tela, só para quem atende") {
		t.Error("a leitura sabe que há, e não vê")
	}
	if r := pagina(h, "GET", foto, sessaoTeste, nil); r.Code != http.StatusForbidden {
		t.Errorf("a leitura abriu a foto: %d", r.Code)
	}
	for range 2 {
		r := pagina(h, "GET", foto, sessaoAdmin, nil)
		if r.Code != 200 || r.Header().Get("Content-Type") != "image/jpeg" || r.Header().Get("Cache-Control") != "no-store" || !bytes.HasPrefix(r.Body.Bytes(), []byte("\xff\xd8")) {
			t.Fatalf("a foto: %d %v", r.Code, r.Header())
		}
	}
	for _, u := range []string{"/painel/atendimento/1/foto/99", "/painel/atendimento/2/foto/1", "/painel/atendimento/1/foto/x"} {
		if r := pagina(h, "GET", u, sessaoAdmin, nil); r.Code != 404 {
			t.Errorf("%s: %d", u, r.Code)
		}
	}
	if pg := pagina(h, "GET", "/painel/configuracao/auditoria.csv?acao=ajuda.foto", sessaoAdmin, nil).Body.String(); strings.Count(pg, "abriu a foto da tela") != 1 || !strings.Contains(pg, "mandou (320x200)") {
		t.Error("a auditoria registra a primeira abertura, uma vez")
	}
	if pg := pagina(h, "GET", "/painel/atendimento", sessaoAdmin, nil).Body.String(); !strings.Contains(pg, "esperando a TI") {
		t.Error("fila")
	}
	// Encerrado: nada mais entra.
	b, _ := json.Marshal(protocol.SelfServiceHelpClose{SelfServiceUser: protocol.SelfServiceUser{Account: contaAna}, ID: 1})
	envia(h, "POST", protocol.SelfServiceHelpClosePath, cred, b)
	if _, r := manda(contaAna, 1, jpg); r.Status != protocol.SelfServiceRefused {
		t.Errorf("encerrado: %+v", r)
	}
	if l, _ := st.HelpPhotos(context.Background(), 1); len(l) != protocol.MaxHelpPhotos {
		t.Errorf("%d fotos", len(l))
	}
}
