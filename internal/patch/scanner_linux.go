package patch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// linuxScanner busca atualizações pelo gerenciador da distribuição (apt, dnf ou zypper).
type linuxScanner struct {
	run      platform.Runner
	readFile func(string) ([]byte, error)
	listDir  func(string) ([]string, error)
	modTime  func(string) (time.Time, error)
	// inContainer: nil nos testes (nunca em container).
	inContainer func() (bool, string)
	// outside roda fora das proteções do serviço do agente; nil: o mesmo run.
	outside platform.Runner
}

// refreshTimeout: o maior prazo para renovar as listas, com a espera por quem está instalando.
const refreshTimeout = 15 * time.Minute

// New devolve o scanner do SO atual.
func New(run platform.Runner) Scanner {
	return linuxScanner{run: run, readFile: os.ReadFile, listDir: listDirNames, modTime: fileModTime, inContainer: platform.InContainer,
		outside: platform.OutsideRunner{Timeout: refreshTimeout}}
}

// Scan escolhe a fonte pelo os-release (a mesma decisão do inventário) e executa a busca.
func (s linuxScanner) Scan(ctx context.Context, opts Options) []protocol.ScanResult {
	var results []protocol.ScanResult

	manager, id, err := inventory.DetectPackageManager(s.readFile)
	switch {
	case err != nil:
		results = append(results, protocol.ScanResult{Source: "linux", Error: err.Error()})
	case manager == "dpkg":
		results = append(results, s.scanApt(ctx))
	case manager == "rpm":
		results = append(results, s.scanDnf(ctx))
	case manager == "zypper":
		results = append(results, s.scanZypper(ctx))
	default:
		results = append(results, protocol.ScanResult{
			Source: "linux",
			Error:  fmt.Sprintf("distribuição %q sem busca de atualizações: %v", id, ErrNotImplemented),
		})
	}

	if opts.OfflineCatalog != "" {
		results = append(results, offlineNotWindows())
	}
	return results
}

// aptListsMaxAge: com listas mais velhas que isto, a busca as atualiza antes, como o dnf faz sozinho. O Ubuntu as renova todo dia; o Debian,
// de fábrica, não: sem isto ele pareceria em dia para sempre.
const aptListsMaxAge = time.Hour

// scanApt simula a atualização completa, sem instalar nada. As datas do catálogo vão no resultado: listas velhas produzem falso negativo.
func (s linuxScanner) scanApt(ctx context.Context) protocol.ScanResult {
	start := time.Now()
	r := protocol.ScanResult{Source: SourceApt}
	refreshed := false
	var dead error
	if _, checked := aptMetadataDates(s.readFile, s.listDir, s.modTime); checked == nil || start.Sub(*checked) > aptListsMaxAge {
		// Um repositório fora do ar não impede a busca nos outros: ela sai, com o aviso. Sem o Error-Mode, o apt sem rede nenhuma
		// diz que deu certo.
		_, err := s.run.Run(ctx, aptGetPath, "update", "-qq", "-o", "DPkg::Lock::Timeout=60", "-o", "APT::Update::Error-Mode=any")
		if refreshed = err == nil; !refreshed {
			dead = notRefreshed(err)
		}
	}
	r.CatalogModifiedAt, r.CatalogCheckedAt = aptMetadataDates(s.readFile, s.listDir, s.modTime)
	if refreshed {
		now := time.Now().UTC()
		r.CatalogCheckedAt = &now
	}
	if dead != nil && r.CatalogModifiedAt == nil { // nem as de antes: "nada falta" seria mentira
		r.Error = dead.Error()
		return r
	}

	out, err := s.run.Run(ctx, aptGetPath, "-s", "dist-upgrade")
	r.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.NoSecurityRepo = !hasSecurityRepo(s.listDir)
	list, perr := parseAptSimulation(out)
	if list == nil {
		list = []protocol.MissingUpdate{}
	}
	r.Missing = list
	if err := errors.Join(perr, dead); err != nil {
		r.Error = err.Error()
	}
	return r
}

