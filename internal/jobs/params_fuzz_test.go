package jobs

import (
	"encoding/json"
	"reflect"
	"testing"
)

// roundtrip: os parâmetros que passam na conferência, gravados de novo e relidos, passam igual.
// O servidor monta os parâmetros, assina o JSON e o agente lê: uma leitura que aceita e depois
// grava outra coisa (campo que some, valor que muda) faria servidor e agente discordarem.
func roundtrip[T any](t *testing.T, name string, parse func(json.RawMessage) (T, error), raw []byte) {
	p, err := parse(raw)
	if err != nil {
		return
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("%s: aceito e não grava: %v (%s)", name, err, raw)
	}
	q, err := parse(b)
	if err != nil {
		t.Fatalf("%s: aceito, gravado e recusado na volta: %v\nentrada %s\ngravado %s", name, err, raw, b)
	}
	if !reflect.DeepEqual(p, q) {
		t.Fatalf("%s: mudou na volta:\n%#v\n%#v", name, p, q)
	}
}

func FuzzParametrosDosJobs(f *testing.F) {
	for _, s := range []string{
		`{"packages":[{"name":"curl","min_version":"8.18.0-1"}]}`,
		`{"app":"7zip","version":"26.04","type":"exe","sha256":"` + "aa" + `","args":["/S"]}`,
		`{"items":["patchd","temp"]}`,
		`{"delay_seconds":120}`,
		`{"kbs":["KB5066835"]}`,
		`{"target":"x","macs":["00:15:5d:01:02:03"],"network":"192.0.2.0/24"}`,
		`{"updates":[{"label":"macOS Tahoe 26.7.5-25G450","version":"26.7.5"}],"deadline":"2026-12-30T21:00:00Z"}`,
		`{}`, `null`, `[]`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		roundtrip(t, "bios_password", ParseBIOSPasswordParams, raw)
		roundtrip(t, "bios_settings", ParseBIOSSettingsParams, raw)
		roundtrip(t, "cleanup", ParseCleanupParams, raw)
		roundtrip(t, "command", ParseCommandParams, raw)
		roundtrip(t, "macos_update", ParseMacUpdateParams, raw)
		roundtrip(t, "query", ParseQueryParams, raw)
		roundtrip(t, "reboot", ParseRebootParams, raw)
		roundtrip(t, "screen", ParseScreenParams, raw)
		roundtrip(t, "script", ParseScriptParams, raw)
		roundtrip(t, "server_url", ParseServerURLParams, raw)
		roundtrip(t, "shutdown", ParseShutdownParams, raw)
		roundtrip(t, "thirdparty", ParseThirdPartyParams, raw)
		roundtrip(t, "uninstall", ParseUninstallParams, raw)
		roundtrip(t, "update", ParseUpdateParams, raw)
		roundtrip(t, "wake_on_lan", ParseWakeOnLANParams, raw)
		roundtrip(t, "windows_update", ParseWinUpdateParams, raw)
	})
}
