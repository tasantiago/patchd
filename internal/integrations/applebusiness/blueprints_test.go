package applebusiness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeApple guarda o estado da "Apple" dos testes: os Blueprints, quem está em cada um e as
// configurações. Só as escritas contam em writes, e fail responde no lugar de uma delas.
type fakeApple struct {
	mu         sync.Mutex
	blueprints map[string][2]string // id → nome, descrição
	members    map[string][]string  // "id/orgDevices" ou "id/configurations" → ids
	configs    map[string]string    // id → tipo
	writes     []string
	fail       func(w http.ResponseWriter, r *http.Request) bool
	afterWrite func()
}

func newFakeApple() *fakeApple {
	return &fakeApple{
		blueprints: map[string][2]string{"bp1": {"macOS - Piloto", "grupo de teste"}, "bp2": {"macOS - Geral", ""}},
		members:    map[string][]string{"bp1/configurations": {"cfg1"}, "bp2/configurations": {"cfg1"}},
		configs:    map[string]string{"cfg1": "SOFTWARE_UPDATE", "cfg2": "SOFTWARE_UPDATE", "cfg3": "FILEVAULT"},
	}
}

func (f *fakeApple) blueprint(id string) map[string]any {
	b := f.blueprints[id]
	return map[string]any{"type": "blueprints", "id": id, "attributes": map[string]string{"name": b[0], "description": b[1], "status": "ACTIVE"}}
}

func (f *fakeApple) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/token" {
		tokenResponse(w)
		return
	}
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	if r.Method != http.MethodGet {
		f.writes = append(f.writes, r.Method+" "+path)
		if f.afterWrite != nil {
			defer f.afterWrite()
		}
	}
	if f.fail != nil && f.fail(w, r) {
		return
	}
	send := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": v}) }
	parts := strings.Split(path, "/")
	switch {
	case path == "configurations":
		out := []any{}
		for id, typ := range f.configs {
			out = append(out, map[string]any{"type": "configurations", "id": id, "attributes": map[string]string{"type": typ, "name": id}})
		}
		send(out)
	case path == "blueprints" && r.Method == http.MethodGet:
		out := []any{}
		for id := range f.blueprints {
			out = append(out, f.blueprint(id))
		}
		send(out)
	case parts[0] == "blueprints" && len(parts) <= 2 && r.Method != http.MethodGet:
		var in struct {
			Data struct {
				Attributes struct{ Name, Description string }
			}
		}
		if json.Unmarshal(body, &in) != nil {
			w.WriteHeader(400)
			return
		}
		id := "novo1"
		if len(parts) == 2 {
			id = parts[1]
		}
		f.blueprints[id] = [2]string{in.Data.Attributes.Name, in.Data.Attributes.Description}
		send(f.blueprint(id))
	case parts[0] == "blueprints" && len(parts) == 2:
		if _, ok := f.blueprints[parts[1]]; !ok {
			w.WriteHeader(404)
			return
		}
		send(f.blueprint(parts[1]))
	case parts[0] == "blueprints" && len(parts) == 4:
		key := parts[1] + "/" + parts[3]
		if r.Method == http.MethodGet {
			out := []any{}
			for _, id := range f.members[key] {
				out = append(out, Linkage{Type: parts[3], ID: id})
			}
			send(out)
			return
		}
		var in struct{ Data []Linkage }
		if json.Unmarshal(body, &in) != nil {
			w.WriteHeader(400)
			return
		}
		for _, l := range in.Data {
			if r.Method == http.MethodPost {
				f.members[key] = append(f.members[key], l.ID)
			} else {
				f.members[key] = slices.DeleteFunc(f.members[key], func(id string) bool { return id == l.ID })
			}
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(404)
	}
}

// blueprintRepo é o banco dos testes. Como o PostgreSQL, recusa gravar com o contexto cancelado.
type blueprintRepo struct {
	Repository
	c        Integration
	snapshot Snapshot
	audits   []Audit
	recorded []Blueprint
	queued   int
	auditErr error
}

