package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// appGuard põe a Central do Windows no lugar e a vigia. Um antivírus pode tirá-la, com um alarme falso (docs/antivirus.md): aí o agente conta ao
// servidor, e a põe de volta no máximo uma vez por dia. Insistir a cada partida faria o antivírus acusar a cada partida; desistir deixaria a
// pessoa sem a Central depois que a equipe de segurança já fez a exceção.
type appGuard struct {
	dest   string // o patchd-app.exe
	record string // ao lado dele: o que o agente sabe
	image  func() ([]byte, error)
	now    func() time.Time

	mu sync.Mutex
}

// appRecord é o que o agente guarda sobre a Central que pôs.
type appRecord struct {
	SHA256 string     `json:"sha256"`
	PutAt  time.Time  `json:"put_at"`            // a última vez que a pôs, ou tentou
	GoneAt *time.Time `json:"gone_at,omitempty"` // desde quando falta
	Reason string     `json:"reason,omitempty"`  // por que não voltou
}

const (
	appRecordFile = "central.json"
	// appRetry: de quanto em quanto tempo a Central que alguém tirou volta ao lugar.
	appRetry = 24 * time.Hour
	// appSettle: a Central posta de volta conta como de volta depois de ficar este tempo no lugar. O antivírus leva segundos para tirá-la.
	appSettle = 10 * time.Minute
)

// errAppGone: alguém tirou a Central há pouco, e ela só volta no dia seguinte.
var errAppGone = errors.New("o arquivo da Central sumiu do computador; em geral foi o antivírus")

func newAppGuard(dest string, image func() ([]byte, error)) *appGuard {
	return &appGuard{dest: dest, record: appRecordPath(dest), image: image, now: time.Now}
}

func appRecordPath(dest string) string { return filepath.Join(filepath.Dir(dest), appRecordFile) }

// Sync deixa a Central igual à que veio no agente. changed: mudou algo. A que alguém tirou só volta depois de appRetry: até lá, errAppGone.
func (g *appGuard) Sync() (changed bool, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.sync()
}

func (g *appGuard) sync() (bool, error) {
	img, err := g.image()
	if err != nil {
		return false, err
	}
	h := sha256.Sum256(img)
	sum, now, rec := hex.EncodeToString(h[:]), g.now().UTC(), g.load()
	missing := g.missing()
	if missing && rec.SHA256 == sum { // a mesma, que já esteve aqui
		if rec.GoneAt == nil {
			rec.GoneAt = &now
		}
		if since := now.Sub(rec.PutAt); since >= 0 && since < appRetry {
			return false, errors.Join(errAppGone, g.save(rec))
		}
	} else if rec.SHA256 != sum { // outra versão: vale tentar já
		rec.GoneAt = nil
	}
	changed, err := writeUserApp(g.dest, img)
	rec.SHA256, rec.Reason = sum, ""
	if changed || err != nil {
		rec.PutAt = now
	}
	if err != nil && missing {
		if rec.GoneAt == nil {
			rec.GoneAt = &now
		}
		why := err
		if in := errors.Unwrap(err); in != nil { // o que o Windows disse
			why = in
		}
		rec.Reason = texto.Clip(why.Error(), protocol.MaxStateText)
	}
	return changed, errors.Join(err, g.save(rec))
}

// Report confere se a Central continua no lugar, põe de volta a que já esperou, e devolve o que contar ao servidor. nil: está no lugar, ou o
// agente nunca a pôs.
func (g *appGuard) Report() *protocol.CentralGone {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	rec, now := g.load(), g.now().UTC()
	if rec.SHA256 == "" {
		return nil
	}
	if g.missing() {
		if since := now.Sub(rec.PutAt); rec.GoneAt == nil || since >= appRetry || since < 0 {
			_, _ = g.sync() // anota desde quando e, se for a hora, põe de volta
			rec = g.load()
		}
	} else if rec.GoneAt != nil && now.Sub(rec.PutAt) >= appSettle {
		rec.GoneAt, rec.Reason = nil, ""
		_ = g.save(rec)
	}
	if rec.GoneAt == nil {
		return nil
	}
	return &protocol.CentralGone{Since: *rec.GoneAt, Reason: rec.Reason}
}

// forgetApp: a Central saiu porque o próprio agente a tirou. A próxima vai para o lugar na hora.
func forgetApp(dest string) error {
	if err := os.Remove(appRecordPath(dest)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (g *appGuard) missing() bool {
	_, err := os.Lstat(g.dest)
	return errors.Is(err, fs.ErrNotExist)
}

func (g *appGuard) load() (r appRecord) {
	b, err := os.ReadFile(g.record)
	if err != nil || json.Unmarshal(b, &r) != nil {
		return appRecord{}
	}
	return r
}

func (g *appGuard) save(r appRecord) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	// #nosec G306 -- sem segredo, na pasta do programa (só o SYSTEM e os administradores escrevem nela)
	if err := os.WriteFile(g.record, append(b, '\n'), 0o644); err != nil {
		return fmt.Errorf("guardar o que se sabe da Central: %w", err)
	}
	return nil
}
