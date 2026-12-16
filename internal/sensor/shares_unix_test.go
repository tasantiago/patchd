package sensor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

func arquivos(m map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if c, ok := m[p]; ok {
			return []byte(c), nil
		}
		return nil, errors.New("não existe")
	}
}

const smbConf = `[global]
   workgroup = EXEMPLO
   ; comentário
   browseable = yes
   include = /etc/samba/compartilhamentos.conf

[homes]
   comment = Pastas pessoais
   read only = no
   browseable = no

[printers]
   path = /var/spool/samba
   printable = yes

[print$]
   path = /var/lib/samba/printers

[desativada]
   path = /srv/velha
   available = no
`

const smbIncluido = `[Publico]
   path = /srv/publico
   guest ok = yes
   writable = yes

[Leitura]
   path = /srv/leitura
   public = yes

[Financeiro$]
   path = /srv/financeiro
   valid users = @financeiro
   read only = no
`

// O Samba: o include, as impressoras e a desativada fora, o convidado com e sem alteração,
// o oculto ($ e browseable = no), as pastas pessoais.
func TestSambaDoLinux(t *testing.T) {
	read := arquivos(map[string]string{"/etc/samba/smb.conf": smbConf, "/etc/samba/compartilhamentos.conf": smbIncluido})
	got := map[string]UnixShare{}
	printers := 0
	for _, s := range parseSmbConf("/etc/samba/smb.conf", read) {
		if s.Printer {
			printers++
			continue
		}
		got[s.Name] = s
	}
	if printers != 2 || len(got) != 4 {
		t.Fatalf("lista: %d impressoras, %+v", printers, got)
	}
	if p := got["Publico"]; p.Open != "alteração" || p.Path != "/srv/publico" || p.Hidden {
		t.Errorf("público: %+v", p)
	}
	if p := got["Leitura"]; p.Open != "leitura" {
		t.Errorf("leitura: %+v", p)
	}
	if p := got["Financeiro$"]; p.Open != "" || !p.Hidden || !strings.Contains(p.Note, "alteração para quem tem conta (só: @financeiro)") {
		t.Errorf("financeiro: %+v", p)
	}
	if p := got["homes"]; !p.Hidden || p.Path != "(a pasta pessoal de cada usuário)" || p.Open != "" {
		t.Errorf("homes: %+v", p)
	}
}

// O NFS: "*" e o cliente sem host são todo mundo; rw é alteração; sem cliente, todos só leitura.
func TestExportsDoNFS(t *testing.T) {
	l := parseExports(`# comentário
/srv/nfs/aberto   *(rw,sync,no_subtree_check)
/srv/nfs/rede     192.0.2.0/24(rw) servidor.exemplo.local(ro)
"/srv/nfs/com espaço" (ro)
/srv/nfs/sozinho
/srv/nfs/longa \
    198.51.100.7(rw)
`)
	got := map[string]UnixShare{}
	for _, s := range l {
		got[s.Name] = s
	}
	if len(got) != 5 {
		t.Fatalf("%+v", l)
	}
	if s := got["/srv/nfs/aberto"]; s.Open != "alteração" || s.Note != "clientes: todos (alteração)" {
		t.Errorf("aberto: %+v", s)
	}
	if s := got["/srv/nfs/rede"]; s.Open != "" || s.Note != "clientes: 192.0.2.0/24 (alteração), servidor.exemplo.local (leitura)" {
		t.Errorf("rede: %+v", s)
	}
	if s := got["/srv/nfs/com espaço"]; s.Open != "leitura" {
		t.Errorf("com espaço: %+v", s)
	}
	if s := got["/srv/nfs/sozinho"]; s.Open != "leitura" || s.Note != "clientes: todos (leitura)" {
		t.Errorf("sozinho: %+v", s)
	}
	if s := got["/srv/nfs/longa"]; s.Note != "clientes: 198.51.100.7 (alteração)" {
		t.Errorf("continuação: %+v", s)
	}
}

const sharingL = `List of Share Points
name:		Público
path:		/Users/Shared/Publico
	afp:	{
		name:	Público
		shared:	1
		guest access:	1
		inherit perms:	0
	}
	ftp:	{
		name:	Público
		shared:	0
		guest access:	0
	}
	smb:	{
		name:	Público
		shared:	1
		guest access:	1
		read only:	0
	}

name:		Projetos
path:		/Users/ana.souza/Projetos
	smb:	{
		name:	Projetos
		shared:	1
		guest access:	0
	}

name:		Desligada
path:		/Users/Shared/Velha
	smb:	{
		name:	Desligada
		shared:	0
		guest access:	1
	}
`

// O Mac: SMB e AFP ligados, o convidado; o desligado fora.
func TestSharingDoMac(t *testing.T) {
	l := parseSharingList(sharingL)
	if len(l) != 3 {
		t.Fatalf("%+v", l)
	}
	got := map[string]UnixShare{}
	for _, s := range l {
		got[s.Proto+":"+s.Name] = s
	}
	if s := got["SMB:Público"]; s.Open != "alteração" || s.Path != "/Users/Shared/Publico" {
		t.Errorf("smb público: %+v", s)
	}
	if s := got["AFP:Público"]; s.Open != "leitura" {
		t.Errorf("afp público: %+v", s)
	}
	if s := got["SMB:Projetos"]; s.Open != "" || s.Note != "quem tem conta no Mac" {
		t.Errorf("projetos: %+v", s)
	}
}

