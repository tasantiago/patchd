package api

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// A consulta do provisionamento em JSON, com a sessão do painel (docs/openapi-provisionamento.json). Só leitura: criar a ficha, autorizar a formatação e gerar o pen
// drive continuam no painel, onde a pessoa vê as conferências antes de confirmar.

type (
	apiPlatform struct {
		Product   string   `json:"produto"`
		Label     string   `json:"nome"`
		Installer string   `json:"instalador"`
		System    string   `json:"sistema"`
		Since     string   `json:"desde,omitempty"` // a versão mais antiga que o instalador sabe fazer
		StickMade bool     `json:"gera_pendrive"`
		Images    []apiImg `json:"imagens"`
	}
	apiImg struct {
		ID       int64  `json:"id"`
		Name     string `json:"nome"`
		Version  string `json:"versao,omitempty"`
		Edition  string `json:"edicao,omitempty"`
		Arch     string `json:"arquitetura"`
		Revision int    `json:"revisao"`
		Active   bool   `json:"em_uso"`
		State    string `json:"estado"` // provada ou experimental
		Proven   int    `json:"computadores_entregues"`
	}
	apiOrder struct {
		ID            int64      `json:"id"`
		State         string     `json:"estado"`
		StateLabel    string     `json:"estado_nome"`
		Hostname      string     `json:"nome_na_rede"`
		Tombo         string     `json:"tombo,omitempty"`
		Serial        string     `json:"serie,omitempty"`
		Ticket        string     `json:"chamado,omitempty"`
		ImageID       int64      `json:"imagem_id"`
		Image         string     `json:"imagem"`
		ImageRevision int        `json:"imagem_revisao,omitempty"` // a autorizada
		CreatedAt     time.Time  `json:"criada_em"`
		UpdatedAt     time.Time  `json:"alterada_em"`
		AuthorizedAt  *time.Time `json:"autorizada_em,omitempty"`
		ExpiresAt     *time.Time `json:"autorizacao_vence_em,omitempty"`
		Stage         string     `json:"etapa,omitempty"` // o último sinal do pen drive
		StageAt       *time.Time `json:"etapa_em,omitempty"`
		InstalledAt   *time.Time `json:"instalada_em,omitempty"`
		ClosedAt      *time.Time `json:"encerrada_em,omitempty"`
		OldMachine    string     `json:"computador_antes,omitempty"`
		NewMachine    string     `json:"computador_depois,omitempty"`
	}
	apiOrderFull struct {
		apiOrder
		Events []apiEvent `json:"historia"`
	}
	apiEvent struct {
		At     time.Time `json:"em"`
		Kind   string    `json:"tipo"`
		Detail string    `json:"detalhe,omitempty"`
		By     string    `json:"por,omitempty"`
	}
	apiPreview struct {
		ImageRevision int       `json:"imagem_revisao"`
		Wipe          bool      `json:"apaga_sem_perguntar"`
		Starts        bool      `json:"comecaria_agora"`
		Why           string    `json:"motivo"`
		Problem       string    `json:"problema,omitempty"` // por que o pen drive não sai
		Steps         []apiStep `json:"passos"`
		Files         []string  `json:"arquivos"`
	}
	apiStep struct {
		What   string `json:"o_que"`
		Detail string `json:"detalhe"`
	}
)

func apiOrderOf(o provision.Order) apiOrder {
	return apiOrder{ID: o.ID, State: o.State, StateLabel: provision.StateLabel(o.State), Hostname: o.Hostname, Tombo: o.Tombo, Serial: o.Serial, Ticket: o.Ticket, ImageID: o.ImageID,
		Image: o.ImageName, ImageRevision: o.ImageRevision, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt, AuthorizedAt: o.AuthorizedAt, ExpiresAt: o.ExpiresAt, Stage: o.Stage,
		StageAt: o.StageAt, InstalledAt: o.InstalledAt, ClosedAt: o.ClosedAt, OldMachine: o.MachineID, NewMachine: o.NewMachineID}
}

