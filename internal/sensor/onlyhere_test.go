package sensor

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/bait"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

func TestSoAqui(t *testing.T) {
	base, agora := t.TempDir(), time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	grava := func(rel string, n int, dias int) {
		t.Helper()
		p := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
		at := agora.AddDate(0, 0, -dias)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	grava("contas/ana.souza/Documentos/a.docx", 100, 3)
	grava("contas/ana.souza/Documentos/sub/b.xlsx", 50, 9)
	grava("contas/ana.souza/Documentos/sub/Controle.accdb", 30, 20)
	grava("contas/ana.souza/Documentos/nuvem.docx", 999, 1)
	grava("contas/ana.souza/Desktop/Programa.lnk", 10, 1) // só atalhos: não há o que guardar
	grava("contas/ana.souza/Desktop/desktop.ini", 10, 1)
	grava("contas/ana.souza/AppData/Local/Microsoft/Outlook/antigo.pst", 5000, 400)
	grava("contas/ana.souza/AppData/Local/Outro/x.bin", 7000, 1)
	grava("contas/ana.souza/AppData/Local/Microsoft/Outlook/conta.ost", 7000, 1)
	grava("contas/ana.souza/"+bait.Folder+"/isca.docx", 7000, 1)
	grava("contas/ana.souza/solto.txt", 5, 2)
	grava("contas/ana.souza/OneDrive - Exemplo/c.docx", 8, 2)
	grava("disco/Sistema/x.dll", 900, 1)
	grava("disco/Dados da seção/lista.csv", 40, 5)
	grava("disco/pagefile.sys", 900, 1)
	grava("disco/leia.txt", 3, 5)
	grava("www/index.html", 12, 5)
	grava("remota/x.docx", 12, 5)
	fora := filepath.Join(base, "fora.docx")
	if err := os.WriteFile(fora, make([]byte, 12345), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" { // um atalho não é seguido
		if err := os.Symlink(base, filepath.Join(base, "contas/ana.souza/Documentos/volta")); err != nil {
			t.Fatal(err)
		}
	}
	s := Sensors{Profiles: func() ([]Profile, error) {
		return []Profile{{"ana.souza", filepath.Join(base, "contas", "ana.souza")}, {"rede", filepath.Join(base, "remota")}, {"sumiu", filepath.Join(base, "nada")}}, nil
	},
		Local:  func(p string) bool { return !strings.Contains(p, "remota") },
		Remote: func(i fs.FileInfo) bool { return i.Name() == "nuvem.docx" },
		Roots: func() []Root {
			return []Root{{Path: filepath.Join(base, "disco"), Skip: []string{"sistema"}, Note: "outro disco"}, {Path: filepath.Join(base, "www"), Whole: true}, {Path: filepath.Join(base, "nao-tem"), Whole: true}}
		},
		Certs: func(context.Context, time.Time) ([]protocol.DiagCert, error) {
			return []protocol.DiagCert{{Person: `EXEMPLO\ana.souza`, Name: "ANA SOUZA", Issuer: "AC Exemplo", ICP: true, From: agora, Until: agora.AddDate(1, 0, 0)},
				{Person: `EXEMPLO\ana.souza`, Name: "VELHO", Issuer: "AC Exemplo", Until: agora.AddDate(0, 0, -5)}, {Name: "PC-1", Issuer: "CA", Until: agora.AddDate(1, 0, 0)}}, nil
		}}
	a := s.onlyHere(t.Context(), agora)
	got := map[string]protocol.AnswerItem{}
	for _, it := range a.Items {
		got[it.Key+"|"+it.Name] = it
	}
	quer := func(k, bytes, files, note string) {
		t.Helper()
		if it, ok := got[k]; !ok || it.Version != bytes || it.Source != files || !strings.Contains(it.Note, note) {
			t.Errorf("%s: %+v", k, it)
		}
		delete(got, k)
	}
	quer("pasta|Documentos", "180", "3", "o mais novo é de 22/12/2026; mais 1 só na nuvem")
	quer("pasta|OneDrive - Exemplo", "8", "1", "confira se ele terminou de sincronizar")
	quer("pasta|(soltos na pasta da conta)", "5", "1", "")
	quer("correio|antigo.pst", "5000", "1", "mexido em")
	quer("banco|Controle.accdb", "30", "1", "mexido em 05/12/2026")
	quer("fora|"+filepath.Join(base, "disco", "Dados da seção"), "40", "1", "outro disco")
	quer("fora|(soltos em "+filepath.Join(base, "disco")+")", "3", "1", "")
	quer("fora|"+filepath.Join(base, "www"), "12", "1", "")
	quer("certificado|ANA SOUZA", "", "", "vale até 25/12/2027")
	quer("rede|A pasta desta conta mora na rede", "", "", "")
	if len(got) != 0 || a.Value != jobs.HereSome || a.Extra != "" {
		t.Errorf("a mais: %+v; %q %q", got, a.Value, a.Extra)
	}

	// Sem tempo: diz que parou, em vez de dizer que não há nada.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if a := s.onlyHere(ctx, agora); !strings.Contains(a.Extra, "parou no limite") {
		t.Errorf("parcial: %+v", a)
	}
	vazio := Sensors{Profiles: func() ([]Profile, error) { return nil, nil }}
	if a := vazio.onlyHere(t.Context(), agora); a.Value != jobs.HereNone {
		t.Errorf("vazio: %+v", a)
	}
}

// Nesta máquina de verdade: responde, no tempo, e sem erro.
func TestSoAquiDeVerdade(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a := For(nil).Answer(ctx, jobs.QueryParams{Sensor: jobs.SensorOnlyHere})
	if a.Value != jobs.HereSome && a.Value != jobs.HereNone {
		t.Fatalf("%+v", a)
	}
	t.Logf("%s; %s; %d itens", a.Value, a.Extra, len(a.Items))
	for _, it := range a.Items[:min(len(a.Items), 12)] {
		t.Logf("%+v", it)
	}
}
