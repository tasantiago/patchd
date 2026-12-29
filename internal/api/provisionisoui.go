package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/winmedia"
)

// As páginas da instalação pela ISO (docs/provisionamento-iso.md): o código, a escolha da sequência e do disco, e os ajustes do administrador.

const isoSetupPath = winmedia.BootPanelPath + "/ajustes"

type isoView struct {
	pageBase
	Code               string // o que a pessoa escreveu
	Waiting            int
	Sequences, Shares  int  // em uso
	NoKey, NoHTTPS     bool // o que falta no servidor
	Setup              string
	Ready, MayOnTheRun bool
}

// isoChoices: as sequências e as pastas em uso.
func (a *api) isoChoices(ctx context.Context) (seqs []provision.Sequence, shares []provision.Share, err error) {
	if seqs, err = a.store.ProvisionSequences(ctx); err != nil {
		return nil, nil, err
	}
	if shares, err = a.store.ProvisionShares(ctx); err != nil {
		return nil, nil, err
	}
	return slices.DeleteFunc(seqs, func(s provision.Sequence) bool { return !s.Active }), slices.DeleteFunc(shares, func(s provision.Share) bool { return !s.Active }), nil
}

func (a *api) renderISO(w http.ResponseWriter, r *http.Request, s panel.Session, status int, code, problem string) {
	seqs, shares, err := a.isoChoices(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as sequências", err)
		return
	}
	v := isoView{pageBase: a.baseFor(r.Context(), s, "Instalar pela ISO", "provisionamento"), Code: texto.Clip(code, 20), Waiting: a.isos.waiting(a.now()), Sequences: len(seqs), Shares: len(shares),
		NoKey: len(a.tgKey) == 0, NoHTTPS: !strings.HasPrefix(a.publicURL, "https://"), Setup: isoSetupPath, MayOnTheRun: a.mayAuthorizeFormat(s.Role)}
	v.Ready, v.Error = v.Sequences > 0 && v.Shares > 0 && !v.NoKey && !v.NoHTTPS, problem
	a.render(w, r, status, "provisionamento-iso", v)
}

// isoPage: GET /painel/provisionamento/iso.
func (a *api) isoPage(w http.ResponseWriter, r *http.Request) {
	s, _ := SessionFrom(r.Context())
	a.renderISO(w, r, s, http.StatusOK, "", "")
}

// isoCodeAction: POST /painel/provisionamento/iso (codigo).
func (a *api) isoCodeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !parseProvisionForm(w, r) {
		return
	}
	q := quota{"iso-codigo\x00" + s.Source + "\x00" + s.Username, maxISOCodes}
	if a.limiter.take(a.now(), q) == 0 {
		a.renderISO(w, r, s, http.StatusTooManyRequests, "", "Códigos errados demais. Espere alguns minutos.")
		return
	}
	code := r.PostFormValue("codigo")
	b, ok := a.isos.claim(code, s.Username, a.now())
	if !ok {
		a.renderISO(w, r, s, http.StatusUnprocessableEntity, code, "Nenhum computador está com esse código. Confira na tela dele: o código muda quando ele é religado.")
		return
	}
	a.limiter.giveBack(q)
	http.Redirect(w, r, isoPath(b.ID, nil), http.StatusSeeOther)
}

type isoDiskRow struct {
	Number     int
	Name       string
	Empty, Odd bool // Odd: não é o que o parque conhecia no computador
	Only       bool
}

type isoPCView struct {
	pageBase
	PC      isoPC
	Serial  string
	Memory  string
	Path    string
	Old     bool // a ISO é de uma versão anterior
	NoUEFI  bool
	NoDisk  bool
	Known   string // o que o parque sabe dele
	Seqs    []provision.Sequence
	SeqID   int64
	New     *provision.Order // o formulário da ficha nova
	Units   []string
	Places  []string
	Order   *provisionRow // a ficha aberta
	OrderOK bool          // já pode formatar
	// Para mandar instalar:
	CanRun, CanAuthorize, Warned, Blocked bool
	Checks                                []provisionCheck
	Version                               int64
	ConfirmLabel                          string
	Disks                                 []isoDiskRow
	Shares                                []provision.Share
	ShareID                               int64
	Domain, Join, JoinFile                string
	// Depois de mandar:
	Running           bool
	Stage             string
	StageWhen         string
	Bad, Done         bool
	Account, Password string
}

// isoOrder: a ficha aberta deste computador; nil: nenhuma. Sem a série, vale a que a página diz, se ela também não tiver uma.
func (a *api) isoOrder(r *http.Request, b isoSession) (*provision.Order, error) {
	f := store.ProvisionFilter{Serial: b.Serial(), Open: true, Limit: 1}
	if f.Serial == "" {
		if f.ID, _ = strconv.ParseInt(cmp.Or(r.URL.Query().Get("ficha"), r.PostFormValue("ficha")), 10, 64); f.ID < 1 {
			return nil, nil
		}
	}
	l, err := a.store.ProvisionOrders(r.Context(), f)
	if err != nil || len(l) == 0 || f.Serial == "" && l[0].Serial != "" {
		return nil, err
	}
	return &l[0], nil
}

// isoMine: a sessão do caminho, se foi esta pessoa que escreveu o código; responde sozinha quando não.
func (a *api) isoMine(w http.ResponseWriter, r *http.Request, s panel.Session) (isoSession, bool) {
	b, ok := a.isos.get(r.PathValue("sessao"), s.Username, a.now())
	if !ok {
		a.renderISO(w, r, s, http.StatusNotFound, "", "Esse computador não está mais esperando. Escreva o código que está na tela dele agora.")
	}
	return b, ok
}

// isoPCPage: GET /painel/provisionamento/iso/pc/{sessao} (sequencia: a escolhida; ficha: sem a série; erro).
func (a *api) isoPCPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if b, ok := a.isoMine(w, r, s); ok {
		a.renderISOPC(w, r, s, b, nil, r.URL.Query().Get("erro"))
	}
}

