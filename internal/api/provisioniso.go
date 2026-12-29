package api

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/httpx"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/winmedia"
)

// A instalação pela ISO (docs/provisionamento-iso.md), o lado do computador. Ele liga a ISO, se apresenta e recebe um código, que mostra na tela, e uma chave,
// que só ele tem. A rede não prova quem é o computador: quem prova é a pessoa que lê o código na tela dele e o escreve no painel. Só então saem a senha da pasta,
// o token e as respostas da ficha, e só para quem tem a chave. Fica tudo na memória: reiniciar o servidor pede outro código.

const (
	maxISOs      = 300                        // computadores à espera ou instalando, ao mesmo tempo
	maxISOStarts = 120                        // códigos que um endereço pede em 15 minutos: uma sala atrás do mesmo NAT cabe
	maxISOMisses = 60                         // e chaves que não valem
	maxISOCodes  = 30                         // códigos errados que uma pessoa escreve em 15 minutos
	isoQuiet     = 2 * time.Minute            // sem perguntar há tanto tempo, o computador foi desligado
	isoLife      = 2 * time.Hour              // o código, enquanto ninguém o usa
	isoReady     = 3 * time.Hour              // e os arquivos da ficha, depois
	isoLetters   = "BCDFGHJKMPQRTVWXY2346789" // sem os que se confundem, e sem vogais
	sharePurpose = "pasta-de-imagens"
)

// isoDisk é um disco, como o computador o descreve.
type isoDisk struct {
	Number int    `json:"numero"`
	ID     string `json:"id"`
	Model  string `json:"modelo"`
	Bytes  uint64 `json:"bytes"`
	Empty  bool   `json:"vazio"`
}

// known: o disco do jeito que o sinal da instalação o guarda.
func (d isoDisk) known() provision.Disk {
	return provision.Disk{ID: texto.Clip(provision.Line(d.ID), 100), Model: texto.Clip(provision.Line(d.Model), 100), Bytes: d.Bytes, Empty: d.Empty}
}

// isoPC é o que o computador conta de si. Nada daqui dá acesso a coisa alguma: serve para a pessoa conferir.
type isoPC struct {
	Version    int       `json:"versao"`
	Boot       string    `json:"partida"`
	Serial     string    `json:"serie"`
	BIOSSerial string    `json:"serie_bios"`
	Tag        string    `json:"etiqueta"`
	Maker      string    `json:"fabricante"`
	Model      string    `json:"modelo"`
	Memory     uint64    `json:"memoria"`
	UEFI       bool      `json:"uefi"`
	Disks      []isoDisk `json:"discos"`
}

type isoFile struct {
	Name string `json:"nome"`
	Size int    `json:"tamanho,omitempty"` // zero: só se sabe na hora de entregar
}

type isoImage struct {
	Path     string `json:"pasta"`
	User     string `json:"conta"`
	Password string `json:"senha"`
	File     string `json:"arquivo"`
	Index    int    `json:"indice"`
}

// isoPlan é o que o computador vai fazer.
type isoPlan struct {
	Order    int64     `json:"ficha"`
	Name     string    `json:"nome"`
	Sequence string    `json:"sequencia"`
	Serial   string    `json:"serie"`
	Signal   string    `json:"sinal"`
	Token    string    `json:"token"`
	Disk     isoDisk   `json:"disco"`
	Image    isoImage  `json:"imagem"`
	Drivers  string    `json:"drivers,omitempty"`
	Files    []isoFile `json:"arquivos"`
}

// isoSession é um computador ligado na ISO.
type isoSession struct {
	ID, Code string // o do endereço da página, e o da tela dele
	key      string // o resumo da chave
	At, Seen time.Time
	IP       netip.Addr
	PC       isoPC
	Who      string // quem escreveu o código
	// Depois de mandar instalar:
	Plan     *isoPlan
	Ready    time.Time
	files    []winmedia.NetFile
	agent    func() ([]byte, error)
	Account  string // a conta local e a senha dela, para quem mandou instalar
	Password string
}

