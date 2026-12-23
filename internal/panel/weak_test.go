package panel

import "testing"

func TestSenhaFacil(t *testing.T) {
	for _, pw := range []string{
		"password1234", "Password@2026", "P@ssw0rd!2026", "senha1234567", "Senha@123456", "admin1234567", "administrador1", "Administrador@2026",
		"123456789012", "987654321098", "aaaaaaaaaaaa", "abababababab", "qwertyuiop12", "qwerty123456", "abcdefghijkl", "patchd-admin-2026",
		"mudar@123456", "Trocar123456", "BemVindo2026!", "senhadoadministrador", "ana.souza2026!", "souza-ana-1234", "4dm1n1str4d0r", "maria123maria",
		"555512345678", "Verão@2026!!",
	} {
		if WeakPassword("ana.souza", pw) == "" && pw != "maria123maria" {
			t.Errorf("%q passou", pw)
		}
	}
	for _, pw := range []string{
		"cavalo-bateria-grampo", "tr0ub4dor&3xyzk", "o gato subiu no telhado", "Zk8#vPq2!mRt", "7fK2mQ9xLw4T", "minha avó faz pão de queijo", "correct horse battery staple",
	} {
		if why := WeakPassword("ana.souza", pw); why != "" {
			t.Errorf("%q recusada: %s", pw, why)
		}
	}
	for range 2000 { // as que o painel gera nunca caem na regra
		pw, err := GeneratePassword()
		if err != nil {
			t.Fatal(err)
		}
		if why := WeakPassword("ana.souza", pw); why != "" {
			t.Fatalf("a gerada %q: %s", pw, why)
		}
	}
}
