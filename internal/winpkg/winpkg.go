// Package winpkg faz do agente do Windows o próprio instalador (docs/instalar-no-windows.md): o executável publicado, inteiro, com os dados do
// registro no fim: o endereço do servidor, a CA dele, o token e, se for o caso, o relé. O Windows não olha o que passa do fim do programa, e o
// agente o lê ao abrir. É um arquivo só para levar até o computador, e a cópia que se instala é a publicada, sem os dados.
package winpkg

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// Setup é o que a instalação precisa saber.
type Setup struct {
	Server string `json:"server"` // https://patchd.exemplo:8443
	Token  string `json:"token"`
	CA     string `json:"ca,omitempty"`    // em PEM; vazia: as do sistema
	Relay  string `json:"relay,omitempty"` // host:porta
}

// O fim do arquivo: os dados em JSON, o SHA-256 deles, o tamanho deles (4 bytes) e a marca.
const (
	mark     = "patchd-instalador-1\n"
	tail     = sha256.Size + 4 + len(mark)
	maxSetup = 256 << 10
)

// ErrDamaged: há dados no fim do arquivo, e eles não conferem.
var ErrDamaged = errors.New("o arquivo chegou estragado: baixe o instalador de novo")

// Write escreve o instalador: o agente como foi publicado e os dados no fim.
func Write(w io.Writer, agent io.Reader, s Setup) error {
	if s.Server == "" || s.Token == "" {
		return errors.New("o instalador precisa do endereço do servidor e do token")
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if len(data) > maxSetup {
		return errors.New("os dados do instalador são grandes demais")
	}
	if n, err := io.Copy(w, agent); err != nil {
		return err
	} else if n == 0 {
		return errors.New("o agente publicado está vazio")
	}
	sum := sha256.Sum256(data)
	end := append(data, sum[:]...)
	end = binary.LittleEndian.AppendUint32(end, uint32(len(data))) // #nosec G115 -- até maxSetup
	_, err = w.Write(append(end, mark...))
	return err
}

// Read lê os dados do fim de um executável de total bytes. s nil: não há dados, é o agente comum. size: o tamanho do agente, sem eles.
func Read(r io.ReaderAt, total int64) (s *Setup, size int64, err error) {
	end := make([]byte, tail)
	if total <= int64(tail) {
		return nil, total, nil
	}
	if _, err := r.ReadAt(end, total-int64(tail)); err != nil {
		return nil, total, err
	}
	if !bytes.HasSuffix(end, []byte(mark)) {
		return nil, total, nil
	}
	n := int64(binary.LittleEndian.Uint32(end[sha256.Size:]))
	size = total - int64(tail) - n
	if n > maxSetup || size <= 0 {
		return nil, total, ErrDamaged
	}
	data := make([]byte, n)
	if _, err := r.ReadAt(data, size); err != nil {
		return nil, total, err
	}
	if sum := sha256.Sum256(data); !bytes.Equal(sum[:], end[:sha256.Size]) {
		return nil, total, ErrDamaged
	}
	s = &Setup{}
	if err := json.Unmarshal(data, s); err != nil || s.Server == "" || s.Token == "" {
		return nil, total, ErrDamaged
	}
	return s, size, nil
}

// Agent abre um executável e devolve só o agente que há nele, com os dados do fim, se houver.
func Agent(path string) (f *os.File, agent *io.SectionReader, s *Setup, err error) {
	f, err = os.Open(path) // #nosec G304 -- o próprio executável, ou o instalado
	if err != nil {
		return nil, nil, nil, err
	}
	fi, err := f.Stat()
	if err == nil {
		var size int64
		if s, size, err = Read(f, fi.Size()); err == nil {
			return f, io.NewSectionReader(f, 0, size), s, nil
		}
	}
	_ = f.Close()
	return nil, nil, nil, fmt.Errorf("%s: %w", path, err)
}
