package patch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/zypper"
)

const (
	noLeap       = "NAME=\"openSUSE Leap\"\nID=\"opensuse-leap\"\nID_LIKE=\"suse opensuse\"\nVERSION_ID=\"15.6\"\n"
	noTumbleweed = "NAME=\"openSUSE Tumbleweed\"\nID=\"opensuse-tumbleweed\"\nID_LIKE=\"opensuse suse\"\nVERSION_ID=\"20261223\"\n"

	zyp       = "/usr/bin/env ZYPP_LOCK_TIMEOUT=330 /usr/bin/zypper --non-interactive "
	zypRenova = zyp + "--quiet --xmlout refresh"
	zypAvisos = zyp + "--quiet --xmlout --no-refresh list-patches"
	zypNovos  = zyp + "--quiet --xmlout --no-refresh list-updates"
	zypInfo   = zyp + "--quiet --no-refresh info -t patch openSUSE-SLE-15.6-2024-2784 openSUSE-SLE-15.6-2025-287 openSUSE-SLE-15.6-2026-1980 openSUSE-SLE-15.6-2026-1715 openSUSE-SLE-15.6-2026-1840"
	zypTravas = zyp + "--quiet --xmlout --no-refresh locks"
	rpmTodos  = "/usr/bin/rpm -qa --qf %{NAME}\t%{EVR}\t%{ARCH}\n"
	semNada   = "<?xml version='1.0'?>\n<stream>\n<update-status version=\"0.6\">\n<update-list>\n</update-list>\n</update-status>\n</stream>\n"
	semTravas = "<?xml version='1.0'?>\n<stream>\n<locks size=\"0\">\n</locks></stream>\n"
)

// saiu: o comando terminou com este código.
type saiu int

func (s saiu) Error() string { return fmt.Sprintf("exit status %d", int(s)) }
func (s saiu) ExitCode() int { return int(s) }

// suse: um openSUSE de mentira. O que roda em unidade transitória chega sem o systemd-run na frente.
type suse struct {
	resp map[string]string
	erro map[string]error
	faz  map[string]func()
	fez  []string
}

func leap(t *testing.T) *suse {
	return &suse{resp: map[string]string{zypRenova: "<stream></stream>", zypAvisos: testemunho(t, "leap156-patches.xml"), zypNovos: testemunho(t, "leap156-updates.xml"),
		zypInfo: testemunho(t, "leap156-info.txt"), rpmTodos: rpmLeap156, zypTravas: semTravas}, erro: map[string]error{}, faz: map[string]func(){}}
}

func (s *suse) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	linha := strings.Join(append([]string{name}, args...), " ")
	if _, dentro, ok := strings.Cut(linha, " -- "); ok && name == systemdRunPath {
		linha = dentro
	}
	s.fez = append(s.fez, linha)
	out, ok := s.resp[linha]
	if f := s.faz[linha]; f != nil {
		f()
	}
	if err := s.erro[linha]; err != nil {
		return []byte(out), err
	}
	if !ok && !strings.Contains(linha, "PackageKit") {
		return nil, fmt.Errorf("comando não previsto no teste: %s", linha)
	}
	return []byte(out), nil
}

func (s *suse) rodou(parte string) bool {
	return slices.ContainsFunc(s.fez, func(l string) bool { return strings.Contains(l, parte) })
}

func releaseFalso(text string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if p == "/etc/os-release" {
			return []byte(text), nil
		}
		return nil, fs.ErrNotExist
	}
}

func buscador(release string, s *suse) linuxScanner {
	return linuxScanner{run: s, readFile: releaseFalso(release), listDir: func(string) ([]string, error) { return nil, fs.ErrNotExist }, modTime: func(string) (time.Time, error) { return time.Time{}, fs.ErrNotExist }}
}