func (a *api) renderISOPC(w http.ResponseWriter, r *http.Request, s panel.Session, b isoSession, typed *provision.Order, problem string) {
	ctx := r.Context()
	fail := func(what string, err error) { a.internalError(w, r, what, err) }
	v := isoPCView{pageBase: a.baseFor(ctx, s, cmp.Or(texto.Model(b.PC.Maker, b.PC.Model), "Computador na ISO"), "provisionamento"), PC: b.PC, Serial: b.Serial(), Path: isoPath(b.ID, nil),
		Old: b.PC.Version < winmedia.BootVersion, NoUEFI: !b.PC.UEFI, NoDisk: len(b.PC.Disks) == 0, CanAuthorize: a.mayAuthorizeFormat(s.Role)}
	if b.PC.Memory > 0 {
		v.Memory = fmt.Sprintf("%d GB", (b.PC.Memory+1<<29)>>30)
	}
	status := http.StatusOK
	if problem != "" {
		v.Error = "Nada foi instalado: " + strings.TrimRight(problem, ".") + "."
		if r.Method == http.MethodPost {
			status = http.StatusUnprocessableEntity
		}
	}
	if b.Plan != nil {
		l, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{ID: b.Plan.Order})
		if err != nil {
			fail("ler a ficha", err)
			return
		}
		if len(l) == 1 {
			o := l[0]
			row := a.provisionRow(o)
			v.Order, v.Stage = &row, "O computador está conferindo a pasta de imagens e os arquivos"
			if o.StageAt != nil && !o.StageAt.Before(b.Ready) {
				v.Stage, v.StageWhen, v.Bad = provision.StageLabel(o.Stage), ago(a.now().Sub(*o.StageAt)), provision.Troubled(o.Stage)
			}
			v.Done = o.InstalledAt != nil || o.ClosedAt != nil
		}
		v.Running, v.Account, v.Password = true, b.Account, b.Password
		if !v.Done {
			v.Refresh = 10
		}
		w.Header().Set("Cache-Control", "no-store") // tem a senha da conta local
		a.render(w, r, status, "provisionamento-iso-pc", v)
		return
	}
	seqs, shares, err := a.isoChoices(ctx)
	if err != nil {
		fail("ler as sequências", err)
		return
	}
	v.SeqID, _ = strconv.ParseInt(cmp.Or(r.PostFormValue("sequencia"), r.URL.Query().Get("sequencia")), 10, 64)
	o, err := a.isoOrder(r, b)
	if err != nil {
		fail("ler as fichas", err)
		return
	}
	all, err := a.fleetEquip(ctx)
	if err != nil {
		fail("ler os computadores", err)
		return
	}
	var known *equip
	if hits, _ := provisionFind(all, nil, v.Serial); v.Serial != "" && len(hits) == 1 {
		known = &hits[0]
		v.Known = strings.Join(slices.DeleteFunc([]string{known.Name, known.OS, known.localText()}, func(s string) bool { return s == "" }), " · ")
	}
	if o == nil {
		if v.Seqs = seqs; len(seqs) == 1 {
			v.SeqID = seqs[0].ID
		}
		if v.New = typed; v.New == nil {
			assets, err := a.assetMap(ctx)
			if err != nil {
				fail("ler o patrimônio", err)
				return
			}
			n := provision.Order{Serial: v.Serial}
			if known != nil {
				n = orderFrom(*known)
			} else if t := tagTombo(b.PC.Tag, assets); t != "" {
				n.Tombo, n.Building, n.Room, n.Unit = t, assets[t].Building, assets[t].Room, assets[t].Unit
			}
			if n.Hostname == "" {
				n.Hostname = suggestHostname(n.Tombo, all, assets)
			}
			v.New = &n
			v.Units, v.Places = assetNames(assets)
		}
		a.render(w, r, status, "provisionamento-iso-pc", v)
		return
	}
	row := a.provisionRow(*o)
	v.Order, v.OrderOK, v.Shares, v.ShareID = &row, mediaNow(*o, a.now()), shares, provision.ShareFor(shares, b.IP)
	v.Seqs = slices.DeleteFunc(seqs, func(q provision.Sequence) bool { return q.ImageID != o.ImageID })
	if len(v.Seqs) == 1 {
		v.SeqID = v.Seqs[0].ID
	}
	if v.CanRun = v.OrderOK; !v.OrderOK && o.Editable(a.now()) {
		if v.Checks, err = a.provisionChecks(ctx, *o); err != nil {
			fail("conferir o computador", err)
			return
		}
		for _, c := range v.Checks {
			v.Warned, v.Blocked = v.Warned || c.Level == checkWarn, v.Blocked || c.Level == checkBlock
		}
		v.CanRun, v.Version = v.CanAuthorize && !v.Blocked, o.UpdatedAt.UnixMicro()
	}
	v.CanRun = v.CanRun && !v.NoUEFI && !v.NoDisk && len(v.Seqs) > 0 && len(v.Shares) > 0
	_, v.ConfirmLabel = confirmText(*o)
	disks := o.Disks
	if len(disks) == 0 {
		for _, c := range v.Checks {
			disks = append(disks, c.Disks...)
		}
	}
	for _, d := range b.PC.Disks {
		k := d.known()
		v.Disks = append(v.Disks, isoDiskRow{d.Number, fmt.Sprintf("%s, %d GB", cmp.Or(k.Model, "disco sem nome"), k.Bytes/1e9), k.Empty, !provision.Expected(k, disks), len(b.PC.Disks) == 1})
	}
	image, err := a.orderImage(ctx, *o)
	if err != nil {
		fail("ler a imagem", err)
		return
	}
	if image.Answer.Domain != "" {
		v.Domain, v.Join, v.JoinFile = image.Answer.Domain, winmedia.JoinCommand(image.Answer.Domain, image.Answer.Unit, o.Hostname), winmedia.JoinFileName(o.Hostname)
	}
	a.render(w, r, status, "provisionamento-iso-pc", v)
}

