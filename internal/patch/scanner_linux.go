package patch

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// linuxScanner busca atualizações pelo gerenciador da distribuição (apt ou dnf).
type linuxScanner struct {
	run      platform.Runner
	readFile func(string) ([]byte, error)
	listDir  func(string) ([]string, error)
	modTime  func(string) (time.Time, error)
	// inContainer: nil nos testes (nunca em container).
	inContainer func() (bool, string)
}

// New devolve o scanner do SO atual.
func New(run platform.Runner) Scanner {
	return linuxScanner{run: run, readFile: os.ReadFile, listDir: listDirNames, modTime: fileModTime, inContainer: platform.InContainer}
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
	if _, checked := aptMetadataDates(s.readFile, s.listDir, s.modTime); checked == nil || start.Sub(*checked) > aptListsMaxAge {
		// Um repositório fora do ar não impede a busca nos outros: quem conta a falha é o diagnóstico.
		_, err := s.run.Run(ctx, aptGetPath, "update", "-qq", "-o", "DPkg::Lock::Timeout=60")
		refreshed = err == nil
	}
	r.CatalogModifiedAt, r.CatalogCheckedAt = aptMetadataDates(s.readFile, s.listDir, s.modTime)
	if refreshed {
		now := time.Now().UTC()
		r.CatalogCheckedAt = &now
	}

	out, err := s.run.Run(ctx, aptGetPath, "-s", "dist-upgrade")
	r.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		r.Error = err.Error()
		return r
	}
	list, perr := parseAptSimulation(out)
	if list == nil {
		list = []protocol.MissingUpdate{}
	}
	r.Missing = list
	if perr != nil {
		r.Error = perr.Error()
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

// dnfMissing lista os avisos de segurança pendentes. Há dois dnf na praça, com o mesmo nome: o 5, da Fedora, responde em JSON
// ("dnf advisory"); o 4, do RHEL, do Rocky, do Alma e do Oracle (8 a 10), não conhece esse comando nem o JSON, e a lista vem em colunas.
func dnfMissing(ctx context.Context, run platform.Runner) ([]protocol.MissingUpdate, error) {
	v, err := run.Run(ctx, dnfPath, "--version")
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(string(v), "dnf5") {
		out, err := run.Run(ctx, dnfPath, "advisory", "list", "--security", "--json")
		if err != nil {
			return nil, err
		}
		return parseDnfAdvisories(out)
	}
	out, err := run.Run(ctx, dnfPath, "-q", "updateinfo", "list", "--security")
	if err != nil {
		return nil, err
	}
	list, err := parseDnf4Advisories(out)
	// As CVEs vêm à parte, na mesma lista com o número delas no lugar do aviso. Do que já foi baixado (-C); sem elas, a lista serve.
	if len(list) > 0 {
		if out, e := run.Run(ctx, dnfPath, "-q", "-C", "updateinfo", "list", "--security", "--with-cve"); e == nil {
			addCVEs(list, out)
		}
	}
	return list, err
}

// History: o histórico do dpkg e do dnf entra numa etapa seguinte.
func (linuxScanner) History(ctx context.Context, max int) ([]protocol.UpdateHistoryEntry, error) {
	return nil, ErrNotImplemented
}