func TestBuscarNoLeap(t *testing.T) {
	s := leap(t)
	r := buscador(noLeap, s).Scan(t.Context(), Options{})
	if len(r) != 1 || r[0].Source != SourceZypper || r[0].Error != "" || len(r[0].Missing) != 11 || r[0].CatalogCheckedAt == nil || r[0].NoSecurityRepo {
		t.Fatalf("%+v", r)
	}
	// Quem larga a trava é a loja de programas; as listas vêm antes da pergunta.
	if !strings.HasSuffix(s.fez[0], "org.freedesktop.PackageKit SuggestDaemonQuit") || s.fez[1] != zypRenova || s.fez[2] != zypAvisos {
		t.Errorf("ordem: %q", s.fez)
	}

	// Um repositório de fora não respondeu: a lista vale, e o motivo vai junto.
	s = leap(t)
	s.resp[zypRenova], s.erro[zypRenova] = "<stream><message type=\"error\">Repository &apos;x&apos; is invalid.\n[programa|https://pacotes.exemplo.local/rpm] Failed to retrieve new repository metadata.\nHistory:\n - Download (curl) error for &apos;https://pacotes.exemplo.local/rpm&apos;:\n   Error message: Could not resolve host: pacotes.exemplo.local\n</message></stream>", saiu(4)
	s.erro[zypAvisos], s.erro[zypNovos] = saiu(zypper.RepoSkipped), saiu(zypper.RepoSkipped)
	if r := buscador(noLeap, s).Scan(t.Context(), Options{}); len(r[0].Missing) != 11 || !strings.Contains(r[0].Error, "programa: Could not resolve host") || r[0].CatalogCheckedAt != nil {
		t.Errorf("%+v", r[0])
	}

	// Alguém está instalando: não há lista, e nada foi perguntado depois.
	s = leap(t)
	s.resp[zypRenova], s.erro[zypRenova] = "<stream><message type=\"error\">System management is locked by the application with pid 812 (yast2).</message></stream>", saiu(zypper.Locked)
	if r := buscador(noLeap, s).Scan(t.Context(), Options{}); r[0].Missing != nil || !strings.Contains(r[0].Error, "yast2 (processo 812)") || s.rodou("list-patches") {
		t.Errorf("%+v %q", r[0], s.fez)
	}

	// Sem dizer de que pacotes são os avisos, a lista enganaria.
	s = leap(t)
	s.resp[zypInfo] = ""
	if r := buscador(noLeap, s).Scan(t.Context(), Options{}); r[0].Missing != nil || !strings.Contains(r[0].Error, "listou 5 avisos e não disse de que pacotes são") {
		t.Errorf("%+v", r[0])
	}

	// Em dia: lista vazia, e não nula; e o rpm nem é perguntado.
	s = leap(t)
	s.resp[zypAvisos], s.resp[zypNovos] = semNada, semNada
	if r := buscador(noLeap, s).Scan(t.Context(), Options{}); r[0].Missing == nil || len(r[0].Missing) != 0 || r[0].Error != "" || s.rodou("rpm") {
		t.Errorf("%+v", r[0])
	}
}

// O Tumbleweed não tem avisos: o que falta é a diferença para o dia de hoje, e não dá para separar a segurança do resto.
func TestBuscarNoTumbleweed(t *testing.T) {
	s := leap(t)
	s.resp[zypAvisos] = semNada
	r := buscador(noTumbleweed, s).Scan(t.Context(), Options{})
	if !r[0].NoSecurityRepo || len(r[0].Missing) != 8 || r[0].Missing[0].Classification != "update" || s.rodou("info -t patch") {
		t.Errorf("%+v %q", r[0], s.fez)
	}
}

func instalaNo(release string, s *suse) linuxInstaller {
	return linuxInstaller{run: s, readFile: releaseFalso(release)}
}