// tagTombo: o tombo que o fabricante, ou vocês, gravaram na placa, se ele existe no patrimônio.
func tagTombo(tag string, assets map[string]store.AssetLocation) string {
	for t := range assets {
		if t != "" && t == strings.TrimLeft(strings.TrimSpace(tag), "0") {
			return t
		}
	}
	return ""
}

// isoOrderAction: POST .../ficha: abre a ficha do computador com a imagem e os programas da sequência. Ainda não autoriza nada.
func (a *api) isoOrderAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	b, ok := a.isoMine(w, r, s)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	seqs, _, err := a.isoChoices(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as sequências", err)
		return
	}
	id, _ := strconv.ParseInt(r.PostFormValue("sequencia"), 10, 64)
	i := slices.IndexFunc(seqs, func(q provision.Sequence) bool { return q.ID == id })
	// A imagem e os programas são os da sequência, e a série é a do computador: o formulário não diz nenhum dos três.
	r.PostForm.Set("serie", b.Serial())
	r.PostForm.Del("imagem")
	r.PostForm.Del("grupo")
	if i >= 0 {
		r.PostForm.Set("imagem", strconv.FormatInt(seqs[i].ImageID, 10))
		for _, g := range seqs[i].Standards {
			r.PostForm.Add("grupo", strconv.FormatInt(g, 10))
		}
	}
	o, image, problem, err := a.readProvision(r, provision.Order{})
	switch {
	case err != nil:
	case i < 0:
		problem = "escolha a sequência"
	case problem == "" && !image.Active:
		problem = "a imagem desta sequência saiu de uso"
	}
	if err == nil && problem == "" {
		o.CreatedAt, o.CreatedBy = a.now(), s.Username
		o.ID, err = a.store.CreateProvisionOrder(r.Context(), o, "pela ISO, sequência "+seqs[i].Name)
		a.provisionStale()
		if errors.Is(err, store.ErrProvisionBusy) || errors.Is(err, store.ErrProvisionReplaced) {
			problem, err = err.Error(), nil
		}
	}
	if err != nil {
		a.internalError(w, r, "abrir a ficha", err)
		return
	}
	if problem != "" {
		a.renderISOPC(w, r, s, b, &o, problem)
		return
	}
	a.audit(r, s, "provisionamento.preparar", o.MachineID, provisionAudit(o))
	q := url.Values{"sequencia": {strconv.FormatInt(id, 10)}}
	if o.Serial == "" {
		q.Set("ficha", strconv.FormatInt(o.ID, 10))
	}
	http.Redirect(w, r, isoPath(b.ID, q), http.StatusSeeOther)
}

// isoRunAction: POST .../instalar (sequencia, disco, pasta, confirma, ciente, versao, dominio): apaga o disco escolhido e instala.
func (a *api) isoRunAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	b, ok := a.isoMine(w, r, s)
	if !ok {
		return
	}
	join, ok := joinUpload(w, r)
	if !ok {
		return
	}
	if b.Plan != nil { // dois cliques
		http.Redirect(w, r, isoPath(b.ID, nil), http.StatusSeeOther)
		return
	}
	ctx := r.Context()
	fail := func(what string, err error) { a.internalError(w, r, what, err) }
	refuse := func(why string) { a.renderISOPC(w, r, s, b, nil, why) }
	o, err := a.isoOrder(r, b)
	if err != nil {
		fail("ler as fichas", err)
		return
	}
	if o == nil {
		refuse("abra a ficha do computador antes")
		return
	}
	seqs, shares, err := a.isoChoices(ctx)
	if err != nil {
		fail("ler as sequências", err)
		return
	}
	num := func(k string) int64 { n, _ := strconv.ParseInt(r.PostFormValue(k), 10, 64); return n }
	seq := slices.IndexFunc(seqs, func(q provision.Sequence) bool { return q.ID == num("sequencia") && q.ImageID == o.ImageID })
	share := slices.IndexFunc(shares, func(p provision.Share) bool { return p.ID == num("pasta") })
	disk := slices.IndexFunc(b.PC.Disks, func(d isoDisk) bool { return strconv.Itoa(d.Number) == r.PostFormValue("disco") })
	may := mediaNow(*o, a.now())
	_, label := confirmText(*o)
	switch {
	case seq < 0:
		refuse("escolha a sequência")
	case disk < 0:
		refuse("escolha o disco")
	case share < 0:
		refuse("escolha de onde vem a imagem")
	case !b.PC.UEFI:
		refuse("o computador ligou no modo antigo (BIOS), e a imagem só entra em UEFI")
	case !confirms(*o, r.PostFormValue("confirma")):
		refuse("escreva o " + label + " do computador, para confirmar que o disco dele pode ser apagado")
	case !may && !o.Editable(a.now()):
		refuse("a ficha deste computador já passou da formatação")
	case !may && !a.mayAuthorizeFormat(s.Role):
		refuse("falta a autorização da ficha, e a sua conta não autoriza")
	default:
		// A imagem é a da autorização; sem uma, a de agora, que é a que vai ser autorizada.
		image, err := a.orderImage(ctx, *o)
		if err != nil {
			fail("ler a imagem", err)
			return
		}
		if len(join) > 0 {
			if err := winmedia.CheckJoinFile(join, o.Hostname, image.Answer.Domain); err != nil || image.Answer.Domain == "" {
				refuse(cmp.Or(errText(err), "a imagem não diz o domínio"))
				return
			}
		}
		if err := seqs[seq].Validate(image); err != nil {
			refuse(err.Error())
			return
		}
		if build, problem := a.mediaAgent(image); build == nil {
			refuse(cmp.Or(problem, "o agente do Windows não está publicado"))
			return
		}
		if !may {
			_, detail, refusal, err := a.authorizeFormat(ctx, *o, time.UnixMicro(num("versao")), 1, r.PostFormValue("ciente") == "sim", s.Username)
			if err != nil {
				fail("autorizar a formatação", err)
				return
			}
			if refusal != "" {
				refuse(refusal)
				return
			}
			a.logger.Warn("formatação autorizada", "ficha", o.ID, "machine_id", o.MachineID, "username", s.Username, "request_id", RequestID(ctx))
			a.audit(r, s, "provisionamento.autorizar", o.MachineID, texto.Clip(provisionAudit(*o)+" · "+detail, 900))
			if o, err = a.isoOrder(r, b); err != nil || o == nil {
				fail("ler a ficha autorizada", cmp.Or(err, errNotAuthorized))
				return
			}
			if image, err = a.orderImage(ctx, *o); err != nil {
				fail("ler a imagem", err)
				return
			}
		}
		problem, err := a.startISO(r, s, isoInstall{b, *o, image, seqs[seq], shares[share], b.PC.Disks[disk], join})
		if err != nil {
			fail("preparar a instalação", err)
			return
		}
		a.provisionStale()
		if problem != "" {
			refuse(problem)
			return
		}
		http.Redirect(w, r, isoPath(b.ID, nil), http.StatusSeeOther)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

type isoSetupView struct {
	pageBase
	NoKey, NoHTTPS bool
	Server         string
	Images         []provision.Image // as da casa, em uso
	Groups         []store.StandardizationPolicy
	Seqs           []provision.Sequence
	Shares         []provision.Share
	Seq            provision.Sequence
	Share          provision.Share
	Networks       string
}

// ImageName e On servem ao modelo da página.
func (v isoSetupView) ImageName(id int64) string {
	for _, i := range v.Images {
		if i.ID == id {
			return i.Name
		}
	}
	return "imagem fora de uso"
}

func (v isoSetupView) On(group int64) bool { return slices.Contains(v.Seq.Standards, group) }

// isoSetupPage: GET /painel/provisionamento/iso/ajustes (sequencia, pasta: a que se altera).
func (a *api) isoSetupPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	a.renderISOSetup(w, r, s, http.StatusOK, nil, nil, "", "")
}