func (r *blueprintRepo) Integration(ctx context.Context) (Integration, error) { return r.c, ctx.Err() }
func (r *blueprintRepo) Snapshot(ctx context.Context) (Snapshot, error)       { return r.snapshot, ctx.Err() }
func (r *blueprintRepo) WithAppleLock(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}
func (r *blueprintRepo) Audit(ctx context.Context, a Audit) error {
	if err := errors.Join(ctx.Err(), r.auditErr); err != nil {
		return err
	}
	r.audits = append(r.audits, a)
	return nil
}
func (r *blueprintRepo) RecordBlueprint(ctx context.Context, b Blueprint, _ string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.recorded = append(r.recorded, b)
	return nil
}
func (r *blueprintRepo) QueueSync(ctx context.Context, _ string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r.queued++
	return nil
}

func (r *blueprintRepo) lastAudit(t *testing.T) Audit {
	t.Helper()
	if len(r.audits) == 0 {
		t.Fatal("nada na auditoria")
	}
	return r.audits[len(r.audits)-1]
}

func blueprintService(t *testing.T) (*Service, *blueprintRepo, *fakeApple) {
	t.Helper()
	f := newFakeApple()
	client := mockClient(t, f.serve, nil)
	yes := true
	c := DefaultIntegration()
	c.Enabled, c.ReadOnly, c.BlueprintsEnabled, c.Revision = true, false, true, 7
	repo := &blueprintRepo{c: c, snapshot: Snapshot{
		Devices: []Device{
			{ID: "d1", OrgID: "org1", Name: "Mac Financeiro", Serial: "SERIE1", OrgPresent: &yes},
			{ID: "d2", OrgID: "org2", Name: "Mac Recepção", Serial: "SERIE2", OrgPresent: &yes},
			{ID: "sem-org", Name: "só no MDM"},
			{ID: "conflito", OrgID: "org4", OrgPresent: &yes, Conflict: "número de série repetido"},
			{ID: "nao-confirmado", OrgID: "org5"},
		},
		Blueprints: []Blueprint{{ID: "bp1", Authorized: true}, {ID: "bp2"}},
	}}
	s := NewService(repo, nil)
	s.Now = func() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC) }
	s.client, s.revision = client, c.Revision
	return s, repo, f
}

func TestSaveBlueprintCria(t *testing.T) {
	s, repo, f := blueprintService(t)
	r, err := s.SaveBlueprint(context.Background(), "", "  Notebooks da recepção ", "só os da entrada", true, "ana")
	if err != nil {
		t.Fatal(err)
	}
	// O nome chega à Apple sem os espaços das pontas: com eles, a conferência do que voltou
	// falharia (ou o nome ficaria com espaço para sempre).
	if r.ID != "novo1" || f.blueprints["novo1"] != [2]string{"Notebooks da recepção", "só os da entrada"} {
		t.Fatalf("criado %+v; na Apple %q", r, f.blueprints["novo1"])
	}
	if len(repo.recorded) != 1 || !repo.recorded[0].Authorized || !repo.recorded[0].CreatedByPatchD || repo.recorded[0].SyncedAt != s.Now() {
		t.Fatalf("no banco: %+v", repo.recorded)
	}
	if len(repo.audits) != 2 || repo.audits[0].Operation != "create_blueprint_requested" || repo.audits[1].Result != "confirmed" || repo.audits[1].Target != "novo1" || repo.audits[1].By != "ana" {
		t.Fatalf("auditoria: %+v", repo.audits)
	}
	if repo.queued != 1 {
		t.Fatalf("sincronizações pedidas: %d", repo.queued)
	}
}

