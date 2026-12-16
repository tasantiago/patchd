package sensor

import (
	"bufio"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// As pastas compartilhadas no Linux e no macOS (jobs.SensorShares), a mesma resposta do
// Windows (shares.go): o nome, a pasta, se está oculta e se está aberta a todos.
//
//   - Linux: o Samba (smb.conf: guest ok/public, read only/writable, browseable, available,
//     [homes], include) e o NFS (/etc/exports e /etc/exports.d: um cliente "*" ou sem host
//     é todo mundo; rw é alteração). Rodando: o smbd na lista de processos; o nfsd pelas
//     threads do kernel (/proc/fs/nfsd/threads).
//   - macOS: o sharing -l (SMB e AFP, com o acesso de convidado).
//
// Só leitura: o agente lê a configuração, não abre os compartilhamentos.

// UnixShare: um compartilhamento do Linux ou do Mac.
type UnixShare struct {
	Name, Path string
	Proto      string // "SMB", "NFS", "AFP"
	Hidden     bool
	Open       string // "alteração", "leitura" ou "" (só quem tem conta)
	Note       string // o acesso, em palavras
	Printer    bool   // impressora compartilhada (fica fora da lista)
}

// UnixShareList: os compartilhamentos e o que se sabe dos serviços.
type UnixShareList struct {
	Shares []UnixShare
	// Stopped: os serviços com compartilhamento configurado que não estão rodando.
	Stopped []string
}

// unixShares: a resposta da pergunta, no formato da do Windows.
func (s Sensors) unixShares(filter string) jobs.QueryAnswer {
	list, err := s.UnixShares()
	if err != nil {
		return jobs.QueryAnswer{Value: "erro ao ler os compartilhamentos", Extra: err.Error()}
	}
	needle := strings.ToLower(filter)
	var items []protocol.AnswerItem
	printers, openChange, openRead := 0, 0, 0
	for _, sh := range list.Shares {
		if sh.Printer {
			printers++
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(sh.Name), needle) && !strings.Contains(strings.ToLower(sh.Path), needle) {
			continue
		}
		note := sh.Note
		switch sh.Open {
		case "alteração":
			openChange++
			note = "aberto a todos com alteração · " + note
		case "leitura":
			openRead++
			note = "aberto a todos para leitura · " + note
		}
		kind := sh.Proto + " visível"
		if sh.Hidden {
			kind = sh.Proto + " oculto"
		}
		if sh.Proto == "NFS" {
			kind = "NFS" // o NFS não tem lista para navegar: nem visível, nem oculto
		}
		items = append(items, protocol.AnswerItem{Key: strings.ToLower(sh.Proto + ":" + sh.Name), Name: sh.Name, Source: kind, Where: sh.Path,
			Note: strings.TrimSuffix(note, " · ")})
	}
	slices.SortFunc(items, func(a, b protocol.AnswerItem) int { return strings.Compare(a.Key, b.Key) })
	extra := fmt.Sprintf("%d pasta(s) compartilhada(s)", len(items))
	if openChange+openRead > 0 {
		extra += fmt.Sprintf("; abertas a todos: %d com alteração, %d só leitura", openChange, openRead)
	}
	if printers > 0 {
		extra += fmt.Sprintf("; %d impressora(s) compartilhada(s) fora da lista", printers)
	}
	if len(items) > 0 && len(list.Stopped) > 0 {
		extra += "; configurado mas parado (nada acessível pela rede por ele agora): " + strings.Join(list.Stopped, ", ")
	}
	value := "com pastas compartilhadas"
	switch {
	case len(items) == 0 && needle != "":
		value = "não encontrado"
	case len(items) == 0:
		value = "nenhuma pasta compartilhada"
	case openChange > 0:
		value = "com pasta aberta a todos com alteração"
	case needle != "":
		value = "encontrado"
	}
	return jobs.QueryAnswer{Value: value, Extra: extra, Items: items}
}

// --- Samba ------------------------------------------------------------------------------

// smbBool: os valores de sim e não do smb.conf.
func smbBool(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "yes", "true", "1", "on":
		return true, true
	case "no", "false", "0", "off":
		return false, true
	}
	return false, false
}

// smbKey: a chave sem espaços nem maiúsculas ("Guest OK" = "guestok").
func smbKey(k string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(k), " ", ""))
}

