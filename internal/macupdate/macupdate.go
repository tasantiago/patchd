// Package macupdate cuida, no próprio Mac, da atualização da Apple que a TI encomendou (job macos_update,
// docs/macos.md), sem MDM nem Apple Business. O que dá para fazer sozinho, o agente faz: instala o que não
// reinicia, baixa a versão nova e, se a TI deixou e ninguém está usando, instala e reinicia. No Apple
// Silicon, a Apple exige a autorização de um dono do volume: a conta de suporte de que o patchd cuida, se
// ela é um; senão, é a vez da pessoa, que escolhe a hora e autoriza na janela do próprio macOS. Nada aqui
// pede, recebe ou guarda a senha de uma pessoa.
//
// A encomenda fica num arquivo do agente: vale depois de reiniciar e sem o servidor. Fora da tomada, sem
// espaço ou com a internet vindo do celular da pessoa, ela espera. Baixar antes é só um adianto: se não der,
// a pessoa atualiza do mesmo jeito, e o macOS baixa na hora.
package macupdate

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/version"
)

const (
	stateFile = "macos-atualizar.json"
	// Every: de quanto em quanto tempo a encomenda é olhada.
	Every = time.Minute
	// versionEvery: de quanto em quanto a versão instalada é conferida (a pessoa pode ter atualizado).
	versionEvery = 10 * time.Minute
	// aloneSlack: sozinho, só começa se sobrar este tanto do prazo: a instalação leva de 20 a 60 minutos.
	aloneSlack = 45 * time.Minute
	// maxTries: quantas vezes tenta baixar, ou instalar sozinho. O que passa disso fica com a pessoa.
	maxTries = 4
	// bootWait: depois de mandar instalar e reiniciar, quanto se espera o Mac reiniciar.
	bootWait = 30 * time.Minute
	// personAfter: o download que não sai (a bateria, o espaço) não segura a vez da pessoa além disto.
	personAfter = 24 * time.Hour
	// keepDone: a encomenda atendida ainda aparece por este tempo.
	keepDone = 48 * time.Hour

	gib = 1 << 30
)

// Prazos dos comandos. A versão nova do macOS tem de 2 a 12 GB.
const (
	ListTimeout  = 5 * time.Minute
	FetchTimeout = 4 * time.Hour
)