func TestAtualizarNoLeap(t *testing.T) {
	pedido := []jobs.Package{{Name: "curl", MinVersion: "8.6.0-150600.4.3.1"}, {Name: "python3", MinVersion: "3.6.15-150300.10.118.1"}}
	const instala = zyp + "--no-refresh update --auto-agree-with-licenses curl python3"
	trocou := func(s *suse) func() {
		return func() {
			s.resp[rpmTodos] = strings.NewReplacer("curl\t8.6.0-150600.2.2", "curl\t8.14.1-150600.4.40.1", "3.6.15-150300.10.109.1", "3.6.15-150300.10.118.1").Replace(rpmLeap156)
		}
	}
	s := leap(t)
	s.resp[instala] = "Loading repository data...\n\nThe following 4 packages are going to be upgraded:\n  curl libpython3_6m1_0 python3 python3-base\n\n4 packages to upgrade.\n"
	s.faz[instala] = trocou(s)
	d, err := instalaNo(noLeap, s).Install(t.Context(), 7, pedido)
	if err != nil || d != "zypper: 2 pacote(s) pedidos (curl, python3); 4 packages to upgrade." {
		t.Fatalf("%q %v\n%q", d, err, s.fez)
	}

	// Terminou e pede reinício, ou o script de um pacote reclamou: está instalado.
	for codigo, recado := range map[int]string{zypper.Reboot: "", zypper.Restart: "", zypper.ScriptFailed: "; atenção: o script de instalação de um dos pacotes deu erro"} {
		s := leap(t)
		s.resp[instala], s.erro[instala], s.faz[instala] = "4 packages to upgrade.\n", saiu(codigo), trocou(s)
		if d, err := instalaNo(noLeap, s).Install(t.Context(), 7, pedido); err != nil || !strings.Contains(d, "4 packages to upgrade."+recado) {
			t.Errorf("código %d: %q %v", codigo, d, err)
		}
	}

	// O zypper diz "Nothing to do" e sai com 0 quando só outro fornecedor tem a versão nova.
	s = leap(t)
	s.resp[instala] = "Nothing to do.\n"
	if _, err := instalaNo(noLeap, s).Install(t.Context(), 7, pedido); err == nil || !strings.Contains(err.Error(), "não trocou curl 8.6.0-150600.2.2, python3 3.6.15-150300.10.109.1") {
		t.Errorf("não instalou nada, e disse que sim: %v", err)
	}

	// O pacote travado (zypper addlock) não é destravado por ninguém: a recusa diz como.
	s = leap(t)
	s.resp[zypTravas] = "<stream><locks size=\"2\"><lock number=\"1\"><name>cur*</name><type>package</type></lock><lock number=\"2\"><name>python3</name><type>patch</type></lock></locks></stream>"
	if _, err := instalaNo(noLeap, s).Install(t.Context(), 7, pedido); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "alguém travou neste computador: curl. ") || !strings.Contains(err.Error(), "zypper removelock curl") || s.rodou("update --auto") {
		t.Errorf("travado: %v %q", err, s.fez)
	}

	// O que não falta não se instala, e o que exigiria tirar outro programa também não.
	s = leap(t)
	if _, err := instalaNo(noLeap, s).Install(t.Context(), 7, []jobs.Package{{Name: "bash", MinVersion: "5"}}); !errors.Is(err, jobs.ErrNotPending) || s.rodou("update --auto") {
		t.Errorf("não pendente: %v", err)
	}
	s = leap(t)
	s.resp[instala], s.erro[instala] = "Problem: 1: curl-8.14 conflicts with outro-1\n Solution 1: deinstallation of outro-1.0-2.x86_64\n Solution 2: do not install curl\n", saiu(4)
	if _, err := instalaNo(noLeap, s).Install(t.Context(), 7, pedido); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "teria de tirar outro, e nada foi mudado") {
		t.Errorf("conflito: %v", err)
	}

	// Falhou no meio: o fim da saída vai no detalhe.
	s = leap(t)
	s.resp[instala], s.erro[instala] = "4 packages to upgrade.\nInstallation of curl failed:\nError: Subprocess failed. Error: RPM failed: Command exited with status 1.\n", saiu(8)
	if d, err := instalaNo(noLeap, s).Install(t.Context(), 7, pedido); err == nil || errors.Is(err, jobs.ErrRefused) || !strings.Contains(d, "RPM failed") {
		t.Errorf("falha: %q %v", d, err)
	}
}

