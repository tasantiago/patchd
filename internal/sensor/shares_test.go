package sensor

import (
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

// sidBytes monta o SID binário de "S-1-<auth>-<sub>...".
func sidBytes(auth byte, subs ...uint32) []byte {
	b := []byte{1, byte(len(subs)), 0, 0, 0, 0, 0, auth}
	for _, s := range subs {
		b = binary.LittleEndian.AppendUint32(b, s)
	}
	return b
}

type aceSpec struct {
	deny bool
	mask uint32
	sid  []byte
}

// sdBytes monta o descritor autorrelativo com o DACL das permissões (o formato do registro).
func sdBytes(aces ...aceSpec) []byte {
	var acl []byte
	for _, a := range aces {
		typ := byte(0)
		if a.deny {
			typ = 1
		}
		size := 8 + len(a.sid)
		acl = append(acl, typ, 0)
		acl = binary.LittleEndian.AppendUint16(acl, uint16(size))
		acl = binary.LittleEndian.AppendUint32(acl, a.mask)
		acl = append(acl, a.sid...)
	}
	hdr := []byte{2, 0}
	hdr = binary.LittleEndian.AppendUint16(hdr, uint16(8+len(acl)))
	hdr = binary.LittleEndian.AppendUint16(hdr, uint16(len(aces)))
	hdr = append(hdr, 0, 0)
	sd := []byte{1, 0}
	sd = binary.LittleEndian.AppendUint16(sd, 0x8004) // autorrelativo, com DACL
	sd = binary.LittleEndian.AppendUint32(sd, 0)      // dono
	sd = binary.LittleEndian.AppendUint32(sd, 0)      // grupo
	sd = binary.LittleEndian.AppendUint32(sd, 0)      // SACL
	sd = binary.LittleEndian.AppendUint32(sd, 20)     // DACL logo depois do cabeçalho
	return append(append(sd, hdr...), acl...)
}

var (
	sidTodos   = sidBytes(1, 0)
	sidAdmins  = sidBytes(5, 32, 544)
	sidDomUser = sidBytes(5, 21, 1111, 2222, 3333, 513)
	sidOutro   = sidBytes(5, 21, 1111, 2222, 3333, 4321)
)

func TestDescritorDoCompartilhamento(t *testing.T) {
	aces, null, err := parseShareSD(sdBytes(aceSpec{mask: 0x1301bf, sid: sidTodos}, aceSpec{mask: shareFull, sid: sidAdmins}))
	if err != nil || null || len(aces) != 2 || aces[0].SID != "S-1-1-0" || aces[1].SID != "S-1-5-32-544" || !aces[0].Allow {
		t.Fatalf("%+v %v %v", aces, null, err)
	}
	for nome, c := range map[string]struct {
		sd         []byte
		text, open string
	}{
		"todos com alteração":   {sdBytes(aceSpec{mask: 0x1301bf, sid: sidTodos}, aceSpec{mask: shareFull, sid: sidAdmins}), "Todos: alteração; Administradores: total", "alteração"},
		"todos só leitura":      {sdBytes(aceSpec{mask: 0x1200a9, sid: sidTodos}), "Todos: leitura", "leitura"},
		"usuários do domínio":   {sdBytes(aceSpec{mask: shareFull, sid: sidDomUser}), "Usuários do domínio: total", "alteração"},
		"conta específica":      {sdBytes(aceSpec{mask: shareFull, sid: sidOutro}), "S-1-5-21-1111-2222-3333-4321: total", ""},
		"todos negado":          {sdBytes(aceSpec{deny: true, mask: shareFull, sid: sidTodos}, aceSpec{mask: shareFull, sid: sidTodos}), "Todos: negado (total); Todos: total", ""},
		"sem permissão gravada": {nil, "sem permissão própria gravada", "leitura"},
		"ilegível":              {[]byte{1, 0, 4}, "permissões ilegíveis", ""},
		"DACL nulo":             {[]byte{1, 0, 0x04, 0x80, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, "todos com acesso total", "alteração"},
	} {
		text, open := shareAccess(c.sd)
		if !strings.Contains(text, c.text) || open != c.open {
			t.Errorf("%s: %q %q", nome, text, open)
		}
	}
	// Descritores cortados ou com tamanhos mentirosos não derrubam nada.
	full := sdBytes(aceSpec{mask: shareFull, sid: sidTodos})
	for i := range full {
		_, _, _ = parseShareSD(full[:i])
	}
	bad := append([]byte(nil), full...)
	binary.LittleEndian.PutUint16(bad[22:24], 0xffff) // o tamanho do ACL além do fim
	if _, _, err := parseShareSD(bad); err == nil {
		t.Error("ACL maior que o descritor aceito")
	}
}

func FuzzDescritorDoCompartilhamento(f *testing.F) {
	f.Add(sdBytes(aceSpec{mask: shareFull, sid: sidTodos}))
	f.Add([]byte{1, 0, 4, 0x80})
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _, _ = parseShareSD(b)
		_, _ = shareAccess(b)
	})
}

