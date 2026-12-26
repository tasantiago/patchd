// Package bait põe iscas contra sequestro de arquivos (docs/isca.md): numa pasta escondida de cada
// usuário, arquivos que ninguém tem motivo para tocar. O programa que cifra tudo o que encontra os
// cifra também, e o agente percebe em segundos.
//
// O agente roda como SYSTEM ou root numa pasta que é do usuário: todo acesso passa pelo os.Root da
// pasta dele, que não segue um atalho plantado para fora dela, e só arquivos comuns são lidos.
package bait

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Folder: a pasta das iscas, na raiz da pasta de cada usuário. O 0 a põe entre as primeiras: quem
// varre em ordem começa por ela.
const Folder = "0-patchd-nao-apagar"

const (
	stateFile = "isca.json"
	lookEvery = 10 * time.Second
	// placeEvery: usuários novos ganham a isca, e a apagada por engano volta.
	placeEvery = time.Hour
	// keepHit: por quanto tempo o agente repete o aviso ao servidor.
	keepHit = 24 * time.Hour
	// rearm: depois de disparar, a pasta fica como está por este tempo. Depois ela muda de nome (é uma
	// prova, não se apaga) e as iscas voltam numa pasta nova.
	rearm  = 6 * time.Hour
	maxDir = 200 // arquivos olhados na pasta
	// asideName: o nome da pasta guardada como prova, com a hora.
	asideName = "patchd-isca-mexida-"
)

// Home é a pasta de um usuário. UID e GID: o dono das iscas (fora do Windows, onde o que vale é a
// permissão herdada da pasta).
type Home struct {
	Dir      string
	UID, GID int
}

// bait: uma isca. O conteúdo é fixo: comparar é o bastante.
type bait struct {
	name string
	data []byte
}

const readme = `Esta pasta e do sistema de protecao da equipe de TI.

Os arquivos daqui sao iscas: nao tem nada de voce nem da instituicao. Se um
programa malicioso comecar a trocar os arquivos do computador, ele mexe nestes
tambem, e a TI e avisada na hora.

Nao abra, nao mude e nao apague.
`

// baits: extensões que esse tipo de programa procura, com o começo de arquivo que cada uma tem.
var baits = []bait{
	{"LEIA-ME.txt", []byte(readme)},
	{"contas-2026.xlsx", filler("PK\x03\x04", 1)},
	{"contrato-assinado.docx", filler("PK\x03\x04", 2)},
	{"documentos.pdf", filler("%PDF-1.7\n", 3)},
	{"fotos.jpg", filler("\xff\xd8\xff\xe0", 4)},
}

// filler: 24 KB sempre iguais, que parecem um arquivo de verdade.
func filler(head string, seed byte) []byte {
	out := []byte(head)
	sum := sha256.Sum256([]byte{seed})
	for len(out) < 24<<10 {
		out = append(out, sum[:]...)
		sum = sha256.Sum256(sum[:])
	}
	return out[:24<<10]
}

// harmless: o que o próprio sistema deixa numa pasta.
var harmless = []string{"desktop.ini", "thumbs.db", ".ds_store", ".directory"}

// folder: o que o agente lembra de uma pasta.
type folder struct {
	seen map[string]stamp // as iscas já conferidas: só se lê de novo o que mudou
}

type stamp struct {
	size int64
	mod  time.Time
}

type state struct {
	Policy protocol.BaitPolicy `json:"policy"`
	Hits   []protocol.BaitHit  `json:"hits,omitempty"`
	// Quiet: as pastas que dispararam, e até quando ficam como estão. Guardado: o reinício do agente
	// não avisa de novo do mesmo ataque.
	Quiet map[string]time.Time `json:"quiet,omitempty"`
}

// Watcher põe e vigia as iscas.
type Watcher struct {
	Homes func() ([]Home, error)
	// Isolate isola o computador da rede (nil: este agente não isola).
	Isolate func(ctx context.Context) error
	// Elsewhere faz a operação (Do) onde a pasta das pessoas aceita escrita: no serviço do Linux, /home é só de leitura para o agente.
	Elsewhere func(op string, h Home) error
	// Changed: há um disparo novo, e o servidor deve saber já.
	Changed func()
	Log     interface {
		Info(msg string, args ...any)
		Warn(msg string, args ...any)
	}

	dir      string
	now      func() time.Time
	counters func() map[uint32]written // quanto cada processo já gravou

	mu      sync.Mutex
	st      state
	folders map[string]*folder
	placed  time.Time
	base    map[uint32]written // a fotografia de até um minuto antes
	baseAt  time.Time
	wake    chan struct{}
}

