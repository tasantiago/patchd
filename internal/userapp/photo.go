package userapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/helpphoto"
	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A foto da tela num pedido de ajuda (docs/pedir-ajuda.md). A pessoa pede, abre a janela com o
// problema, a foto sai segundos depois e volta para ela conferir: só o "Mandar à TI" a tira do
// computador. Enquanto isso, ela fica na memória da Central, por pouco tempo.

const (
	photoDelay   = 8 * time.Second
	photoKeep    = 10 * time.Minute
	maxPhotoFile = 20 << 20
)

type helpPhoto struct {
	id    int64     // o pedido
	due   time.Time // quando a foto sai; zero: já saiu
	made  time.Time
	jpeg  []byte
	error string
}

// photoView: a foto em preparo, como a página mostra.
type photoView struct {
	ID       int64
	Wait     int // segundos até a página voltar; 0: pronta (ou com erro)
	Src      string
	Error    string
	CanShoot bool
}

func (a *App) photoView(st *protocol.SelfServiceHelpState) *photoView {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.photo
	if p == nil {
		return nil
	}
	ok := false // o pedido pode ter encerrado enquanto isso
	for _, t := range st.Tickets {
		ok = ok || t.ID == p.id && t.CanPhoto
	}
	if !ok || p.due.IsZero() && time.Since(p.made) > photoKeep {
		a.photo = nil
		return nil
	}
	v := &photoView{ID: p.id, Error: p.error, CanShoot: a.Capture != nil}
	switch {
	case !p.due.IsZero():
		v.Wait = max(int(time.Until(p.due)/time.Second)+2, 2)
	case p.error != "":
		a.photo = nil // o erro aparece uma vez
	default:
		v.Src = a.base() + "foto.jpg?v=" + strconv.FormatInt(p.made.UnixNano(), 36)
	}
	return v
}

// photoFile: GET foto.jpg, a prévia.
func (a *App) photoFile(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	var b []byte
	if a.photo != nil {
		b = a.photo.jpeg
	}
	a.mu.Unlock()
	if len(b) == 0 {
		http.Error(w, "não encontrado", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
}

func (a *App) setPhoto(p *helpPhoto) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.photo = p
}

// shoot tira a foto depois de delay e a deixa para conferir, se a pessoa não desistiu nem pediu
// outra: quem desistiu nem tem a tela fotografada.
func (a *App) shoot(p *helpPhoto, delay time.Duration) {
	time.Sleep(delay)
	a.mu.Lock()
	gone := a.photo != p
	a.mu.Unlock()
	if gone {
		return
	}
	img, err := a.Capture()
	var b []byte
	if err == nil {
		b, err = helpphoto.FromImage(img)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.photo != p {
		return
	}
	p.due, p.made, p.jpeg = time.Time{}, time.Now(), b
	if err != nil {
		p.error = "Não foi possível fotografar a tela. Tente de novo, ou escolha um arquivo de imagem."
	}
}

// helpPhoto: POST ajuda-foto (id e acao: tela, arquivo, enviar ou descartar).
func (a *App) helpPhoto(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoFile+64<<10)
	// #nosec G120 -- o corpo já tem limite na linha de cima; o que passa de 1 MB vai para o disco
	if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		var big *http.MaxBytesError
		if !errors.As(err, &big) {
			http.Error(w, "formulário inválido", http.StatusBadRequest)
			return
		}
		a.photoBack(w, r, &flash{"erro", "A imagem é grande demais: escolha uma de até 20 MB."})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll() //nolint:errcheck // o arquivo temporário
	}
	id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "pedido inválido", http.StatusBadRequest)
		return
	}
	switch r.PostFormValue("acao") {
	case "tela":
		if a.Capture == nil {
			a.photoBack(w, r, &flash{"erro", "Neste computador, escolha um arquivo de imagem."})
			return
		}
		delay := a.photoDelay
		if delay <= 0 {
			delay = photoDelay
		}
		p := &helpPhoto{id: id, due: time.Now().Add(delay)}
		a.setPhoto(p)
		go a.shoot(p, delay)
		a.photoBack(w, r, nil)
	case "arquivo":
		f, _, err := r.FormFile("arquivo")
		if err != nil {
			a.photoBack(w, r, &flash{"erro", "Escolha o arquivo da imagem."})
			return
		}
		defer f.Close()
		b, err := io.ReadAll(f)
		if err == nil {
			b, err = helpphoto.FromFile(b)
		}
		if err != nil {
			a.photoBack(w, r, &flash{"erro", sentence(err.Error())})
			return
		}
		a.setPhoto(&helpPhoto{id: id, made: time.Now(), jpeg: b})
		a.photoBack(w, r, nil)
	case "descartar":
		a.setPhoto(nil)
		a.photoBack(w, r, &flash{"sucesso", "A foto foi apagada. Nada foi mandado."})
	case "enviar":
		a.photoSend(w, r, id)
	default:
		http.Error(w, "ação inválida", http.StatusBadRequest)
	}
}

func (a *App) photoBack(w http.ResponseWriter, r *http.Request, f *flash) {
	if f != nil {
		a.mu.Lock()
		a.flash = f
		a.mu.Unlock()
	}
	http.Redirect(w, r, a.base()+"?aba="+tabHelp, http.StatusSeeOther)
}

func (a *App) photoSend(w http.ResponseWriter, r *http.Request, id int64) {
	a.mu.Lock()
	var jpeg []byte
	if p := a.photo; p != nil && p.id == id {
		jpeg = p.jpeg
	}
	a.mu.Unlock()
	if len(jpeg) == 0 {
		a.photoBack(w, r, &flash{"atencao", "Não há foto para mandar: tire outra."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	resp, err := a.Call(ctx, localapi.Request{Op: localapi.OpHelpPhoto, ID: id, JPEG: jpeg})
	switch {
	case err != nil:
		a.photoBack(w, r, &flash{"erro", fmt.Sprintf("Não foi possível falar com o patchd neste computador: %v", err)})
	case !resp.OK && (resp.Code == localapi.CodeInvalid || resp.Code == localapi.CodeServer):
		a.photoBack(w, r, &flash{"erro", sentence(resp.Error)})
	case !resp.OK:
		a.photoBack(w, r, &flash{"erro", userError(resp)})
	case resp.Result == nil || resp.Result.Status != protocol.SelfServiceHelpPhotoSent:
		msg := "A foto não foi enviada."
		if resp.Result != nil && resp.Result.Message != "" {
			msg = resp.Result.Message
		}
		a.photoBack(w, r, &flash{"atencao", msg})
	default:
		a.setPhoto(nil)
		a.photoBack(w, r, &flash{"sucesso", resp.Result.Message})
	}
}