// Serial: a série que serve para reconhecer o computador; vazia: o fabricante não gravou uma.
func (b isoSession) Serial() string {
	for _, s := range []string{b.PC.Serial, b.PC.BIOSSerial} {
		if n, ok := identity.NormalizeSerial(s); ok {
			return n
		}
	}
	return ""
}

type isoDesk struct {
	mu sync.Mutex
	l  map[string]*isoSession // pelo resumo da chave
}

func (d *isoDesk) prune(now time.Time) {
	for k, b := range d.l {
		if b.Plan != nil && now.Sub(b.Ready) > isoReady || b.Plan == nil && (now.Sub(b.Seen) > isoQuiet || now.Sub(b.At) > isoLife) {
			delete(d.l, k)
		}
	}
}

func isoCode() string {
	b := make([]byte, 0, 8)
	for one := make([]byte, 1); len(b) < 8; {
		_, _ = rand.Read(one) // o crypto/rand não falha
		if n := int(one[0]); n < 240 {
			b = append(b, isoLetters[n%len(isoLetters)])
		}
	}
	return string(b[:4]) + "-" + string(b[4:])
}

// start abre a sessão. ok falso: há computadores demais.
func (d *isoDesk) start(pc isoPC, ip netip.Addr, now time.Time) (code, key string, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune(now)
	if len(d.l) >= maxISOs {
		return "", "", false
	}
	if d.l == nil {
		d.l = map[string]*isoSession{}
	}
	for code == "" || d.byCode(code) != nil {
		code = isoCode()
	}
	key, hash := identity.NewSecret("patchd_iso_")
	d.l[string(hash)] = &isoSession{ID: strings.ToLower(rand.Text()), Code: code, key: string(hash), At: now, Seen: now, IP: ip, PC: pc}
	return code, key, true
}

func (d *isoDesk) byCode(code string) *isoSession {
	for _, b := range d.l {
		if b.Code == code {
			return b
		}
	}
	return nil
}

// byKey: a sessão da chave, e anota que o computador continua ligado.
func (d *isoDesk) byKey(key string, now time.Time) (isoSession, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune(now)
	b := d.l[string(identity.Hash(key))]
	if b == nil {
		return isoSession{}, false
	}
	b.Seen = now
	return *b, true
}

// claim: quem escreveu o código passa a ser quem escolhe. Depois de mandar instalar, o código não serve para mais ninguém.
func (d *isoDesk) claim(code, who string, now time.Time) (isoSession, bool) {
	code = strings.Map(func(r rune) rune {
		if r = asciiUpper(r); strings.ContainsRune(isoLetters, r) {
			return r
		}
		return -1
	}, code)
	if len(code) != 8 {
		return isoSession{}, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune(now)
	b := d.byCode(code[:4] + "-" + code[4:])
	if b == nil || b.Plan != nil && b.Who != who {
		return isoSession{}, false
	}
	b.Who = who
	return *b, true
}

func asciiUpper(r rune) rune {
	if r >= 'a' && r <= 'z' {
		return r - 'a' + 'A'
	}
	return r
}

// get: a sessão que who escolheu.
func (d *isoDesk) get(id, who string, now time.Time) (isoSession, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune(now)
	for _, b := range d.l {
		if b.ID == id && b.Who == who {
			return *b, true
		}
	}
	return isoSession{}, false
}

// ready entrega o plano ao computador. false: ele desligou, ou outra pessoa mandou instalar antes.
func (d *isoDesk) ready(b isoSession, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune(now)
	have := d.l[b.key]
	if have == nil || have.Plan != nil || have.Who != b.Who {
		return false
	}
	b.Seen, b.Ready = have.Seen, now
	d.l[b.key] = &b
	return true
}

func (d *isoDesk) waiting(now time.Time) (n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune(now)
	for _, b := range d.l {
		if b.Plan == nil {
			n++
		}
	}
	return n
}

// provisionISOStart: POST /api/v1/provision/boot/start, sem credencial: o computador ainda não é ninguém. Só recebe um código para mostrar.
func (a *api) provisionISOStart(w http.ResponseWriter, r *http.Request) {
	if a.limiter.take(a.now(), quota{"iso\x00" + limitAddr(remoteIP(r)), maxISOStarts}) == 0 {
		w.Header().Set("Retry-After", "300")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "pedidos demais daqui")
		return
	}
	var pc isoPC
	if !decodeJSONUpTo(w, r, &pc, 32<<10, 32<<10) {
		return
	}
	for _, p := range []*string{&pc.Serial, &pc.BIOSSerial, &pc.Tag, &pc.Maker, &pc.Model} {
		*p = texto.Clip(provision.Line(*p), 100)
	}
	pc.Disks = slices.DeleteFunc(pc.Disks, func(d isoDisk) bool {
		return d.Number < 0 || d.Number > 63 || d.Bytes == 0 || d.Bytes > 1<<60 || len(d.ID) > 300 || len(d.Model) > 300
	})
	if len(pc.Disks) > 32 || !bootID.MatchString(pc.Boot) {
		writeError(w, http.StatusUnprocessableEntity, "bad_computer", "o que o computador contou não faz sentido")
		return
	}
	ip, _ := netip.ParseAddr(remoteIP(r))
	code, key, ok := a.isos.start(pc, ip, a.now())
	if !ok {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusServiceUnavailable, "too_many", "computadores demais esperando")
		return
	}
	a.logger.Info("provisionamento: computador ligado na ISO", "serie", pc.Serial, "modelo", pc.Model, "remote", remoteIP(r), "request_id", RequestID(r.Context()))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]string{"codigo": code, "chave": key})
}

