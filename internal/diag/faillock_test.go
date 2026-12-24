package diag

import (
	"testing"
	"time"
)

// O que o faillock respondeu num Rocky 9, depois de três senhas erradas.
const faillockReal = `ana:
When                Type  Source                                           Valid
2026-12-24 01:33:48 SVC   su                                                   V
2026-12-24 01:33:51 SVC   su                                                   V
2026-12-24 01:33:54 SVC   su                                                   V
`

func TestContaTravadaPorSenhaErrada(t *testing.T) {
	agora := time.Date(2026, 12, 24, 1, 36, 0, 0, time.UTC)
	const pam = "auth required pam_env.so\nauth required pam_faillock.so preauth silent deny=5 unlock_time=0\n# auth pam_faillock.so deny=1\nauth sufficient pam_unix.so\n"
	for nome, c := range map[string]struct {
		texto, conf string
		agora       time.Time
		quer        bool
	}{
		"o padrão":                     {faillockReal, "", agora, true},
		"passaram os 10 minutos":       {faillockReal, "", agora.Add(9 * time.Minute), false},
		"só um administrador destrava": {faillockReal, "deny = 3\nunlock_time = 0\n", agora.Add(48 * time.Hour), true},
		"nunca destrava":               {faillockReal, "unlock_time = never\n", agora.Add(48 * time.Hour), true},
		"limite maior":                 {faillockReal, "# deny = 3\ndeny = 5\n", agora, false},
		"o limite que o PAM passa":     {faillockReal, pamFaillock(pam), agora, false},
		"comentado":                    {faillockReal, "# unlock_time = 0\n#deny = 9\n", agora, true},
		"nenhuma senha errada":         {"ana:\nWhen                Type  Source                                           Valid\n", "", agora, false},
	} {
		if got := faillockCounts(c.texto, c.conf, c.agora); got != c.quer {
			t.Errorf("%s: %v", nome, got)
		}
	}
	if p := pamFaillock(pam); faillockCounts(faillockReal+"2026-12-24 01:34:10 SVC   su  V\n2026-12-24 01:34:12 SVC   su  V\n", p, agora.Add(72*time.Hour)) != true {
		t.Errorf("cinco senhas, sem prazo: %q", p)
	}
}