// New lê a política de antes do reinício: a isca vale desde a partida, sem esperar o servidor.
func New(dataDir string) *Watcher {
	w := &Watcher{dir: dataDir, now: time.Now, counters: writes, folders: map[string]*folder{}, wake: make(chan struct{}, 1)}
	if raw, err := os.ReadFile(filepath.Join(dataDir, stateFile)); err == nil { // #nosec G304 -- a pasta do próprio agente
		_ = json.Unmarshal(raw, &w.st) // ilegível: começa desligado, e o check-in diz a política
	}
	return w
}

func (w *Watcher) save() {
	raw, err := json.Marshal(w.st)
	if err == nil {
		err = platform.WriteAtomic(filepath.Join(w.dir, stateFile), raw)
	}
	if err != nil {
		w.Log.Warn("isca: guardar o estado", "error", err)
	}
}

// SetPolicy: o que o servidor mandou no check-in. nil: desligado.
func (w *Watcher) SetPolicy(p *protocol.BaitPolicy) {
	var want protocol.BaitPolicy
	if p != nil && p.On {
		want = *p
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if want == w.st.Policy {
		return
	}
	was := w.st.Policy.On
	w.st.Policy, w.placed = want, time.Time{}
	w.save()
	w.Log.Info("isca contra sequestro de arquivos", "ligada", want.On, "isolar", want.Isolate)
	if was && !want.On {
		w.removeAll()
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Report: os disparos das últimas 24 horas, para o estado do check-in.
func (w *Watcher) Report() []protocol.BaitHit {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(slices.DeleteFunc(slices.Clone(w.st.Hits), func(h protocol.BaitHit) bool { return w.now().Sub(h.At) > keepHit }))
}

// Run vigia até o ctx acabar.
func (w *Watcher) Run(ctx context.Context) {
	for {
		w.Look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-time.After(lookEvery):
		}
	}
}

// Look faz uma passada: põe as que faltam (de hora em hora) e confere todas.
func (w *Watcher) Look(ctx context.Context) {
	w.mu.Lock()
	if !w.st.Policy.On {
		w.mu.Unlock()
		return
	}
	now := w.now()
	if w.placed.IsZero() || now.Sub(w.placed) >= placeEvery || now.Before(w.placed) {
		w.placed = now
		w.placeAll(now)
	}
	var hits []protocol.BaitHit
	for dir, f := range w.folders {
		if _, quiet := w.st.Quiet[dir]; quiet {
			continue
		}
		if what := f.check(dir); len(what) > 0 {
			if w.st.Quiet == nil {
				w.st.Quiet = map[string]time.Time{}
			}
			w.st.Quiet[dir] = now.Add(rearm)
			hits = append(hits, protocol.BaitHit{At: now.UTC().Truncate(time.Second), Folder: filepath.Join(dir, Folder), What: what})
		}
	}
	policy := w.st.Policy
	if len(hits) > 0 {
		w.save()
	} else if w.baseAt.IsZero() || now.Sub(w.baseAt) >= writerWindow || now.Before(w.baseAt) {
		w.base, w.baseAt = w.counters(), now
	}
	w.mu.Unlock()
	if len(hits) == 0 {
		return
	}
	slices.SortFunc(hits, func(a, b protocol.BaitHit) int { return strings.Compare(a.Folder, b.Folder) })
	hit := hits[0] // várias pastas na mesma passada: é o mesmo ataque
	for _, h := range hits[1:] {
		hit.What = append(hit.What, h.Folder+": "+strings.Join(h.What, ", "))
	}
	w.Log.Warn("ISCA MEXIDA: possível sequestro de arquivos", "pasta", hit.Folder, "o_que", hit.What)
	// Isolar vem primeiro: cada segundo é mais um arquivo na pasta compartilhada.
	if policy.Isolate {
		if err := w.isolate(ctx); err != nil {
			hit.Error = err.Error()
			w.Log.Warn("isca: o computador não foi isolado", "error", err)
		} else {
			hit.Isolated = true
		}
	}
	w.mu.Lock()
	hit.Writers = w.recentWriters()
	w.st.Hits = protocol.ClipBaitHits(append([]protocol.BaitHit{hit}, w.st.Hits...))
	w.save()
	w.mu.Unlock()
	if w.Changed != nil {
		w.Changed()
	}
}

func (w *Watcher) isolate(ctx context.Context) error {
	if w.Isolate == nil {
		return errors.New("este computador não isola a rede pelo patchd")
	}
	return w.Isolate(ctx)
}

// placeAll põe as iscas na pasta de cada usuário.
func (w *Watcher) placeAll(now time.Time) {
	homes, err := w.Homes()
	if err != nil {
		w.Log.Warn("isca: listar os usuários", "error", err)
		return
	}
	keep := map[string]bool{}
	for _, h := range homes {
		keep[h.Dir] = true
		f := w.folders[h.Dir]
		if f == nil {
			f = &folder{seen: map[string]stamp{}}
			w.folders[h.Dir] = f
		}
		if until, quiet := w.st.Quiet[h.Dir]; quiet {
			if now.Before(until) && until.Sub(now) <= rearm { // o relógio que voltou no tempo não a prende
				continue
			}
			if err := w.write(OpAside, h, func() error { return aside(h.Dir, now) }); err != nil && !errors.Is(err, fs.ErrNotExist) {
				w.Log.Warn("isca: a pasta mexida não pôde ser guardada", "pasta", h.Dir, "error", err)
				continue
			}
			delete(w.st.Quiet, h.Dir)
			w.save()
			clear(f.seen)
		}
		// Só repõe depois de conferir: repor antes apagaria o sinal.
		if len(f.seen) > 0 && len(f.check(h.Dir)) > 0 {
			continue
		}
		err := w.write(OpPlace, h, func() error { return f.place(h) })
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			w.Log.Warn("isca: não pôde ser posta", "pasta", h.Dir, "error", err)
		}
	}
	for dir := range w.folders {
		if !keep[dir] {
			delete(w.folders, dir)
		}
	}
}

// O que mexe na pasta das pessoas.
const (
	OpPlace  = "por"
	OpAside  = "guardar"
	OpRemove = "tirar"
)

// Do faz uma operação na pasta de um usuário, sem o estado do Watcher: é o que o agente roda fora das proteções do serviço.
func Do(op string, h Home) error {
	switch op {
	case OpPlace:
		return (&folder{seen: map[string]stamp{}}).place(h)
	case OpAside:
		return aside(h.Dir, time.Now())
	case OpRemove:
		return remove(h.Dir)
	}
	return fmt.Errorf("operação %q desconhecida", op)
}

// write faz a operação aqui; se a pasta é só de leitura para o agente, pede-a a quem consegue e confere aqui o resultado.
func (w *Watcher) write(op string, h Home, here func() error) error {
	err := here()
	if !errors.Is(err, syscall.EROFS) || w.Elsewhere == nil {
		return err
	}
	if err := w.Elsewhere(op, h); err != nil {
		return err
	}
	if op == OpPlace {
		return here() // anota as que passaram a existir
	}
	return nil
}

// place cria a pasta e as iscas que faltam. Um arquivo que já existe com outro conteúdo fica: na
// partida do agente, ele é o próprio sinal (o check o vê).
func (f *folder) place(h Home) error {
	root, err := os.OpenRoot(h.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	created := false
	if err := root.Mkdir(Folder, 0o755); err == nil {
		created = true
	} else if !errors.Is(err, fs.ErrExist) {
		return err
	}
	if i, err := root.Lstat(Folder); err != nil || !i.IsDir() {
		return errors.Join(errors.New("há outra coisa com o nome da pasta das iscas"), err)
	}
	if created {
		if err := own(root, Folder, h); err != nil {
			return err
		}
		hide(filepath.Join(h.Dir, Folder))
	}
	if !created && len(f.seen) == 0 {
		// A pasta já estava lá quando o agente partiu. Se falta isca e há arquivo estranho, o ataque foi
		// com o agente parado: repor agora apagaria o sinal, e o check o vê assim.
		names, err := list(root)
		if err != nil {
			return err
		}
		if len(strangers(names)) > 0 {
			for _, b := range baits {
				f.seen[b.name] = stamp{size: -1}
			}
			return nil
		}
	}
	for _, b := range baits {
		name := filepath.Join(Folder, b.name)
		file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			if i, err := root.Lstat(name); err == nil {
				if _, known := f.seen[b.name]; !known {
					f.seen[b.name] = stamp{-1, i.ModTime()} // de antes desta partida: o check lê
				}
			}
			continue
		}
		if err != nil {
			return err
		}
		_, err = file.Write(b.data)
		if err := errors.Join(err, file.Close()); err != nil {
			return errors.Join(err, root.Remove(name)) // disco cheio: meia isca pareceria mexida
		}
		if err := own(root, name, h); err != nil {
			return err
		}
		i, err := root.Lstat(name)
		if err != nil {
			return err
		}
		f.seen[b.name] = stamp{i.Size(), i.ModTime()}
	}
	return nil
}

// check diz o que mudou. nil: nada, ou alguém só apagou a pasta (ela volta em até uma hora).
//
// Conta como ataque: o conteúdo trocado; e a isca que sumiu com um arquivo estranho no lugar (a
// cópia cifrada, com outro nome, ou o pedido de resgate). Sumir, sozinho, é alguém arrumando a pasta.
func (f *folder) check(home string) []string {
	if len(f.seen) == 0 {
		return nil
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil // a pasta do usuário saiu (perfil apagado, disco desmontado)
	}
	defer root.Close()
	names, err := list(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			clear(f.seen) // apagada: a próxima reposição recomeça
		}
		return nil
	}
	var changed, missing []string
	strange := strangers(names)
	for _, b := range baits {
		old, known := f.seen[b.name]
		if !known {
			continue
		}
		if !slices.Contains(names, b.name) {
			missing = append(missing, b.name)
			continue
		}
		same, now, err := intact(root, b, old)
		if err != nil {
			continue // aberta por outro (o antivírus): a próxima passada olha
		}
		if !same {
			changed = append(changed, b.name)
			continue
		}
		f.seen[b.name] = now
	}
	if len(changed) == 0 && (len(missing) == 0 || len(strange) == 0) {
		for _, n := range missing { // some da lembrança, e volta na reposição
			delete(f.seen, n)
		}
		return nil
	}
	var out []string
	for _, n := range changed {
		out = append(out, n+": conteúdo trocado")
	}
	for _, n := range missing {
		out = append(out, n+": sumiu")
	}
	for i, n := range strange {
		if i == 4 {
			out = append(out, fmt.Sprintf("e mais %d arquivo(s) estranho(s)", len(strange)-i))
			break
		}
		out = append(out, "apareceu "+n)
	}
	return out
}

