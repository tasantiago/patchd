// Package linuxpkg monta os instaladores do Linux, um .deb e um .rpm, sem as ferramentas de cada um. É como o servidor entrega o agente num
// arquivo só, que se abre com dois cliques ou vai por qualquer ferramenta de distribuição (docs/linux.md). O pacote não é assinado: ele não vem de
// um repositório.
package linuxpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
	"time"
)

// File vai para a pasta do pacote.
type File struct {
	Name string
	Mode int64 // 0755, 0644, 0600
	Data []byte
	Goes bool // o script de instalação o apaga: a falta dele não é defeito
}

// Package é o instalador.
type Package struct {
	Name    string // "patchd-agente"
	Version string // "0.90.0"
	Build   string // distingue dois pacotes da mesma versão: só algarismos
	Arch    string // como o Go chama: amd64, arm64
	Title   string // uma linha
	About   string
	Dir     string // "/usr/lib/patchd-instalador"
	Files   []File
	Install string // roda como root, com os arquivos já no lugar
	Remove  string // roda como root, antes de os arquivos saírem
	At      time.Time
}

var (
	namePattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9.+-]+$`)
	versionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,3}$`)
	buildPattern   = regexp.MustCompile(`^[0-9]{1,20}$`)
	dirPattern     = regexp.MustCompile(`^(/[a-z0-9-]+){2,}$`)
	filePattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	rpmArch        = map[string]string{"amd64": "x86_64", "arm64": "aarch64"}
)

func (p Package) check() error {
	switch {
	case !namePattern.MatchString(p.Name), !dirPattern.MatchString(p.Dir):
		return fmt.Errorf("nome %q ou pasta %q inválidos", p.Name, p.Dir)
	case !versionPattern.MatchString(p.Version), !buildPattern.MatchString(p.Build):
		return fmt.Errorf("versão %q (%q) inválida", p.Version, p.Build)
	case rpmArch[p.Arch] == "":
		return fmt.Errorf("processador %q sem pacote", p.Arch)
	case p.Title == "" || strings.ContainsAny(p.Title, "\r\n"):
		return errors.New("o título é uma linha só")
	case !strings.HasPrefix(p.Install, "#!/bin/sh\n"), !strings.HasPrefix(p.Remove, "#!/bin/sh\n"):
		return errors.New("os scripts são do /bin/sh")
	}
	for _, f := range p.Files {
		if !filePattern.MatchString(f.Name) {
			return fmt.Errorf("arquivo %q inválido", f.Name)
		}
	}
	return nil
}

// DebName e RPMName: o nome do arquivo, como cada distribuição escreve.
func (p Package) DebName() string { return p.Name + "_" + p.Version + "_" + p.Arch + ".deb" }
func (p Package) RPMName() string { return p.Name + "-" + p.Version + "." + rpmArch[p.Arch] + ".rpm" }

// WriteDeb escreve o .deb: um arquivo ar com a versão do formato, os dados do pacote e os arquivos.
func (p Package) WriteDeb(w io.Writer) error {
	if err := p.check(); err != nil {
		return err
	}
	size := 0
	for _, f := range p.Files {
		size += len(f.Data)
	}
	about := strings.ReplaceAll(strings.TrimSpace(p.About), "\n\n", "\n.\n")
	control := fmt.Sprintf("Package: %s\nVersion: %s+%s\nArchitecture: %s\nMaintainer: Equipe de TI <root@localhost>\nInstalled-Size: %d\nSection: admin\nPriority: optional\nDescription: %s\n %s\n",
		p.Name, p.Version, p.Build, p.Arch, (size+1023)/1024, p.Title, strings.ReplaceAll(about, "\n", "\n "))
	meta, err := p.tarball(nil, []File{{Name: "control", Mode: 0o644, Data: []byte(control)}, {Name: "postinst", Mode: 0o755, Data: []byte(p.Install)}, {Name: "prerm", Mode: 0o755, Data: []byte(p.Remove)}})
	if err != nil {
		return err
	}
	var dirs []string
	for d := p.Dir; d != "/"; d = path.Dir(d) {
		dirs = append([]string{"." + d + "/"}, dirs...)
	}
	data, err := p.tarball(dirs, p.Files)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, "!<arch>\n"); err != nil {
		return err
	}
	for _, m := range []File{{Name: "debian-binary", Data: []byte("2.0\n")}, {Name: "control.tar.gz", Data: meta}, {Name: "data.tar.gz", Data: data}} {
		if _, err := fmt.Fprintf(w, "%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.Name, p.At.Unix(), 0, 0, "100644", len(m.Data)); err != nil {
			return err
		}
		if len(m.Data)%2 != 0 { // cada parte começa num byte par
			m.Data = append(m.Data, '\n')
		}
		if _, err := w.Write(m.Data); err != nil {
			return err
		}
	}
	return nil
}

// tarball: as pastas, e os arquivos na última delas.
func (p Package) tarball(dirs []string, files []File) ([]byte, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	t := tar.NewWriter(z)
	last := "./"
	for _, d := range append([]string{last}, dirs...) {
		if err := t.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: d, Mode: 0o755, ModTime: p.At, Uname: "root", Gname: "root", Format: tar.FormatGNU}); err != nil {
			return nil, err
		}
		last = d
	}
	for _, f := range files {
		if err := t.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: last + f.Name, Mode: f.Mode, Size: int64(len(f.Data)), ModTime: p.At, Uname: "root", Gname: "root", Format: tar.FormatGNU}); err != nil {
			return nil, err
		}
		if _, err := t.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err := errors.Join(t.Close(), z.Close()); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