// item é uma atualização da encomenda.
type item struct {
	Label   string `json:"label"`
	Title   string `json:"title"`
	Version string `json:"version,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Restart bool   `json:"restart,omitempty"`
	Done    bool   `json:"done,omitempty"`
}

// order é a encomenda, como fica no arquivo.
type order struct {
	JobID      int64      `json:"job_id"`
	At         time.Time  `json:"at"`
	Items      []item     `json:"items"`
	Start      *time.Time `json:"start,omitempty"`
	AloneUntil *time.Time `json:"alone_until,omitempty"`
	Deadline   *time.Time `json:"deadline,omitempty"`
	Phase      string     `json:"phase"`
	Since      time.Time  `json:"since"`
	Blockers   []string   `json:"blockers,omitempty"`
	Detail     string     `json:"detail,omitempty"`
	Tries      int        `json:"tries,omitempty"`
	NotBefore  time.Time  `json:"not_before,omitzero"` // a próxima tentativa
	Downloaded bool       `json:"downloaded,omitempty"`
	BootBefore time.Time  `json:"boot_before,omitzero"`
	Woken      bool       `json:"woken,omitempty"` // o despertar na janela já foi marcado
	Reminded   int        `json:"reminded,omitempty"`
	RemindedAt time.Time  `json:"reminded_at,omitzero"`
	Snooze     time.Time  `json:"snooze,omitzero"` // a pessoa pediu para lembrar a esta hora
	// Account e Password (o envelope, em base64): quem autoriza no Apple Silicon, enquanto o Mac pode instalar sozinho.
	Account  string `json:"account,omitempty"`
	Password string `json:"password,omitempty"`
}

// encode: como ela fica no arquivo.
func (o *order) encode() ([]byte, error) {
	return json.Marshal(o) // #nosec G117 -- a senha está fechada para a caixa deste Mac
}

// system: a atualização que reinicia (a do macOS), se houver.
func (o *order) system() *item {
	for i := range o.Items {
		if o.Items[i].Restart && !o.Items[i].Done {
			return &o.Items[i]
		}
	}
	return nil
}

func (o order) clone() order {
	o.Items, o.Blockers = slices.Clone(o.Items), slices.Clone(o.Blockers)
	return o
}

// Keeper cuida da encomenda. Os campos são injetáveis nos testes.
type Keeper struct {
	Run platform.Runner // os comandos curtos
	// Tool roda o softwareupdate, que leva de minutos a horas, com a entrada dada, e entrega cada linha que ele escreve.
	Tool func(ctx context.Context, stdin string, line func(string), args ...string) error
	// Open abre a senha da conta de suporte, fechada para a caixa BoxKeyID deste Mac (nil: este agente não autoriza por ninguém), e
	// Valid confere que ela vale agora.
	Open     func(sealed []byte) ([]byte, error)
	BoxKeyID string
	Valid    func(ctx context.Context, account, pw string) error
	// OpenTCC abre o arquivo que só abre com o Acesso Total ao Disco.
	OpenTCC func() error
	// Users: quem está com a sessão aberta. Boot: a última inicialização. Free: bytes livres no disco do
	// sistema.
	Users func(ctx context.Context) ([]protocol.LoggedUser, error)
	Boot  func(ctx context.Context) (time.Time, error)
	Free  func() (int64, error)
	Now   func() time.Time
	Log   func(msg string, args ...any)
	// Changed: a fase mudou; o servidor pode saber já.
	Changed func()

	dir  string
	kick chan struct{}

	mu        sync.Mutex
	order     *order
	percent   int
	silicon   *bool
	versionAt time.Time

	enrolled   *string // o que o mdm leu da última vez
	enrolledAt time.Time
}

// New monta o Keeper com a encomenda guardada em dir.
func New(dir string) *Keeper {
	k := &Keeper{dir: dir, kick: make(chan struct{}, 1), Now: time.Now, Log: func(string, ...any) {},
		Run: platform.ExecRunner{Timeout: ListTimeout}, Tool: softwareUpdate, OpenTCC: openTCC}
	raw, err := os.ReadFile(k.path()) // #nosec G304 -- a pasta de dados do próprio agente
	if err == nil {
		var o order
		if json.Unmarshal(raw, &o) == nil && len(o.Items) > 0 {
			k.order = &o
		}
	}
	return k
}

func (k *Keeper) path() string { return filepath.Join(k.dir, stateFile) }

// save grava a encomenda (sem ela, apaga o arquivo). Quem chama segura o mu.
func (k *Keeper) save() error {
	if k.order == nil {
		if err := os.Remove(k.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := k.order.encode()
	if err != nil {
		return err
	}
	return platform.WriteAtomic(k.path(), raw)
}

// Do recebe a encomenda (o job). Só o que a lista da Apple neste Mac mostra agora entra: jobs.ErrNotPending
// quando nada do pedido está nela.
func (k *Keeper) Do(ctx context.Context, jobID int64, p jobs.MacUpdateParams) (string, error) {
	if err := p.Validate(); err != nil {
		return "", fmt.Errorf("%w: %w", jobs.ErrRefused, err)
	}
	list, err := k.list(ctx)
	if err != nil {
		return "", fmt.Errorf("procurar as atualizações da Apple: %w", err)
	}
	now := k.Now().UTC()
	o := &order{JobID: jobID, At: now, Start: p.Start, AloneUntil: p.AloneUntil, Deadline: p.Deadline, Phase: protocol.MacWaiting, Since: now}
	var missing []string
	for _, want := range p.Updates {
		i := slices.IndexFunc(list, func(u protocol.MissingUpdate) bool { return u.ID == want.Label })
		switch {
		case i < 0:
			missing = append(missing, want.Label)
			continue
		case list[i].Classification == "upgrade":
			return "", fmt.Errorf("%w: %s é troca de versão principal, e o patchd não a faz", jobs.ErrRefused, list[i].Title)
		}
		u := list[i]
		o.Items = append(o.Items, item{Label: u.ID, Title: u.Title, Version: u.FixedVersion, Size: u.SizeBytes, Restart: u.RestartRequired})
	}
	if len(o.Items) == 0 {
		return "", fmt.Errorf("%w: a lista da Apple neste Mac não mostra %s (já instalada, ou trocada por uma mais nova)", jobs.ErrNotPending, strings.Join(missing, ", "))
	}
	note := ""
	if p.Account != "" && o.system() != nil {
		o.Account, o.Password = p.Account, p.Password
		why := "a senha dela foi fechada para outra chave deste Mac"
		if p.BoxKey == k.BoxKeyID {
			_, why = k.authority(ctx, *o)
		}
		if note = "; instala e reinicia com a conta " + p.Account + ", quando ninguém estiver com a sessão aberta"; why != "" {
			o.Account, o.Password, note = "", "", "; a conta "+p.Account+" não autoriza: "+why
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	prev := k.order
	if prev != nil && prev.Phase == protocol.MacInstalling {
		return "", fmt.Errorf("%w: %s está sendo instalada agora", jobs.ErrRefused, prev.Items[0].Title)
	}
	if prev != nil {
		if was, is := prev.system(), o.system(); was != nil && is != nil && was.Label == is.Label && prev.Downloaded {
			o.Downloaded = true // não baixa de novo
		}
	}
	k.order = o
	if err := k.save(); err != nil {
		k.order = prev
		return "", fmt.Errorf("guardar a encomenda: %w", err)
	}
	k.wakeLoop()
	return o.promise(missing) + note, nil
}

// promise: o que vai acontecer, para quem pediu.
func (o *order) promise(missing []string) string {
	var small, out []string
	for _, it := range o.Items {
		if !it.Restart {
			small = append(small, it.name())
		}
	}
	if len(small) > 0 {
		out = append(out, "instala sem reiniciar: "+strings.Join(small, ", "))
	}
	if s := o.system(); s != nil {
		text := "cuida de " + s.name()
		if s.Size > 0 {
			text += " (" + sizeText(s.Size) + ")"
		}
		out = append(out, text+"; o andamento aparece na página do Mac")
	}
	if len(missing) > 0 {
		out = append(out, "fora da lista da Apple neste Mac: "+strings.Join(missing, ", "))
	}
	return "encomenda aceita: " + strings.Join(out, "; ")
}

// name: "Safari 27.3.1", "macOS Tahoe 26.7.5" (a versão já está no título).
func (it item) name() string {
	if it.Version == "" || strings.Contains(it.Title, it.Version) {
		return it.Title
	}
	return it.Title + " " + it.Version
}

// sizeText: "3,7 GB", na conta da Apple (1 GB = 10^9).
func sizeText(n int64) string {
	return strings.ReplaceAll(fmt.Sprintf("%.1f GB", float64(n)/1e9), ".", ",")
}

func (k *Keeper) wakeLoop() {
	select {
	case k.kick <- struct{}{}:
	default:
	}
}

// Loop anda com a encomenda até ctx acabar.
func (k *Keeper) Loop(ctx context.Context) {
	t := time.NewTicker(Every)
	defer t.Stop()
	for {
		k.Step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-k.kick:
		}
	}
}

// set muda a encomenda atual, se ainda for a do job; devolve falso quando ela foi trocada no meio.
func (k *Keeper) set(jobID int64, change func(o *order)) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.order == nil || k.order.JobID != jobID {
		return false
	}
	before, _ := k.order.encode()
	phase, blockers := k.order.Phase, slices.Clone(k.order.Blockers)
	change(k.order)
	moved := k.order.Phase != phase
	if moved {
		k.order.Since = k.Now().UTC()
	}
	after, _ := k.order.encode()
	if string(before) != string(after) { // o passo que não muda nada não gasta o disco
		if err := k.save(); err != nil {
			k.Log("atualização do macOS: guardar o andamento", "error", err)
		}
	}
	if k.Changed != nil && (moved || !slices.Equal(k.order.Blockers, blockers)) {
		k.Changed()
	}
	return true
}

func (k *Keeper) wait(jobID int64, why ...string) {
	k.set(jobID, func(o *order) { o.Phase, o.Blockers = protocol.MacWaiting, why })
}

// current: uma cópia da encomenda; ok falso se não há nenhuma.
func (k *Keeper) current() (order, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.order == nil {
		return order{}, false
	}
	return k.order.clone(), true
}

// Step dá um passo: confere, instala, baixa, ou espera. É chamado de um lugar só (Loop).
func (k *Keeper) Step(ctx context.Context) {
	o, ok := k.current()
	if !ok {
		return
	}
	now := k.Now()
	switch o.Phase {
	case protocol.MacInstalled:
		if now.Sub(o.Since) > keepDone {
			k.drop(o.JobID)
		}
		return
	case protocol.MacFailed:
		return // só outra encomenda recomeça
	}
	due := k.versionDue(now)
	if o.Phase == protocol.MacPerson && !due {
		return // a pessoa leva dias: não vale perguntar ao sistema a cada minuto
	}
	// A pessoa pode ter atualizado por conta própria, e o Mac pode ter acabado de reiniciar.
	if s := o.system(); s != nil && (o.Phase == protocol.MacInstalling || due) {
		v, err := k.osVersion(ctx)
		if err != nil {
			k.Log("atualização do macOS: ler a versão instalada", "error", err)
			return
		}
		if reached(v, s.Version) {
			k.finish(o.JobID, "o Mac está no macOS "+v)
			return
		}
		if o.Phase == protocol.MacInstalling {
			k.unfinished(ctx, o, *s, v)
			return
		}
	}
	if o.Start != nil && now.Before(*o.Start) {
		if !o.Woken {
			k.wakeAt(ctx, o.JobID, *o.Start)
		}
		k.wait(o.JobID, protocol.MacBlockTime)
		return
	}
	if !k.installSmall(ctx, o) {
		return
	}
	if o, ok = k.current(); !ok {
		return
	}
	s := o.system()
	if s == nil {
		k.finish(o.JobID, "")
		return
	}
	if !o.Downloaded && o.Tries < maxTries && !now.Before(o.NotBefore) {
		if !k.download(ctx, o, *s) {
			return
		}
		if o, ok = k.current(); !ok || o.system() == nil {
			return
		}
	}
	if k.alone(ctx, o, *s) {
		return
	}
	// A vez da pessoa: a versão está no disco, ou o adianto não deu certo.
	k.person(ctx, o, *s)
}

// wakeAt marca o Mac de mesa para acordar no começo da janela. O notebook fica de fora: acordaria fechado,
// dentro da mochila. O pmset lê a hora no fuso do Mac.
func (k *Keeper) wakeAt(ctx context.Context, jobID int64, at time.Time) {
	out, err := k.Run.Run(ctx, pmsetPath, "-g", "batt")
	if err != nil {
		return // sem saber se tem bateria, não marca; o próximo passo pergunta de novo
	}
	if _, _, battery := parseBattery(string(out)); !battery {
		if _, err := k.Run.Run(ctx, pmsetPath, "schedule", "wake", at.Local().Format("01/02/2006 15:04:05"), "com.patchd.janela"); err != nil {
			k.Log("atualização do macOS: marcar o despertar na janela", "error", err)
		}
	}
	k.set(jobID, func(o *order) { o.Woken = true })
}

// versionDue: está na hora de conferir a versão instalada.
func (k *Keeper) versionDue(now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.versionAt.IsZero() && now.Sub(k.versionAt) < versionEvery && !now.Before(k.versionAt) {
		return false
	}
	k.versionAt = now
	return true
}

// reached: a versão instalada já é a pedida, ou mais nova.
func reached(have, want string) bool {
	if want == "" {
		return false
	}
	c, err := version.CompareDotted(have, want)
	return err == nil && c >= 0
}

func (k *Keeper) drop(jobID int64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.order == nil || k.order.JobID != jobID {
		return
	}
	k.order = nil
	if err := k.save(); err != nil {
		k.Log("atualização do macOS: apagar a encomenda atendida", "error", err)
	}
}

func (k *Keeper) finish(jobID int64, detail string) {
	if k.set(jobID, func(o *order) {
		for i := range o.Items {
			o.Items[i].Done = true
		}
		o.Phase, o.Blockers, o.Detail, o.Account, o.Password = protocol.MacInstalled, nil, detail, "", ""
	}) {
		k.Log("atualização do macOS: feita", "job_id", jobID, "detail", detail)
	}
}

// failed conta a falha e marca a próxima tentativa: 1 h, 4 h, 16 h. A falha costuma ser da rede, ou dos
// servidores da Apple no dia da publicação.
func (k *Keeper) failed(jobID int64, what string, err error) (tries int) {
	k.Log("atualização do macOS: "+what, "job_id", jobID, "error", err)
	k.set(jobID, func(o *order) {
		o.Tries++
		tries = o.Tries
		o.Phase, o.Blockers, o.Detail = protocol.MacWaiting, nil, what+": "+err.Error()
		o.NotBefore = k.Now().UTC().Add(time.Hour << (2 * (o.Tries - 1)))
	})
	return tries
}

// tool roda o softwareupdate e traduz a resposta.
func (k *Keeper) tool(ctx context.Context, stdin string, args ...string) error {
	o := output{last: -1, percent: func(n int) {
		k.mu.Lock()
		k.percent = n
		k.mu.Unlock()
	}}
	return o.err(k.Tool(ctx, stdin, o.line, args...))
}

// installSmall instala o que não reinicia, um de cada vez. false: falhou, ou espera a próxima tentativa.
func (k *Keeper) installSmall(ctx context.Context, o order) bool {
	for i, it := range o.Items {
		if it.Restart || it.Done {
			continue
		}
		if k.Now().Before(o.NotBefore) {
			return false
		}
		if !k.set(o.JobID, func(o *order) { o.Phase, o.Blockers, o.Detail = protocol.MacInstalling, nil, it.name() }) {
			return false
		}
		err := k.tool(ctx, "", "--install", it.Label)
		if ctx.Err() != nil {
			return false
		}
		if err != nil {
			if k.failed(o.JobID, "instalar "+it.name(), err) >= maxTries {
				k.set(o.JobID, func(o *order) {
					o.Tries, o.NotBefore = 0, time.Time{}
					if o.system() == nil {
						o.Phase = protocol.MacFailed
						return
					}
					o.Items = slices.DeleteFunc(o.Items, func(x item) bool { return x.Label == it.Label }) // a do sistema segue
				})
			}
			return false
		}
		k.Log("atualização da Apple instalada", "job_id", o.JobID, "item", it.Label)
		if !k.set(o.JobID, func(o *order) {
			if i < len(o.Items) {
				o.Items[i].Done = true
			}
			o.Phase, o.Detail, o.Tries = protocol.MacWaiting, "", 0
		}) {
			return false
		}
	}
	return true
}

// download adianta a versão nova. false: o passo para aqui e espera a condição. true: baixou, ou não deu, e a
// pessoa atualiza assim mesmo.
func (k *Keeper) download(ctx context.Context, o order, s item) bool {
	if why := k.blockers(ctx, s.Size, true); len(why) > 0 {
		if k.Now().Sub(o.At) > personAfter && (o.AloneUntil == nil || k.Now().After(*o.AloneUntil)) {
			return true
		}
		k.wait(o.JobID, why...)
		return false
	}
	k.mu.Lock()
	k.percent = 0
	k.mu.Unlock()
	if !k.set(o.JobID, func(o *order) { o.Phase, o.Blockers, o.Detail = protocol.MacDownloading, nil, "" }) {
		return false
	}
	err := k.tool(ctx, "", "--download", s.Label)
	if ctx.Err() != nil {
		return false // o agente está parando: a encomenda continua na volta
	}
	if err != nil {
		k.failed(o.JobID, "baixar "+s.name(), err)
		return true
	}
	k.Log("atualização do macOS: baixada", "job_id", o.JobID, "item", s.Label)
	return k.set(o.JobID, func(o *order) { o.Downloaded, o.Tries, o.NotBefore, o.Detail = true, 0, time.Time{}, "" })
}

// alone instala e reinicia sem a pessoa: dentro do prazo que a TI deu, na tomada e sem ninguém com a sessão aberta. No Apple
// Silicon, só com a conta que autoriza. true: está cuidando disso (instalando, ou esperando a condição).
func (k *Keeper) alone(ctx context.Context, o order, s item) bool {
	now := k.Now()
	silicon := k.appleSilicon(ctx)
	if silicon == nil {
		return false
	}
	if *silicon && o.Account == "" || o.AloneUntil == nil || !now.Before(o.AloneUntil.Add(-aloneSlack)) || o.Tries >= maxTries {
		k.set(o.JobID, func(o *order) { o.Account, o.Password = "", "" }) // não vai mais precisar dela
		return false
	}
	if now.Before(o.NotBefore) {
		return true
	}
	if why := k.blockers(ctx, s.Size, false); len(why) > 0 {
		k.wait(o.JobID, why...)
		return true
	}
	users, err := k.Users(ctx)
	if err != nil || len(users) > 0 { // sem saber quem está usando, não reinicia
		k.wait(o.JobID, protocol.MacBlockInUse)
		return true
	}
	boot, err := k.Boot(ctx)
	if err != nil {
		k.failed(o.JobID, "ler a hora em que o Mac ligou", err)
		return true
	}
	args, stdin := []string{"--install", s.Label, "--restart"}, ""
	if *silicon {
		pw, why := k.authority(ctx, o)
		if why != "" {
			why = "a conta " + o.Account + " não autoriza mais: " + why
			k.Log("atualização do macOS: "+why, "job_id", o.JobID)
			k.set(o.JobID, func(o *order) { o.Account, o.Password, o.Detail = "", "", why })
			return false
		}
		args, stdin = append(args, "--user", o.Account, "--stdinpass"), pw+"\n"
	}
	if !k.set(o.JobID, func(o *order) {
		o.Phase, o.Blockers, o.Detail, o.BootBefore = protocol.MacInstalling, nil, s.name(), boot.UTC()
	}) {
		return true
	}
	k.Log("atualização do macOS: instalando e reiniciando, sem ninguém usando", "job_id", o.JobID, "item", s.Label)
	err = k.tool(ctx, stdin, args...)
	if ctx.Err() == nil && err != nil { // sem erro, o Mac reinicia; a volta confere a versão
		k.failed(o.JobID, "instalar "+s.name(), err)
	}
	return true
}

// authority: a senha da conta de suporte que autoriza a atualização neste Mac. why: por que ela não serve.
func (k *Keeper) authority(ctx context.Context, o order) (pw, why string) {
	if k.Open == nil {
		return "", "este agente não abre a senha dela"
	}
	sealed, err := base64.StdEncoding.DecodeString(o.Password)
	if err != nil {
		return "", "o envelope da senha é ilegível"
	}
	raw, err := k.Open(sealed)
	if err != nil {
		return "", "o envelope da senha não abre neste Mac"
	}
	defer clear(raw)
	if owners, ok := k.Owners(ctx); !ok || !slices.Contains(owners, o.Account) {
		return "", "ela não tem o token seguro neste Mac"
	}
	if err := k.Valid(ctx, o.Account, string(raw)); err != nil {
		return "", "a senha dela neste Mac não é a que está na guarda"
	}
	return string(raw), ""
}

// Renewed: a senha da conta de suporte mudou neste Mac (o job admin-local). sealed: o envelope da nova, em base64.
func (k *Keeper) Renewed(account, sealed string) {
	if o, ok := k.current(); ok && o.Account == account {
		k.set(o.JobID, func(o *order) { o.Password = sealed })
	}
}

// unfinished: a instalação estava em andamento e a versão ainda é a antiga.
func (k *Keeper) unfinished(ctx context.Context, o order, s item, v string) {
	boot, err := k.Boot(ctx)
	switch {
	case err != nil:
		k.Log("atualização do macOS: ler a hora em que o Mac ligou", "error", err)
	case boot.After(o.BootBefore.Add(time.Minute)):
		k.failed(o.JobID, "instalar "+s.name(), fmt.Errorf("o Mac reiniciou e continua no macOS %s", v))
	case k.Now().Sub(o.Since) > bootWait:
		k.failed(o.JobID, "instalar "+s.name(), errors.New("o macOS preparou a instalação e não reiniciou"))
	}
}

// person: daqui em diante, quem usa o Mac escolhe a hora. Os avisos dizem o que ela precisa resolver antes.
func (k *Keeper) person(ctx context.Context, o order, s item) {
	why := k.blockers(ctx, s.Size, false)
	if silicon := k.appleSilicon(ctx); silicon != nil && *silicon {
		switch owners, ok := k.Owners(ctx); {
		case !ok:
		case len(owners) == 0:
			why = append(why, protocol.MacBlockNoOwner)
		case k.strangers(ctx, owners):
			why = append(why, protocol.MacBlockAccount)
		}
	}
	k.set(o.JobID, func(o *order) { o.Phase, o.Blockers = protocol.MacPerson, why })
}

// Report: o andamento, para o check-in e para a Central. nil: nenhuma encomenda.
func (k *Keeper) Report() *protocol.MacUpdate {
	if k == nil {
		return nil
	}
	o, ok := k.current()
	if !ok {
		return nil
	}
	main := o.Items[0]
	if i := slices.IndexFunc(o.Items, func(it item) bool { return it.Restart }); i >= 0 {
		main = o.Items[i]
	}
	r := &protocol.MacUpdate{JobID: o.JobID, Title: main.name(), Version: main.Version, Restart: main.Restart, Phase: o.Phase, Since: o.Since,
		Blockers: o.Blockers, Detail: o.Detail, Downloaded: o.Downloaded, Deadline: o.Deadline, Size: main.Size, Reminded: o.Reminded}
	if o.Phase == protocol.MacDownloading {
		k.mu.Lock()
		r.Percent = k.percent
		k.mu.Unlock()
	}
	if main.Restart && o.Phase != protocol.MacInstalled && k.Free != nil {
		if n, err := k.Free(); err == nil {
			r.Free, r.Need = n, spaceNeeded(main.Size)
		}
	}
	return r
}