// No Tumbleweed, quem aprova tudo o que falta leva o computador para o dia de hoje; quem aprova uma parte, só ela.
func TestAtualizarNoTumbleweed(t *testing.T) {
	todos := []jobs.Package{}
	novo := rpmLeap156
	for _, u := range resposta(t, "leap156-updates.xml").Updates {
		todos = append(todos, jobs.Package{Name: u.Name, MinVersion: u.Edition})
		novo = strings.ReplaceAll(novo, u.Name+"\t"+u.Old+"\t", u.Name+"\t"+u.Edition+"\t")
	}
	const dup = zyp + "--no-refresh dup --auto-agree-with-licenses --no-allow-vendor-change"
	s := leap(t)
	s.resp[zypAvisos], s.resp[dup] = semNada, "8 packages to upgrade, 2 new, 1 to remove.\n"
	s.faz[dup] = func() { s.resp[rpmTodos] = novo }
	if d, err := instalaNo(noTumbleweed, s).Install(t.Context(), 7, todos); err != nil || !strings.HasSuffix(d, "8 packages to upgrade, 2 new, 1 to remove.") {
		t.Fatalf("%q %v %q", d, err, s.fez)
	}
	// O pacote que mudou de nome some da lista, e não ficou faltando; a lista vazia, sim, não prova nada.
	s = leap(t)
	s.resp[zypAvisos], s.resp[dup] = semNada, "8 packages to upgrade, 1 new, 1 to remove.\n"
	s.faz[dup] = func() { s.resp[rpmTodos] = strings.ReplaceAll(novo, "curl\t", "curl-novo\t") }
	if _, err := instalaNo(noTumbleweed, s).Install(t.Context(), 7, todos); err != nil {
		t.Errorf("trocado por outro: %v", err)
	}
	s.faz[dup] = func() { s.resp[rpmTodos] = "" }
	if _, err := instalaNo(noTumbleweed, s).Install(t.Context(), 7, todos); err == nil {
		t.Error("sem a lista, disse que deu certo")
	}
	const um = zyp + "--no-refresh update --auto-agree-with-licenses curl"
	s = leap(t)
	s.resp[zypAvisos], s.resp[um], s.faz[um] = semNada, "2 packages to upgrade.\n", func() { s.resp[rpmTodos] = novo }
	if _, err := instalaNo(noTumbleweed, s).Install(t.Context(), 7, []jobs.Package{{Name: "curl", MinVersion: "8.14.1-150600.4.40.1"}}); err != nil || s.rodou(" dup ") {
		t.Errorf("%v %q", err, s.fez)
	}
}

// O MicroOS e o Leap Micro são uma imagem só de leitura: nada se instala, e o motivo vai para quem pediu.
func TestImagemSoDeLeitura(t *testing.T) {
	imagem := func() string { return "este sistema é uma imagem só de leitura" }
	s := leap(t)
	i := instalaNo(noTumbleweed, s)
	i.image = imagem
	if _, err := i.Install(t.Context(), 7, []jobs.Package{{Name: "curl", MinVersion: "1"}}); !errors.Is(err, jobs.ErrRefused) || len(s.fez) != 0 {
		t.Errorf("%v %q", err, s.fez)
	}
	const busca = zyp + "--quiet --xmlout --no-refresh search --match-exact --type package vim"
	s.resp[busca] = "<stream><search-result><solvable-list><solvable name=\"vim\"/></solvable-list></search-result></stream>"
	s.erro[pergunta("vim")] = errors.New("exit status 1")
	a := &ProgramAdder{Run: s, ReadFile: releaseFalso(noTumbleweed), image: imagem}
	if _, err := a.Add(t.Context(), 7, programa("Vim", jobs.LinuxPackages{Dnf: []string{"vim"}})); !errors.Is(err, jobs.ErrRefused) || s.rodou("install") {
		t.Errorf("%v %q", err, s.fez)
	}
	r := &PackageRemover{Run: s, ReadFile: releaseFalso(noTumbleweed), image: imagem}
	if _, err := r.Remove(t.Context(), 7, pacote("vim", protocol.SourceRPM)); !errors.Is(err, jobs.ErrRefused) || s.rodou("rpm -e") {
		t.Errorf("%v %q", err, s.fez)
	}
}

func pergunta(nome string) string { return "/usr/bin/rpm -q --qf " + rpmRemoveFormat + " " + nome }

