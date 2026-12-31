package api_test

import (
	"fmt"
	"html"
	"net/http"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/qr"
	"github.com/tasantiago/patchd/internal/store"
)

func qrDe(t *testing.T, texto string) string {
	t.Helper()
	c, err := qr.Encode([]byte(texto))
	if err != nil {
		t.Fatal(err)
	}
	return c.SVG("QR da página do computador")
}

func TestEtiquetas(t *testing.T) {
	ctx := t.Context()
	h, st, _ := ambientePaginas(t)
	poe := func(id, nome string) {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id + nome, OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: nome}}); err != nil {
			t.Fatal(err)
		}
	}
	poe(maqWin, "SALA-900002")
	poe(maqDiag, "SALA-900001")
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: "PREDIO B", Room: "SALA 9"}, {Tombo: "900002", Building: "ANEXO <A>", Room: "SALA 1"}}, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	ver := func(u string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessaoTeste, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	b := ver("/painel/etiquetas?id=" + maqWin)
	if strings.Count(b, `class="etiqueta"`) != 1 || !strings.Contains(b, "<b>SALA-900002</b>Tombo 900002<br>") || !strings.Contains(b, "Anexo &lt;a&gt;") ||
		!strings.Contains(b, qrDe(t, "http://example.com/painel/maquinas/"+maqWin)) || !strings.Contains(b, "PATCHD_PUBLIC_URL") {
		t.Errorf("uma etiqueta:\n%s", b)
	}
	// Na ordem de andar (prédio e sala), e não na do nome.
	b = ver("/painel/etiquetas?q=SALA-9")
	if i, j := strings.Index(b, "<b>SALA-900002</b>"), strings.Index(b, "<b>SALA-900001</b>"); i < 0 || j < i {
		t.Errorf("ordem: %d %d", i, j)
	}
	if b := ver("/painel/etiquetas?q=nada-disso"); !strings.Contains(b, "Nenhum computador com este filtro") {
		t.Error("vazio")
	}
	if r := pagina(h, "GET", "/painel/etiquetas?id=nao-existe", sessaoTeste, nil); r.Code != http.StatusNotFound {
		t.Errorf("não existe: %d", r.Code)
	}
	if b := ver("/painel/maquinas/" + maqWin); !strings.Contains(b, `href="/painel/etiquetas?id=`+maqWin+`"`) {
		t.Error("sem o botão na página do computador")
	}
	if b := html.UnescapeString(ver("/painel/inventario?q=SALA-9&predio=PREDIO+B")); !strings.Contains(b, `href="/painel/etiquetas?predio=PREDIO+B&q=SALA-9"`) {
		t.Error("o Inventário leva o filtro")
	}
}

func TestEtiquetasEnderecoEPaginas(t *testing.T) {
	ctx := t.Context()
	h, st, _ := ambientePaginas(t, api.WithPublicURL("https://patchd.exemplo.local:8443/"))
	for i := range 250 {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		credencialDe(t, st, id)
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: fmt.Sprintf("LOTE-%03d", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	b := pagina(h, "GET", "/painel/etiquetas?q=LOTE-", sessaoTeste, nil).Body.String()
	if strings.Count(b, `class="etiqueta"`) != 240 || !strings.Contains(b, "1–240 de 250") || !strings.Contains(b, "10 folha(s)") || strings.Contains(b, "PATCHD_PUBLIC_URL") ||
		!strings.Contains(b, qrDe(t, "https://patchd.exemplo.local:8443/painel/maquinas/00000000-0000-4000-8000-000000000000")) {
		t.Errorf("primeira página: %d", strings.Count(b, `class="etiqueta"`))
	}
	b = pagina(h, "GET", "/painel/etiquetas?q=LOTE-&pagina=99", sessaoTeste, nil).Body.String()
	if strings.Count(b, `class="etiqueta"`) != 10 || !strings.Contains(b, "<b>LOTE-249</b>") {
		t.Error("a última página")
	}
}

func TestEtiquetasComEnderecoLongo(t *testing.T) {
	h, _, _ := ambientePaginas(t, api.WithPublicURL("https://"+strings.Repeat("predio-teste.", 16)+"exemplo.local"))
	r := pagina(h, "GET", "/painel/etiquetas", sessaoAdmin, nil)
	if b := r.Body.String(); r.Code != 200 || !strings.Contains(b, "não cabe no QR Code") || strings.Contains(b, `class="etiquetas"`) || !strings.Contains(b, `href="/painel/inventario">Voltar`) {
		t.Errorf("etiquetas com endereço longo: HTTP %d, faltou orientação ou saiu uma folha parcial", r.Code)
	}
}
