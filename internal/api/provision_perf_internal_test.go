package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// TestProvisionamentoComOParqueInteiro (PATCHD_PROVISION_PERF=1 e o PostgreSQL de teste): as páginas e as ações do provisionamento com 3.500 computadores,
// 3.000 fichas antigas, 2.000 formatações sem ficha e lotes de 200. Mostra quanto cada uma leva, e falha acima de 3 s.
func TestProvisionamentoComOParqueInteiro(t *testing.T) {
	if os.Getenv("PATCHD_PROVISION_PERF") != "1" {
		t.Skip("defina PATCHD_PROVISION_PERF=1 (e PATCHD_TEST_DATABASE_URL)")
	}
	st, pool := shieldPG(t)
	ctx, now := context.Background(), time.Now().UTC()
	const machines = 3500
	var software []protocol.Software
	for i := range 120 {
		software = append(software, protocol.Software{Name: fmt.Sprintf("Programa de exemplo %03d", i), Version: "1.2.3", Publisher: "Fabricante", Scope: "machine", Source: "registry"})
	}
	var assets []store.AssetLocation
	for g := range machines + 500 {
		tombo := strconv.Itoa(41000 + g)
		assets = append(assets, store.AssetLocation{Tombo: tombo, Building: fmt.Sprintf("PREDIO %02d", g%40), Room: fmt.Sprintf("SALA %03d", g%300), Unit: fmt.Sprintf("SETOR %03d", g%150)})
		if g >= machines {
			continue
		}
		if _, err := st.SaveInventory(ctx, "pc-"+strconv.Itoa(g), protocol.InventoryReport{SchemaVersion: 1, Hash: tombo, OS: protocol.OSInfo{Family: "windows", Name: "Windows 10 Pro", Version: "22H2", Hostname: "PC-0" + tombo},
			Hardware: &protocol.Hardware{Manufacturer: "Fabricante", Model: "Modelo 1", SerialNumber: "SN" + tombo}, Software: software}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ReplaceAssetLocations(ctx, assets, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	image, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "Windows 11 Pro 25H2", OS: provision.Windows, Kind: provision.KindWindows, Edition: "Windows 11 Pro", Arch: "amd64", Active: true, UpdatedAt: now, UpdatedBy: "t"})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO provision_orders (state, tombo, serial, machine_id, image_id, image_name, hostname, building, unit, created_at, created_by, updated_at, authorized_by, installed_at, new_machine_id, closed_at, closed_by)
		 SELECT 'entregue', (41000 + g % 3500)::text, 'SN' || (41000 + g % 3500), 'pc-' || g % 3500, ` + strconv.FormatInt(image, 10) + `, 'Windows 11 Pro 25H2', 'PC-0' || (41000 + g % 3500), 'PREDIO 01', 'SETOR 001',
		        now() - g * interval '1 hour', 't', now() - g * interval '1 hour', 't', now() - g * interval '1 hour', 'pc-' || g % 3500, now() - g * interval '1 hour', 't' FROM generate_series(1, 3000) g`,
		`INSERT INTO provision_events (order_id, at, kind, detail, by) SELECT o.id, o.created_at, 'criada', '', 't' FROM provision_orders o, generate_series(1, 5)`,
		`INSERT INTO identity_links (machine_id, related_machine_id, relation, created_at) SELECT 'pc-' || g, 'pc-' || g + 1, '` + identity.RelationSameHardware + `', now() - (g + 9000) * interval '1 hour' FROM generate_series(1000, 2999) g`,
		`ANALYZE`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	const session = panel.SessionPrefix + "sessao-de-teste-do-parque-inteiro"
	if err := st.CreatePanelSession(ctx, identity.Hash(session), panel.Session{Username: "ti", Role: panel.RoleAdmin, Source: panel.SourceLocal, CreatedAt: now, ExpiresAt: now.Add(time.Hour), LastSeenAt: now}); err != nil {
		t.Fatal(err)
	}
	h := New(st, slog.New(slog.DiscardHandler))
	do := func(label, method, path string, form url.Values) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: session})
		w, t0 := httptest.NewRecorder(), time.Now()
		h.ServeHTTP(w, r)
		took := time.Since(t0)
		t.Logf("%-34s %8s  %d  %d KB", label, took.Round(time.Millisecond), w.Code, w.Body.Len()/1024)
		if w.Code != http.StatusOK && w.Code != http.StatusSeeOther {
			t.Errorf("%s: %d %.300s", label, w.Code, w.Body)
		}
		if took > 3*time.Second {
			t.Errorf("%s: levou %s", label, took)
		}
		return w.Body.String()
	}
	const root = "/painel/provisionamento"
	do("a ajuda (o primeiro acesso)", "GET", "/painel/ajuda", nil)
	do("a lista", "GET", root, nil)
	do("procurar pelo tombo", "GET", root+"/nova?q=44499", nil)
	do("preparar um do parque", "GET", root+"/nova?maquina=pc-3400", nil)
	var list strings.Builder
	list.WriteString("Tombo;Série\n")
	for g := range provision.MaxBatch {
		fmt.Fprintf(&list, "%d;NOVO%d\n", 41000+machines+g, g)
	}
	batch := url.Values{"lista": {list.String()}, "imagem": {strconv.FormatInt(image, 10)}}
	do("lote: conferir 200", "POST", root+"/lote", batch)
	batch.Set("acao", "criar")
	do("lote: abrir 200", "POST", root+"/lote", batch)
	page := do("autorizar vários: a página", "GET", root+"/autorizar", nil)
	ids := regexp.MustCompile(`name="ficha" value="([0-9]+:[0-9]+)"`).FindAllStringSubmatch(page, -1)
	if len(ids) != provision.MaxBatch {
		t.Fatalf("prontas para autorizar: %d", len(ids))
	}
	form := url.Values{"prazo": {"3"}, "quantos": {strconv.Itoa(len(ids))}}
	for _, m := range ids {
		form.Add("ficha", m[1])
	}
	do("autorizar 200", "POST", root+"/autorizar", form)
	do("uma ficha", "GET", root+"/3001", nil)
	do("um pen drive para vários", "GET", root+"/pendrive", nil)
	do("a bancada", "GET", root+"/bancada", nil)
	do("as etiquetas", "GET", root+"/etiquetas", nil)
	if b := do("o histórico", "GET", root+"/historico", nil); !strings.Contains(b, "5000 formatações") {
		t.Error("o histórico não tem as 5.000")
	}
	do("os resultados por modelo", "GET", root+"/resultados", nil)
	do("a planilha do histórico", "GET", root+"/historico.csv", nil)
	// Cada inventário confere se o computador é o de alguma ficha: com 200 abertas, isso não pode pesar no parque inteiro.
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: time.Now}
	t0 := time.Now()
	for g := range 500 {
		a.noteArrival(ctx, "pc-"+strconv.Itoa(g), "SN"+strconv.Itoa(41000+g), "PC-0"+strconv.Itoa(41000+g))
	}
	if each := time.Since(t0) / 500; each > 20*time.Millisecond {
		t.Errorf("conferir a chegada em cada inventário: %s", each)
	} else {
		t.Logf("conferir a chegada em cada inventário: %s", each.Round(time.Microsecond))
	}
}
