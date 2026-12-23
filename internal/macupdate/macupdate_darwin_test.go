package macupdate

import (
	"context"
	"encoding/json"
	"os/exec"
	"os/user"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Num Mac de verdade, só leitura: as respostas do sistema que decidem a atualização são entendidas.
func TestEstadoDoMacDeVerdade(t *testing.T) {
	k := New(t.TempDir())
	ctx := context.Background()
	s := k.State(ctx)
	b, _ := json.MarshalIndent(s, "", "  ")
	t.Logf("%s", b)
	if s.AppleSilicon == nil || *s.AppleSilicon != (runtime.GOARCH == "arm64") {
		t.Errorf("processador: %v num %s", s.AppleSilicon, runtime.GOARCH)
	}
	if s.Owners == nil {
		t.Fatal("as contas com o token seguro não foram lidas")
	}
	// Quem o sysadminctl diz que tem o token é quem está na lista (ele responde pela saída de erro).
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("/usr/sbin/sysadminctl", "-secureTokenStatus", me.Username).CombinedOutput()
	t.Logf("sysadminctl: %s", out)
	if has := strings.Contains(string(out), "is ENABLED"); has != slices.Contains(s.Owners, me.Username) {
		t.Errorf("%s: o sysadminctl diz %v, e a lista é %v", me.Username, has, s.Owners)
	}
	if s.MDM == nil || *s.MDM != "" {
		t.Errorf("o executor do CI não está em MDM nenhum: %v", s.MDM)
	}
	hw, err := exec.CommandContext(ctx, "/usr/sbin/system_profiler", "SPHardwareDataType", "-json").Output()
	if err != nil {
		t.Fatal(err)
	}
	if diz := strings.Contains(string(hw), `"activation_lock_status"`); diz != (s.ActivationLock != nil) {
		t.Errorf("Bloqueio de Ativação: %v, e o system_profiler o diz: %v", s.ActivationLock, diz)
	}
	if v, err := k.osVersion(ctx); err != nil || !strings.Contains(v, ".") {
		t.Errorf("versão do macOS: %q %v", v, err)
	}
	if k.hotspot(ctx) {
		t.Error("o executor do CI não está no celular de ninguém")
	}
	list, err := k.list(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range list {
		t.Logf("a Apple oferece: %s (%s, %s, reinicia: %v)", u.ID, u.Classification, sizeText(u.SizeBytes), u.RestartRequired)
		if u.Title == "" || u.FixedVersion == "" || u.SizeBytes == 0 {
			t.Errorf("item lido pela metade: %+v", u)
		}
	}
}