// A resposta: no formato da do Windows, com o parado e o filtro.
func TestRespostaDasPastasNoLinux(t *testing.T) {
	read := arquivos(map[string]string{"/etc/samba/smb.conf": smbConf, "/etc/samba/compartilhamentos.conf": smbIncluido,
		"/etc/exports": "/srv/nfs/aberto *(rw)\n"})
	glob := func(string) ([]string, error) { return nil, nil }
	s := Sensors{UnixShares: func() (UnixShareList, error) {
		return linuxShares(read, glob, func(string) bool { return false })
	}}
	a := s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares})
	if a.Value != "com pasta aberta a todos com alteração" || len(a.Items) != 5 ||
		!strings.Contains(a.Extra, "5 pasta(s) compartilhada(s); abertas a todos: 2 com alteração, 1 só leitura; 2 impressora(s)") ||
		!strings.Contains(a.Extra, "configurado mas parado (nada acessível pela rede por ele agora): Samba (smbd), servidor NFS (nfsd)") {
		t.Fatalf("%+v", a)
	}
	if a := s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares, Arg: "financ"}); a.Value != "encontrado" || len(a.Items) != 1 ||
		a.Items[0].Source != "SMB oculto" {
		t.Errorf("filtro: %+v", a)
	}
	// Sem nada configurado.
	vazio := Sensors{UnixShares: func() (UnixShareList, error) {
		return linuxShares(arquivos(nil), glob, func(string) bool { return true })
	}}
	if a := vazio.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares}); a.Value != "nenhuma pasta compartilhada" {
		t.Errorf("vazio: %+v", a)
	}
	if !nfsdRunning(arquivos(map[string]string{"/proc/fs/nfsd/threads": "8\n"})) || nfsdRunning(arquivos(map[string]string{"/proc/fs/nfsd/threads": "0\n"})) {
		t.Error("nfsd")
	}
}

// O que a revisão achou: sinônimos de read only entre o compartilhamento e o [global], valid
// users com convidado, o NFS para 0.0.0.0/0 e com "-opções", as usershares e a chave igual à
// do Windows.
func TestPastasCompartilhadasRevisao(t *testing.T) {
	read := arquivos(map[string]string{
		"/etc/samba/smb.conf": `[global]
   writeable = no
   usershare max shares = 100
   usershare allow guests = yes
[Publico]
   path = /srv/publico
   guest ok = yes
   read only = no
[Financeiro]
   path = /srv/financeiro
   guest ok = yes
   writable = yes
   valid users = @financeiro
`,
		"/var/lib/samba/usershares/fotos": "#VERSION 2\npath=/home/ana.souza/Fotos\ncomment=\nusershare_acl=S-1-1-0:F,\nguest_ok=y\nsharename=Fotos\n",
		"/var/lib/samba/usershares/docs":  "#VERSION 2\npath=/home/ana.souza/Docs\nusershare_acl=S-1-1-0:R,\nguest_ok=n\nsharename=Docs\n",
		"/etc/exports":                    "/srv/nfs/mundo 0.0.0.0/0(rw)\n/srv/nfs/padrao -rw,sync 192.0.2.5 198.51.100.9(ro)\n",
	})
	glob := func(p string) ([]string, error) {
		if p == "/var/lib/samba/usershares/*" {
			return []string{"/var/lib/samba/usershares/fotos", "/var/lib/samba/usershares/docs"}, nil
		}
		return nil, nil
	}
	list, err := linuxShares(read, glob, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]UnixShare{}
	for _, s := range list.Shares {
		got[s.Name] = s
	}
	if s := got["Publico"]; s.Open != "alteração" {
		t.Errorf("read only = no do compartilhamento vence o writeable = no do global: %+v", s)
	}
	if s := got["Financeiro"]; s.Open != "" || !strings.Contains(s.Note, "mas só: @financeiro") {
		t.Errorf("valid users com convidado não é aberto a todos: %+v", s)
	}
	if s := got["Fotos"]; s.Open != "alteração" || s.Path != "/home/ana.souza/Fotos" || !strings.Contains(s.Note, "usershare") {
		t.Errorf("usershare de convidado com alteração: %+v", s)
	}
	if s := got["Docs"]; s.Open != "" || !strings.Contains(s.Note, "leitura para quem tem conta") {
		t.Errorf("usershare sem convidado: %+v", s)
	}
	if s := got["/srv/nfs/mundo"]; s.Open != "alteração" {
		t.Errorf("0.0.0.0/0 é todo mundo: %+v", s)
	}
	if s := got["/srv/nfs/padrao"]; s.Open != "" || s.Note != "clientes: 192.0.2.5 (alteração), 198.51.100.9 (leitura)" {
		t.Errorf("-opções vale para os clientes seguintes: %+v", s)
	}
	// Sem usershare max shares, o Samba não serve as usershares.
	semMax := arquivos(map[string]string{"/etc/samba/smb.conf": "[global]\n   usershare allow guests = yes\n",
		"/var/lib/samba/usershares/fotos": "path=/home/ana.souza/Fotos\nusershare_acl=S-1-1-0:F,\nguest_ok=y\nsharename=Fotos\n"})
	if l, _ := linuxShares(semMax, glob, func(string) bool { return true }); len(l.Shares) != 0 {
		t.Errorf("usershares desligadas: %+v", l.Shares)
	}
	// A chave do SMB é a do Windows; a do NFS leva o protocolo.
	s := Sensors{UnixShares: func() (UnixShareList, error) { return list, nil }}
	keys := map[string]bool{}
	for _, it := range s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares}).Items {
		keys[it.Key] = true
	}
	if !keys["publico"] || !keys["fotos"] || !keys["nfs:/srv/nfs/mundo"] {
		t.Errorf("chaves: %v", keys)
	}
}
