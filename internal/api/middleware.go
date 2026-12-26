package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

type ctxKey int

const requestIDKey ctxKey = 0

// requestIDPattern: IDs vindos do cliente só são aceitos neste formato (evita lixo no log).
var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// RequestID devolve o ID da requisição guardado no contexto.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// withRequestID usa o X-Request-ID do cliente (se válido) ou gera um, devolve-o na
// resposta e o coloca no contexto: é o que casa o log do agente com o do servidor.
func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if !requestIDPattern.MatchString(id) {
			id = newRequestID()
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// maxLocation: o maior endereço de volta. Um cabeçalho muito maior o navegador recusa, e a página não abre: acontecia quando o que se digitou
// (ou o motivo do erro, que o repete) voltava inteiro (docs/seguranca-owasp.md, W30).
const maxLocation = 8 << 10

// shortLocation corta os textos longos do endereço de volta; se nem assim couber, sobra a página, sem eles.
func shortLocation(l string) string {
	path, _, _ := strings.Cut(l, "?")
	u, err := url.Parse(l)
	if err != nil || len(path) > maxLocation {
		return "/painel/"
	}
	q := u.Query()
	for _, list := range q {
		for i, v := range list {
			list[i] = texto.Clip(v, 300)
		}
	}
	u.RawQuery = q.Encode()
	if s := u.String(); len(s) <= maxLocation {
		return s
	}
	return path
}

// statusRecorder guarda o status e os bytes escritos, para o log de acesso.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	if l := s.Header().Get("Location"); len(l) > maxLocation {
		s.Header().Set("Location", shortLocation(l))
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// Unwrap deixa o http.ResponseController (prazo de escrita dos downloads grandes, Aula
// 6.6) alcançar a conexão por baixo do registro.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// withAccessLog registra cada requisição: método, caminho, status, tamanho, duração e ID.
// observe (pode ser nil) recebe a requisição já atendida: as métricas (Aula 10.2) leem a
// rota que o ServeMux casou (r.Pattern).
func withAccessLog(logger *slog.Logger, observe func(*http.Request, int, time.Duration), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		if observe != nil {
			observe(r, rec.status, time.Since(start))
		}
		level := slog.LevelInfo
		if quietPath(r.URL.Path) && rec.status < 400 {
			// O canal em tempo real: cada agente refaz o pedido a cada 45 s, e uma linha por
			// pedido que deu certo seria a maior parte do log (2.000 máquinas: ~44 linhas por
			// segundo, perto de 4 milhões por dia, para dizer "nada de novo"). Fica no nível
			// debug; os erros continuam no info, e as métricas contam todos.
			level = slog.LevelDebug
		}
		if !logger.Enabled(r.Context(), level) {
			return
		}
		logger.Log(r.Context(), level, "requisição",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"request_bytes", r.ContentLength,
			"bytes", rec.bytes,
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", RequestID(r.Context()),
			"remote", r.RemoteAddr,
		)
	})
}

// quietPath: as rotas de rotina cujo acesso bem-sucedido não vai ao log no nível info.
func quietPath(path string) bool { return path == protocol.ChannelPath }

// withRecover transforma um pânico no tratamento de uma requisição num 500 registrado,
// em vez de derrubar o servidor. http.ErrAbortHandler é o aborto intencional do net/http.
func withRecover(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			logger.Error("pânico ao tratar requisição",
				"panic", fmt.Sprint(v),
				"stack", string(debug.Stack()),
				"request_id", RequestID(r.Context()),
			)
			if isPanel(r) {
				panelError(w, RequestID(r.Context()))
				return
			}
			writeError(w, http.StatusInternalServerError, "internal", "erro interno do servidor")
		}()
		next.ServeHTTP(w, r)
	})
}
