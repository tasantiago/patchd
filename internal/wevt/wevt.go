// Package wevt lê os eventos do Windows que o wevtutil escreve (/f:XML ou /f:RenderedXml): uma sequência
// de <Event>, sem raiz. Só a leitura do texto: quem roda o comando é quem chama.
package wevt

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/tasantiago/patchd/internal/texto"
)

// Event é um evento.
type Event struct {
	Provider string
	ID       int64
	Level    int
	At       time.Time
	Message  string
	Data     []string // os valores do EventData, na ordem
	Named    map[string]string
}

type xmlEvent struct {
	System struct {
		Provider struct {
			Name string `xml:"Name,attr"`
		} `xml:"Provider"`
		EventID     string `xml:"EventID"`
		Level       string `xml:"Level"`
		TimeCreated struct {
			SystemTime string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
	} `xml:"System"`
	EventData struct {
		Data []struct {
			Name  string `xml:"Name,attr"`
			Value string `xml:",chardata"`
		} `xml:"Data"`
	} `xml:"EventData"`
	Rendering struct {
		Message string `xml:"Message"`
	} `xml:"RenderingInfo"`
}

// Decode: a saída de um comando do Windows em UTF-8. O wevtutil com /uni:true escreve em
// UTF-16 (com ou sem a marca do começo); sem ela, na página de código do console.
func Decode(b []byte) string {
	if len(b) >= 2 && (b[0] == 0xff && b[1] == 0xfe || b[0] != 0 && b[1] == 0) {
		if b[0] == 0xff {
			b = b[2:]
		}
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(b[2*i:])
		}
		return string(utf16.Decode(u))
	}
	return texto.Clean(string(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
}

// Parse lê os eventos; o que não é evento (um pedaço cortado) encerra a leitura.
func Parse(text string) []Event {
	dec := xml.NewDecoder(strings.NewReader(text))
	dec.Strict = false
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var out []Event
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Event" {
			continue
		}
		var x xmlEvent
		if dec.DecodeElement(&x, &se) != nil {
			return out
		}
		id, _ := strconv.ParseInt(strings.TrimSpace(x.System.EventID), 10, 64)
		level, _ := strconv.Atoi(strings.TrimSpace(x.System.Level))
		at, _ := time.Parse(time.RFC3339Nano, x.System.TimeCreated.SystemTime)
		e := Event{Provider: x.System.Provider.Name, ID: id, Level: level, At: at.UTC(), Message: strings.TrimSpace(x.Rendering.Message), Named: map[string]string{}}
		for _, d := range x.EventData.Data {
			v := strings.TrimSpace(d.Value)
			e.Data = append(e.Data, v)
			if d.Name != "" {
				e.Named[d.Name] = v
			}
		}
		out = append(out, e)
	}
}
