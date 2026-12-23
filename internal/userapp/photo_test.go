package userapp

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A foto sai segundos depois, volta para a pessoa conferir e só vai com o "Mandar". Outra foto,
// desistir, arquivo do computador, e o que dá errado.
func TestFotoNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	loja.Catalog.Help = &protocol.SelfServiceHelpState{Tickets: []protocol.SelfServiceHelpView{{ID: 5, Category: "programa", Text: "erro", State: protocol.HelpAttending, CreatedAt: time.Now()}}}
	c := &canal{loja: loja}
	var enviadas []localapi.Request
	resposta := localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpPhotoSent, Message: "Foto enviada no pedido nº 5."}}
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpHelpPhoto {
			enviadas = append(enviadas, r)
			return resposta, nil
		}
		return c.call(ctx, r)
	})
	a.Addr = "127.0.0.1:5555"
	origem := "http://127.0.0.1:5555"
	aba := func() (string, http.Header) {
		w := get(a, a.base()+"?aba=ajuda")
		return w.Body.String(), w.Header()
	}
	if pg, _ := aba(); strings.Contains(pg, "ajuda-foto") {
		t.Error("servidor que não recebe foto: nada a oferecer")
	}
	loja.Catalog.Help.Tickets[0].CanPhoto = true
	if pg, _ := aba(); !strings.Contains(pg, "Mostrar a tela à TI") || strings.Contains(pg, "Fotografar a tela") || !strings.Contains(pg, `name="arquivo"`) {
		t.Error("sem captura (Linux, Mac): só o arquivo")
	}
	manda := func(acao string) int {
		return post(a, a.base()+"ajuda-foto", url.Values{"id": {"5"}, "acao": {acao}}, origem).Code
	}
	if manda("tela"); a.photo != nil {
		t.Error("sem captura, nada sai")
	}
	var bloqueada atomic.Bool
	var capturas atomic.Int32
	a.Capture = func() (image.Image, error) {
		capturas.Add(1)
		if bloqueada.Load() {
			return nil, errors.New("tela bloqueada")
		}
		return image.NewRGBA(image.Rect(0, 0, 300, 200)), nil
	}
	a.photoDelay = 300 * time.Millisecond
	if w := post(a, a.base()+"ajuda-foto", url.Values{"id": {"5"}, "acao": {"tela"}}, "http://exemplo.invalid"); w.Code != 403 {
		t.Errorf("de outra origem: %d", w.Code)
	}
	if manda("tela") != 303 {
		t.Fatal("fotografar")
	}
	pg, cab := aba()
	if !strings.Contains(pg, "Abra a janela com o problema") || cab.Get("Refresh") == "" || get(a, a.base()+"foto.jpg").Code != 404 {
		t.Error("antes da foto: a página espera e volta sozinha")
	}
	manda("enviar")
	if len(enviadas) != 0 {
		t.Fatal("não há o que mandar ainda")
	}
	espera := func() {
		t.Helper()
		for range 200 {
			a.mu.Lock()
			pronta := a.photo != nil && a.photo.due.IsZero()
			a.mu.Unlock()
			if pronta {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("a foto não saiu")
	}
	espera()
	pg, cab = aba()
	if !strings.Contains(pg, "Confira a foto antes de mandar") || !strings.Contains(pg, "Tirar outra") || cab.Get("Refresh") != "" {
		t.Error("a prévia")
	}
	if w := get(a, a.base()+"foto.jpg"); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
	if len(enviadas) != 0 {
		t.Fatal("nada sai sem a pessoa mandar")
	}
	resposta.Result.Status = protocol.SelfServiceRefused
	if manda("enviar"); len(enviadas) != 1 || enviadas[0].ID != 5 || !bytes.HasPrefix(enviadas[0].JPEG, []byte("\xff\xd8")) || a.photo == nil {
		t.Errorf("recusada, a foto fica: %d", len(enviadas))
	}
	resposta.Result.Status = protocol.SelfServiceHelpPhotoSent
	manda("enviar")
	if pg, _ := aba(); !strings.Contains(pg, "Foto enviada no pedido nº 5.") || strings.Contains(pg, "Confira a foto") {
		t.Error("mandada: some daqui")
	}

	// Desistir enquanto espera: a tela nem é fotografada.
	antes := capturas.Load()
	manda("tela")
	manda("descartar")
	time.Sleep(400 * time.Millisecond)
	if a.photo != nil || capturas.Load() != antes {
		t.Error("desistiu, e a tela foi fotografada")
	}
	bloqueada.Store(true)
	manda("tela")
	espera()
	if pg, _ := aba(); !strings.Contains(pg, "Não foi possível fotografar") || strings.Contains(pg, "Mandar à TI") {
		t.Error("a falha da captura")
	}

	arquivo := func(conteudo []byte) {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		_ = m.WriteField("id", "5")
		_ = m.WriteField("acao", "arquivo")
		f, _ := m.CreateFormFile("arquivo", "tela.png")
		_, _ = f.Write(conteudo)
		_ = m.Close()
		r := httptest.NewRequest("POST", a.base()+"ajuda-foto", &b)
		r.Host = a.Addr
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("Origin", origem)
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		if w.Code != 303 {
			t.Fatalf("arquivo: %d", w.Code)
		}
	}
	arquivo([]byte("isto não é imagem"))
	if pg, _ := aba(); !strings.Contains(pg, "não é uma imagem PNG ou JPEG") {
		t.Error("arquivo que não é imagem")
	}
	arquivo(make([]byte, maxPhotoFile+1<<20))
	if pg, _ := aba(); !strings.Contains(pg, "até 20 MB") {
		t.Error("arquivo enorme")
	}
	var p bytes.Buffer
	_ = png.Encode(&p, image.NewRGBA(image.Rect(0, 0, 50, 50)))
	arquivo(p.Bytes())
	if pg, _ := aba(); !strings.Contains(pg, "Confira a foto") {
		t.Error("o arquivo também se confere antes")
	}
	loja.Catalog.Help.Tickets[0].CanPhoto = false
	if pg, _ := aba(); strings.Contains(pg, "Confira a foto") || a.photo != nil {
		t.Error("o pedido encerrou: a foto não fica")
	}
	for _, f := range []url.Values{{"id": {"x"}, "acao": {"tela"}}, {"id": {"5"}, "acao": {"outra"}}} {
		if w := post(a, a.base()+"ajuda-foto", f, origem); w.Code != 400 {
			t.Errorf("%v: %d", f, w.Code)
		}
	}
}