// scanDnf lista os advisories de segurança pendentes. O dnf baixa metadados sozinho
// quando os locais vencem: a busca pode levar mais de um minuto.
func (s linuxScanner) scanDnf(ctx context.Context) protocol.ScanResult {
	start := time.Now()
	r := protocol.ScanResult{Source: SourceDnf}

	list, err := dnfMissing(ctx, s.run)
	r.DurationMS = time.Since(start).Milliseconds()
	r.Missing = list // a lista parcial vem com o erro
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

// dnfFive diz qual dos dois dnf está no computador: o 5, da Fedora, ou o 4, do RHEL e dos parentes dele.
func dnfFive(ctx context.Context, run platform.Runner) (bool, error) {
	v, err := run.Run(ctx, dnfPath, "--version")
	return strings.HasPrefix(string(v), "dnf5"), err
}

// dnfMissing lista os avisos de segurança pendentes. Há dois dnf na praça, com o mesmo nome: o 5, da Fedora, responde em JSON
// ("dnf advisory"); o 4, do RHEL, do Rocky, do Alma e do Oracle (8 a 10), não conhece esse comando nem o JSON, e a lista vem em colunas.
// Lista com erro: um repositório de fora não respondeu, e o resto foi conferido.
func dnfMissing(ctx context.Context, run platform.Runner) ([]protocol.MissingUpdate, error) {
	five, err := dnfFive(ctx, run)
	if err != nil {
		return nil, err
	}
	list, parse := []string{"-q", "updateinfo", "list", "--security"}, parseDnf4Advisories
	if five {
		list, parse = []string{"advisory", "list", "--security", "--json"}, parseDnfAdvisories
	}
	out, skip, dead, err := skipDead(func(args ...string) ([]byte, error) { return run.Run(ctx, dnfPath, args...) }, list...)
	if err != nil {
		return nil, err
	}
	missing, err := parse(out)
	// As CVEs vêm à parte, na mesma lista com o número delas no lugar do aviso. Do que já foi baixado (-C); sem elas, a lista serve.
	if !five && len(missing) > 0 {
		if out, e := run.Run(ctx, dnfPath, append(skip, "-q", "-C", "updateinfo", "list", "--security", "--with-cve")...); e == nil {
			addCVEs(missing, out)
		}
	}
	return missing, errors.Join(err, dead)
}

// baseRepo: os repositórios da própria distribuição. Sem eles, a lista não vale, e "nada falta" seria mentira.
var baseRepo = regexp.MustCompile(`(?i)^(baseos|appstream|extras|crb|powertools|base|fedora|updates|rhel-|ol[0-9]+_|codeready)`)

var failedRepo = regexp.MustCompile(`repo(?:sitory)? ['"]([A-Za-z0-9._:-]+)['"]`)

// skipDead roda o dnf, que não faz nada em repositório nenhum enquanto um deles não responde (o de um programa que mudou de endereço).
// O de fora da distribuição sai da conta, e a tentativa se repete sem ele. skip: as opções que o deixam de fora; dead: qual foi, e por quê.
func skipDead(run func(args ...string) ([]byte, error), args ...string) (out []byte, skip []string, dead, err error) {
	for {
		if out, err = run(append(slices.Clone(skip), args...)...); err == nil {
			return out, skip, dead, nil
		}
		m := failedRepo.FindStringSubmatch(err.Error())
		if m == nil || baseRepo.MatchString(m[1]) || slices.Contains(skip, "--disablerepo="+m[1]) || len(skip) == 5 {
			return out, skip, dead, err
		}
		skip = append(skip, "--disablerepo="+m[1])
		dead = errors.Join(dead, notRefreshed(err))
	}
}

// notRefreshed: o aviso que vai com a lista, com a linha em que o apt ou o dnf conta qual repositório falhou.
func notRefreshed(err error) error {
	text := err.Error()
	if i := strings.Index(text, "(stderr: "); i >= 0 {
		text = strings.TrimSuffix(text[i+len("(stderr: "):], ")")
	}
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "E: ") || strings.HasPrefix(line, "Error: ") || strings.HasPrefix(line, "W: ") {
			text = line
			break
		}
	}
	return fmt.Errorf("as listas de pacotes não foram renovadas por inteiro, e pode faltar o que saiu agora: %s", texto.Clip(strings.Join(strings.Fields(text), " "), 300))
}

// History: o histórico do dpkg e do dnf entra numa etapa seguinte.
func (linuxScanner) History(ctx context.Context, max int) ([]protocol.UpdateHistoryEntry, error) {
	return nil, ErrNotImplemented
}

// hasSecurityRepo diz se algum repositório do computador é só de correções de segurança (noble-security, trixie-security). Sem ler a lista, supõe que sim.
func hasSecurityRepo(listDir func(string) ([]string, error)) bool {
	names, err := listDir(aptListsDir)
	return err != nil || slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, "-security_") })
}