func (a *api) renderISOSetup(w http.ResponseWriter, r *http.Request, s panel.Session, status int, seq *provision.Sequence, share *provision.Share, networks, problem string) {
	ctx := r.Context()
	v := isoSetupView{pageBase: a.baseFor(ctx, s, "Ajustes da ISO", "provisionamento"), NoKey: len(a.tgKey) == 0, NoHTTPS: !strings.HasPrefix(a.publicURL, "https://"), Server: a.publicURL}
	images, err := a.store.ProvisionImages(ctx)
	if err == nil {
		v.Seqs, err = a.store.ProvisionSequences(ctx)
	}
	if err == nil {
		v.Shares, err = a.store.ProvisionShares(ctx)
	}
	if err == nil {
		v.Groups, err = a.standardGroups(ctx)
	}
	if err != nil {
		a.internalError(w, r, "ler os ajustes da ISO", err)
		return
	}
	v.Images = slices.DeleteFunc(images, func(i provision.Image) bool { return !i.Active || !i.Answer.Own || i.Arch != "amd64" })
	v.Seq, v.Share = provision.Sequence{Active: true}, provision.Share{Active: true}
	q := r.URL.Query()
	for _, x := range v.Seqs {
		if strconv.FormatInt(x.ID, 10) == q.Get("sequencia") {
			v.Seq = x
		}
	}
	for _, x := range v.Shares {
		if strconv.FormatInt(x.ID, 10) == q.Get("pasta") {
			v.Share, v.Networks = x, strings.Join(x.Networks, "\n")
		}
	}
	if seq != nil {
		v.Seq = *seq
	}
	if share != nil {
		v.Share, v.Networks = *share, networks
	}
	if problem != "" {
		v.Error = "Nada foi gravado: " + problem + "."
	}
	if q.Get("feito") == "gravado" {
		v.Flash = "Gravado. Vale para a próxima instalação."
	}
	a.render(w, r, status, "provisionamento-iso-ajustes", v)
}

// isoSequenceAction: POST /painel/provisionamento/iso/sequencias (id, nome, imagem, arquivo, drivers, grupo, em-uso).
func (a *api) isoSequenceAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !parseProvisionForm(w, r) {
		return
	}
	f := r.PostFormValue
	q := provision.Sequence{Name: f("nome"), File: f("arquivo"), Drivers: f("drivers") == "sim", Active: f("em-uso") == "sim", UpdatedAt: a.now(), UpdatedBy: s.Username}
	q.ID, _ = strconv.ParseInt(f("id"), 10, 64)
	q.ImageID, _ = strconv.ParseInt(f("imagem"), 10, 64)
	q.Normalize()
	images, err := a.store.ProvisionImages(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	groups, err := a.standardGroups(r.Context())
	if err != nil {
		a.internalError(w, r, "ler a Padronização", err)
		return
	}
	for _, g := range groups {
		if slices.Contains(r.PostForm["grupo"], strconv.FormatInt(g.ID, 10)) {
			q.Standards = append(q.Standards, g.ID)
		}
	}
	var image provision.Image
	if i := slices.IndexFunc(images, func(i provision.Image) bool { return i.ID == q.ImageID }); i >= 0 {
		image = images[i]
	}
	id := int64(0)
	if err = q.Validate(image); err == nil {
		if id, err = a.store.SaveProvisionSequence(r.Context(), q); err != nil && !errors.Is(err, store.ErrProvisionSameName) {
			a.internalError(w, r, "gravar a sequência", err)
			return
		}
	}
	if err != nil {
		a.renderISOSetup(w, r, s, http.StatusUnprocessableEntity, &q, nil, "", err.Error())
		return
	}
	if id == 0 {
		http.NotFound(w, r)
		return
	}
	a.audit(r, s, "provisionamento.iso-sequencia", "", texto.Clip(fmt.Sprintf("sequência %d · %s · imagem %s · %s%s%s", id, q.Name, image.Name, q.File, map[bool]string{true: " · com os drivers do modelo"}[q.Drivers], map[bool]string{false: " · fora de uso"}[q.Active]), 600))
	http.Redirect(w, r, isoSetupPath+"?feito=gravado#sequencias", http.StatusSeeOther)
}