// strangers: os arquivos que não são iscas nem do próprio sistema.
func strangers(names []string) (out []string) {
	for _, n := range names {
		if !slices.ContainsFunc(baits, func(b bait) bool { return b.name == n }) && !slices.Contains(harmless, strings.ToLower(n)) &&
			!strings.HasPrefix(n, "~$") && !strings.HasPrefix(n, ".~lock") {
			out = append(out, n)
		}
	}
	return out
}

// aside troca o nome da pasta mexida, para as iscas voltarem numa nova.
func aside(home string, now time.Time) error {
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Rename(Folder, asideName+now.UTC().Format("20060102-150405"))
}

func list(root *os.Root) ([]string, error) {
	d, err := platform.OpenDirIn(root, Folder)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	names, err := d.Readdirnames(maxDir)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	slices.Sort(names)
	return names, err
}

// intact diz se a isca continua a mesma. O que não é mais um arquivo comum não se abre: um atalho
// ou um canal no lugar dela prenderia o agente.
func intact(root *os.Root, b bait, old stamp) (same bool, now stamp, err error) {
	name := filepath.Join(Folder, b.name)
	i, err := root.Lstat(name)
	if err != nil {
		return false, now, err
	}
	now = stamp{i.Size(), i.ModTime()}
	if !i.Mode().IsRegular() || i.Size() != int64(len(b.data)) {
		return false, now, nil
	}
	if now == old {
		return true, now, nil
	}
	file, err := platform.OpenPlainIn(root, name)
	if err != nil {
		return false, now, err
	}
	defer file.Close()
	got, err := io.ReadAll(io.LimitReader(file, int64(len(b.data))+1))
	return bytes.Equal(got, b.data), now, err
}

