package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// Inventário › Acesso remoto depois da saída do RustDesk: só a supervisão da Tela remota (as
// sessões, testadas em TestTelaRemotaSupervisao). Nenhuma menção ao RustDesk; quem só lê vê a
// explicação, e o admin, sem a Tela ligada, o caminho para ligar.
func TestAcessoRemotoDaFrota(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	leitura := pagina(h, "GET", "/painel/inventario/acesso-remoto", sessaoTeste, nil)
	admin := pagina(h, "GET", "/painel/inventario/acesso-remoto", sessaoAdmin, nil)
	if leitura.Code != http.StatusOK || admin.Code != http.StatusOK {
		t.Fatalf("códigos: %d %d", leitura.Code, admin.Code)
	}
	for _, b := range []string{leitura.Body.String(), admin.Body.String()} {
		if strings.Contains(strings.ToLower(b), "rustdesk") {
			t.Error("a página ainda fala do RustDesk")
		}
	}
	if b := leitura.Body.String(); !strings.Contains(b, "aparecem aqui para os administradores") || strings.Contains(b, "tela-sessoes") {
		t.Error("leitura: a explicação, sem a supervisão")
	}
	if b := admin.Body.String(); !strings.Contains(b, "tela-sessoes") || !strings.Contains(b, "A Tela remota está desligada") {
		t.Error("admin: a supervisão e o aviso de desligada")
	}
	// As rotas do RustDesk na página da máquina saíram.
	for _, p := range []string{"/painel/maquinas/60ef97e4-0001/acesso-remoto", "/painel/maquinas/60ef97e4-0001/acesso-remoto/senha", "/painel/maquinas/60ef97e4-0001/acesso-remoto/encerrar"} {
		if r := pagina(h, "POST", p, sessaoAdmin, nil); r.Code != http.StatusNotFound && r.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: %d (a rota do RustDesk ainda existe)", p, r.Code)
		}
	}
}
