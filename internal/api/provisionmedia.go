package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/httpx"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/winmedia"
	"github.com/tasantiago/patchd/internal/winpkg"
)

// O pen drive de instalação (docs/provisionamento.md): os arquivos que respondem ao instalador oficial e põem o agente, feitos para uma ficha só. Leva um
// token de registro dela, que vence pouco depois da autorização: quem se registra com ele é o computador da ficha.

const (
	// mediaTokenExtra: o computador formatado no último dia da autorização ainda tem tempo de se registrar.
	mediaTokenExtra = 3 * 24 * time.Hour
	// mediaTokenUses: refazer a instalação não pede outro pen drive.
	mediaTokenUses = 3
)

// mediaView: o quadro do pen drive, na ficha autorizada. Problem: por que não há um.
type mediaView struct {
	Kind    string // a família do instalador
	Problem string
	CanWipe bool // só com a série: o pen drive confere o computador antes de apagar
	Serial  string
	Account string
}

func (a *api) mediaView(o provision.Order, image provision.Image) *mediaView {
	if image.Kind != provision.KindWindows {
		return nil
	}
	v := &mediaView{Kind: image.Kind, CanWipe: o.Serial != "", Serial: o.Serial, Account: image.Answer.Account}
	_, _, v.Problem = a.windowsMediaAgent(image.Arch)
	return v
}

// windowsMediaAgent: a versão e o agente publicado do processador da imagem.
func (a *api) windowsMediaAgent(arch string) (version string, data []byte, problem string) {
	version, files, problem := a.publishedAgents("windows")
	switch {
	case problem != "":
		return "", nil, problem
	case files[arch].Name == "":
		return "", nil, "a versão publicada não tem o agente do Windows para este processador"
	}
	data, err := a.windowsAgent(version, files[arch])
	if err != nil {
		return "", nil, err.Error()
	}
	return version, data, ""
}

// provisionMediaAction: POST /painel/provisionamento/{id}/pendrive (disco: "escolher" ou "apagar").
func (a *api) provisionMediaAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	ctx := r.Context()
	refuse := func(why string) {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {why}}.Encode(), http.StatusSeeOther)
	}
	if o.State != provision.Authorized || o.Expired(a.now()) {
		refuse("o pen drive sai depois de a formatação ser autorizada")
		return
	}
	images, err := a.store.ProvisionImages(ctx)
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	var image provision.Image
	for _, i := range images {
		if i.ID == o.ImageID {
			image = i
		}
	}
	if image.Kind != provision.KindWindows {
		refuse("o patchd não gera o pen drive deste tipo de imagem")
		return
	}
	wipe := r.PostFormValue("disco") == "apagar"
	if wipe && !confirms(o, r.PostFormValue("confirma")) {
		_, label := confirmText(o)
		refuse("para apagar o disco sem perguntar, escreva o " + label + " do computador")
		return
	}
	data, name, problem, err := a.windowsKit(ctx, o, image, wipe)
	if err != nil {
		a.internalError(w, r, "montar o pen drive", err)
		return
	}
	if problem != "" {
		refuse(problem)
		return
	}
	a.logger.Info("pen drive de instalação baixado", "ficha", o.ID, "username", s.Username, "apaga_o_disco", wipe, "request_id", RequestID(ctx))
	a.audit(r, s, "provisionamento.pendrive", o.MachineID, texto.Clip(provisionAudit(o)+map[bool]string{true: " · apaga o primeiro disco", false: " · o disco é escolhido na tela"}[wipe], 900))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(data.Len()))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = data.WriteTo(httpx.ExtendWrites(w, downloadIdle))
}

// windowsKit monta o pacote. problem: por que não dá.
func (a *api) windowsKit(ctx context.Context, o provision.Order, image provision.Image, wipe bool) (data *bytes.Buffer, name, problem string, err error) {
	version, agent, problem := a.windowsMediaAgent(image.Arch)
	if problem != "" {
		return nil, "", problem, nil
	}
	answer := winmedia.Answer{Arch: image.Arch, Computer: o.Hostname, Language: "pt-BR", Region: "pt-BR", Keyboard: winmedia.Keyboards[0].ID, TimeZone: winmedia.TimeZone(a.tz()),
		Edition: image.Edition, Account: image.Answer.Account, WipeDisk0: wipe}
	if image.Answer.Language != "" {
		answer.Language = image.Answer.Language
	}
	if image.Answer.Keyboard != "" {
		answer.Keyboard = image.Answer.Keyboard
	}
	if image.Answer.KMS {
		if answer.Key, _ = winmedia.KMSKey(image.Edition); answer.Key == "" {
			return nil, "", "a imagem pede a ativação por volume, e a edição dela não tem uma chave conhecida", nil
		}
	}
	if answer.Account != "" {
		answer.Password = adminpw.Generate()
	}
	if err := answer.Validate(); err != nil {
		return nil, "", err.Error(), nil
	}
	now := a.now()
	token, hash := identity.NewSecret(identity.EnrollmentPrefix)
	// O token só passa a valer com o pacote pronto: um erro no meio não derruba o pen drive que a pessoa já tem.
	setup := winpkg.Setup{Server: a.publicURL, Token: token, CA: string(a.agentCA), Relay: a.relayAddr()}
	var msi bytes.Buffer
	if err := winpkg.Write(&msi, winpkg.Agent{Version: version, Arch: image.Arch, Data: agent}, setup, now); err != nil {
		return nil, "", "", err
	}
	kit := winmedia.Kit{Answer: answer, Order: o.ID, Tombo: o.Tombo, Serial: o.Serial, Image: image.Name, Source: image.Source, SHA256: image.SHA256, Agent: msi.Bytes(), At: now}
	expires := now.Add(mediaTokenExtra)
	if o.ExpiresAt != nil {
		expires, kit.Expiry = o.ExpiresAt.Add(mediaTokenExtra), a.stamp(*o.ExpiresAt)
	}
	data = &bytes.Buffer{}
	if err := kit.Write(data); err != nil {
		return nil, "", err.Error(), nil
	}
	if _, err := a.store.CreateProvisionToken(ctx, o.ID, hash, fmt.Sprintf("ficha %d de provisionamento · %s", o.ID, o.Hostname), expires, mediaTokenUses); err != nil {
		return nil, "", "", err
	}
	return data, fmt.Sprintf("pendrive-%s-ficha-%d.zip", strings.ToLower(o.Hostname), o.ID), "", nil
}

// dropMedia: o pen drive da ficha deixa de registrar computadores. A falha não desfaz o cancelamento: vai para o log, e o token vence sozinho.
func (a *api) dropMedia(ctx context.Context, order int64) {
	if err := a.store.RevokeProvisionTokens(ctx, order); err != nil && !errors.Is(err, context.Canceled) {
		a.logger.Error("provisionamento: o token do pen drive não foi revogado", "ficha", order, "error", err, "request_id", RequestID(ctx))
	}
}
