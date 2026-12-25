package macupdate

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/patch"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Os fatos do Mac que decidem a hora de baixar e de instalar: só comandos do próprio sistema, por caminho
// absoluto. O código não depende do sistema em que compila, para ser testado em qualquer um.
const (
	swVersPath  = "/usr/bin/sw_vers"
	sysctlPath  = "/usr/sbin/sysctl"
	pmsetPath   = "/usr/bin/pmset"
	dsclPath    = "/usr/bin/dscl"
	routePath   = "/sbin/route"
	plutilPath  = "/usr/bin/plutil"
	updatePlist = "/Library/Preferences/com.apple.SoftwareUpdate.plist"

	profilesPath = "/usr/bin/profiles"
	profilerPath = "/usr/sbin/system_profiler"
	tccPath      = "/Library/Application Support/com.apple.TCC/TCC.db"
)

const (
	spaceFloor = 15 * gib // o que a Apple costuma pedir para uma atualização da mesma linha
	spaceSlack = 5 * gib
)

func (k *Keeper) osVersion(ctx context.Context) (string, error) {
	out, err := k.Run.Run(ctx, swVersPath, "-productVersion")
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(out))
	if v == "" {
		return "", errors.New("o sw_vers não disse a versão")
	}
	return v, nil
}

// list: as atualizações que a Apple oferece a este Mac agora.
func (k *Keeper) list(ctx context.Context) ([]protocol.MissingUpdate, error) {
	v, err := k.osVersion(ctx)
	if err != nil {
		return nil, err
	}
	out, err := k.Run.Run(ctx, patch.SoftwareUpdatePath, "--list")
	if err != nil {
		return nil, err
	}
	return patch.ParseSoftwareUpdateList(out, v), nil
}

// appleSilicon: nil quando não deu para saber. O agente de Intel, rodando num Apple Silicon pelo Rosetta,
// recebe a mesma resposta: quem responde é o sysctl do sistema.
func (k *Keeper) appleSilicon(ctx context.Context) *bool {
	k.mu.Lock()
	known := k.silicon
	k.mu.Unlock()
	if known != nil {
		return known
	}
	v := false
	out, err := k.Run.Run(ctx, sysctlPath, "-n", "hw.optional.arm64")
	switch text := strings.TrimSpace(string(out)); {
	case text == "1":
		v = true
	case err == nil && (text == "0" || text == ""):
	case err != nil && strings.Contains(err.Error(), "unknown oid"): // os Macs com Intel não têm a chave
	default:
		return nil
	}
	k.mu.Lock()
	k.silicon = &v
	k.mu.Unlock()
	return &v
}

// blockers: o que falta para instalar agora: a tomada e o espaço. fetch: para baixar, também não pelo celular
// da pessoa.
func (k *Keeper) blockers(ctx context.Context, size int64, fetch bool) []string {
	var out []string
	if on, _, ok := k.battery(ctx); ok && on {
		out = append(out, protocol.MacBlockBattery)
	}
	if n, err := k.Free(); err == nil && n < spaceNeeded(size) {
		out = append(out, protocol.MacBlockSpace)
	}
	if fetch && k.hotspot(ctx) {
		out = append(out, protocol.MacBlockHotspot)
	}
	return out
}

// spaceNeeded: o espaço livre para baixar e instalar uma atualização deste tamanho.
func spaceNeeded(size int64) int64 { return max(spaceFloor, 2*size+spaceSlack) }

var chargePattern = regexp.MustCompile(`(\d{1,3})%`)

// battery: on, se o Mac está gastando a bateria agora; ok falso, se não tem bateria ou não deu para ler.
func (k *Keeper) battery(ctx context.Context) (on bool, charge int, ok bool) {
	out, err := k.Run.Run(ctx, pmsetPath, "-g", "batt")
	if err != nil {
		return false, 0, false
	}
	return parseBattery(string(out))
}

func parseBattery(text string) (on bool, charge int, ok bool) {
	if !strings.Contains(text, "InternalBattery") {
		return false, 0, false
	}
	if m := chargePattern.FindStringSubmatch(text); m != nil {
		charge, _ = strconv.Atoi(m[1])
	}
	return strings.Contains(text, "'Battery Power'"), charge, true
}

var gatewayPattern = regexp.MustCompile(`(?m)^\s*gateway:\s*(\S+)`)

// hotspot: a internet vem do Acesso Pessoal de um iPhone, que usa sempre a rede 172.20.10.0/28. O de outros
// aparelhos não tem sinal que se possa conferir.
func (k *Keeper) hotspot(ctx context.Context) bool {
	out, err := k.Run.Run(ctx, routePath, "-n", "get", "default")
	if err != nil {
		return false
	}
	m := gatewayPattern.FindSubmatch(out)
	return m != nil && string(m[1]) == "172.20.10.1"
}

// Owners: as contas locais com o token seguro, que são as que podem autorizar a atualização no Apple
// Silicon. ok falso: não deu para ler.
func (k *Keeper) Owners(ctx context.Context) ([]string, bool) {
	out, err := k.Run.Run(ctx, dsclPath, ".", "-list", "/Users", "AuthenticationAuthority")
	if err != nil {
		return nil, false
	}
	return parseOwners(string(out)), true
}

