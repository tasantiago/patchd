package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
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
	Where   string // para onde vão os arquivos
	Problem string
	Own     bool // a imagem da casa: ocupa o disco inteiro
	CanWipe bool // só com a série: o pen drive confere o computador antes de apagar
	Serial  string
	Account string
	NoZone  bool // o fuso do painel não tem nome no Windows: ele entraria com a hora errada
	// A entrada no domínio, quando a imagem diz qual: o comando que cria a conta do computador, e o arquivo que ele grava.
	Domain, Join, JoinFile string
}

func (a *api) mediaView(o provision.Order, image provision.Image) *mediaView {
	agent, problem := a.mediaAgent(image)
	if agent == nil && problem == "" {
		return nil
	}
	v := &mediaView{Kind: image.Kind, Where: whereFiles(image), Own: image.Answer.Own, CanWipe: o.Serial != "", Serial: o.Serial, Account: image.Answer.Account, Problem: problem}
	v.NoZone = installers[image.Kind].goos == "windows" && winmedia.TimeZone(a.tz()) == ""
	if installers[image.Kind].domain && image.Answer.Domain != "" {
		v.Domain, v.Join, v.JoinFile = image.Answer.Domain, winmedia.JoinCommand(image.Answer.Domain, image.Answer.Unit, o.Hostname), winmedia.JoinFileName(o.Hostname)
	}
	return v
}

// joinUpload lê o formulário do pen drive e o arquivo do djoin, se veio um. O arquivo não é guardado: vai no pacote, e só. ok falso: já respondeu.
func joinUpload(w http.ResponseWriter, r *http.Request) (data []byte, ok bool) {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "multipart/form-data" {
		return nil, parseProvisionForm(w, r)
	}
	r.Body = http.MaxBytesReader(w, r.Body, winmedia.MaxJoinFile+64<<10)
	if err := parseUpload(r, winmedia.MaxJoinFile+64<<10); err != nil {
		http.Error(w, "formulário inválido, ou arquivo grande demais: o do domínio tem poucos KB", http.StatusBadRequest)
		return nil, false
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, _, err := r.FormFile("dominio")
	if errors.Is(err, http.ErrMissingFile) {
		return nil, true
	}
	if err == nil {
		defer f.Close()
		data, err = io.ReadAll(io.LimitReader(f, winmedia.MaxJoinFile+1))
	}
	if err != nil {
		http.Error(w, "não deu para ler o arquivo do domínio", http.StatusBadRequest)
		return nil, false
	}
	return data, true
}

// whereFiles: para onde vão os arquivos do pacote.
func whereFiles(i provision.Image) string {
	if i.Answer.Own {
		return "Copie-os para a raiz do pen drive que já tem a imagem de vocês no lugar da da Microsoft."
	}
	return installers[i.Kind].where
}

// mediaAgent acha o agente publicado para a imagem e devolve quem monta o instalador dele com um token. As duas respostas vazias: é uma imagem de que o
// patchd não faz pen drive.
func (a *api) mediaAgent(image provision.Image) (build func(token string) ([]byte, error), problem string) {
	goos, format := installers[image.Kind].goos, installers[image.Kind].format
	if goos == "" {
		return nil, ""
	}
	version, files, problem := a.publishedAgents(goos)
	f := files[image.Arch]
	switch {
	case problem != "":
		return nil, problem
	case f.Name == "":
		return nil, "a versão publicada não tem o agente deste sistema para este processador"
	case goos == "linux":
		return func(token string) ([]byte, error) {
			p, err := a.linuxPackage(version, f, token)
			if err != nil {
				return nil, err
			}
			var b bytes.Buffer
			write := p.WriteDeb
			if format == "rpm" {
				write = p.WriteRPM
			}
			err = write(&b)
			return b.Bytes(), err
		}, ""
	}
	agent, err := a.windowsAgent(version, f)
	if err != nil {
		return nil, err.Error()
	}
	return func(token string) ([]byte, error) {
		var b bytes.Buffer
		err := winpkg.Write(&b, winpkg.Agent{Version: version, Arch: image.Arch, Data: agent}, winpkg.Setup{Server: a.publicURL, Token: token, CA: string(a.agentCA), Relay: a.relayAddr()}, a.now())
		return b.Bytes(), err
	}, ""
}

// provisionMediaAction: POST /painel/provisionamento/{id}/pendrive (disco: "escolher" ou "apagar").
func (a *api) provisionMediaAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok {
		return
	}
	join, ok := joinUpload(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	refuse := func(why string) {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {why}}.Encode(), http.StatusSeeOther)
	}
	if !mediaNow(o, a.now()) {
		refuse("o pen drive sai depois de a formatação ser autorizada")
		return
	}
	image, err := a.orderImage(ctx, o)
	if err != nil {
		a.internalError(w, r, "ler a imagem", err)
		return
	}
	wipe := r.PostFormValue("disco") == "apagar"
	if wipe && !confirms(o, r.PostFormValue("confirma")) {
		_, label := confirmText(o)
		refuse("para apagar o disco sem perguntar, escreva o " + label + " do computador")
		return
	}
	if len(join) > 0 {
		if image.Answer.Domain == "" || !installers[image.Kind].domain {
			refuse("a imagem desta ficha não diz o domínio")
			return
		}
		if err := winmedia.CheckJoinFile(join, o.Hostname, image.Answer.Domain); err != nil {
			refuse(err.Error())
			return
		}
	}
	data, name, problem, err := a.mediaKit(ctx, o, image, wipe, join)
	if err != nil {
		a.internalError(w, r, "montar o pen drive", err)
		return
	}
	if problem != "" {
		refuse(problem)
		return
	}
	a.logger.Info("pen drive de instalação baixado", "ficha", o.ID, "username", s.Username, "apaga_o_disco", wipe, "dominio", len(join) > 0, "request_id", RequestID(ctx))
	a.audit(r, s, "provisionamento.pendrive", o.MachineID, texto.Clip(provisionAudit(o)+map[bool]string{true: " · apaga o primeiro disco", false: " · o disco é escolhido na tela"}[wipe]+map[bool]string{true: " · entra no domínio " + image.Answer.Domain}[len(join) > 0], 900))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(data.Len()))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = data.WriteTo(httpx.ExtendWrites(w, downloadIdle))
}

