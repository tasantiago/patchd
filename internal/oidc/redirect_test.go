package oidc

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// O cliente do provedor recusa o redirecionamento de https para http (o segredo do cliente iria
// junto, em texto claro); de http para https e dentro do https, segue.
func TestRedirecionamentoDoProvedorSemRebaixar(t *testing.T) {
	p, err := New(Config{Issuer: "https://sso.exemplo.local/realms/patchd", ClientID: "patchd", ClientSecret: "segredo",
		RedirectURL: "https://patchd.exemplo.local/painel/oidc/retorno", RolesClaim: "realm_access.roles", AdminRole: "patchd-admin"}, nil)
	if err != nil {
		t.Fatalf("configuração de teste recusada: %v", err)
	}
	chk := p.http.CheckRedirect
	if chk == nil {
		t.Fatal("sem conferência de redirecionamento")
	}
	via := []*http.Request{httptest.NewRequest("POST", "https://sso.exemplo.local/token", nil)}
	if chk(httptest.NewRequest("POST", "http://sso.exemplo.local/token", nil), via) == nil {
		t.Error("https → http aceito")
	}
	if err := chk(httptest.NewRequest("POST", "https://sso.exemplo.local/outro", nil), via); err != nil {
		t.Errorf("https → https recusado: %v", err)
	}
	if err := chk(httptest.NewRequest("GET", "https://sso.exemplo.local/x", nil), []*http.Request{httptest.NewRequest("GET", "http://127.0.0.1/x", nil)}); err != nil {
		t.Errorf("http → https recusado: %v", err)
	}
	// O cliente de quem chama, com a conferência dele, fica como está.
	own := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	p2, _ := New(p.cfg, &http.Client{CheckRedirect: own})
	if p2.http.CheckRedirect == nil {
		t.Error("perdeu a conferência de quem chamou")
	}
}
