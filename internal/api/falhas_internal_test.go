package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// lojaCortada: o banco cai no meio da lista de itens da pergunta e na leitura do histórico.
type lojaCortada struct {
	*store.Memory
	falha error
}

func (l lojaCortada) EachQuestionItem(_ context.Context, _ int64, fn func(store.QuestionItem) error) error {
	for range 2000 { // o bastante para o começo já ter saído
		if err := fn(store.QuestionItem{MachineID: "m1", Name: strings.Repeat("x", 80)}); err != nil {
			return err
		}
	}
	return l.falha
}

func (l lojaCortada) MachineMergeMembers(context.Context, string) ([]store.MachineMerge, error) {
	return []store.MachineMerge{{SourceID: "m1", TargetID: "m1"}}, nil
}

func (l lojaCortada) MachineReportByID(context.Context, string, string, int64) (json.RawMessage, error) {
	return nil, l.falha
}

// O CSV que não chegou ao fim não pode parecer inteiro: a conexão cai, e o navegador acusa.
func TestCSVCortadoNaoPareceInteiro(t *testing.T) {
	for _, falha := range []error{nil, errors.New("o banco caiu")} {
		a := &api{store: lojaCortada{store.NewMemory(), falha}, logger: slog.New(slog.DiscardHandler), now: time.Now}
		srv := httptest.NewServer(withRecover(a.logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a.questionListCSV(w, r, panel.Session{}, store.Question{ID: 1, Sensor: jobs.SensorShares}, nil, nil)
		})))
		r, err := http.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		srv.Close()
		if (err != nil) != (falha != nil) || len(b) == 0 {
			t.Errorf("falha %v: leu %d bytes, erro %v", falha, len(b), err)
		}
	}
}

// O erro do banco no histórico não vira "não existe".
func TestHistoricoComOBancoFora(t *testing.T) {
	for falha, quer := range map[error]int{store.ErrNoMachine: http.StatusNotFound, errors.New("o banco caiu"): http.StatusInternalServerError} {
		a := &api{store: lojaCortada{store.NewMemory(), falha}, logger: slog.New(slog.DiscardHandler), now: time.Now}
		r := httptest.NewRequest("GET", "/painel/maquinas/m1/historico/inventario/7?registro=m1", nil)
		r.SetPathValue("id", "m1")
		r.SetPathValue("kind", "inventario")
		r.SetPathValue("report", "7")
		w := httptest.NewRecorder()
		if a.mergedHistoryReport(w, r, panel.Session{}); w.Code != quer {
			t.Errorf("%v: %d", falha, w.Code)
		}
	}
}
