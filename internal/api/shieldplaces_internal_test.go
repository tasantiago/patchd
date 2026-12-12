package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/shield"
	"github.com/tasantiago/patchd/internal/store"
)

func TestShieldRankingsPorLugar(t *testing.T) {
	st, pool := shieldPG(t)
	ctx := context.Background()
	agora := time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC)
	maquinas := []struct {
		id, host, ip string
		reboot       bool
	}{
		{"m1", "EQ1001", "10.1.1.10", false}, {"m2", "EQ1002", "10.1.1.11", false},
		{"m3", "EQ1003", "10.1.2.10", true}, {"m4", "EQ1004", "10.1.2.11", false},
		{"m5", "EQ2001", "10.2.0.5", false}, {"m6", "EQ2002", "10.2.0.6", false},
		{"m7", "SEMTOMBO", "10.9.9.9", false},
	}
	inv := agora.Add(-time.Hour)
	cs := &complianceShield{}
	for _, m := range maquinas {
		users := `{}`
		if m.id == "m3" {
			users = `{"users":[{"account":"EXEMPLO\\ana.souza","session":"console","active":true}]}`
		}
		var invID, scanID int64
		if _, err := pool.Exec(ctx, `INSERT INTO machines (id, last_seen_at, last_checkin_addr, state) VALUES ($1, $2, $3::inet, $4::jsonb)`, m.id, agora, m.ip, users); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO inventory_reports (machine_id, hash, schema_version, collected_at, hostname, report) VALUES ($1, 'h', 1, $2, $3, '{}') RETURNING id`,
			m.id, inv, m.host).Scan(&invID); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO scan_reports (machine_id, schema_version, scanned_at, reboot_pending, report) VALUES ($1, 1, $2, $3, '{}') RETURNING id`,
			m.id, agora, m.reboot).Scan(&scanID); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE machines SET current_inventory_id = $2, current_scan_id = $3 WHERE id = $1`, m.id, invID, scanID); err != nil {
			t.Fatal(err)
		}
		cs.status = append(cs.status, protocol.ComplianceStatus{MachineID: m.id, State: "em_dia", InventoryCollectedAt: &inv, Catalog: "x"})
	}
	if _, err := pool.Exec(ctx, `INSERT INTO asset_locations (tombo, building, room) VALUES
		('1001','Edifício Sede','101'), ('1002','Edifício Sede','101'), ('1003','Edifício Sede','201'), ('1004','Edifício Sede','201'),
		('2001','Anexo','1'), ('2002','Anexo','1')`); err != nil {
		t.Fatal(err)
	}
	// Os andares por faixa de IP, de cada prédio (Configuração › Localizações).
	if _, err := pool.Exec(ctx, `INSERT INTO floor_locations (building, spec, name, updated_by) VALUES
		('Edifício Sede', '10.1.1.0/24', '1º andar', 't'), ('Edifício Sede', '10.1.2.0/24', '2º andar', 't'), ('Anexo', '10.0.0.0/8', 'Térreo', 't')`); err != nil {
		t.Fatal(err)
	}
	pol := shield.Default()
	pol.Enabled = true
	pol.Ranking.MinGroup, pol.Ranking.MinRoom = 2, 2
	if _, err := st.SaveShieldPolicy(ctx, pol, "", "admin"); err != nil {
		t.Fatal(err)
	}
	a := &api{store: st, compliance: cs, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }}
	if err := a.shieldRun(ctx, st, agora); err != nil {
		t.Fatal(err)
	}
	sc, _, _ := st.ShieldScoreOf(ctx, "m3")
	if sc.Place != (shield.Place{Building: "Edifício Sede", Room: "201", Floor: "andar:2º andar"}) {
		t.Fatalf("lugar de m3 (a faixa do prédio): %+v", sc.Place)
	}
	b, _ := st.ShieldRankings(ctx, shield.RankBuilding, "", 10)
	if len(b) != 2 || b[0].Label != "Anexo" || b[1].Label != "Edifício Sede" || b[1].Sealed != 3 || b[1].Machines != 4 {
		t.Fatalf("prédios (o Anexo, 100%%, à frente): %+v", b)
	}
	f, _ := st.ShieldRankings(ctx, shield.RankFloor, "", 10)
	if len(f) != 2 || f[0].Label != "1º andar" || f[0].Building != "Edifício Sede" || f[1].Label != "2º andar" {
		t.Fatalf("andares só na Sede (duas faixas), com o nome do andar: %+v", f)
	}
	r, _ := st.ShieldRankings(ctx, shield.RankRoom, "Edifício Sede", 10)
	if len(r) != 2 || r[0].Label != "101" || r[1].Label != "201" || r[1].Pos != 2 {
		t.Fatalf("salas da Sede: %+v", r)
	}
	// A Central da pessoa em m3, sem grupo de competição: só todos os prédios. Sem o andar
	// (fora do grupo por andar), sem a sala (LGPD) e sem o ranking dos grupos de implantação.
	v, err := a.shieldView(ctx, st, "m3", protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`, Groups: []string{}}, agora)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Places) != 1 || v.Places[0].Title != "Todos os prédios" || v.Places[0].Mine != "Edifício Sede" || v.Places[0].Pos != 2 || len(v.Groups) != 0 {
		t.Fatalf("lugares na Central: %+v / grupos %+v", v.Places, v.Groups)
	}
	// Grupo de prédios: a disputa do grupo primeiro, todos os prédios abaixo.
	if _, err := pool.Exec(ctx, `INSERT INTO buildings (name) VALUES ('Edifício Sede'), ('Anexo') ON CONFLICT (name) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	bl, _ := st.Buildings(ctx)
	for _, b := range bl {
		ids[b.Name] = b.ID
	}
	// Os andares de cada prédio (o que o grupo por andar exige: mais de 3).
	if fc, err := a.shieldFloorCounts(ctx); err != nil || fc[ids["Edifício Sede"]] != 2 || fc[ids["Anexo"]] != 1 {
		t.Fatalf("andares por prédio: %+v %v", fc, err)
	}
	gid, err := st.SaveShieldCompetition(ctx, store.ShieldCompetition{Name: "Interior", Kind: store.CompetitionBuildings}, []int64{ids["Edifício Sede"], ids["Anexo"]}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	v, _ = a.shieldView(ctx, st, "m3", protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`}, agora)
	if len(v.Places) != 2 || v.Places[0].Title != "Seu grupo — Interior" || v.Places[0].Kind != shield.RankBuilding || v.Places[0].Pos != 2 || v.Places[0].Of != 2 ||
		v.Places[1].Title != "Todos os prédios" {
		t.Fatalf("grupo de prédios na Central: %+v", v.Places)
	}
	// Grupo por andar (o painel exige mais de 3 andares; aqui, direto no banco): os andares da
	// Sede primeiro.
	if _, ok, err := st.DeleteShieldCompetition(ctx, gid); err != nil || !ok {
		t.Fatal(err)
	}
	if _, err := st.SaveShieldCompetition(ctx, store.ShieldCompetition{Name: "Sede", Kind: store.CompetitionFloors}, []int64{ids["Edifício Sede"]}, "admin"); err != nil {
		t.Fatal(err)
	}
	v, err = a.shieldView(ctx, st, "m3", protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`, Groups: []string{}}, agora)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Places) != 2 || v.Places[0].Kind != shield.RankFloor || v.Places[0].Mine != "2º andar" || v.Places[0].Pos != 2 || v.Places[1].Mine != "Edifício Sede" {
		t.Fatalf("grupo por andar na Central: %+v", v.Places)
	}
	// Grupo à parte com os dois prédios: a Central mostra só o ranking do grupo, com o nome
	// dele, e nenhum "Todos os prédios" (os dois saíram do geral).
	if err := func() error {
		comps, err := st.ShieldCompetitions(ctx)
		if err != nil {
			return err
		}
		_, _, err = st.DeleteShieldCompetition(ctx, comps[0].ID)
		return err
	}(); err != nil {
		t.Fatal(err)
	}
	apart, err := st.SaveShieldCompetition(ctx, store.ShieldCompetition{Name: "Fóruns digitais", Kind: store.CompetitionBuildings, Separate: true},
		[]int64{ids["Edifício Sede"], ids["Anexo"]}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := a.shieldView(ctx, st, "m3", protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`}, agora); len(v.Places) != 1 || v.Places[0].Title != "Fóruns digitais" ||
		v.Places[0].Pos != 2 || v.Places[0].Of != 2 {
		t.Fatalf("grupo à parte na Central: %+v", v.Places)
	}
	if _, _, err := st.DeleteShieldCompetition(ctx, apart); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveShieldCompetition(ctx, store.ShieldCompetition{Name: "Sede", Kind: store.CompetitionFloors}, []int64{ids["Edifício Sede"]}, "admin"); err != nil {
		t.Fatal(err)
	}
	// O Anexo, fora do grupo: só todos os prédios.
	if v, _ := a.shieldView(ctx, st, "m5", protocol.SelfServiceUser{Account: `EXEMPLO\rui`}, agora); len(v.Places) != 1 || v.Places[0].Mine != "Anexo" || v.Places[0].Pos != 1 {
		t.Fatalf("prédio sem grupo: %+v", v.Places)
	}
	j, _ := json.Marshal(v)
	if strings.Contains(string(j), "10.1.") || strings.Contains(string(j), "/24") {
		t.Fatalf("a Central recebeu a faixa de IP: %s", j)
	}
	if err := v.Check(); err != nil {
		t.Fatal(err)
	}
	// Desligar as salas some com elas na próxima passada.
	pol.Ranking.Rooms = false
	if _, err := st.SaveShieldPolicy(ctx, pol, "", "admin"); err != nil {
		t.Fatal(err)
	}
	a.shieldPolicyStale()
	if err := a.shieldRun(ctx, st, agora.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.ShieldRankings(ctx, shield.RankRoom, "", 10); len(r) != 0 {
		t.Fatalf("salas desligadas continuam: %+v", r)
	}
	// O cadastro físico não depende da política de ranking e lista todos os prédios do
	// patrimônio, com as regras de cada um.
	view, err := a.floorLocationsView(ctx)
	if err != nil || len(view) != 2 || view[1].Building != "Edifício Sede" || len(view[1].Rows) != 2 || view[1].Rows[1].Name != "2º andar" || view[1].Rows[1].Machines != 2 {
		t.Fatalf("localizações detectadas: %+v, %v", view, err)
	}
	if err := st.SaveFloorLocations(ctx, []store.FloorLocation{
		{FloorKey: store.FloorKey{Building: "Edifício Sede", Spec: "10.1.1.0/24"}, Name: "Térreo"},
		{FloorKey: store.FloorKey{Building: "Edifício Sede", Spec: "10.1.2.0/24"}, Name: "1º andar"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := a.shieldRun(ctx, st, agora.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	v, err = a.shieldView(ctx, st, "m3", protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`}, agora.Add(10*time.Minute))
	if err != nil || len(v.Places) != 2 || v.Places[0].Mine != "1º andar" {
		t.Fatalf("nome físico na Central: %+v, %v", v, err)
	}
	if err := st.SaveFloorLocations(ctx, []store.FloorLocation{
		{FloorKey: store.FloorKey{Building: "Edifício Sede", Spec: "10.1.2.0/24"}, Name: "Térreo"},
	}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := a.shieldRun(ctx, st, agora.Add(15*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Duas faixas representam agora um único andar, sem disputa consigo mesmo.
	if f, err := st.ShieldRankings(ctx, shield.RankFloor, "Edifício Sede", 10); err != nil || len(f) != 0 {
		t.Fatalf("prédio de um único andar físico: %+v, %v", f, err)
	}
}

// O ranking geral sem os prédios dos grupos à parte: a ordem continua; os de fora saem.
func TestShieldRankingGeralSemOsAParte(t *testing.T) {
	b := []store.ShieldRank{{Rank: shield.Rank{Building: "SEDE"}}, {Rank: shield.Rank{Building: "FORUM DIGITAL A"}}, {Rank: shield.Rank{Building: "ANEXO"}},
		{Rank: shield.Rank{Building: "FORUM DIGITAL B"}}}
	comps := []store.ShieldCompetition{
		{Name: "Fóruns digitais", Kind: store.CompetitionBuildings, Separate: true, Buildings: []store.CompetitionBuilding{{Name: "FORUM DIGITAL A"}, {Name: "FORUM DIGITAL B"}}},
		{Name: "Sedes", Kind: store.CompetitionBuildings, Buildings: []store.CompetitionBuilding{{Name: "SEDE"}, {Name: "ANEXO"}}},
	}
	got, apart := shieldGeneralRanking(b, comps)
	if len(got) != 2 || got[0].Building != "SEDE" || got[1].Building != "ANEXO" || len(apart) != 2 || !apart["FORUM DIGITAL B"] {
		t.Fatalf("geral: %+v / à parte: %v", got, apart)
	}
	if got, apart := shieldGeneralRanking(b, comps[1:]); len(got) != 4 || len(apart) != 0 {
		t.Fatalf("sem grupo à parte, o geral é o mesmo: %+v %v", got, apart)
	}
}

// O ranking das salas na Central (Ranking.RoomsCentral): as 3 primeiras do andar (ou do prédio)
// e a sala da pessoa; as outras não aparecem, e a sala menor que o mínimo não entra.
func TestShieldRankingDasSalasNaCentral(t *testing.T) {
	st, pool := shieldPG(t)
	ctx := context.Background()
	agora := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	inv := agora.Add(-time.Hour)
	cs := &complianceShield{}
	// sala → andar (faixa) e quantas máquinas com reinício pendente (fora do selo).
	salas := []struct {
		sala, rede string
		maquinas   int
		reinicio   int
	}{
		{"101", "10.1.1", 2, 0}, {"102", "10.1.1", 2, 1}, {"103", "10.1.1", 2, 1}, {"105", "10.1.1", 2, 2},
		{"106", "10.1.1", 1, 0}, // menor que o mínimo: fica fora
		{"201", "10.1.2", 2, 0}, {"202", "10.1.2", 2, 0},
	}
	n := 0
	var tombos []string
	for _, s := range salas {
		for i := 0; i < s.maquinas; i++ {
			n++
			id, tombo := fmt.Sprintf("m%d", n), fmt.Sprintf("%d", 3000+n)
			var invID, scanID int64
			if _, err := pool.Exec(ctx, `INSERT INTO machines (id, last_seen_at, last_checkin_addr, state) VALUES ($1, $2, $3::inet, '{}')`,
				id, agora, fmt.Sprintf("%s.%d", s.rede, 10+n)); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `INSERT INTO inventory_reports (machine_id, hash, schema_version, collected_at, hostname, report) VALUES ($1, 'h', 1, $2, $3, '{}') RETURNING id`,
				id, inv, "EQ"+tombo).Scan(&invID); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `INSERT INTO scan_reports (machine_id, schema_version, scanned_at, reboot_pending, report) VALUES ($1, 1, $2, $3, '{}') RETURNING id`,
				id, agora, i < s.reinicio).Scan(&scanID); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `UPDATE machines SET current_inventory_id = $2, current_scan_id = $3 WHERE id = $1`, id, invID, scanID); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO asset_locations (tombo, building, room) VALUES ($1, 'PREDIO TESTE', $2)`, tombo, s.sala); err != nil {
				t.Fatal(err)
			}
			cs.status = append(cs.status, protocol.ComplianceStatus{MachineID: id, State: "em_dia", InventoryCollectedAt: &inv, Catalog: "x"})
			tombos = append(tombos, s.sala+":"+id)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO floor_locations (building, spec, name, updated_by) VALUES
		('PREDIO TESTE', '10.1.1.0/24', '1º andar', 't'), ('PREDIO TESTE', '10.1.2.0/24', '2º andar', 't')`); err != nil {
		t.Fatal(err)
	}
	maquina := func(sala string) string {
		for _, x := range tombos {
			if s, id, _ := strings.Cut(x, ":"); s == sala {
				return id
			}
		}
		t.Fatalf("sem máquina na sala %s", sala)
		return ""
	}
	pol := shield.Default()
	pol.Enabled = true
	pol.Ranking.MinGroup, pol.Ranking.MinRoom = 2, 2
	a := &api{store: st, compliance: cs, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }}
	salvar := func(modo string) {
		t.Helper()
		pol.Ranking.RoomsCentral = modo
		if err := pol.Validate(); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveShieldPolicy(ctx, pol, "", "admin"); err != nil {
			t.Fatal(err)
		}
		a.shieldPolicyStale()
		if err := a.shieldRun(ctx, st, agora); err != nil {
			t.Fatal(err)
		}
	}
	salas2 := func(id string) *protocol.ShieldPlaceView {
		t.Helper()
		v, err := a.shieldView(ctx, st, id, protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`}, agora)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.Check(); err != nil {
			t.Fatal(err)
		}
		for i := range v.Places {
			if v.Places[i].Kind == shield.RankRoom {
				if i != 0 {
					t.Errorf("as salas vêm primeiro: %+v", v.Places)
				}
				return &v.Places[i]
			}
		}
		return nil
	}
	nomes := func(pv *protocol.ShieldPlaceView) string {
		var out []string
		for _, r := range pv.Rows {
			s := fmt.Sprintf("%d:%s", r.Pos, r.Name)
			if r.Mine {
				s += "*"
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}

	// Desligado (o padrão): nenhuma sala na Central.
	salvar("")
	if pv := salas2(maquina("105")); pv != nil {
		t.Fatalf("salas sem a opção: %+v", pv)
	}
	r, _ := st.ShieldRankings(ctx, shield.RankRoom, "PREDIO TESTE", 50)
	andar := map[string]string{}
	for _, x := range r {
		andar[x.Label] = x.Floor
	}
	if len(r) != 6 || andar["101"] == "" || andar["101"] != andar["105"] || andar["201"] == "" || andar["201"] == andar["101"] {
		t.Fatalf("salas com o andar: %+v", r)
	}

	// Do andar: as 3 primeiras do 1º andar e a 105 (4ª de 4); nada do 2º andar.
	salvar(shield.RoomsOfFloor)
	pv := salas2(maquina("105"))
	if pv == nil || nomes(pv) != "1:101 2:102 3:103 4:105*" || pv.Of != 4 || pv.Pos != 4 || pv.Mine != "105" || !strings.HasPrefix(pv.Title, "Salas do seu andar") {
		t.Fatalf("salas do andar: %+v (%s)", pv, nomes(pv))
	}
	// Quem está numa das 3 primeiras vê só as 3.
	if pv := salas2(maquina("102")); pv == nil || nomes(pv) != "1:101 2:102* 3:103" || pv.Pos != 2 {
		t.Fatalf("sala no pódio: %+v", pv)
	}
	// A sala pequena (106) não entra: a pessoa vê as 3 primeiras do andar, sem posição.
	if pv := salas2(maquina("106")); pv == nil || nomes(pv) != "1:101 2:102 3:103" || pv.Pos != 0 || pv.Mine != "" {
		t.Fatalf("sala pequena: %+v", pv)
	}
	// O 2º andar tem duas salas: as duas.
	if pv := salas2(maquina("202")); pv == nil || nomes(pv) != "1:201 2:202*" {
		t.Fatalf("2º andar: %+v", pv)
	}

	// Do prédio: as 3 primeiras de todas as salas e a 105 (6ª de 6).
	salvar(shield.RoomsOfBuilding)
	pv = salas2(maquina("105"))
	if pv == nil || nomes(pv) != "1:101 2:201 3:202 6:105*" || pv.Of != 6 || !strings.HasPrefix(pv.Title, "Salas do ") || strings.Contains(pv.Title, "andar") {
		t.Fatalf("salas do prédio: %+v (%s)", pv, nomes(pv))
	}
	// A opção exige o ranking das salas.
	pol.Ranking.Rooms = false
	if err := pol.Validate(); err == nil {
		t.Error("salas na Central sem o ranking das salas")
	}
}

// CompactCentral: no ranking dos prédios da Central, só os 3 primeiros e o prédio da pessoa;
// desligado, como antes (os 10 primeiros).
func TestShieldRankingCompactoNaCentral(t *testing.T) {
	st, pool := shieldPG(t)
	ctx := context.Background()
	agora := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	inv := agora.Add(-time.Hour)
	cs := &complianceShield{}
	predios := []string{"PREDIO A", "PREDIO B", "PREDIO C", "PREDIO D", "PREDIO E", "PREDIO F"}
	n := 0
	for i, p := range predios {
		for k := 0; k < 2; k++ {
			n++
			id, tombo := fmt.Sprintf("m%d", n), fmt.Sprintf("%d", 5000+n)
			var invID, scanID int64
			if _, err := pool.Exec(ctx, `INSERT INTO machines (id, last_seen_at, last_checkin_addr, state) VALUES ($1, $2, $3::inet, '{}')`,
				id, agora, fmt.Sprintf("10.%d.0.%d", i+1, 10+n)); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `INSERT INTO inventory_reports (machine_id, hash, schema_version, collected_at, hostname, report) VALUES ($1, 'h', 1, $2, $3, '{}') RETURNING id`,
				id, inv, "EQ"+tombo).Scan(&invID); err != nil {
				t.Fatal(err)
			}
			// O último prédio fica com as duas máquinas fora do selo.
			if err := pool.QueryRow(ctx, `INSERT INTO scan_reports (machine_id, schema_version, scanned_at, reboot_pending, report) VALUES ($1, 1, $2, $3, '{}') RETURNING id`,
				id, agora, i == len(predios)-1 || (i >= 3 && k == 0)).Scan(&scanID); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `UPDATE machines SET current_inventory_id = $2, current_scan_id = $3 WHERE id = $1`, id, invID, scanID); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO asset_locations (tombo, building, room) VALUES ($1, $2, '1')`, tombo, p); err != nil {
				t.Fatal(err)
			}
			cs.status = append(cs.status, protocol.ComplianceStatus{MachineID: id, State: "em_dia", InventoryCollectedAt: &inv, Catalog: "x"})
		}
	}
	pol := shield.Default()
	pol.Enabled = true
	pol.Ranking.MinGroup, pol.Ranking.MinRoom = 2, 2
	a := &api{store: st, compliance: cs, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }}
	geral := func(compacto bool) protocol.ShieldPlaceView {
		t.Helper()
		pol.Ranking.CompactCentral = compacto
		if _, err := st.SaveShieldPolicy(ctx, pol, "", "admin"); err != nil {
			t.Fatal(err)
		}
		a.shieldPolicyStale()
		if err := a.shieldRun(ctx, st, agora); err != nil {
			t.Fatal(err)
		}
		v, err := a.shieldView(ctx, st, fmt.Sprintf("m%d", n), protocol.SelfServiceUser{Account: `EXEMPLO\ana.souza`}, agora)
		if err != nil || v.Check() != nil {
			t.Fatal(err)
		}
		for _, p := range v.Places {
			if p.Title == "Todos os prédios" {
				return p
			}
		}
		t.Fatalf("sem o ranking geral: %+v", v.Places)
		return protocol.ShieldPlaceView{}
	}
	if p := geral(false); len(p.Rows) != 6 || p.Pos != 6 || p.Of != 6 {
		t.Fatalf("como antes: %+v", p)
	}
	p := geral(true)
	if len(p.Rows) != 4 || p.Pos != 6 || p.Of != 6 || p.Rows[3].Pos != 6 || !p.Rows[3].Mine || p.Rows[2].Pos != 3 {
		t.Fatalf("compacto: %+v", p)
	}
}
