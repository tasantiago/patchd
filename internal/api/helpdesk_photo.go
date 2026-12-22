package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/helpphoto"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A foto da tela no pedido de ajuda (docs/pedir-ajuda.md): quem pediu fotografa, confere e manda.
// Aqui a imagem é aberta e refeita antes de gravar; só quem atende a vê.

// HelpPhotoKey: "1" (ligada) ou "0".
const HelpPhotoKey = "PATCHD_AJUDA_FOTO"

func (a *api) helpPhotoOn() bool { return a.params != nil && a.params.Value(HelpPhotoKey) == "1" }

// selfServiceHelpPhoto: POST /api/v1/agent/selfservice/help/photo.
func (a *api) selfServiceHelpPhoto(w http.ResponseWriter, r *http.Request, id string) {
	var p protocol.SelfServiceHelpPhoto
	if !decodeJSON(w, r, &p) {
		return
	}
	if err := p.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_help", err.Error())
		return
	}
	if !a.helpOn() || !a.helpPhotoOn() {
		writeJSON(w, http.StatusOK, helpRefused("A equipe de TI não recebe fotos da tela por aqui."))
		return
	}
	ctx := r.Context()
	t, _, ok := a.ownHelp(w, r, id, p.ID, p.Account)
	if !ok {
		return
	}
	have, err := a.store.HelpPhotos(ctx, t.ID)
	if err != nil {
		a.internalError(w, r, "ler as fotos do pedido", err)
		return
	}
	n, ev, err := helpdesk.PhotoByUser(t, len(have), a.now())
	if err != nil {
		writeJSON(w, http.StatusOK, helpRefused("Não foi enviada: "+err.Error()+"."))
		return
	}
	img, err := helpphoto.Check(p.JPEG)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_help", err.Error())
		return
	}
	err = a.store.SaveHelpPhoto(ctx, n, ev, helpdesk.Screenshot{W: img.W, H: img.H, JPEG: img.JPEG})
	if errors.Is(err, helpdesk.ErrConflict) {
		writeJSON(w, http.StatusOK, helpRefused("O pedido acabou de mudar: confira e tente de novo."))
		return
	} else if err != nil {
		a.internalError(w, r, "guardar a foto do pedido de ajuda", err)
		return
	}
	a.logger.Info("pedido de ajuda: a pessoa mandou uma foto da tela", "pedido", t.ID, "machine_id", id, "bytes", len(img.JPEG), "request_id", RequestID(ctx))
	a.auditAs(r, p.Account, "autoatendimento", "ajuda.foto", id, fmt.Sprintf("pedido %d · mandou (%dx%d)", t.ID, img.W, img.H))
	a.chromeStale()
	a.tgKickResults()
	writeJSON(w, http.StatusOK, protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpPhotoSent, HelpID: t.ID, Message: fmt.Sprintf("Foto enviada no pedido nº %d.", t.ID)})
}

type helpPhotoRow struct {
	Href, When string
	W, H       int
}

func (a *api) helpPhotoRows(ctx context.Context, ticket int64) ([]helpPhotoRow, error) {
	list, err := a.store.HelpPhotos(ctx, ticket)
	var out []helpPhotoRow
	for _, p := range list {
		out = append(out, helpPhotoRow{Href: fmt.Sprintf("/painel/atendimento/%d/foto/%d", ticket, p.ID), When: a.stamp(p.At), W: p.W, H: p.H})
	}
	return out, err
}

// helpPhotoFile: GET /painel/atendimento/{id}/foto/{foto}. A tela de alguém: só para quem atende. A
// primeira vez que cada um abre fica na auditoria.
func (a *api) helpPhotoFile(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := helpID(r)
	n, err := strconv.ParseInt(r.PathValue("foto"), 10, 64)
	if !ok || err != nil {
		http.NotFound(w, r)
		return
	}
	p, ok, err := a.store.HelpPhoto(r.Context(), id, n)
	if err != nil {
		a.internalError(w, r, "ler a foto do pedido", err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	if _, seen := a.photoSeen.LoadOrStore(fmt.Sprintf("%s\x00%d", s.Username, n), true); !seen {
		t, _, _, err := a.store.HelpTicket(r.Context(), id)
		if err != nil {
			a.photoSeen.Delete(fmt.Sprintf("%s\x00%d", s.Username, n))
			a.internalError(w, r, "ler o pedido de ajuda", err)
			return
		}
		a.audit(r, s, "ajuda.foto", t.MachineID, fmt.Sprintf("pedido %d · abriu a foto da tela", id))
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Length", strconv.Itoa(len(p.JPEG)))
	_, _ = w.Write(p.JPEG)
}
