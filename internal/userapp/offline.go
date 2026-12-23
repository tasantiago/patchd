package userapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// A Central sem o servidor (docs/resolver.md). Quem está sem internet, no Wi-Fi do hotel ou com a VPN fora é quem mais
// precisa de "Resolver um problema", e é justo quando o servidor não responde. A conferência é toda deste computador: do
// servidor ela só precisa de uns poucos ajustes, que ficam guardados na pasta da própria pessoa.

const (
	memoryFile = "central.json"
	maxMemory  = 256 << 10
	// Os guias da TI ("como ligar a VPN de casa") fazem mais falta a quem está sem rede. guidesEvery: de quanto em quanto
	// tempo a cópia se renova, sem a pessoa abrir a aba.
	guidesFile  = "guias.json"
	maxGuides   = 2 << 20 // cabem todos, no maior tamanho
	guidesEvery = 24 * time.Hour
	// lostFor: depois de uma pergunta sem resposta, por quanto tempo a aba Resolver não espera de novo pelo servidor.
	lostFor = 45 * time.Second
	// solveWait e otherWait: quanto a página espera pela loja, se há o que mostrar sem ela. A resposta costuma levar menos
	// de um segundo, e o canal dá ao servidor um minuto: com ele mudo, a pessoa ficaria esse minuto diante de uma página em
	// branco. A primeira é a da aba Resolver.
	solveWait = 8 * time.Second
	otherWait = 20 * time.Second
)

// MemoryDir é a pasta em que a Central guarda o que precisa para funcionar sem o servidor. Vazio: não se sabe qual é.
func MemoryDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "patchd")
}

// memory é o que se lembra, e desde quando o servidor não responde.
type memory struct {
	mu     sync.Mutex
	saved  []byte // o que está no arquivo
	guides []byte // e no dos guias
	asked  time.Time
	lostAt time.Time
	wait   time.Duration // zero: solveWait e otherWait; os testes encurtam
}

// essentials é o que se guarda da loja: se a TI oferece a aba, a cara da Central, o sistema de chamados, o telefone e o nome
// dos sistemas. O estado deles não: sem o servidor, não se sabe.
func essentials(c protocol.SelfServiceCatalog) protocol.SelfServiceCatalog {
	out := protocol.SelfServiceCatalog{MyComputer: c.MyComputer, AppName: c.AppName, Brand: c.Brand, Dark: c.Dark, Desk: c.Desk, Phone: c.Phone}
	for _, s := range c.Systems {
		out.Systems = append(out.Systems, protocol.SelfServiceSystem{Name: s.Name, Site: s.Site})
	}
	return out
}

// remember guarda o essencial da loja que acabou de chegar, se mudou.
func (a *App) remember(c *protocol.SelfServiceCatalog) {
	a.mu.Lock()
	life := a.life
	a.mu.Unlock()
	a.memory.mu.Lock()
	defer a.memory.mu.Unlock()
	a.memory.lostAt = time.Time{}
	b, err := json.Marshal(essentials(*c))
	if err != nil || a.Memory == "" {
		return
	}
	a.memory.keep(filepath.Join(a.Memory, memoryFile), &a.memory.saved, b, maxMemory)
	switch {
	case c.Guides == 0: // a TI tirou todos, ou desligou
		a.memory.keep(filepath.Join(a.Memory, guidesFile), &a.memory.guides, []byte("[]"), maxGuides)
	case life != nil && time.Since(a.memory.asked) > guidesEvery: // só com a Central no ar
		a.memory.asked = time.Now()
		go a.renewGuides(life)
	}
}

// keep grava o que mudou. saved é o que se sabe que está no arquivo.
func (m *memory) keep(path string, saved *[]byte, b []byte, limit int) {
	if *saved == nil {
		*saved = readMemory(path, limit)
	}
	if len(b) <= limit && !bytes.Equal(b, *saved) && writeMemory(path, b) == nil {
		*saved = b
	}
}

// renewGuides pede os guias só para guardá-los.
func (a *App) renewGuides(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	_, _, _ = a.readGuides(ctx)
}