// parseOwners: uma conta por linha, com as formas de autenticação dela; as continuações vêm recuadas.
func parseOwners(text string) []string {
	owners := []string{}
	name := ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			name = f[0]
		}
		if name != "" && !strings.HasPrefix(name, "_") && strings.Contains(line, ";SecureToken;") && !slices.Contains(owners, name) {
			owners = append(owners, name)
		}
	}
	return owners
}

// Auto: as preferências da atualização automática. nil: não deu para ler.
func (k *Keeper) Auto(ctx context.Context) *protocol.MacAuto {
	out, err := k.Run.Run(ctx, plutilPath, "-p", updatePlist)
	if err != nil {
		return nil
	}
	a := parseAuto(string(out))
	return &a
}

var plistFlag = regexp.MustCompile(`(?m)^\s*"([A-Za-z]+)" => (1|0|true|false)\s*$`)

func parseAuto(text string) protocol.MacAuto {
	got := map[string]*bool{}
	for _, m := range plistFlag.FindAllStringSubmatch(text, -1) {
		v := m[2] == "1" || m[2] == "true"
		got[m[1]] = &v
	}
	a := protocol.MacAuto{Check: got["AutomaticCheckEnabled"], Download: got["AutomaticDownload"], Install: got["AutomaticallyInstallMacOSUpdates"]}
	if c, d := got["CriticalUpdateInstall"], got["ConfigDataInstall"]; c != nil || d != nil {
		v := (c == nil || *c) && (d == nil || *d)
		a.Security = &v
	}
	return a
}

var (
	enrolled  = regexp.MustCompile(`(?m)^MDM enrollment: (Yes|No)`)
	mdmServer = regexp.MustCompile(`(?m)^MDM server: *(\S+)`)
)

// parseEnrollment lê o "profiles status -type enrollment".
func parseEnrollment(text string) *string {
	m := enrolled.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	if m[1] == "No" {
		return new("")
	}
	host := "servidor não informado"
	if s := mdmServer.FindStringSubmatch(text); s != nil {
		host = s[1]
		if u, err := url.Parse(s[1]); err == nil && u.Host != "" {
			host = u.Host
		}
	}
	return &host
}

// slowEvery: o que só muda quando alguém mexe no Mac é lido uma vez por hora, e não a cada contato.
const slowEvery = time.Hour

// slow é um desses fatos. v nil, com at: o Mac respondeu e não diz.
type slow[T any] struct {
	v  *T
	at time.Time
}

// get devolve o que já se sabe ou lê de novo. O que falhou é lido outra vez no próximo contato.
func (f *slow[T]) get(k *Keeper, read func() (*T, error)) *T {
	k.mu.Lock()
	v, fresh := f.v, k.Now().Sub(f.at) < slowEvery
	k.mu.Unlock()
	if fresh {
		return v
	}
	v, err := read()
	if err != nil {
		return nil
	}
	k.mu.Lock()
	f.v, f.at = v, k.Now()
	k.mu.Unlock()
	return v
}

// mdm: o servidor de MDM em que este Mac está registrado; "" nenhum. nil: não deu para ler.
func (k *Keeper) mdm(ctx context.Context) *string {
	return k.enrolled.get(k, func() (*string, error) {
		out, err := k.Run.Run(ctx, profilesPath, "status", "-type", "enrollment")
		return parseEnrollment(string(out)), err
	})
}

// activationLock: o Mac está preso à Conta Apple de alguém, que ligou o Buscar Mac. nil: este modelo não tem o bloqueio, ou não deu
// para ler.
func (k *Keeper) activationLock(ctx context.Context) *bool {
	return k.locked.get(k, func() (*bool, error) {
		out, err := k.Run.Run(ctx, profilerPath, "SPHardwareDataType", "-json")
		return parseActivationLock(out), err
	})
}

// parseActivationLock lê o "system_profiler SPHardwareDataType -json".
func parseActivationLock(data []byte) *bool {
	var sp struct {
		Items []struct {
			Status string `json:"activation_lock_status"`
		} `json:"SPHardwareDataType"`
	}
	if json.Unmarshal(data, &sp) != nil || len(sp.Items) == 0 {
		return nil
	}
	switch sp.Items[0].Status {
	case "activation_lock_enabled":
		return new(true)
	case "activation_lock_disabled":
		return new(false)
	}
	return nil
}

// openTCC: o macOS só deixa abrir este arquivo quem tem o Acesso Total ao Disco, mesmo sendo root. Nada é lido.
func openTCC() error {
	f, err := os.Open(tccPath)
	if err != nil {
		return err
	}
	return f.Close()
}

// fullDisk: o agente tem o Acesso Total ao Disco. nil: não deu para saber.
func (k *Keeper) fullDisk() *bool {
	switch err := k.OpenTCC(); {
	case err == nil:
		return new(true)
	case errors.Is(err, fs.ErrPermission):
		return new(false)
	}
	return nil
}

// State monta o que vai no estado de cada check-in.
func (k *Keeper) State(ctx context.Context) *protocol.MacState {
	if k == nil {
		return nil
	}
	s := &protocol.MacState{AppleSilicon: k.appleSilicon(ctx), Auto: k.Auto(ctx), Update: k.Report(), MDM: k.mdm(ctx), FullDisk: k.fullDisk(), ActivationLock: k.activationLock(ctx)}
	if owners, ok := k.Owners(ctx); ok {
		s.Owners = owners
	}
	return s
}