func TestSaveBlueprintEdita(t *testing.T) {
	s, repo, f := blueprintService(t)
	if _, err := s.SaveBlueprint(context.Background(), "bp1", "macOS - Piloto 2", "novo texto", false, "ana"); err != nil {
		t.Fatal(err)
	}
	if f.blueprints["bp1"] != [2]string{"macOS - Piloto 2", "novo texto"} || !slices.Equal(f.writes, []string{"PATCH blueprints/bp1"}) {
		t.Fatalf("na Apple %q, escritas %v", f.blueprints["bp1"], f.writes)
	}
	// Editar não mexe na autorização dada antes (a edição não grava o registro local).
	if len(repo.recorded) != 0 || repo.lastAudit(t).Operation != "edit_blueprint" || repo.lastAudit(t).Result != "confirmed" {
		t.Fatalf("registro %+v, auditoria %+v", repo.recorded, repo.audits)
	}
}

// Cada recusa deixa a Apple como estava: nenhuma escrita sai.
func TestSaveBlueprintRecusaSemEscrever(t *testing.T) {
	for nome, c := range map[string]struct {
		id, name, description string
		arruma                func(*blueprintRepo, *fakeApple)
		quer                  error
		texto                 string
	}{
		"sem nome":             {name: "  ", texto: "informe nome"},
		"nome longo":           {name: strings.Repeat("ã", 256), texto: "255 caracteres"},
		"descrição longa":      {name: "x", description: strings.Repeat("a", 4001), texto: "4000"},
		"integração desligada": {name: "x", arruma: func(r *blueprintRepo, _ *fakeApple) { r.c.Enabled = false }, quer: ErrDisabled},
		"somente leitura":      {name: "x", arruma: func(r *blueprintRepo, _ *fakeApple) { r.c.ReadOnly = true }, quer: ErrReadOnly},
		"Blueprints desligados": {name: "x", arruma: func(r *blueprintRepo, _ *fakeApple) { r.c.BlueprintsEnabled = false },
			quer: ErrReadOnly},
		"nome que já existe":      {name: "MACOS - geral ", texto: "já existe um Blueprint"},
		"editar sem autorização":  {id: "bp2", name: "x", quer: ErrForbidden},
		"editar um desconhecido":  {id: "bp9", name: "x", quer: ErrForbidden},
		"sumiu da Apple":          {id: "bp1", name: "x", arruma: func(_ *blueprintRepo, f *fakeApple) { delete(f.blueprints, "bp1") }, texto: "404"},
		"auditoria fora do ar":    {name: "x", arruma: func(r *blueprintRepo, _ *fakeApple) { r.auditErr = errors.New("banco parado") }, texto: "banco parado"},
		"lista da Apple com erro": {name: "x", arruma: func(_ *blueprintRepo, f *fakeApple) { f.fail = respond(403) }, texto: "403"},
	} {
		t.Run(nome, func(t *testing.T) {
			s, repo, f := blueprintService(t)
			if c.arruma != nil {
				c.arruma(repo, f)
			}
			_, err := s.SaveBlueprint(context.Background(), c.id, c.name, c.description, true, "ana")
			if err == nil || c.quer != nil && !errors.Is(err, c.quer) || !strings.Contains(err.Error(), c.texto) {
				t.Fatalf("erro %v", err)
			}
			if len(f.writes) != 0 || len(repo.recorded) != 0 || repo.queued != 0 {
				t.Fatalf("escritas %v, registros %v, sincronizações %d", f.writes, repo.recorded, repo.queued)
			}
		})
	}
}

func respond(status int) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, _ *http.Request) bool { w.WriteHeader(status); return true }
}

func respondWrites(status int) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodGet {
			return false
		}
		w.WriteHeader(status)
		return true
	}
}