// isoShareAction: POST /painel/provisionamento/iso/pastas (id, nome, caminho, redes, conta, senha, em-uso). Senha em branco: fica a de antes.
func (a *api) isoShareAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !parseProvisionForm(w, r) {
		return
	}
	f := r.PostFormValue
	p := provision.Share{Name: f("nome"), Path: f("caminho"), User: f("conta"), Active: f("em-uso") == "sim", UpdatedAt: a.now(), UpdatedBy: s.Username}
	p.ID, _ = strconv.ParseInt(f("id"), 10, 64)
	p.Normalize()
	refuse := func(why string) {
		a.renderISOSetup(w, r, s, http.StatusUnprocessableEntity, nil, &p, f("redes"), why)
	}
	var err error
	if p.Networks, err = provision.ParseNetworks(f("redes")); err == nil {
		err = p.Validate()
	}
	if err != nil {
		refuse(err.Error())
		return
	}
	if len(a.tgKey) == 0 {
		refuse("o servidor está sem a chave mestra das integrações, que fecha a senha da conta")
		return
	}
	password := f("senha")
	if password == "" {
		l, err := a.store.ProvisionShares(r.Context())
		if err != nil {
			a.internalError(w, r, "ler as pastas", err)
			return
		}
		i := slices.IndexFunc(l, func(x provision.Share) bool { return x.ID == p.ID })
		if i < 0 || shareBind(l[i]) != shareBind(p) { // outra pasta, ou outra conta: a senha guardada não vai para lá
			refuse("escreva a senha da conta que lê a pasta")
			return
		}
		p.Sealed = l[i].Sealed
	} else {
		if err := provision.CheckSharePassword(password); err != nil {
			refuse(err.Error())
			return
		}
		if p.Sealed, err = a.sealShare(p, password); err != nil {
			a.internalError(w, r, "fechar a senha da pasta", err)
			return
		}
	}
	id, err := a.store.SaveProvisionShare(r.Context(), p)
	if errors.Is(err, store.ErrProvisionSameName) {
		refuse(err.Error())
		return
	}
	if err != nil {
		a.internalError(w, r, "gravar a pasta", err)
		return
	}
	if id == 0 {
		http.NotFound(w, r)
		return
	}
	a.audit(r, s, "provisionamento.iso-pasta", "", texto.Clip(fmt.Sprintf("pasta %d · %s · %s · conta %s · redes %s%s%s", id, p.Name, p.Path, p.User, cmp.Or(strings.Join(p.Networks, ", "), "nenhuma"),
		map[bool]string{true: " · senha trocada"}[password != ""], map[bool]string{false: " · fora de uso"}[p.Active]), 900))
	http.Redirect(w, r, isoSetupPath+"?feito=gravado#pastas", http.StatusSeeOther)
}