func TestPerguntaDasPastasCompartilhadas(t *testing.T) {
	list := ShareList{ServerRunning: true, Shares: []Share{
		{Name: "Publico", Fields: []string{"Path=D:\\Publico", "Type=0", "Remark=arquivos do setor"}, Security: sdBytes(aceSpec{mask: 0x1301bf, sid: sidTodos})},
		{Name: "Projetos$", Fields: []string{"Path=E:\\Projetos", "Type=0"}, Security: sdBytes(aceSpec{mask: shareFull, sid: sidAdmins})},
		{Name: "print$", Fields: []string{"Path=C:\\Windows\\system32\\spool\\drivers", "Type=0"}},
		{Name: "HP-SALA", Fields: []string{"Path=HP-SALA,LocalsplOnly", "Type=1"}},
		{Name: "D$", Fields: []string{"Path=D:\\", "Type=2147483648"}},
	}}
	s := Sensors{Shares: func() (ShareList, error) { return list, nil }}
	a := s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares})
	if a.Value != "com pasta aberta a todos com alteração" || len(a.Items) != 2 || a.Items[0].Name != "Projetos$" || a.Items[1].Name != "Publico" {
		t.Fatalf("lista: %+v", a)
	}
	pub := a.Items[1]
	if pub.Key != "publico" || pub.Where != `D:\Publico` || pub.Source != "visível" || !strings.HasPrefix(pub.Note, "aberto a todos com alteração · Todos: alteração") ||
		!strings.Contains(pub.Note, "descrição: arquivos do setor") || a.Items[0].Source != "oculto ($)" || strings.Contains(a.Items[0].Note, "aberto a todos") {
		t.Errorf("itens: %+v", a.Items)
	}
	if !strings.Contains(a.Extra, "2 pasta(s) compartilhada(s); abertas a todos: 1 com alteração, 0 só leitura; 1 impressora(s)") {
		t.Errorf("resumo: %s", a.Extra)
	}
	// O filtro: pelo nome ou pelo caminho.
	if a := s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares, Arg: "projetos"}); a.Value != "encontrado" || len(a.Items) != 1 {
		t.Errorf("filtro: %+v", a)
	}
	if a := s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares, Arg: `E:\`}); len(a.Items) != 1 {
		t.Errorf("filtro pelo caminho: %+v", a)
	}
	if a := s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares, Arg: "nada"}); a.Value != "não encontrado" || len(a.Items) != 0 {
		t.Errorf("filtro sem achado: %+v", a)
	}
	// O serviço Servidor parado: a lista vem, com o aviso.
	list.ServerRunning = false
	if a := s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares}); !strings.Contains(a.Extra, "LanmanServer") {
		t.Errorf("servidor parado: %s", a.Extra)
	}
	// Só as administrativas e impressoras: nenhuma pasta.
	list = ShareList{ServerRunning: true, Shares: list.Shares[2:]}
	if a := s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares}); a.Value != "nenhuma pasta compartilhada" || len(a.Items) != 0 {
		t.Errorf("sem pastas: %+v", a)
	}
	// Fora do Windows, e com erro de leitura.
	if a := (Sensors{}).Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares}); a.Value != NotApplicable {
		t.Errorf("fora do Windows: %+v", a)
	}
	s.Shares = func() (ShareList, error) { return ShareList{}, errors.New("acesso negado") }
	if a := s.Answer(context.Background(), jobs.QueryParams{Sensor: jobs.SensorShares}); a.Value != "erro ao ler os compartilhamentos" {
		t.Errorf("erro: %+v", a)
	}
}