func TestInstalarProgramaNoLeap(t *testing.T) {
	const (
		busca   = zyp + "--quiet --xmlout --no-refresh search --match-exact --type package MozillaFirefox MozillaFirefox-translations-common"
		instala = zyp + "--no-refresh install --auto-agree-with-licenses MozillaFirefox MozillaFirefox-translations-common"
		achou   = "<stream><search-result version=\"0.0\"><solvable-list>\n<solvable status=\"not-installed\" name=\"MozillaFirefox\" kind=\"package\"/>\n<solvable name=\"MozillaFirefox-translations-common\"/>\n</solvable-list></search-result></stream>"
		contar  = "/usr/bin/rpm -qa --qf %{NAME}\n"
	)
	p := programa("Firefox", jobs.LinuxPackages{Dnf: []string{"MozillaFirefox", "MozillaFirefox-translations-common"}})
	novo := func() *suse {
		s := leap(t)
		s.resp[busca], s.resp[contar], s.resp[instala] = achou, "bash\n", "3 new packages to install.\n"
		s.erro[pergunta("MozillaFirefox")], s.erro[pergunta("MozillaFirefox-translations-common")] = errors.New("exit status 1"), errors.New("exit status 1")
		return s
	}
	s := novo()
	s.faz[instala] = func() {
		clear(s.erro)
		s.resp[pergunta("MozillaFirefox")], s.resp[pergunta("MozillaFirefox-translations-common")] = "(none)|140.5.0-1.1|x86_64\n", "(none)|140.5.0-1.1|x86_64\n"
		s.resp[contar] = "bash\nMozillaFirefox\nMozillaFirefox-translations-common\nlibx\n"
	}
	a := &ProgramAdder{Run: s, ReadFile: releaseFalso(noLeap)}
	d, err := a.Add(t.Context(), 7, p)
	if err != nil || d != "Firefox instalado pelo zypper: MozillaFirefox 140.5.0-1.1, MozillaFirefox-translations-common 140.5.0-1.1, com mais 1 pacote(s) de que ele precisa" {
		t.Fatalf("%q %v\n%q", d, err, s.fez)
	}
	s.fez = nil
	if d, err := a.Add(t.Context(), 8, p); err != nil || !strings.HasPrefix(d, "Firefox já estava instalado") || s.rodou("install") {
		t.Errorf("de novo: %q %v %q", d, err, s.fez)
	}

	// O que ninguém oferece, e o que tiraria outro programa.
	s = novo()
	s.resp[busca], s.erro[busca] = "<stream><message type=\"info\">No matching items found.</message></stream>", saiu(zypper.NotFound)
	if _, err := (&ProgramAdder{Run: s, ReadFile: releaseFalso(noLeap)}).Add(t.Context(), 7, p); err == nil || !strings.Contains(err.Error(), "não está em nenhum repositório deste computador: os repositórios do zypper (sem MozillaFirefox, ") || s.rodou("install") {
		t.Errorf("não há de onde: %v %q", err, s.fez)
	}
	s = novo()
	s.resp[instala], s.erro[instala] = "Problem: 1: Detailed information: \n- the installed x-1-1.noarch conflicts with 'y'\n Solution 1: deinstallation of x-1-1.noarch\n Solution 2: do not install MozillaFirefox\n", saiu(4)
	if _, err := (&ProgramAdder{Run: s, ReadFile: releaseFalso(noLeap)}).Add(t.Context(), 7, p); !errors.Is(err, jobs.ErrRefused) || !strings.Contains(err.Error(), "teria de tirar x") {
		t.Errorf("conflito: %v", err)
	}
	s = novo() // saiu com 0, e o programa não está lá
	if _, err := (&ProgramAdder{Run: s, ReadFile: releaseFalso(noLeap)}).Add(t.Context(), 7, p); err == nil || !strings.Contains(err.Error(), "não ficou instalado") {
		t.Errorf("sumiu: %v", err)
	}
}