// isoKit: GET /painel/provisionamento/iso/arquivos.zip: com que se monta a ISO. Não tem segredo.
func (a *api) isoKit(w http.ResponseWriter, r *http.Request, s panel.Session) {
	var b bytes.Buffer
	if err := (winmedia.Boot{Server: a.publicURL, CA: a.agentCA, At: a.now()}).Write(&b); err != nil {
		a.renderISOSetup(w, r, s, http.StatusConflict, nil, nil, "", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="patchd-iso.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = b.WriteTo(w)
}

func init() {
	template.Must(pages.New("provisionamento-iso").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "iso")}}
<header class="pv-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">Uma ISO só para todos os computadores. Ligue o computador por ela: a tela mostra um código, e a imagem vem pela rede.</p></div>{{if .Admin}}<div class="maq-acoes"><a class="btn" href="{{.Setup}}">Ajustes da ISO</a></div>{{end}}</header>
{{if not .Ready}}<div class="card" id="falta"><h2>O que falta para usar</h2><ul>{{if .NoHTTPS}}<li>O endereço público do servidor precisa ser https.</li>{{end}}{{if .NoKey}}<li>O servidor precisa da chave mestra das integrações (<code>PATCHD_INTEGRATIONS_KEY_FILE</code>).</li>{{end}}{{if not .Shares}}<li>Uma pasta de rede com as imagens.</li>{{end}}{{if not .Sequences}}<li>Uma sequência: qual imagem, qual arquivo e quais programas.</li>{{end}}</ul>{{if .Admin}}<p class="acoes"><a class="btn pv-principal" href="{{.Setup}}">Abrir os ajustes</a></p>{{else}}<p class="muted">Quem ajusta é o administrador do painel.</p>{{end}}</div>
{{else if .Support}}<div class="card pv-agora"><form class="formulario" method="post" action="/painel/provisionamento/iso"><div class="campo"><label for="iso-codigo">O código que está na tela do computador</label><input type="text" id="iso-codigo" name="codigo" required maxlength="20" autocomplete="off" autocapitalize="characters" spellcheck="false" placeholder="ABCD-2346" value="{{.Code}}"><small class="muted">{{if eq .Waiting 0}}Nenhum computador está esperando agora.{{else if eq .Waiting 1}}Um computador está esperando.{{else}}{{.Waiting}} computadores estão esperando.{{end}}</small></div>
<p class="acoes"><button type="submit">Continuar</button></p></form></div>{{end}}
<div class="card"><h2>Como funciona</h2><ol class="pv-guia"><li><b>Ligue pela ISO</b><br>Num pen drive ou numa máquina virtual, com o cabo de rede. Nada é apagado ao ligar.</li><li><b>Escreva o código aqui</b><br>É ele que prova qual é o computador da sua frente.</li><li><b>Escolha a sequência e o disco</b><br>{{if .MayOnTheRun}}Se ainda não houver ficha, ela é aberta e autorizada na hora.{{else}}Se a ficha ainda não foi autorizada, quem autoriza libera antes.{{end}}</li><li><b>Tire o pen drive quando ele pedir</b><br>O Windows termina sozinho, com o agente e os programas do setor.</li></ol></div>
</div>{{template "fim"}}`))

	template.Must(pages.New("provisionamento-iso-pc").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "iso")}}
<header class="pv-cab">{{template "pv-sistema" false}}<div class="maq-id"><h1>{{.Title}}</h1><p class="muted">{{if .Serial}}série {{.Serial}}{{else}}sem número de série{{end}}{{with .Memory}} · {{.}} de memória{{end}}{{with .Known}} · no parque: {{.}}{{end}}</p></div></header>
{{if .Old}}<p class="aviso atencao">A ISO deste computador é de uma versão anterior. Ela ainda instala; monte outra quando puder.</p>{{end}}
{{if .Running}}<div class="card pv-agora{{if .Bad}} pv-atencao{{end}}" id="andamento"><p class="pv-vez">{{if .Done}}Terminado{{else if .Bad}}Precisa de alguém{{else}}Agora é com o computador{{end}}</p><div class="pv-titulo"><h2>{{.Stage}}</h2>{{with .StageWhen}}<span class="muted">há {{.}}</span>{{end}}</div>
{{if .Bad}}<p>O motivo está na tela dele e na ficha. Para tentar de novo, use o código novo que ele mostrar.</p>{{else if not .Done}}<p>Esta página se atualiza sozinha. Quando ele pedir, tire o pen drive.</p>{{end}}
{{with .Order}}<p class="acoes"><a class="btn" href="{{.Href}}">Ficha do {{.Hostname}}</a></p>{{end}}</div>
{{if .Password}}<div class="card" id="conta"><h2>Conta local de administrador</h2><dl class="dados"><dt>Conta</dt><dd><code>{{.Account}}</code></dd><dt>Senha</dt><dd><code>{{.Password}}</code></dd></dl><p class="muted">Só você a vê, e só por algumas horas: ela não fica guardada. Anote onde vocês guardam senhas.</p></div>{{end}}
{{else}}
{{if .NoUEFI}}<p class="aviso erro">Ele ligou no modo antigo (BIOS ou Legacy), e a imagem só entra em UEFI. Na configuração da placa, mude para UEFI, desligue o CSM e ligue de novo pela ISO.</p>{{end}}
{{if .NoDisk}}<p class="aviso erro">Ele não enxerga nenhum disco interno. Na configuração da placa, procure VMD, RST ou RAID e mude para AHCI (ou NVMe); ou ponha o driver do disco na ISO.</p>{{end}}
{{if .New}}<form class="formulario pv-ficha" method="post" action="{{.Path}}/ficha">{{with .New.MachineID}}<input type="hidden" name="maquina" value="{{.}}">{{end}}
<section class="card"><h2>O que instalar</h2>{{$sel := .SeqID}}{{if .Seqs}}<fieldset class="escolhas"><legend>Sequência</legend>{{range .Seqs}}<label class="opcao"><input type="radio" name="sequencia" value="{{.ID}}" required{{if eq .ID $sel}} checked{{end}}><span><b>{{.Name}}</b><small>{{.File}}</small></span></label>{{end}}</fieldset>{{else}}<p class="aviso atencao">Nenhuma sequência em uso.</p>{{end}}
{{with .New}}<div class="pv-campos dois"><div class="campo"><label for="iso-nome">Nome na rede</label><input type="text" id="iso-nome" name="nome" maxlength="15" required autocapitalize="characters" spellcheck="false" value="{{.Hostname}}"></div>
<div class="campo"><label for="iso-tombo">Tombo</label><input type="text" id="iso-tombo" name="tombo" inputmode="numeric" maxlength="20" value="{{.Tombo}}"></div></div></section>
<section class="card"><h2>Para onde ele vai</h2><div class="pv-campos dois"><div class="campo"><label for="iso-setor">Setor</label><input type="text" id="iso-setor" name="setor" list="iso-setores" maxlength="200" value="{{.Unit}}"></div>
<div class="campo"><label for="iso-pessoa">Quem vai usar</label><input type="text" id="iso-pessoa" name="pessoa" maxlength="120" value="{{.Person}}"></div>
<div class="campo"><label for="iso-sala">Sala</label><input type="text" id="iso-sala" name="sala" maxlength="200" value="{{.Room}}"></div>
<div class="campo"><label for="iso-predio">Prédio</label><input type="text" id="iso-predio" name="predio" list="iso-predios" maxlength="200" value="{{.Building}}"></div>
<div class="campo"><label for="iso-chamado">Chamado</label><input type="text" id="iso-chamado" name="chamado" maxlength="60" value="{{.Ticket}}"></div></div>{{end}}
<datalist id="iso-setores">{{range .Units}}<option value="{{.}}"></option>{{end}}</datalist><datalist id="iso-predios">{{range .Places}}<option value="{{.}}"></option>{{end}}</datalist></section>
<div class="pv-gravar"><button type="submit">Continuar</button><span class="muted">Nada é apagado ainda: o próximo passo mostra as conferências e o disco.</span></div></form>
{{else if .Order}}<div class="card"><div class="card-cab"><h2>{{.Order.Hostname}}</h2><a href="{{.Order.Href}}">Ver a ficha</a></div><p class="muted">{{.Order.ImageName}}{{with .Order.Place}} · {{.}}{{end}}{{with .Order.Person}} · {{.}}{{end}}</p>
{{if .Checks}}<ul class="pv-checks">{{range .Checks}}<li class="n-{{.Level}}">{{template "pv-nivel" .Level}}<span><b>{{.Label}}</b> {{.Text}}{{if .Href}} <a href="{{.Href}}">{{.Link}}</a>{{end}}</span></li>{{end}}</ul>{{else if .OrderOK}}<p class="aviso ok">A formatação já está autorizada.</p>{{end}}
{{if not .Seqs}}<p class="aviso atencao">Nenhuma sequência em uso instala a imagem desta ficha. {{if .Admin}}<a href="/painel/provisionamento/iso/ajustes">Cadastre uma</a>, ou altere a imagem na ficha.{{else}}Quem cadastra é o administrador.{{end}}</p>{{end}}
{{if and (not .OrderOK) (not .CanAuthorize)}}<p class="aviso atencao" id="sem-autorizacao">Falta a autorização desta ficha, e a sua conta não autoriza. Peça a quem autoriza e atualize esta página: o computador continua esperando.</p>{{end}}
{{if .Blocked}}<p class="aviso erro">Com o que está acima, este computador não pode ser formatado.</p>{{end}}</div>
{{if .CanRun}}<form class="formulario pv-ficha" id="instalar" method="post" action="{{.Path}}/instalar" enctype="multipart/form-data"><input type="hidden" name="ficha" value="{{.Order.ID}}"><input type="hidden" name="versao" value="{{.Version}}">
<section class="card"><h2>O que vai acontecer</h2>{{$sel := .SeqID}}<fieldset class="escolhas"><legend>Sequência</legend>{{range .Seqs}}<label class="opcao"><input type="radio" name="sequencia" value="{{.ID}}" required{{if eq .ID $sel}} checked{{end}}><span><b>{{.Name}}</b><small>{{.File}}{{if .Drivers}} · com os drivers do modelo{{end}}</small></span></label>{{end}}</fieldset>
{{$sh := .ShareID}}<fieldset class="escolhas"><legend>De onde vem a imagem</legend>{{range .Shares}}<label class="opcao"><input type="radio" name="pasta" value="{{.ID}}" required{{if eq .ID $sh}} checked{{end}}><span><b>{{.Name}}</b><small>{{.Path}}</small></span></label>{{end}}</fieldset></section>
<section class="card"><h2>O disco que será APAGADO INTEIRO</h2><fieldset class="escolhas"><legend>Disco</legend>{{range .Disks}}<label class="opcao"><input type="radio" name="disco" value="{{.Number}}" required{{if .Only}} checked{{end}}><span><b>{{.Name}}</b><small>disco {{.Number}} · {{if .Empty}}vazio{{else}}tem dados{{end}}{{if .Odd}} · não é o que o patchd conhecia neste computador{{end}}</small></span></label>{{end}}</fieldset>
{{if .Domain}}<details class="pv-mais" id="dominio"><summary>Já entrar no domínio {{.Domain}} (opcional)</summary><p class="muted">Num computador do domínio, com a conta de quem pode criar computadores nele, rode a linha abaixo e escolha o arquivo que ela grava.</p><pre>{{.Join}}</pre><div class="campo"><label for="iso-dominio">O arquivo {{.JoinFile}}</label><input type="file" id="iso-dominio" name="dominio" accept=".txt,.djoin"></div></details>{{end}}
<div class="campo"><label for="iso-confirma">Para apagar, escreva o {{.ConfirmLabel}} do computador</label><input type="text" id="iso-confirma" name="confirma" required maxlength="120" autocomplete="off" spellcheck="false"><small class="muted">O da plaqueta ou da etiqueta do equipamento que está na sua frente.</small></div>
{{if .Warned}}<p><label><input type="checkbox" name="ciente" value="sim" required> Li os avisos acima, e este computador pode ser formatado assim mesmo</label></p>{{end}}
<p class="acoes"><button type="submit" class="perigo">Apagar o disco e instalar</button></p></section></form>{{end}}{{end}}{{end}}
</div>{{template "fim"}}`))

	template.Must(pages.New("provisionamento-iso-ajustes").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "iso")}}