// provisionPlatformsJSON: GET /api/v1/provision/platforms: o que se sabe instalar, e as imagens cadastradas de cada um.
func (a *api) provisionPlatformsJSON(w http.ResponseWriter, r *http.Request) {
	images, err := a.store.ProvisionImages(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	system := func(kind string) string { return cmp.Or(installers[kind].goos, provision.Linux) }
	out := make([]apiPlatform, 0, len(provision.Products)+1)
	at := map[string]int{}
	for _, p := range provision.Products {
		_, ours := installers[p.Kind]
		at[p.ID] = len(out)
		out = append(out, apiPlatform{p.ID, p.Label, p.Kind, system(p.Kind), p.Since, ours, []apiImg{}})
	}
	for _, i := range images {
		n, ok := at[i.Product]
		if !ok { // as de antes do catálogo
			n = len(out)
			at[i.Product] = n
			out = append(out, apiPlatform{i.Product, "Sem o sistema no cadastro", "", "", "", false, []apiImg{}})
		}
		state := "experimental"
		if i.Proven > 0 {
			state = "provada"
		}
		out[n].Images = append(out[n].Images, apiImg{i.ID, i.Name, i.Version, i.Edition, i.Arch, i.Revision, i.Active, state, i.Proven})
	}
	writeJSON(w, http.StatusOK, out)
}

// provisionOrdersJSON: GET /api/v1/provision/orders (abertas; todas=sim, com as encerradas; desde, limite).
func (a *api) provisionOrdersJSON(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.ProvisionFilter{Open: q.Get("todas") != "sim", Limit: 200}
	if s := q.Get("desde"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "desde é uma data como 2026-12-29T09:00:00Z")
			return
		}
		f.Since = t
	}
	if s := q.Get("limite"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 1000 {
			writeError(w, http.StatusBadRequest, "bad_request", "limite vai de 1 a 1000")
			return
		}
		f.Limit = n
	}
	l, err := a.store.ProvisionOrders(r.Context(), f)
	if err != nil {
		a.internalError(w, r, "ler as fichas", err)
		return
	}
	out := make([]apiOrder, 0, len(l))
	for _, o := range l {
		out = append(out, apiOrderOf(o))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *api) orderJSON(w http.ResponseWriter, r *http.Request) (provision.Order, bool) {
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if n > 0 {
		l, err := a.store.ProvisionOrders(r.Context(), store.ProvisionFilter{ID: n})
		if err != nil {
			a.internalError(w, r, "ler a ficha", err)
			return provision.Order{}, false
		}
		if len(l) == 1 {
			return l[0], true
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "não há ficha com este número")
	return provision.Order{}, false
}

// provisionOrderJSON: GET /api/v1/provision/orders/{id}, com a história.
func (a *api) provisionOrderJSON(w http.ResponseWriter, r *http.Request) {
	o, ok := a.orderJSON(w, r)
	if !ok {
		return
	}
	events, err := a.store.ProvisionEvents(r.Context(), o.ID)
	if err != nil {
		a.internalError(w, r, "ler a história da ficha", err)
		return
	}
	out := apiOrderFull{apiOrderOf(o), make([]apiEvent, 0, len(events))}
	for _, e := range events {
		out.Events = append(out.Events, apiEvent{e.At, e.Kind, e.Detail, e.By})
	}
	slices.SortStableFunc(out.Events, func(x, y apiEvent) int { return x.At.Compare(y.At) })
	writeJSON(w, http.StatusOK, out)
}

// provisionPreviewJSON: GET /api/v1/provision/orders/{id}/preview (disco=apagar), a simulação do painel. Vale para qualquer perfil, e por isso os arquivos vão
// só pelo nome.
func (a *api) provisionPreviewJSON(w http.ResponseWriter, r *http.Request) {
	o, ok := a.orderJSON(w, r)
	if !ok {
		return
	}
	p, _, err := a.preview(r.Context(), o, r.URL.Query().Get("disco") == "apagar")
	if err != nil {
		a.internalError(w, r, "ler a imagem", err)
		return
	}
	out := apiPreview{ImageRevision: p.Revision, Wipe: p.Wipe, Starts: p.NowOK, Why: p.Now, Problem: p.Problem, Steps: []apiStep{}, Files: []string{}}
	for _, s := range p.Steps {
		out.Steps = append(out.Steps, apiStep(s))
	}
	for _, f := range p.Files {
		out.Files = append(out.Files, f[0])
	}
	writeJSON(w, http.StatusOK, out)
}