// rememberGuides guarda os guias que acabaram de chegar, sem o que a pessoa respondeu.
func (a *App) rememberGuides(list []protocol.SelfServiceGuide) {
	list = slices.Clone(list)
	for i := range list {
		list[i].Voted = ""
	}
	b, err := json.Marshal(list)
	if err != nil || a.Memory == "" {
		return
	}
	a.memory.mu.Lock()
	defer a.memory.mu.Unlock()
	a.memory.asked = time.Now()
	a.memory.keep(filepath.Join(a.Memory, guidesFile), &a.memory.guides, b, maxGuides)
}

// recallGuides são os guias guardados. O que não valeria no servidor não vale aqui.
func (a *App) recallGuides() (list []protocol.SelfServiceGuide) {
	if a.Memory == "" || json.Unmarshal(readMemory(filepath.Join(a.Memory, guidesFile), maxGuides), &list) != nil {
		return nil
	}
	list = slices.DeleteFunc(list, func(g protocol.SelfServiceGuide) bool {
		return g.ID <= 0 || protocol.CheckGuide(g.Title, g.Text, g.Category) != nil
	})
	return list[:min(len(list), protocol.MaxGuides)]
}

// recall devolve o que se lembra, no lugar da loja. ok falso: a Central ainda não falou com o servidor, ou a TI não oferece
// a aba.
func (a *App) recall() (localapi.Response, bool) {
	a.mu.Lock()
	last, account := a.catalog.Catalog, a.catalog.Account
	a.mu.Unlock()
	if last == nil && a.Memory != "" {
		var c protocol.SelfServiceCatalog
		if json.Unmarshal(readMemory(filepath.Join(a.Memory, memoryFile), maxMemory), &c) == nil {
			last = &c
		}
	}
	if last == nil || a.Solve == nil {
		return localapi.Response{}, false
	}
	c := essentials(*last)
	if c.Brand = clip(texto.Clean(c.Brand), 80); protocol.CheckAppName(c.AppName) != nil {
		c.AppName = ""
	}
	c.Guides = len(a.recallGuides())
	return localapi.Response{OK: true, Account: account, Catalog: &c}, c.MyComputer != ""
}

// askCatalog pede a loja, sem esperar mais do que wait se há o que mostrar sem ela. alone: há, além do que se lembra.
func (a *App) askCatalog(ctx context.Context, wait time.Duration, alone bool) (localapi.Response, error) {
	if _, ok := a.recall(); ok || alone {
		if a.memory.wait > 0 {
			wait = a.memory.wait
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, wait)
		defer cancel()
	}
	r, err := a.Call(ctx, localapi.Request{Op: localapi.OpCatalog})
	if errors.Is(err, context.DeadlineExceeded) { // o agente está lá; quem não respondeu foi o servidor
		return localapi.Response{Code: localapi.CodeUnavailable}, nil
	}
	return r, err
}

// noAnswer: ninguém respondeu, o servidor ou o próprio agente. Os outros erros são respostas.
func noAnswer(r localapi.Response, err error) bool {
	return err != nil || !r.OK && r.Code == localapi.CodeUnavailable
}

// lose anota que o servidor não respondeu, e lost diz se foi há pouco.
func (a *App) lose() {
	a.memory.mu.Lock()
	a.memory.lostAt = time.Now()
	a.memory.mu.Unlock()
}

func (a *App) lost() bool {
	a.memory.mu.Lock()
	defer a.memory.mu.Unlock()
	return !a.memory.lostAt.IsZero() && time.Since(a.memory.lostAt) < lostFor
}

func (a *App) found() {
	a.memory.mu.Lock()
	a.memory.lostAt = time.Time{}
	a.memory.mu.Unlock()
}

func readMemory(path string, limit int) []byte {
	f, err := os.Open(path) // #nosec G304 -- um nome fixo, na pasta da própria pessoa
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(b) > limit {
		return nil
	}
	return b
}

func writeMemory(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return platform.WriteAtomic(path, b)
}