<header class="pv-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">De onde vêm as imagens, o que cada sequência instala, e os arquivos com que se monta a ISO.</p></div></header>
{{if .NoHTTPS}}<p class="aviso atencao">O endereço público do servidor não é https: a ISO não fala com ele.</p>{{end}}{{if .NoKey}}<p class="aviso atencao">O servidor está sem a chave mestra das integrações (<code>PATCHD_INTEGRATIONS_KEY_FILE</code>): ela fecha a senha da conta que lê a pasta.</p>{{end}}
<section class="card" id="pastas"><h2>1. As pastas de imagens</h2><p class="muted">Uma por prédio, com os mesmos arquivos dentro. O computador recebe a senha desta conta para abrir a pasta: use uma que <b>só leia</b> esta pasta e não sirva para mais nada.</p>
{{if .Shares}}<div class="tabela pv-iso"><table><thead><tr><th>Pasta</th><th>Caminho</th><th>Redes</th><th>Conta</th><th></th></tr></thead><tbody>{{range .Shares}}<tr><td>{{.Name}}{{if not .Active}} (fora de uso){{end}}</td><td><code>{{.Path}}</code></td><td>{{range $i, $n := .Networks}}{{if $i}}, {{end}}{{$n}}{{else}}quem escolhe é a pessoa{{end}}</td><td><code>{{.User}}</code></td><td><a href="?pasta={{.ID}}#pasta">Alterar<span class="sr"> {{.Name}}</span></a></td></tr>{{end}}</tbody></table></div>{{end}}
<details class="pv-mais" id="pasta"{{if or .Share.ID .Share.Path (not .Shares)}} open{{end}}><summary>{{if .Share.ID}}Alterar {{.Share.Name}}{{else}}Nova pasta{{end}}</summary><form class="formulario" method="post" action="/painel/provisionamento/iso/pastas"><input type="hidden" name="id" value="{{.Share.ID}}">
<div class="pv-campos dois"><div class="campo"><label for="ip-nome">Nome</label><input type="text" id="ip-nome" name="nome" required maxlength="80" value="{{.Share.Name}}" placeholder="Sede"></div>
<div class="campo"><label for="ip-caminho">Caminho</label><input type="text" id="ip-caminho" name="caminho" required maxlength="300" spellcheck="false" value="{{.Share.Path}}" placeholder="\\servidor.exemplo.local\imagens"></div>
<div class="campo"><label for="ip-conta">Conta que lê a pasta</label><input type="text" id="ip-conta" name="conta" required maxlength="256" spellcheck="false" autocomplete="off" value="{{.Share.User}}" placeholder="EXEMPLO\leitura.imagens"></div>
<div class="campo"><label for="ip-senha">Senha dela</label><input type="password" id="ip-senha" name="senha" maxlength="256" autocomplete="new-password"{{if not .Share.ID}} required{{end}}>{{if .Share.ID}}<small class="muted">Em branco, fica a de antes, se o caminho e a conta forem os mesmos.</small>{{end}}</div></div>
<div class="campo"><label for="ip-redes">Redes que a usam (opcional)</label><textarea id="ip-redes" name="redes" rows="2" maxlength="2000" spellcheck="false" placeholder="192.0.2.0/24">{{.Networks}}</textarea><small class="muted">Um computador destas redes já vem com esta pasta marcada.</small></div>
<p><label><input type="checkbox" name="em-uso" value="sim"{{if .Share.Active}} checked{{end}}> Em uso</label></p><p class="acoes"><button type="submit">Gravar a pasta</button></p></form></details></section>
<section class="card" id="sequencias"><h2>2. As sequências</h2><p class="muted">Cada uma faz, nesta ordem: prepara o disco, põe a imagem, os drivers do modelo, o nome e o domínio, e instala o agente. Depois, o agente instala os programas do setor.</p>
{{if .Seqs}}<div class="tabela pv-iso"><table><thead><tr><th>Sequência</th><th>Imagem</th><th>Arquivo</th><th></th></tr></thead><tbody>{{range .Seqs}}<tr><td>{{.Name}}{{if not .Active}} (fora de uso){{end}}</td><td>{{$.ImageName .ImageID}}</td><td><code>{{.File}}</code>{{if .Drivers}} e drivers{{end}}</td><td><a href="?sequencia={{.ID}}#sequencia">Alterar<span class="sr"> {{.Name}}</span></a></td></tr>{{end}}</tbody></table></div>{{end}}
{{if not .Images}}<p class="aviso atencao">Falta uma imagem da casa em uso. <a href="/painel/imagens?nova=1">Cadastre a do seu .wim</a>, marcando que ela é de vocês.</p>{{else}}<details class="pv-mais" id="sequencia"{{if or .Seq.ID .Seq.File (not .Seqs)}} open{{end}}><summary>{{if .Seq.ID}}Alterar {{.Seq.Name}}{{else}}Nova sequência{{end}}</summary><form class="formulario" method="post" action="/painel/provisionamento/iso/sequencias"><input type="hidden" name="id" value="{{.Seq.ID}}">
<div class="pv-campos dois"><div class="campo"><label for="is-nome">Nome</label><input type="text" id="is-nome" name="nome" required maxlength="80" value="{{.Seq.Name}}" placeholder="Windows 11 do atendimento"></div>
<div class="campo"><label for="is-imagem">Imagem</label><select id="is-imagem" name="imagem" required>{{$i := .Seq.ImageID}}<option value="">Escolha</option>{{range .Images}}<option value="{{.ID}}"{{if eq .ID $i}} selected{{end}}>{{.Name}}</option>{{end}}</select><small class="muted">A conta, o idioma, o domínio e o número dentro do .wim vêm dela.</small></div></div>
<div class="campo"><label for="is-arquivo">Arquivo na pasta de imagens</label><input type="text" id="is-arquivo" name="arquivo" required maxlength="300" spellcheck="false" value="{{.Seq.File}}" placeholder="win11\padrao.wim"></div>
<p><label><input type="checkbox" name="drivers" value="sim"{{if .Seq.Drivers}} checked{{end}}> Pôr os drivers do modelo, da pasta <code>drivers\Fabricante\Modelo</code>, se ela existir</label></p>
{{if .Groups}}<fieldset class="escolhas"><legend>Os programas do setor</legend>{{range .Groups}}<label class="opcao"><input type="checkbox" name="grupo" value="{{.ID}}"{{if $.On .ID}} checked{{end}}><span>{{.Name}}{{with .Description}}<small>{{.}}</small>{{end}}</span></label>{{end}}</fieldset>{{end}}
<p><label><input type="checkbox" name="em-uso" value="sim"{{if .Seq.Active}} checked{{end}}> Em uso</label></p><p class="acoes"><button type="submit">Gravar a sequência</button></p></form></details>{{end}}</section>
<section class="card" id="iso"><h2>3. A ISO</h2><p>O pacote tem o programa que roda na ISO e um roteiro que a monta com as ferramentas da Microsoft (o ADK), num Windows de vocês. O LEIA-ME explica. A ISO não leva senha nem token, só o endereço <code>{{.Server}}</code>.</p>
<p class="acoes">{{if .NoHTTPS}}<span class="muted">Falta o endereço https.</span>{{else}}<a class="btn pv-principal" href="/painel/provisionamento/iso/arquivos.zip">Baixar os arquivos da ISO (.zip)</a>{{end}}</p></section>
</div>{{template "fim"}}`))
}