func TestRemoverPacoteNoLeap(t *testing.T) {
	s := leap(t)
	s.resp[pergunta("vlc")] = "(none)|3.0.21-1|x86_64\n"
	for _, c := range []string{"/usr/bin/rpm --test -e vlc", "/usr/bin/rpm -e --test vlc", "/usr/bin/rpm -e vlc"} {
		s.resp[c] = ""
	}
	r := &PackageRemover{Run: s, ReadFile: releaseFalso(noLeap)}
	d, err := r.Remove(t.Context(), 9, pacote("vlc", protocol.SourceRPM))
	if err != nil || !strings.Contains(d, "vlc") || !s.rodou("rpm -e vlc") {
		t.Errorf("%q %v %q", d, err, s.fez)
	}
	s = leap(t)
	s.resp[pergunta("vlc")] = "(none)|3.0.21-1|x86_64\n(none)|3.0.21-1|i586\n"
	if _, err := (&PackageRemover{Run: s, ReadFile: releaseFalso(noLeap)}).Remove(t.Context(), 9, pacote("vlc", protocol.SourceRPM)); err == nil || !strings.Contains(err.Error(), "remova pelo zypper") {
		t.Errorf("duas arquiteturas: %v", err)
	}
}

func TestReinicioNoLeap(t *testing.T) {
	arquivos := map[string]string{"/etc/os-release": noLeap, runningKernelPath: "6.4.0-150600.23.100-default\n", procStatPath: "btime 1791065810\n"}
	st, err := scannerDeReboot(arquivos, []string{"vmlinuz", "vmlinuz-6.4.0-150600.23.100-default"}).Reboot(t.Context())
	if err != nil || st.Pending == nil || *st.Pending || len(st.Signals) != 2 || st.Signals[0].Source != zypperRebootPath {
		t.Errorf("em dia: %+v %v", st, err)
	}
	// O zypper trocou a glibc, ou o núcleo.
	arquivos[zypperRebootPath] = ""
	if st, _ := scannerDeReboot(arquivos, []string{"vmlinuz-6.4.0-150600.23.100-default", "vmlinuz-6.4.0-150600.23.103-default"}).Reboot(t.Context()); st.Pending == nil || !*st.Pending || !st.Signals[0].Pending || !st.Signals[1].Pending || st.NewestKernel != "6.4.0-150600.23.103-default" {
		t.Errorf("pendente: %+v", st)
	}

	// O systemd-boot deixa o /boot sem núcleo: vale o que veio com os módulos.
	delete(arquivos, zypperRebootPath)
	arquivos["/etc/os-release"], arquivos[runningKernelPath] = noTumbleweed, "7.3.10-1-default\n"
	arquivos["/usr/lib/modules/7.3.10-1-default/vmlinuz"], arquivos["/usr/lib/modules/7.4.1-1-default/vmlinuz"] = "x", "x"
	s := scannerDeReboot(arquivos, []string{"grub2"})
	s.listDir = func(p string) ([]string, error) {
		return map[string][]string{bootDir: {"efi", "grub2"}, modulesDir: {"7.3.10-1-default", "7.4.1-1-default", "7.5.0-1-default"}}[p], nil // o último só tem os módulos de fora
	}
	if st, _ := s.Reboot(t.Context()); st.Pending == nil || !*st.Pending || st.NewestKernel != "7.4.1-1-default" {
		t.Errorf("sem núcleo no /boot: %+v", st)
	}
}

// O gerenciador quebrado aparece no motivo da falha, com a correção.
func TestAtualizarComOBancoDePacotesQuebrado(t *testing.T) {
	s := leap(t)
	s.erro[zypAvisos], s.resp[zypAvisos] = saiu(4), "<stream><message type=\"error\">Target initialization failed</message></stream>"
	i := instalaNo(noLeap, s)
	i.sick = func(_ context.Context, manager string) string {
		if manager != pkgstate.Zypper {
			t.Errorf("gerenciador %q", manager)
		}
		return "a lista de pacotes instalados deste computador está com defeito"
	}
	if _, err := i.Install(t.Context(), 7, []jobs.Package{{Name: "curl", MinVersion: "1"}}); err == nil || !strings.Contains(err.Error(), "está com defeito") || !strings.Contains(err.Error(), "Target initialization failed") {
		t.Errorf("%v", err)
	}
}
