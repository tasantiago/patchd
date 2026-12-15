package protocol

import (
	"strings"
	"testing"
	"time"
)

// O detalhe do vizinho (docs/vizinhos.md): só os textos conhecidos, curtos e sem controle; as
// portas estendidas valem; o vizinho sem detalhe (agente anterior) continua valendo.
func TestDetalheDoVizinho(t *testing.T) {
	base := Neighbor{IP: "192.0.2.10", MAC: "00:50:04:aa:bb:cc", Source: NeighborARP, SeenAt: time.Now(), Ports: []int{22, 80, 9100, 62078}}
	if err := base.Check(); err != nil {
		t.Fatalf("portas estendidas: %v", err)
	}
	ok := base
	ok.Detail = &NeighborDetail{Banners: map[string]string{"ssh": "SSH-2.0-OpenSSH_9.6p1 Ubuntu-3", "http": "3Com Wireless Access Point"},
		Services: []string{"_ipp._tcp", "_device-info._tcp"}, Model: "MacBookPro18,1", NetBIOS: "PC-EXEMPLO01"}
	if err := ok.Check(); err != nil {
		t.Fatalf("detalhe bom: %v", err)
	}
	for nome, d := range map[string]*NeighborDetail{
		"texto desconhecido":  {Banners: map[string]string{"ftp": "x"}},
		"texto vazio":         {Banners: map[string]string{"ssh": ""}},
		"texto com controle":  {Banners: map[string]string{"ssh": "a\x1b[31mb"}},
		"texto longo":         {Banners: map[string]string{"http": strings.Repeat("a", MaxNeighborBanner+1)}},
		"serviço mal formado": {Services: []string{"ipp"}},
		"serviços demais":     {Services: strings.Split(strings.Repeat("_a._tcp,", MaxNeighborServices+1)[:(MaxNeighborServices+1)*8-1], ",")},
		"modelo com controle": {Model: "Mac\nBook"},
		"NetBIOS longo":       {NetBIOS: "NOME-COMPRIDO-DEMAIS"},
	} {
		n := base
		n.Detail = d
		if n.Check() == nil {
			t.Errorf("%s aceito", nome)
		}
	}
	fora := base
	fora.Ports = []int{8080}
	if fora.Check() == nil {
		t.Error("porta fora da lista aceita")
	}
	if got := CleanBanner("  SSH-2.0-OpenSSH\r\n\x00lixo\t  fim "); got != "SSH-2.0-OpenSSH lixo fim" {
		t.Errorf("limpeza: %q", got)
	}
	if got := CleanBanner(strings.Repeat("é", 200)); len(got) > MaxNeighborBanner || !strings.HasPrefix(got, "é") || strings.ContainsRune(got, '�') {
		t.Errorf("corte: %d %q", len(got), got)
	}
	// O que o CleanBanner devolve passa no Check.
	n := base
	n.Detail = &NeighborDetail{Banners: map[string]string{"telnet": CleanBanner("\xff\xfd\x18Login: \x07")}}
	if err := n.Check(); err != nil {
		t.Errorf("texto limpo recusado: %v (%q)", err, n.Detail.Banners["telnet"])
	}
}