// isoSession acha a sessão pela chave; responde sozinha quando ela não vale.
func (a *api) isoSession(w http.ResponseWriter, r *http.Request) (isoSession, bool) {
	key, _ := identity.BearerToken(r.Header.Get("Authorization"))
	b, ok := a.isos.byKey(key, a.now())
	if ok {
		w.Header().Set("Cache-Control", "no-store")
		return b, true
	}
	if a.limiter.take(a.now(), quota{"iso-chave\x00" + limitAddr(remoteIP(r)), maxISOMisses}) == 0 {
		w.Header().Set("Retry-After", "300")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "pedidos demais daqui")
		return b, false
	}
	unauthorized(w, "o código venceu: peça outro")
	return b, false
}

// provisionISONext: POST /api/v1/provision/boot/next, com a chave: já escolheram? O plano sai aqui, e só aqui.
func (a *api) provisionISONext(w http.ResponseWriter, r *http.Request) {
	if b, ok := a.isoSession(w, r); ok {
		writeJSON(w, http.StatusOK, struct {
			Who  string   `json:"quem"`
			Plan *isoPlan `json:"plano,omitempty"`
		}{b.Who, b.Plan})
	}
}

// provisionISOFile: GET /api/v1/provision/boot/file/{nome}, com a chave.
func (a *api) provisionISOFile(w http.ResponseWriter, r *http.Request) {
	b, ok := a.isoSession(w, r)
	if !ok {
		return
	}
	i := slices.IndexFunc(b.files, func(f winmedia.NetFile) bool { return f.Name == r.PathValue("nome") })
	if i < 0 {
		writeError(w, http.StatusNotFound, "not_found", "arquivo desconhecido")
		return
	}
	data := b.files[i].Data
	if data == nil {
		var err error
		if data, err = b.agent(); err != nil {
			a.internalError(w, r, "montar o agente da ficha", err)
			return
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	_, _ = httpx.ExtendWrites(w, downloadIdle).Write(data)
}

// A senha da conta que lê a pasta de imagens fica presa ao caminho e à conta: apontar a linha do banco para outro servidor não a leva junto.
func shareBind(s provision.Share) string { return strings.ToLower(s.Path+"\x00"+s.User) + "\x00" }

func (a *api) sealShare(s provision.Share, password string) ([]byte, error) {
	pub, err := machinebox.Public(a.tgKey)
	if err != nil {
		return nil, err
	}
	return machinebox.Seal(pub, sharePurpose, []byte(shareBind(s)+password))
}

func (a *api) openShare(s provision.Share) (string, error) {
	if len(a.tgKey) == 0 {
		return "", errors.New("sem a chave mestra das integrações")
	}
	plain, err := machinebox.Open(a.tgKey, sharePurpose, s.Sealed)
	if err != nil {
		return "", err
	}
	password, ok := strings.CutPrefix(string(plain), shareBind(s))
	if !ok {
		return "", errors.New("a senha guardada é de outra pasta")
	}
	return password, nil
}

// driverFolder: drivers\Fabricante\Modelo, só com o que serve num caminho. Vazio: o computador não diz o modelo.
func driverFolder(maker, model string) string {
	part := func(s string) string {
		s = strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || strings.ContainsRune(" ._-", r) {
				return r
			}
			return -1
		}, s)
		return strings.Trim(strings.Join(strings.Fields(s), " "), ". ")
	}
	if maker, model = part(maker), part(model); maker == "" || model == "" {
		return ""
	}
	return `drivers\` + maker + `\` + model
}

// isoInstall é o que a pessoa mandou fazer, já conferido.
type isoInstall struct {
	boot     isoSession
	order    provision.Order
	image    provision.Image
	sequence provision.Sequence
	share    provision.Share
	disk     isoDisk
	join     []byte
}

// startISO prepara os arquivos da ficha e entrega o plano ao computador. problem: por que não dá.
func (a *api) startISO(r *http.Request, s panel.Session, in isoInstall) (problem string, err error) {
	ctx, o := r.Context(), in.order
	password, err := a.openShare(in.share)
	if err != nil {
		a.logger.Error("provisionamento: a senha da pasta de imagens não abre", "pasta", in.share.ID, "error", err)
		return "a senha guardada da pasta " + in.share.Name + " não abre: grave-a de novo nos ajustes da ISO", nil
	}
	build, problem := a.mediaAgent(in.image)
	if build == nil {
		return cmp.Or(problem, "a imagem não é do Windows"), nil
	}
	d, problem := a.draftMedia(o, in.image, false, in.join)
	if problem != "" {
		return problem, nil
	}
	kit, ok := d.kit.(*winmedia.Kit)
	if !ok {
		return "a imagem não é do Windows", nil
	}
	files, err := kit.Network()
	if err != nil {
		return err.Error(), nil
	}
	if ok, err = a.mediaToken(ctx, o, d); err != nil || !ok {
		return "a ficha foi encerrada enquanto você escolhia", err
	}
	if ok, err = a.store.ChooseProvisionDisk(ctx, o.ID, in.disk.known(), a.now()); err != nil || !ok {
		return "a autorização da ficha venceu", err
	}
	b := in.boot
	b.Plan = &isoPlan{Order: o.ID, Name: o.Hostname, Sequence: in.sequence.Name, Serial: b.Serial(), Signal: a.stageURL(), Token: d.token, Disk: in.disk,
		Image: isoImage{in.share.Path, in.share.User, password, in.sequence.File, in.image.Answer.Index}}
	if in.sequence.Drivers {
		b.Plan.Drivers = driverFolder(b.PC.Maker, b.PC.Model)
	}
	for _, f := range files {
		b.Plan.Files = append(b.Plan.Files, isoFile{f.Name, len(f.Data)})
	}
	b.files, b.agent, b.Account, b.Password = files, func() ([]byte, error) { return build(d.token) }, kit.Answer.Account, kit.Answer.Password
	if !a.isos.ready(b, a.now()) {
		a.dropMedia(ctx, o.ID)
		return "o computador não está mais esperando: veja o código na tela dele e comece de novo", nil
	}
	a.logger.Warn("instalação pela ISO mandada", "ficha", o.ID, "username", s.Username, "sequencia", in.sequence.ID, "remote", b.IP.String(), "request_id", RequestID(ctx))
	a.audit(r, s, "provisionamento.iso", o.MachineID, texto.Clip(provisionAudit(o)+" · sequência "+in.sequence.Name+" · pasta "+in.share.Name+" · APAGA o disco "+in.disk.known().String()+
		map[bool]string{true: " · entra no domínio " + in.image.Answer.Domain}[len(in.join) > 0], 900))
	return "", nil
}

func isoPath(id string, q url.Values) string {
	p := winmedia.BootPanelPath + "/pc/" + id
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	return p
}