// parseSmbConf lê o smb.conf (com os include = de caminho absoluto, até 3 níveis). read
// devolve o conteúdo de um arquivo.
func parseSmbConf(path string, read func(string) ([]byte, error)) []UnixShare {
	type section struct {
		name string
		kv   map[string]string
	}
	var sections []section
	var cur *section
	var load func(p string, depth int)
	load = func(p string, depth int) {
		b, err := read(p)
		if err != nil || depth > 3 {
			return
		}
		sc := bufio.NewScanner(strings.NewReader(string(b)))
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		var pending string
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if strings.HasSuffix(line, `\`) { // continuação
				pending += strings.TrimSuffix(line, `\`) + " "
				continue
			}
			line, pending = pending+line, ""
			if line == "" || line[0] == '#' || line[0] == ';' {
				continue
			}
			if line[0] == '[' {
				if end := strings.IndexByte(line, ']'); end > 1 {
					sections = append(sections, section{name: strings.TrimSpace(line[1:end]), kv: map[string]string{}})
					cur = &sections[len(sections)-1]
				}
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k, v = smbKey(k), strings.TrimSpace(v)
			if k == "include" && strings.HasPrefix(v, "/") && !strings.Contains(v, "%") {
				load(v, depth+1)
				continue
			}
			if cur != nil {
				cur.kv[k] = v
			}
		}
	}
	load(path, 0)
	global := map[string]string{}
	for _, s := range sections {
		if strings.EqualFold(s.name, "global") {
			for k, v := range s.kv {
				global[k] = v
			}
		}
	}
	get := func(s section, keys ...string) (bool, bool) {
		for _, src := range []map[string]string{s.kv, global} {
			for _, k := range keys {
				if v, ok := src[k]; ok {
					if b, ok := smbBool(v); ok {
						return b, true
					}
				}
			}
		}
		return false, false
	}
	var out []UnixShare
	for _, s := range sections {
		name := s.name
		if strings.EqualFold(name, "global") {
			continue
		}
		if on, set := get(s, "available"); set && !on {
			continue
		}
		if printable, _ := get(s, "printable", "printok"); printable || strings.EqualFold(name, "printers") || strings.EqualFold(name, "print$") {
			out = append(out, UnixShare{Name: name, Proto: "SMB", Printer: true})
			continue
		}
		sh := UnixShare{Name: name, Path: s.kv["path"], Proto: "SMB", Hidden: strings.HasSuffix(name, "$")}
		if strings.EqualFold(name, "homes") && sh.Path == "" {
			sh.Path = "(a pasta pessoal de cada usuário)"
		}
		if b, set := get(s, "browseable", "browsable"); set && !b {
			sh.Hidden = true
		}
		write := false
		if ro, set := get(s, "readonly"); set {
			write = !ro
		}
		if w, set := get(s, "writable", "writeable", "writeok"); set {
			write = w
		}
		guest, _ := get(s, "guestok", "public")
		access := "leitura para quem tem conta"
		if write {
			access = "leitura e alteração para quem tem conta"
		}
		if users := strings.TrimSpace(s.kv["validusers"]); users != "" {
			access += " (só: " + users + ")"
		}
		if guest {
			sh.Open = "leitura"
			if write {
				sh.Open = "alteração"
			}
			access = "convidado sem senha (guest ok)"
			if write {
				access += ", com alteração"
			}
		}
		sh.Note = access
		out = append(out, sh)
	}
	return out
}

// --- NFS --------------------------------------------------------------------------------

// parseExports lê o /etc/exports: "pasta cliente(opções) ...". Um cliente "*" ou só
// "(opções)" é todo mundo; sem opções, o padrão é só leitura.
func parseExports(content string) []UnixShare {
	var out []UnixShare
	sc := bufio.NewScanner(strings.NewReader(content))
	var pending string
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasSuffix(line, `\`) {
			pending += strings.TrimSuffix(line, `\`) + " "
			continue
		}
		line, pending = pending+line, ""
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		var path, rest string
		if line[0] == '"' {
			end := strings.IndexByte(line[1:], '"')
			if end < 0 {
				continue
			}
			path, rest = line[1:end+1], line[end+2:]
		} else {
			path, rest, _ = strings.Cut(line, " ")
			if i := strings.IndexAny(path, "\t"); i >= 0 {
				path, rest = path[:i], path[i:]+" "+rest
			}
		}
		if !strings.HasPrefix(path, "/") {
			continue
		}
		sh := UnixShare{Name: path, Path: path, Proto: "NFS"}
		var clients []string
		for _, c := range strings.Fields(rest) {
			host, opts, _ := strings.Cut(c, "(")
			opts = strings.TrimSuffix(opts, ")")
			rw := slices.Contains(strings.Split(opts, ","), "rw")
			if host == "" || host == "*" {
				host = "todos"
				if rw {
					sh.Open = "alteração"
				} else if sh.Open == "" {
					sh.Open = "leitura"
				}
			}
			mode := "leitura"
			if rw {
				mode = "alteração"
			}
			clients = append(clients, host+" ("+mode+")")
		}
		if len(clients) == 0 { // sem cliente: todo mundo, só leitura
			sh.Open, clients = "leitura", []string{"todos (leitura)"}
		}
		sh.Note = "clientes: " + strings.Join(clients, ", ")
		out = append(out, sh)
	}
	return out
}

// --- macOS ------------------------------------------------------------------------------

// parseSharingList lê a saída do sharing -l: blocos "name:"/"path:" com os serviços (smb,
// afp) entre chaves, cada um com shared e guest access.
func parseSharingList(out string) []UnixShare {
	type block struct {
		name, path string
		protos     map[string]map[string]string
	}
	var blocks []block
	var cur *block
	var proto string
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		raw := sc.Text()
		line := strings.TrimSpace(raw)
		k, v, ok := strings.Cut(line, ":")
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch {
		case line == "}":
			proto = ""
		case ok && strings.HasPrefix(v, "{"):
			proto = k
			if cur != nil {
				cur.protos[proto] = map[string]string{}
			}
		case ok && proto != "" && cur != nil:
			cur.protos[proto][k] = v
		case ok && k == "name" && !strings.HasPrefix(raw, "\t") && !strings.HasPrefix(raw, " "):
			blocks = append(blocks, block{name: v, protos: map[string]map[string]string{}})
			cur = &blocks[len(blocks)-1]
		case ok && k == "path" && cur != nil:
			cur.path = v
		}
	}
	var shares []UnixShare
	for _, b := range blocks {
		for _, p := range []string{"smb", "afp"} {
			kv := b.protos[p]
			if kv == nil || kv["shared"] != "1" {
				continue
			}
			sh := UnixShare{Name: cmpOr(kv["name"], b.name), Path: b.path, Proto: strings.ToUpper(p), Note: "quem tem conta no Mac"}
			if kv["guest access"] == "1" {
				sh.Open = "leitura"
				sh.Note = "convidado sem senha (a escrita depende das permissões da pasta)"
				if kv["read only"] == "0" {
					sh.Open, sh.Note = "alteração", "convidado sem senha, sem só leitura"
				}
			}
			shares = append(shares, sh)
		}
	}
	return shares
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// --- leitura no sistema -------------------------------------------------------------------

// linuxShares: o Samba e o NFS desta máquina.
func linuxShares(read func(string) ([]byte, error), glob func(string) ([]string, error), running func(string) bool) (UnixShareList, error) {
	var out UnixShareList
	smb := parseSmbConf("/etc/samba/smb.conf", read)
	out.Shares = append(out.Shares, smb...)
	if slices.ContainsFunc(smb, func(s UnixShare) bool { return !s.Printer }) && !running("smbd") {
		out.Stopped = append(out.Stopped, "Samba (smbd)")
	}
	files := []string{"/etc/exports"}
	if more, err := glob("/etc/exports.d/*.exports"); err == nil {
		files = append(files, more...)
	}
	nfs := 0
	for _, f := range files {
		if b, err := read(f); err == nil {
			list := parseExports(string(b))
			nfs += len(list)
			out.Shares = append(out.Shares, list...)
		}
	}
	if nfs > 0 && !running("nfsd") {
		out.Stopped = append(out.Stopped, "servidor NFS (nfsd)")
	}
	return out, nil
}

// nfsdRunning: as threads do servidor NFS do kernel (0 ou sem o arquivo: parado).
func nfsdRunning(read func(string) ([]byte, error)) bool {
	b, err := read("/proc/fs/nfsd/threads")
	return err == nil && strings.TrimSpace(string(b)) != "" && strings.TrimSpace(string(b)) != "0"
}