func TestSaveBlueprintFalhaDaApple(t *testing.T) {
	// Um 500 numa escrita não diz se a mudança valeu: uma tentativa só, e o aviso de conferir.
	s, repo, f := blueprintService(t)
	f.fail = respondWrites(500)
	_, err := s.SaveBlueprint(context.Background(), "", "Novo", "", true, "ana")
	var ae *APIError
	if !errors.As(err, &ae) || !ae.Uncertain || len(f.writes) != 1 || len(repo.recorded) != 0 {
		t.Fatalf("erro %v, escritas %v, registros %v", err, f.writes, repo.recorded)
	}
	if a := repo.lastAudit(t); a.Operation != "create_blueprint" || !strings.Contains(a.Result, "não confirmado") {
		t.Fatalf("auditoria %+v", a)
	}
	// A Apple respondeu bem, mas guardou outra coisa: conflito, e nada é dado como certo.
	s, repo, f = blueprintService(t)
	f.afterWrite = func() { f.blueprints["novo1"] = [2]string{"outro nome", ""} }
	if _, err = s.SaveBlueprint(context.Background(), "", "Novo", "", true, "ana"); !errors.Is(err, ErrConflict) || len(repo.recorded) != 0 {
		t.Fatalf("erro %v, registros %v", err, repo.recorded)
	}
	if a := repo.lastAudit(t); a.Operation != "create_blueprint" || a.Target != "novo1" || a.Result == "confirmed" {
		t.Fatalf("a divergência tem de ficar na auditoria: %+v", a)
	}
}

// Quem pediu fecha a aba com a mudança já entregue à Apple: o rastro fica do mesmo jeito.
func TestEscritaNaAppleFicaNaAuditoriaMesmoComOPedidoCancelado(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s, repo, f := blueprintService(t)
	f.afterWrite = cancel
	_, _ = s.SaveBlueprint(ctx, "bp1", "Outro nome", "", false, "ana")
	if len(f.writes) != 1 || repo.lastAudit(t).Operation != "edit_blueprint" {
		t.Fatalf("edição: escritas %v, auditoria %+v", f.writes, repo.audits)
	}

	ctx, cancel = context.WithCancel(context.Background())
	s, repo, f = blueprintService(t)
	p, err := s.Associate(ctx, "bp1", []string{"d1"}, "add", "", false, "ana")
	if err != nil {
		t.Fatal(err)
	}
	f.afterWrite = cancel
	_, _ = s.Associate(ctx, "bp1", []string{"d1"}, "add", p.Hash, true, "ana")
	if a := repo.lastAudit(t); len(f.writes) != 1 || a.Operation != "blueprint_devices_add" || !slices.Equal(a.To, []string{"org1"}) {
		t.Fatalf("associação: escritas %v, auditoria %+v", f.writes, repo.audits)
	}
}

