package usbstore

import (
	"bytes"
	"encoding/xml"
	"strconv"
	"strings"
)

// A saída do diskutil do macOS (plist), lida em todo sistema para testar.

// wholeDisks: os discos inteiros de "diskutil list -plist external physical".
func wholeDisks(plist []byte) (out []string) {
	walk(plist, func(key, kind, val string) {
		if key == "WholeDisks" && kind == "string" && strings.HasPrefix(val, "disk") && len(val) < 16 {
			out = append(out, val)
		}
	})
	return out
}

// diskInfo: o aparelho de "diskutil info -plist diskN". ok falso: não é USB, ou está sem mídia.
func diskInfo(plist []byte) (d Device, ok bool) {
	bus := ""
	walk(plist, func(key, kind, val string) {
		switch {
		case key == "BusProtocol" && kind == "string":
			bus = val
		case key == "MediaName" && kind == "string":
			d.Name = strings.TrimSpace(strings.TrimSuffix(val, " Media"))
		case key == "TotalSize" && kind == "integer":
			d.Bytes, _ = strconv.ParseUint(val, 10, 64)
		}
	})
	return d, bus == "USB" && d.Bytes > 0 && !cardReader(d.Name)
}

// walk percorre os textos e os números de um plist, cada um com o último nome de campo que veio antes.
func walk(plist []byte, f func(key, kind, val string)) {
	dec := xml.NewDecoder(bytes.NewReader(plist))
	key, kind, val := "", "", ""
	for {
		t, err := dec.Token()
		if err != nil { // o fim, ou uma saída cortada
			return
		}
		switch t := t.(type) {
		case xml.StartElement:
			kind, val = t.Name.Local, ""
		case xml.CharData:
			val += string(t)
		case xml.EndElement:
			switch kind {
			case "key":
				key = val
			case "string", "integer":
				f(key, kind, val)
			}
			kind = ""
		}
	}
}
