package diag

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Os eventos do Windows pelo wevtutil (/f:RenderedXml): uma sequência de <Event>, sem raiz.

type winEvent struct {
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

// decodeText: a saída de um comando do Windows em UTF-8. O wevtutil com /uni:true escreve em
// UTF-16 (com ou sem a marca do começo); sem ela, na página de código do console.
func decodeText(b []byte) string {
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

// parseWevt lê os eventos; o que não é evento (um pedaço cortado) encerra a leitura.
func parseWevt(text string) []winEvent {
	dec := xml.NewDecoder(strings.NewReader(text))
	dec.Strict = false
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var out []winEvent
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
		e := winEvent{Provider: x.System.Provider.Name, ID: id, Level: level, At: at.UTC(), Message: strings.TrimSpace(x.Rendering.Message), Named: map[string]string{}}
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

// groupWin agrupa por origem e número do evento; a mensagem é a do mais recente.
func groupWin(log string, list []winEvent) []protocol.DiagEvent {
	type key struct {
		src string
		id  int64
	}
	at := map[key]int{}
	var out []protocol.DiagEvent
	for _, e := range list {
		k := key{e.Provider, e.ID}
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, protocol.DiagEvent{Log: log, Source: e.Provider, ID: e.ID, Level: protocol.DiagError})
		}
		g := &out[i]
		g.Count++
		if e.Level == 1 {
			g.Level = protocol.DiagCritical
		}
		if g.Message == "" || e.At.After(g.Last) {
			msg := e.Message
			if msg == "" {
				msg = strings.Join(e.Data, " · ")
			}
			g.Message = msg
		}
		if e.At.After(g.Last) {
			g.Last = e.At
		}
	}
	return out
}

// winCrashes: as quedas de 7 dias. O 41 (a máquina voltou sem ter sido encerrada) e o 6008
// contam o mesmo desligamento: o 6008 só entra quando não há 41 perto dele.
func winCrashes(system, apps []winEvent) []protocol.DiagCrash {
	var set crashSet
	var power []time.Time
	for _, e := range system {
		p := strings.ToLower(e.Provider)
		switch {
		case e.ID == 41 && strings.Contains(p, "kernel-power"):
			power = append(power, e.At)
			if code := e.Named["BugcheckCode"]; code != "" && code != "0" {
				continue // a tela azul conta pelo evento dela (1001)
			}
			set.add(protocol.DiagCrashPower, "", e.At, "")
		case e.ID == 1001 && (strings.Contains(p, "systemerrorreporting") || p == "bugcheck"):
			name := ""
			if len(e.Data) > 0 {
				name = strings.ToUpper(strings.SplitN(e.Data[0], " ", 2)[0])
				name = strings.Replace(name, "0X", "0x", 1)
			}
			set.add(protocol.DiagCrashSystem, name, e.At, "")
		case p == "disk" && (e.ID == 7 || e.ID == 51 || e.ID == 153):
			set.add(protocol.DiagCrashDisk, "", e.At, e.Message)
		case e.ID == 129 && (strings.Contains(p, "stor") || strings.Contains(p, "nvme") || strings.Contains(p, "iastor")):
			set.add(protocol.DiagCrashDisk, "", e.At, e.Message)
		case strings.Contains(p, "ntfs") && (e.ID == 55 || e.ID == 98 && e.Level > 0 && e.Level <= 2):
			set.add(protocol.DiagCrashFiles, "", e.At, e.Message)
		case e.ID == 4101 && strings.Contains(p, "display"):
			set.add(protocol.DiagCrashDriver, "", e.At, "")
		case e.ID == 86 && strings.Contains(p, "kernel-power"):
			set.add(protocol.DiagCrashHeat, "", e.At, "")
		}
	}
	for _, e := range system {
		if e.ID != 6008 {
			continue
		}
		near := false
		for _, at := range power {
			if d := e.At.Sub(at); d > -10*time.Minute && d < 10*time.Minute {
				near = true
			}
		}
		if !near {
			set.add(protocol.DiagCrashPower, "", e.At, "")
		}
	}
	for _, e := range apps {
		if len(e.Data) == 0 {
			continue
		}
		name := e.Data[0]
		if v := e.Named["AppName"]; v != "" {
			name = v
		}
		switch {
		case e.ID == 1000 && e.Provider == "Application Error":
			set.add(protocol.DiagCrashApp, name, e.At, "")
		case e.ID == 1002 && e.Provider == "Application Hang":
			set.add(protocol.DiagCrashHang, name, e.At, "")
		}
	}
	return set.list()
}