// mediaNow: a ficha dá um pen drive: a formatação está autorizada, e o computador ainda não voltou.
func mediaNow(o provision.Order, now time.Time) bool {
	return o.MayFormat(now) && o.State != provision.Installed
}

// stageURL: para onde o pen drive dá os sinais da instalação.
func (a *api) stageURL() string { return strings.TrimRight(a.publicURL, "/") + provision.StagePath }

// mediaDraft é o pen drive de uma ficha, ainda sem o agente.
type mediaDraft struct {
	kit     mediaKit
	token   string
	hash    []byte
	expires time.Time // do token
}

// draftMedia prepara o pen drive de uma ficha, com um token e uma senha novos. problem: por que não dá.
func (a *api) draftMedia(o provision.Order, image provision.Image, wipe bool, join []byte) (d mediaDraft, problem string) {
	password := ""
	if image.Answer.Account != "" {
		password = adminpw.Generate()
	}
	d.token, d.hash = identity.NewSecret(identity.EnrollmentPrefix)
	d.expires = a.now().Add(mediaTokenExtra)
	if o.ExpiresAt != nil {
		d.expires = o.ExpiresAt.Add(mediaTokenExtra)
	}
	d.kit, problem = a.kitFor(o, image, wipe, join, d.token, password)
	return d, problem
}

// kitFor monta o pen drive com o token e a senha de quem chama.
func (a *api) kitFor(o provision.Order, image provision.Image, wipe bool, join []byte, token, password string) (kit mediaKit, problem string) {
	if wipe && o.Serial == "" {
		return nil, "sem o número de série na ficha, o pen drive não confere o computador, e não pode apagar o disco sem perguntar"
	}
	d := kitRequest{order: o, image: image, wipe: wipe, join: join, token: token, password: password, now: a.now(), zone: a.tz(), signal: a.stageURL(), format: installers[image.Kind].format, ca: a.agentCA}
	if o.ExpiresAt != nil {
		d.until, d.limit = a.stamp(*o.ExpiresAt), *o.ExpiresAt
		if loc, err := time.LoadLocation(a.tz()); err == nil { // na hora local: é com ela que a conferência do Windows compara
			d.limit = d.limit.In(loc)
		}
	}
	return installers[image.Kind].kit(d)
}

// diskModels: os modelos conhecidos; com um disco sem modelo, não há como comparar.
func diskModels(l []provision.Disk) (out []string) {
	for _, d := range l {
		if d.Model == "" {
			return nil
		}
		out = append(out, d.Model)
	}
	return out
}

// mediaToken faz valer o token de um pen drive, e derruba o do anterior. ok falso: a ficha foi encerrada enquanto o pacote era montado.
func (a *api) mediaToken(ctx context.Context, o provision.Order, d mediaDraft) (ok bool, err error) {
	id, err := a.store.CreateProvisionToken(ctx, o.ID, d.hash, fmt.Sprintf("ficha %d de provisionamento · %s", o.ID, o.Hostname), d.expires, mediaTokenUses)
	return id != 0, err
}

// mediaKit monta o pacote. problem: por que não dá.
func (a *api) mediaKit(ctx context.Context, o provision.Order, image provision.Image, wipe bool, join []byte) (data *bytes.Buffer, name, problem string, err error) {
	build, problem := a.mediaAgent(image)
	switch {
	case problem != "":
		return nil, "", problem, nil
	case build == nil:
		return nil, "", "o patchd não gera o pen drive deste tipo de imagem", nil
	}
	d, problem := a.draftMedia(o, image, wipe, join)
	if problem != "" {
		return nil, "", problem, nil
	}
	agent, err := build(d.token)
	if err != nil {
		return nil, "", "", err
	}
	data = &bytes.Buffer{}
	d.kit.Put(agent)
	if err = d.kit.Write(data); err != nil {
		return nil, "", err.Error(), nil
	}
	// O token só passa a valer com o pacote pronto: um erro no meio não derruba o pen drive que a pessoa já tem.
	ok, err := a.mediaToken(ctx, o, d)
	if err != nil {
		return nil, "", "", err
	}
	if !ok {
		return nil, "", "a ficha foi encerrada enquanto o pacote era montado", nil
	}
	return data, fmt.Sprintf("pendrive-%s-ficha-%d.zip", strings.ToLower(o.Hostname), o.ID), "", nil
}

// dropMedia: o pen drive da ficha deixa de registrar computadores. A falha não desfaz o cancelamento: vai para o log, e o token vence sozinho.
func (a *api) dropMedia(ctx context.Context, order int64) {
	if err := a.store.RevokeProvisionTokens(ctx, order); err != nil && !errors.Is(err, context.Canceled) {
		a.logger.Error("provisionamento: o token do pen drive não foi revogado", "ficha", order, "error", err, "request_id", RequestID(ctx))
	}
}