// removeAll tira as iscas de todos os usuários, e só elas: o que alguém pôs na pasta fica.
func (w *Watcher) removeAll() {
	homes, err := w.Homes()
	if err != nil {
		w.Log.Warn("isca: listar os usuários para tirar", "error", err)
	}
	for _, h := range homes {
		if err := w.write(OpRemove, h, func() error { return remove(h.Dir) }); err != nil && !errors.Is(err, fs.ErrNotExist) {
			w.Log.Warn("isca: não pôde ser tirada", "pasta", h.Dir, "error", err)
		}
	}
	clear(w.folders)
}

func remove(home string) error {
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, b := range baits {
		if same, _, err := intact(root, b, stamp{-1, time.Time{}}); err != nil || !same {
			continue // mexida: é prova, fica
		}
		if err := root.Remove(filepath.Join(Folder, b.name)); err != nil {
			return err
		}
	}
	if err := root.Remove(Folder); err != nil && !errors.Is(err, fs.ErrNotExist) {
		if names, e := list(root); e == nil && len(names) > 0 {
			return nil // sobrou algo que não é nosso
		}
		return err
	}
	return nil
}

// RemoveAll tira as iscas na remoção do agente.
func RemoveAll(dataDir string, homes func() ([]Home, error)) {
	w := New(dataDir)
	w.Homes, w.Log = homes, silent{}
	if w.st.Policy.On {
		w.removeAll()
	}
}

type silent struct{}

func (silent) Info(string, ...any) {}
func (silent) Warn(string, ...any) {}