func TestAssociateConfereEExecuta(t *testing.T) {
	ctx := context.Background()
	s, repo, f := blueprintService(t)
	f.members["bp1/orgDevices"] = []string{"org2"}
	p, err := s.Associate(ctx, "bp1", []string{"d1", "d2"}, "add", "", false, "ana")
	if err != nil {
		t.Fatal(err)
	}
	if p.Executed || p.Hash == "" || len(f.writes) != 0 || len(repo.audits) != 0 {
		t.Fatalf("a conferência não pode mudar nada: %+v, escritas %v", p, f.writes)
	}
	if len(p.Devices) != 2 || p.Devices[0].Status != StatusAssociation || p.Devices[1].Status != StatusAssociated {
		t.Fatalf("linhas %+v", p.Devices)
	}
	// Sem a conferência, ou com a de outro estado, nada sai.
	for _, hash := range []string{"", "abc"} {
		if _, err = s.Associate(ctx, "bp1", []string{"d1", "d2"}, "add", hash, true, "ana"); !errors.Is(err, ErrConflict) {
			t.Fatalf("hash %q: %v", hash, err)
		}
	}
	if len(f.writes) != 0 {
		t.Fatalf("escritas %v", f.writes)
	}
	r, err := s.Associate(ctx, "bp1", []string{"d1", "d2"}, "add", p.Hash, true, "ana")
	if err != nil || !r.Executed {
		t.Fatalf("%+v %v", r, err)
	}
	if !slices.Equal(f.members["bp1/orgDevices"], []string{"org2", "org1"}) {
		t.Fatalf("na Apple: %v", f.members["bp1/orgDevices"]) // só quem faltava foi mandado
	}
	if a := repo.lastAudit(t); a.HTTPStatus != 204 || a.Result != "acknowledged" || a.Target != "bp1" || !slices.Equal(a.To, []string{"org1"}) {
		t.Fatalf("auditoria %+v", a)
	}
	// A conferência antiga não vale de novo: o estado mudou.
	if _, err = s.Associate(ctx, "bp1", []string{"d1", "d2"}, "add", p.Hash, true, "ana"); !errors.Is(err, ErrConflict) {
		t.Fatalf("repetida: %v", err)
	}
	// Remover é a mesma conferência ao contrário, e não mexe nos outros.
	if p, err = s.Associate(ctx, "bp1", []string{"d1"}, "remove", "", false, "ana"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Associate(ctx, "bp1", []string{"d1"}, "remove", p.Hash, true, "ana"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.members["bp1/orgDevices"], []string{"org2"}) || repo.lastAudit(t).Operation != "blueprint_devices_remove" {
		t.Fatalf("na Apple: %v; auditoria %+v", f.members["bp1/orgDevices"], repo.lastAudit(t))
	}
	if repo.queued != 2 {
		t.Fatalf("sincronizações pedidas: %d", repo.queued)
	}
}

func TestAssociateRecusaSemEscrever(t *testing.T) {
	muitos := make([]string, 101)
	for i := range muitos {
		muitos[i] = fmt.Sprint("d", i)
	}
	for nome, c := range map[string]struct {
		bp, mode string
		ids      []string
		arruma   func(*blueprintRepo, *fakeApple)
		quer     error
		texto    string
	}{
		"Blueprint inválido":      {bp: "../x", ids: []string{"d1"}, texto: "informe Blueprint"},
		"sem dispositivo":         {texto: "1 a 100"},
		"mais de cem":             {ids: muitos, texto: "1 a 100"},
		"modo inventado":          {mode: "swap", ids: []string{"d1"}, texto: "add/remove"},
		"integração desligada":    {ids: []string{"d1"}, arruma: func(r *blueprintRepo, _ *fakeApple) { r.c.Enabled = false; r.c.Revision++ }, quer: ErrDisabled},
		"somente leitura":         {ids: []string{"d1"}, arruma: func(r *blueprintRepo, _ *fakeApple) { r.c.ReadOnly = true }, quer: ErrReadOnly},
		"Blueprint não liberado":  {bp: "bp2", ids: []string{"d1"}, quer: ErrForbidden},
		"repetido":                {ids: []string{"d1", "d1"}, texto: "repetido"},
		"desconhecido":            {ids: []string{"nada"}, texto: "sem organização"},
		"só no MDM":               {ids: []string{"sem-org"}, texto: "sem organização"},
		"identidade em conflito":  {ids: []string{"conflito"}, texto: "conflito de identidade"},
		"vínculo não confirmado":  {ids: []string{"nao-confirmado"}, texto: "confirme o vínculo"},
		"configuração sem tipo":   {ids: []string{"d1"}, arruma: func(_ *blueprintRepo, f *fakeApple) { f.members["bp1/configurations"] = []string{"cfg9"} }, texto: "desconhecida"},
		"outra política na outra": {ids: []string{"d1"}, arruma: outraPolitica("cfg2"), texto: "conflito entre configurações"},
		"a outra sem tipo":        {ids: []string{"d1"}, arruma: outraPolitica("cfg9"), texto: "conflito entre configurações"},
		"Apple fora do ar":        {ids: []string{"d1"}, arruma: func(_ *blueprintRepo, f *fakeApple) { f.fail = respond(403) }, texto: "403"},
	} {
		t.Run(nome, func(t *testing.T) {
			s, repo, f := blueprintService(t)
			if c.arruma != nil {
				c.arruma(repo, f)
			}
			if c.bp == "" {
				c.bp = "bp1"
			}
			if c.mode == "" {
				c.mode = "add"
			}
			r, err := s.Associate(context.Background(), c.bp, c.ids, c.mode, "qualquer", true, "ana")
			if err == nil || c.quer != nil && !errors.Is(err, c.quer) || !strings.Contains(err.Error(), c.texto) {
				t.Fatalf("erro %v", err)
			}
			if r.Executed || len(f.writes) != 0 || repo.queued != 0 {
				t.Fatalf("%+v, escritas %v", r, f.writes)
			}
		})
	}
	// Sem conflito de verdade, a máquina em dois Blueprints passa: a mesma configuração nos dois,
	// ou configurações de tipos diferentes.
	for _, id := range []string{"cfg1", "cfg3"} {
		s, repo, f := blueprintService(t)
		outraPolitica(id)(repo, f)
		if _, err := s.Associate(context.Background(), "bp1", []string{"d1"}, "add", "", false, "ana"); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

// outraPolitica põe o org1 também no bp2, com esta configuração.
func outraPolitica(config string) func(*blueprintRepo, *fakeApple) {
	return func(_ *blueprintRepo, f *fakeApple) {
		f.members["bp2/orgDevices"] = []string{"org1"}
		f.members["bp2/configurations"] = []string{config}
	}
}

// A conferência pode ser feita em modo somente leitura; a execução, não. E um resultado
// incerto não é repetido sozinho nem dado como feito.
func TestAssociateLeituraEResultadoIncerto(t *testing.T) {
	ctx := context.Background()
	s, repo, f := blueprintService(t)
	repo.c.ReadOnly = true
	p, err := s.Associate(ctx, "bp1", []string{"d1"}, "add", "", false, "ana")
	if err != nil || p.Hash == "" {
		t.Fatalf("%+v %v", p, err)
	}
	repo.c.ReadOnly = false
	f.fail = respondWrites(503)
	r, err := s.Associate(ctx, "bp1", []string{"d1"}, "add", p.Hash, true, "ana")
	var ae *APIError
	if !errors.As(err, &ae) || !ae.Uncertain || r.Executed || len(f.writes) != 1 || repo.queued != 0 {
		t.Fatalf("%+v %v, escritas %v", r, err, f.writes)
	}
	if a := repo.lastAudit(t); a.HTTPStatus != 503 || !strings.Contains(a.Result, "não confirmado") {
		t.Fatalf("auditoria %+v", a)
	}
}

// Os identificadores vão para o endereço da Apple: nenhum caminho aceita um que saia dele.
func TestIdentificadorInvalidoNaoViraPedido(t *testing.T) {
	ctx := context.Background()
	f := newFakeApple()
	pedidos := 0
	c := mockClient(t, func(w http.ResponseWriter, r *http.Request) { pedidos++; f.serve(w, r) }, nil)
	for _, id := range []string{"", "../orgDevices", "a/b", "a?b=c", "a..b", "a b", strings.Repeat("a", 257)} {
		_, e1 := c.Device(ctx, id)
		_, e2 := c.Details(ctx, id)
		_, e3 := c.Warranty(ctx, id)
		_, e4 := c.Blueprint(ctx, id)
		_, e5 := c.Configuration(ctx, id)
		_, e6 := c.BlueprintMembers(ctx, id, "orgDevices")
		e7 := c.UpdateBlueprint(ctx, id, "x", "")
		e8 := c.AssociateDevices(ctx, id, []string{"org1"})
		e9 := c.RemoveDevices(ctx, "bp1", []string{id})
		e10 := c.AssociateConfigurations(ctx, "bp1", []string{id})
		for i, err := range []error{e1, e2, e3, e4, e5, e6, e7, e8, e9, e10} {
			if err == nil {
				t.Errorf("%q aceito na chamada %d", id, i+1)
			}
		}
	}
	if _, err := c.BlueprintMembers(ctx, "bp1", "users"); err == nil {
		t.Error("relacionamento fora da lista aceito")
	}
	if err := c.AssociateDevices(ctx, "bp1", nil); err == nil {
		t.Error("lista vazia aceita")
	}
	if pedidos != 0 {
		t.Fatalf("%d pedidos saíram", pedidos)
	}
}
