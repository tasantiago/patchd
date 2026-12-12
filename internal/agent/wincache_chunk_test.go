package agent

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/wucache"
)

// Várias atualizações juntas (uma máquina atrasada) passam de 64 arquivos: o agente pede
// ao servidor em partes de até 64 (o limite dele por pedido), em vez de desistir do job
// inteiro, e cada endereço recebe o arquivo certo.
func TestCacheDoWindowsEmPartes(t *testing.T) {
	const total = 150
	conteudo := func(k string) string { return "pacote " + k }
	var pedidos, maior atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == protocol.WinCachePath:
			zr, err := gzip.NewReader(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			var req protocol.WinCacheRequest
			_ = json.NewDecoder(zr).Decode(&req)
			pedidos.Add(1)
			if n := int32(len(req.URLs)); n > maior.Load() {
				maior.Store(n)
			}
			if len(req.URLs) == 0 || len(req.URLs) > wucache.MaxURLs { // como o servidor de verdade
				http.Error(w, `{"error":"invalid"}`, http.StatusBadRequest)
				return
			}
			resp := protocol.WinCacheResponse{}
			for _, u := range req.URLs {
				i := strings.TrimPrefix(u, "http://download.windowsupdate.com/c/msdownload/kb")
				k := fmt.Sprintf("%016x-kb%s.msu", 1, strings.TrimSuffix(i, ".msu"))
				c := conteudo(k)
				sum := sha256.Sum256([]byte(c))
				resp.Files = append(resp.Files, protocol.WinCacheFile{URL: u, Key: k, State: wucache.StateReady,
					Size: int64(len(c)), Done: int64(len(c)), SHA256: hex.EncodeToString(sum[:])})
			}
			_ = json.NewEncoder(w).Encode(resp)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, protocol.WinCachePath+"/"):
			k := strings.TrimPrefix(r.URL.Path, protocol.WinCachePath+"/")
			http.ServeContent(w, r, k, time.Time{}, strings.NewReader(conteudo(k)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var urls []string
	for i := range total {
		urls = append(urls, fmt.Sprintf("http://download.windowsupdate.com/c/msdownload/kb%07d.msu", 5070000+i))
	}
	f := WinCacheFetcher{Client: NewClient(srv.URL, "cred", "teste"), Dir: t.TempDir(), Poll: 1}
	got, err := f.Fetch(context.Background(), urls)
	if err != nil {
		t.Fatalf("%d arquivos: %v", total, err)
	}
	if pedidos.Load() != 3 || maior.Load() != wucache.MaxURLs {
		t.Errorf("pedidos: %d (maior com %d endereços); quer 3, de até %d", pedidos.Load(), maior.Load(), wucache.MaxURLs)
	}
	if len(got) != total {
		t.Fatalf("arquivos entregues: %d", len(got))
	}
	for i, u := range urls {
		b, err := os.ReadFile(got[u])
		want := fmt.Sprintf("kb%07d", 5070000+i)
		if err != nil || !strings.HasSuffix(string(b), want+".msu") {
			t.Fatalf("%s recebeu %q (%v)", u, b, err)
		}
	}

	// O teto do job continua: acima dele, recusa sem perguntar ao servidor.
	pedidos.Store(0)
	muitos := make([]string, winCacheMaxFiles+1)
	for i := range muitos {
		muitos[i] = fmt.Sprintf("http://download.windowsupdate.com/c/msdownload/x%d.msu", i)
	}
	if _, err := f.Fetch(context.Background(), muitos); err == nil || pedidos.Load() != 0 {
		t.Errorf("acima do teto: %v, %d pedidos", err, pedidos.Load())
	}
}
