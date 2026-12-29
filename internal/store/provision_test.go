package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
)

type contratoProvisionamento interface {
	ProvisionRevisions(ctx context.Context, image int64) ([]provision.Revision, error)
	SaveProvisionImage(ctx context.Context, i provision.Image) (int64, bool, error)
	ProvisionImages(ctx context.Context) ([]provision.Image, error)
	CreateProvisionOrder(ctx context.Context, o provision.Order, detail string) (int64, error)
	UpdateProvisionOrder(ctx context.Context, o provision.Order, detail, by string) (bool, error)
	CancelProvisionOrder(ctx context.Context, id int64, by, note string, at time.Time) (bool, error)
	AuthorizeProvisionOrder(ctx context.Context, id int64, seen time.Time, by, detail string, disks []provision.Disk, at, expires time.Time) (bool, error)
	ArriveProvisionOrder(ctx context.Context, id int64, machineID, by, detail string, at time.Time) (bool, error)
	SetProvisionPost(ctx context.Context, id int64, c provision.ChannelPost) error
	CreateProvisionToken(ctx context.Context, order int64, hash []byte, note string, expires time.Time, uses int) (int64, error)
	RevokeProvisionTokens(ctx context.Context, order int64) error
	ProvisionPlaybook(ctx context.Context) (provision.Playbook, error)
	SaveProvisionPlaybook(ctx context.Context, b provision.Playbook) error
	TickProvisionSteps(ctx context.Context, id int64, on, off []string, by string, at time.Time) (string, error)
	ProvisionOrderByToken(ctx context.Context, machineID string) (int64, error)
	StageProvisionOrder(ctx context.Context, hash []byte, s provision.Signal, at time.Time) (int64, string, bool, error)
	ReleaseProvisionWipe(ctx context.Context, id int64, by string, at time.Time) (bool, error)
	ProvisionSequences(ctx context.Context) ([]provision.Sequence, error)
	SaveProvisionSequence(ctx context.Context, s provision.Sequence) (int64, error)
	ProvisionShares(ctx context.Context) ([]provision.Share, error)
	SaveProvisionShare(ctx context.Context, s provision.Share) (int64, error)
	ChooseProvisionDisk(ctx context.Context, order int64, d provision.Disk, at time.Time) (bool, error)
	EnrollmentTokens(ctx context.Context) ([]identity.EnrollmentToken, error)
	Enroll(ctx context.Context, tokenHash []byte, nm identity.NewMachine) ([]protocol.IdentityLink, error)
	DeliverProvisionOrder(ctx context.Context, o provision.Order, d provision.Delivery) (bool, error)
	RevokeProvisionOrder(ctx context.Context, id int64, by, note string, at time.Time) (bool, error)
	ProvisionOrders(ctx context.Context, f ProvisionFilter) ([]provision.Order, error)
	ProvisionEvents(ctx context.Context, order int64) ([]provision.Event, error)
	ProvisionAttempts(ctx context.Context) (map[int64]provision.Attempt, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
	ProvisionBIOS(ctx context.Context, order int64) (ProvisionBIOS, bool, error)
	ReusableProvisionBIOS(ctx context.Context, order int64) (ProvisionBIOS, bool, error)
	CreateProvisionBIOS(ctx context.Context, b ProvisionBIOS, from int64) (ProvisionBIOS, bool, error)
	OpenProvisionBIOS(ctx context.Context, machineID string) ([]ProvisionBIOS, error)
	AdoptProvisionBIOS(ctx context.Context, order int64, b BIOSPassword) (BIOSPassword, bool, error)
	CloseProvisionBIOS(ctx context.Context, order int64, at time.Time) error
	BIOSPasswords(ctx context.Context, machineID string) ([]BIOSPassword, error)
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
}

func testarProvisionamento(t *testing.T, st contratoProvisionamento, registra func(id string)) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	registra("velha")
	registra("nova")
	imagem := func(i provision.Image) int64 {
		t.Helper()
		i.UpdatedAt, i.UpdatedBy = agora, "ana"
		id, ok, err := st.SaveProvisionImage(ctx, i)
		if err != nil || !ok {
			t.Fatalf("imagem: %t %v", ok, err)
		}
		return id
	}
	win := imagem(provision.Image{Name: "Windows 11 Pro 25H2", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Source: "\x00pen drive", Active: true})
	lin := imagem(provision.Image{Name: "ubuntu 26.04", OS: provision.Linux, Kind: provision.KindUbuntu, Arch: "amd64", Active: true})
	if _, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "WINDOWS 11 PRO 25H2", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", UpdatedAt: agora}); !errors.Is(err, ErrProvisionName) {
		t.Errorf("nome repetido: %v", err)
	}
	if _, ok, err := st.SaveProvisionImage(ctx, provision.Image{ID: 99, Name: "não existe", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", UpdatedAt: agora}); ok || err != nil {
		t.Errorf("imagem que não existe: %t %v", ok, err)
	}
	cria := func(o provision.Order) (int64, error) {
		o.CreatedAt, o.CreatedBy = agora, "rui"
		return st.CreateProvisionOrder(ctx, o, "ficha nova")
	}
	a, err := cria(provision.Order{Tombo: "41200", Serial: "ABC123", MachineID: "velha", ImageID: win, ImageName: "Windows 11 Pro 25H2", Hostname: "PC-041200", Unit: "Protocolo", Reason: "disco trocado", Previous: "PC-041200 · Windows 10"})
	if err != nil {
		t.Fatal(err)
	}
	for nome, o := range map[string]provision.Order{
		"mesmo tombo": {Tombo: "41200", Hostname: "PC-X"}, "mesma série": {Serial: "ABC123", Hostname: "PC-Y"}, "mesmo nome": {Tombo: "9", Hostname: "pc-041200"},
	} {
		o.ImageID, o.ImageName = win, "x"
		if _, err := cria(o); !errors.Is(err, ErrProvisionBusy) {
			t.Errorf("%s: %v", nome, err)
		}
	}
	b, err := cria(provision.Order{Tombo: "41201", ImageID: lin, ImageName: "ubuntu 26.04", Hostname: "PC-041201"})
	if err != nil {
		t.Fatal(err)
	}
	fichas := func(f ProvisionFilter) []provision.Order {
		t.Helper()
		l, err := st.ProvisionOrders(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := fichas(ProvisionFilter{ID: a}); len(l) != 1 || l[0].State != provision.Prepared || l[0].MachineID != "velha" || l[0].ImageOS != provision.Windows || l[0].ImageKind != provision.KindWindows ||
		l[0].Unit != "Protocolo" || !l[0].CreatedAt.Equal(agora) || l[0].CreatedBy != "rui" || l[0].ClosedAt != nil {
		t.Fatalf("ficha: %+v", l)
	}
	for nome, f := range map[string]ProvisionFilter{"tombo": {Tombo: "41200"}, "série": {Serial: "ABC123"}, "nome": {Hostname: "pc-041200"}, "máquina": {MachineID: "velha"}} {
		if l := fichas(f); len(l) != 1 || l[0].ID != a {
			t.Errorf("pelo %s: %+v", nome, l)
		}
	}
	// Alterar: o mesmo computador pode, o de outra ficha não.
	o := fichas(ProvisionFilter{ID: a})[0]
	o.Room, o.UpdatedAt, o.ImageID, o.ImageName = "712", agora.Add(time.Minute), lin, "ubuntu 26.04"
	if ok, err := st.UpdateProvisionOrder(ctx, o, "sala 712", "ana"); !ok || err != nil {
		t.Fatalf("alterar: %t %v", ok, err)
	}
	o.Hostname = "PC-041201"
	if ok, err := st.UpdateProvisionOrder(ctx, o, "", "ana"); ok || !errors.Is(err, ErrProvisionBusy) {
		t.Errorf("nome de outra: %t %v", ok, err)
	}
	if l := fichas(ProvisionFilter{ID: a}); l[0].Room != "712" || l[0].ImageOS != provision.Linux || l[0].Hostname != "PC-041200" || !l[0].UpdatedAt.Equal(agora.Add(time.Minute)) {
		t.Errorf("alterada: %+v", l)
	}
	img, err := st.ProvisionImages(ctx)
	if err != nil || len(img) != 2 || img[0].ID != lin || img[0].Uses != 2 || img[1].Source != "\uFFFDpen drive" || img[1].CreatedBy != "ana" {
		t.Errorf("imagens: %+v %v", img, err)
	}
	// Cancelar libera o computador.
	if ok, err := st.CancelProvisionOrder(ctx, b, "ana", "desistiram", agora.Add(time.Hour)); !ok || err != nil {
		t.Fatalf("cancelar: %t %v", ok, err)
	}
	if ok, _ := st.CancelProvisionOrder(ctx, b, "ana", "de novo", agora); ok {
		t.Error("cancelada duas vezes")
	}
	if ok, err := st.UpdateProvisionOrder(ctx, provision.Order{ID: b, Tombo: "41201", ImageID: lin, ImageName: "x", Hostname: "PC-041201", UpdatedAt: agora}, "", "ana"); ok || err != nil {
		t.Errorf("alterar a cancelada: %t %v", ok, err)
	}
	c, err := cria(provision.Order{Tombo: "41201", ImageID: win, ImageName: "Windows 11 Pro 25H2", Hostname: "PC-041201"})
	if err != nil {
		t.Fatal(err)
	}
	if l := fichas(ProvisionFilter{}); len(l) != 3 || l[0].ID != c || l[1].ID != a || l[2].ID != b || l[2].ClosedBy != "ana" || l[2].CloseNote != "desistiram" {
		t.Errorf("ordem: %+v", l)
	}
	if l := fichas(ProvisionFilter{Open: true, Limit: 1}); len(l) != 1 || l[0].ID != c {
		t.Errorf("limite: %+v", l)
	}
	ev, err := st.ProvisionEvents(ctx, a)
	if err != nil || len(ev) != 2 || ev[0].Kind != provision.EventCreated || ev[0].By != "rui" || ev[1].Kind != provision.EventChanged || ev[1].Detail != "sala 712" || !ev[1].At.Equal(agora.Add(time.Minute)) {
		t.Errorf("história: %+v %v", ev, err)
	}
	// A imagem que sai de uso continua nas fichas, e vai para o fim da lista.
	i := img[0]
	i.Active, i.UpdatedAt, i.UpdatedBy = false, agora.Add(time.Hour), "bia"
	if _, ok, err := st.SaveProvisionImage(ctx, i); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if img, _ = st.ProvisionImages(ctx); img[1].ID != lin || img[1].Active || img[1].CreatedBy != "ana" || img[1].UpdatedBy != "bia" {
		t.Errorf("fora de uso: %+v", img)
	}
	// A mensagem do canal fica na ficha, sem contar como mudança dela.
	antes := fichas(ProvisionFilter{ID: a})[0].UpdatedAt
	if err := st.SetProvisionPost(ctx, a, provision.ChannelPost{Chat: -100123, Msg: 77, State: provision.Prepared, At: &antes}); err != nil {
		t.Fatal(err)
	}
	if o := fichas(ProvisionFilter{ID: a})[0]; o.Channel.Chat != -100123 || o.Channel.Msg != 77 || o.Channel.State != provision.Prepared || o.Channel.At == nil || !o.Channel.At.Equal(antes) || !o.UpdatedAt.Equal(antes) {
		t.Errorf("mensagem do canal: %+v", o)
	}
	if l := fichas(ProvisionFilter{Since: agora.Add(30 * time.Minute)}); len(l) != 1 || l[0].ID != b {
		t.Errorf("as que mudaram há pouco: %+v", l)
	}
	// O computador volta: a ficha guarda o registro novo, e continua achável pelos dois.
	// A primeira tentativa de instalar foi refeita: vale o último registro.
	if ok, err := st.ArriveProvisionOrder(ctx, a, "velha", "", "WIN-1", agora.Add(time.Hour)); !ok || err != nil {
		t.Fatalf("a primeira tentativa: %t %v", ok, err)
	}
	if ok, err := st.ArriveProvisionOrder(ctx, a, "nova", "", "PC-041200", agora.Add(2*time.Hour)); !ok || err != nil {
		t.Fatalf("chegada: %t %v", ok, err)
	}
	if ok, _ := st.ArriveProvisionOrder(ctx, a, "nova", "", "", agora); ok {
		t.Error("chegou duas vezes")
	}
	if ok, _ := st.ArriveProvisionOrder(ctx, b, "nova", "", "", agora); ok {
		t.Error("chegou numa ficha cancelada")
	}
	for _, id := range []string{"velha", "nova"} {
		if l := fichas(ProvisionFilter{MachineID: id, Open: true}); len(l) != 1 || l[0].State != provision.Installed || l[0].NewMachineID != "nova" || l[0].InstalledAt == nil || !l[0].InstalledAt.Equal(agora.Add(2*time.Hour)) || l[0].Previous != "PC-041200 · Windows 10" {
			t.Errorf("depois de chegar, por %s: %+v", id, l)
		}
	}
	// A entrega guarda o relatório da hora e o destino que valeu.
	pronta := fichas(ProvisionFilter{ID: a})[0]
	pronta.Room, pronta.Person = "SALA 900", "Rui Lima"
	d := provision.Delivery{At: agora.Add(3 * time.Hour), By: "ana", To: "Rui \x00Lima", Note: "com o monitor", Name: "PC-041200", System: "Windows 11 Pro", Items: []provision.Item{{Label: "Nome", Result: provision.Pass}, {Label: "Atualizações", Result: provision.Pending, Text: "2 faltando"}}, Lost: []string{"Leitor de PDF"}, Programs: 12}
	if ok, err := st.DeliverProvisionOrder(ctx, provision.Order{ID: c}, d); ok || err != nil {
		t.Errorf("entregou a que não voltou: %t %v", ok, err)
	}
	if ok, err := st.DeliverProvisionOrder(ctx, pronta, d); !ok || err != nil {
		t.Fatalf("entregar: %t %v", ok, err)
	}
	if ok, _ := st.DeliverProvisionOrder(ctx, pronta, d); ok {
		t.Error("entregue duas vezes")
	}
	if o := fichas(ProvisionFilter{ID: a})[0]; o.State != provision.Delivered || o.Delivery == nil || o.Delivery.To != "Rui \uFFFDLima" || !o.Delivery.At.Equal(d.At) || len(o.Delivery.Items) != 2 || o.Delivery.PendingItems() != 1 ||
		o.Delivery.Lost[0] != "Leitor de PDF" || o.Room != "SALA 900" || o.Person != "Rui Lima" || o.ClosedBy != "ana" || o.CloseNote != "com o monitor" {
		t.Errorf("entregue: %+v %+v", o, o.Delivery)
	}
	if ok, _ := st.CancelProvisionOrder(ctx, a, "ana", "tarde", agora); ok {
		t.Error("cancelou a entregue")
	}
	// A troca: um computador antigo só é trocado por uma ficha aberta de cada vez.
	c1, err := cria(provision.Order{Tombo: "50300", ImageID: win, ImageName: "x", Hostname: "PC-050300", ReplacesID: "velha", Replaces: "PC-041200 · Windows 10"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cria(provision.Order{Tombo: "50301", ImageID: win, ImageName: "x", Hostname: "PC-050301", ReplacesID: "velha"}); !errors.Is(err, ErrProvisionReplaced) {
		t.Errorf("trocado duas vezes: %v", err)
	}
	c2, err := cria(provision.Order{Tombo: "50301", ImageID: win, ImageName: "x", Hostname: "PC-050301", ReplacesID: "nova"})
	if err != nil {
		t.Fatal(err)
	}
	o2 := fichas(ProvisionFilter{ID: c2})[0]
	o2.ReplacesID, o2.UpdatedAt = "velha", agora.Add(time.Minute)
	if ok, err := st.UpdateProvisionOrder(ctx, o2, "", "ana"); ok || !errors.Is(err, ErrProvisionReplaced) {
		t.Errorf("alterar para o que já é trocado: %t %v", ok, err)
	}
	if ok, err := st.CancelProvisionOrder(ctx, c1, "ana", "não vai mais", agora.Add(time.Minute)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := st.UpdateProvisionOrder(ctx, o2, "", "ana"); !ok || err != nil {
		t.Errorf("livre depois de cancelar: %t %v", ok, err)
	}
	if l := fichas(ProvisionFilter{Replaces: "velha"}); len(l) != 2 || l[0].ID != c2 || l[0].ReplacesID != "velha" || l[1].Replaces != "PC-041200 · Windows 10" {
		t.Errorf("pela troca: %+v", l)
	}
	// O roteiro da casa, e os passos de uma ficha: quem marcou primeiro fica, e a ficha não conta como mudada.
	if b, err := st.ProvisionPlaybook(ctx); err != nil || len(b.Before)+len(b.After) != 0 || b.UpdatedBy != "" {
		t.Errorf("roteiro que ninguém escreveu: %+v %v", b, err)
	}
	for _, passos := range [][]string{{"A", "B"}, {"C"}} {
		if err := st.SaveProvisionPlaybook(ctx, provision.Playbook{After: passos, Terms: "Eu, {pessoa}", UpdatedAt: agora, UpdatedBy: "ana"}); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := st.ProvisionPlaybook(ctx); err != nil || len(b.Before) != 0 || !slices.Equal(b.After, []string{"C"}) || b.Terms != "Eu, {pessoa}" || !b.UpdatedAt.Equal(agora) || b.UpdatedBy != "ana" {
		t.Errorf("roteiro: %+v %v", b, err)
	}
	mexida := fichas(ProvisionFilter{ID: c2})[0].UpdatedAt
	for _, x := range []struct {
		on, off  []string
		by, quer string
	}{{[]string{"A", "B"}, nil, "ana", "feito: A; B"}, {[]string{"A"}, nil, "rui", ""}, {[]string{"C"}, []string{"B"}, "rui", "feito: C. desmarcado: B"}} {
		if g, err := st.TickProvisionSteps(ctx, c2, x.on, x.off, x.by, agora); err != nil || g != x.quer {
			t.Errorf("marcar %v: %q %v", x.on, g, err)
		}
	}
	if o := fichas(ProvisionFilter{ID: c2})[0]; len(o.Steps) != 2 || o.Steps[0] != (provision.Tick{Step: "A", By: "ana", At: agora}) || o.Steps[1].By != "rui" || !o.UpdatedAt.Equal(mexida) {
		t.Errorf("passos: %+v", o.Steps)
	}
	if g, err := st.TickProvisionSteps(ctx, a, []string{"A"}, nil, "ana", agora); g != "" || err != nil {
		t.Errorf("marcar na encerrada: %q %v", g, err)
	}
	// Na mescla, a ficha segue com o equipamento.
	if err := st.MergeMachines(ctx, "velha", "nova", "mesmo equipamento, reinstalado", AuditEvent{Username: "ana", Source: "local", At: agora}); err != nil {
		t.Fatal(err)
	}
	if l := fichas(ProvisionFilter{MachineID: "nova"}); len(l) != 1 || l[0].ID != a || l[0].MachineID != "nova" || l[0].NewMachineID != "nova" {
		t.Errorf("mescla: %+v", l)
	}
	if l := fichas(ProvisionFilter{Replaces: "nova", Open: true}); len(l) != 1 || l[0].ID != c2 {
		t.Errorf("mescla do que é trocado: %+v", l)
	}
}

// A autorização vale só para a ficha que a pessoa leu, até o prazo; vencida, a ficha pode mudar e pede outra.
func testarAutorizacao(t *testing.T, st contratoProvisionamento) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	img, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "Imagem", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Active: true, UpdatedAt: agora, UpdatedBy: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateProvisionOrder(ctx, provision.Order{Tombo: "77", ImageID: img, ImageName: "Imagem", Hostname: "PC-77", CreatedAt: agora, CreatedBy: "rui"}, "")
	if err != nil {
		t.Fatal(err)
	}
	ficha := func() provision.Order {
		t.Helper()
		l, err := st.ProvisionOrders(ctx, ProvisionFilter{ID: id})
		if err != nil || len(l) != 1 {
			t.Fatal(l, err)
		}
		return l[0]
	}
	autoriza := func(visto, em time.Time) bool {
		t.Helper()
		ok, err := st.AuthorizeProvisionOrder(ctx, id, visto, "ana", "sem avisos", nil, em, em.Add(24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if autoriza(agora.Add(-time.Second), agora) {
		t.Error("autorizou uma ficha que mudou desde que foi lida")
	}
	h1 := agora.Add(time.Hour)
	if !autoriza(agora, h1) {
		t.Fatal("autorizar")
	}
	o := ficha()
	if o.State != provision.Authorized || o.AuthorizedBy != "ana" || o.AuthorizedAt == nil || !o.AuthorizedAt.Equal(h1) || o.ExpiresAt == nil || !o.ExpiresAt.Equal(h1.Add(24*time.Hour)) || o.Editable(h1) {
		t.Fatalf("autorizada: %+v", o)
	}
	if autoriza(o.UpdatedAt, h1.Add(time.Minute)) {
		t.Error("autorizada duas vezes")
	}
	o.Room, o.UpdatedAt = "800", h1.Add(time.Minute)
	if ok, err := st.UpdateProvisionOrder(ctx, o, "sala", "rui"); ok || err != nil {
		t.Errorf("alterar a autorizada: %t %v", ok, err)
	}
	// Vencida: muda e volta a pedir autorização.
	o.UpdatedAt = h1.Add(24 * time.Hour)
	if ok, err := st.UpdateProvisionOrder(ctx, o, "sala", "rui"); !ok || err != nil {
		t.Fatalf("alterar a vencida: %t %v", ok, err)
	}
	if o = ficha(); o.State != provision.Prepared || o.ExpiresAt != nil || o.AuthorizedBy != "" || o.Room != "800" {
		t.Errorf("depois de vencer: %+v", o)
	}
	// Vencida também se autoriza de novo, sem alterar.
	h2 := h1.Add(48 * time.Hour)
	if !autoriza(o.UpdatedAt, h2) || !autoriza(h2, h2.Add(24*time.Hour)) {
		t.Error("autorizar de novo depois do prazo")
	}
	if ok, err := st.RevokeProvisionOrder(ctx, id, "rui", "a pessoa pediu para esperar", h2.Add(25*time.Hour)); !ok || err != nil {
		t.Errorf("desautorizar: %t %v", ok, err)
	}
	if ok, _ := st.RevokeProvisionOrder(ctx, id, "rui", "de novo", h2); ok {
		t.Error("desautorizar duas vezes")
	}
	if o = ficha(); o.State != provision.Prepared || o.AuthorizedAt != nil {
		t.Errorf("desautorizada: %+v", o)
	}
	ev, err := st.ProvisionEvents(ctx, id)
	if err != nil || len(ev) != 6 || ev[1].Kind != provision.EventAuthorized || ev[1].Detail != "sem avisos" || ev[5].Kind != provision.EventRevoked {
		t.Errorf("história: %+v %v", ev, err)
	}
	if !autoriza(o.UpdatedAt, h2.Add(26*time.Hour)) {
		t.Fatal("autorizar pela última vez")
	}
	if ok, _ := st.CancelProvisionOrder(ctx, id, "ana", "desistiu", h2.Add(27*time.Hour)); !ok {
		t.Error("cancelar a autorizada")
	}
	if autoriza(h2.Add(27*time.Hour), h2.Add(28*time.Hour)) {
		t.Error("autorizou a cancelada")
	}
}

// O token do pen drive é da ficha: o mais novo derruba o anterior, e o computador que entra com ele é o dela.
func testarTokenDaFicha(t *testing.T, st contratoProvisionamento) {
	ctx := context.Background()
	agora := time.Now().UTC()
	img, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "Imagem do pen drive", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Active: true, UpdatedAt: agora, UpdatedBy: "ana",
		Answer: provision.Answer{Language: "pt-BR", Keyboard: "0416:00010416", Account: "suporte", KMS: true}})
	if err != nil {
		t.Fatal(err)
	}
	l, err := st.ProvisionImages(ctx)
	if err != nil || !slices.ContainsFunc(l, func(i provision.Image) bool {
		return i.ID == img && i.Answer == provision.Answer{Language: "pt-BR", Keyboard: "0416:00010416", Account: "suporte", KMS: true}
	}) {
		t.Errorf("a resposta da imagem: %+v %v", l, err)
	}
	id, err := st.CreateProvisionOrder(ctx, provision.Order{Tombo: "88", ImageID: img, ImageName: "Imagem", Hostname: "PC-88", CreatedAt: agora, CreatedBy: "rui"}, "")
	if err != nil {
		t.Fatal(err)
	}
	entra := func(hash []byte, nome string) error {
		_, cred := identity.NewSecret(identity.CredentialPrefix)
		_, err := st.Enroll(ctx, hash, identity.NewMachine{ID: nome, CredentialHash: cred, Keys: identity.Keys{InstallID: "guid-" + nome}, Evidence: protocol.IdentityEvidence{OSFamily: "windows"}})
		return err
	}
	_, h1 := identity.NewSecret(identity.EnrollmentPrefix)
	_, h2 := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateProvisionToken(ctx, id, h1, "ficha", agora.Add(time.Hour), 2); err != nil {
		t.Fatal(err)
	}
	tid, err := st.CreateProvisionToken(ctx, id, h2, "ficha", agora.Add(time.Hour), 2)
	if err != nil {
		t.Fatal(err)
	}
	toks, err := st.EnrollmentTokens(ctx)
	if err != nil || !slices.ContainsFunc(toks, func(x identity.EnrollmentToken) bool { return x.ID == tid && x.Order == id && x.RevokedAt == nil }) {
		t.Errorf("tokens: %+v %v", toks, err)
	}
	if entra(h1, "do-pen-drive-velho") == nil {
		t.Error("o pen drive velho ainda registra")
	}
	if err := entra(h2, "do-pen-drive"); err != nil {
		t.Fatal(err)
	}
	if o, err := st.ProvisionOrderByToken(ctx, "do-pen-drive"); o != id || err != nil {
		t.Errorf("a ficha do computador: %d %v", o, err)
	}
	for _, m := range []string{"nova", "nao-existe"} {
		if o, err := st.ProvisionOrderByToken(ctx, m); o != 0 || err != nil {
			t.Errorf("%s: %d %v", m, o, err)
		}
	}
	// As etapas: o sinal do pen drive, com o token dele.
	sinal := func(h []byte, etapa string, em time.Time) (may, known bool) {
		t.Helper()
		o, resposta, known, err := st.StageProvisionOrder(ctx, h, provision.Signal{Stage: etapa, Detail: "série ABC"}, em)
		if err != nil || known && o != id {
			t.Fatalf("%s: %d %v", etapa, o, err)
		}
		return resposta == provision.StageMay, known
	}
	ficha := func() provision.Order {
		t.Helper()
		l, err := st.ProvisionOrders(ctx, ProvisionFilter{ID: id})
		if err != nil || len(l) != 1 {
			t.Fatal(l, err)
		}
		return l[0]
	}
	if may, known := sinal(h2, provision.StageStarted, agora); may || !known || ficha().State != provision.Prepared {
		t.Errorf("sem autorização: %v %v %s", may, known, ficha().State)
	}
	if ok, err := st.AuthorizeProvisionOrder(ctx, id, ficha().UpdatedAt, "ana", "", nil, agora, agora.Add(30*time.Minute)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if may, known := sinal([]byte("outro token"), provision.StageStarted, agora); may || known {
		t.Error("um token qualquer deu sinal")
	}
	if may, known := sinal(h1, provision.StageStarted, agora); may || !known || ficha().State != provision.Authorized {
		t.Errorf("o pen drive velho: %v %v %s", may, known, ficha().State)
	}
	sinal(h2, provision.StageWrong, agora)
	if o := ficha(); o.State != provision.Authorized || o.Stage != provision.StageWrong || o.StageAt == nil {
		t.Errorf("outro computador não começa a instalação: %+v", o)
	}
	if may, _ := sinal(h2, provision.StageStarted, agora.Add(time.Minute)); !may || ficha().State != provision.Installing {
		t.Errorf("começou: %v %s", may, ficha().State)
	}
	antes, _ := st.ProvisionEvents(ctx, id)
	sinal(h2, provision.StageStarted, agora.Add(2*time.Minute))
	if depois, _ := st.ProvisionEvents(ctx, id); len(depois) != len(antes) || depois[len(depois)-1].Kind != provision.EventStage+provision.StageStarted || depois[len(depois)-1].Detail != "série ABC" {
		t.Errorf("o sinal repetido entrou na história: %+v", depois)
	}
	sinal(h2, provision.StageCopied, agora.Add(3*time.Minute))
	if o := ficha(); o.State != provision.Installing || o.Stage != provision.StageCopied || !o.UpdatedAt.Equal(*o.StageAt) {
		t.Errorf("copiado: %+v", o)
	}
	if may, _ := sinal(h2, provision.StageStarted, agora.Add(31*time.Minute)); may {
		t.Error("a autorização venceu, e o pen drive ainda pode")
	}
	if ok, err := st.RevokeProvisionOrder(ctx, id, "ana", "parou no meio", agora.Add(32*time.Minute)); !ok || err != nil || ficha().Stage != "" || ficha().State != provision.Prepared {
		t.Errorf("desfazer no meio da instalação: %v %v %+v", ok, err, ficha())
	}
	if err := st.RevokeProvisionTokens(ctx, id); err != nil || entra(h2, "atrasado") == nil {
		t.Errorf("a ficha cancelada ainda registra: %v", err)
	}
	if ok, err := st.CancelProvisionOrder(ctx, id, "ana", "não vai mais", agora.Add(33*time.Minute)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	_, h3 := identity.NewSecret(identity.EnrollmentPrefix)
	if n, err := st.CreateProvisionToken(ctx, id, h3, "ficha", agora.Add(time.Hour), 2); n != 0 || err != nil || entra(h3, "depois do cancelamento") == nil {
		t.Errorf("a ficha encerrada ganhou token: %d %v", n, err)
	}
}

func TestProvisionamentoMemoria(t *testing.T) {
	st := NewMemory()
	testarProvisionamento(t, st, registraMaquinas(t, st))
	testarAutorizacao(t, st)
	testarTokenDaFicha(t, st)
	testarRevisoes(t, st)
	testarApagarUmaVez(t, st)
	testarISO(t, st)
	testarSenhaDaFicha(t, st)
}

func TestProvisionamentoPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarProvisionamento(t, st, registraMaquinas(t, st))
	testarAutorizacao(t, st)
	testarTokenDaFicha(t, st)
	testarRevisoes(t, st)
	testarApagarUmaVez(t, st)
	testarISO(t, st)
	testarSenhaDaFicha(t, st)
	for _, sql := range []string{`UPDATE provision_image_revisions SET by = 'outro'`, `DELETE FROM provision_image_revisions`} {
		if _, err := pool.Exec(context.Background(), sql); err == nil {
			t.Errorf("o banco deixou: %s", sql)
		}
	}
}

// As revisões: mudar o que se instala cria uma, e a ficha autorizada fica com a dela.
func testarRevisoes(t *testing.T, st contratoProvisionamento) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	i := provision.Image{Name: "Congelada", Media: "Index : 1\nName : x", OS: provision.Windows, Kind: provision.KindWindows, Product: "windows-11", Arch: "amd64", Edition: "Windows 11 Pro", Active: true, UpdatedAt: agora, UpdatedBy: "ana"}
	grava := func(muda func(*provision.Image)) {
		t.Helper()
		muda(&i)
		i.UpdatedAt = i.UpdatedAt.Add(time.Second)
		id, ok, err := st.SaveProvisionImage(ctx, i)
		if err != nil || !ok {
			t.Fatalf("gravar: %t %v", ok, err)
		}
		i.ID = id
	}
	revisoes := func() []provision.Revision {
		t.Helper()
		l, err := st.ProvisionRevisions(ctx, i.ID)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	grava(func(*provision.Image) {})
	ficha := func(tombo string) func() provision.Order {
		id, err := st.CreateProvisionOrder(ctx, provision.Order{Tombo: tombo, Serial: "S" + tombo, ImageID: i.ID, ImageName: i.Name, Hostname: "PC-" + tombo, CreatedAt: agora, CreatedBy: "rui"}, "")
		if err != nil {
			t.Fatal(err)
		}
		return func() provision.Order {
			l, err := st.ProvisionOrders(ctx, ProvisionFilter{ID: id})
			if err != nil || len(l) != 1 {
				t.Fatalf("ficha: %v %v", l, err)
			}
			return l[0]
		}
	}
	autoriza := func(o provision.Order) bool {
		t.Helper()
		ok, err := st.AuthorizeProvisionOrder(ctx, o.ID, o.UpdatedAt, "bia", "", nil, agora.Add(time.Minute), agora.Add(48*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	um, dois := ficha("52001"), ficha("52002")
	if o := um(); o.ImageRevision != 0 || o.ImageLatest != 1 {
		t.Errorf("antes de autorizar: %d de %d", o.ImageRevision, o.ImageLatest)
	}
	lida := dois() // alguém abriu a segunda ficha para autorizar
	if !autoriza(um()) {
		t.Fatal("não autorizou")
	}
	// As observações e o uso não mudam o que se instala.
	grava(func(i *provision.Image) { i.Notes = "outra observação" })
	if l := revisoes(); len(l) != 1 || l[0].Number != 1 || l[0].By != "ana" {
		t.Fatalf("observação criou revisão: %+v", l)
	}
	if !dois().UpdatedAt.Equal(lida.UpdatedAt) {
		t.Error("a observação mexeu na ficha")
	}
	// Mudar a edição cria a segunda, e a primeira fica como era.
	provada := func(quando string, entregues, andando int) {
		t.Helper()
		l, err := st.ProvisionImages(ctx)
		if err != nil {
			t.Fatal(err)
		}
		k := slices.IndexFunc(l, func(x provision.Image) bool { return x.ID == i.ID })
		if l[k].Proven != entregues || l[k].Trying != andando || l[k].Product != i.Product || l[k].Media != i.Media {
			t.Errorf("%s: %d entregues, %d em andamento, produto %q", quando, l[k].Proven, l[k].Trying, l[k].Product)
		}
	}
	provada("autorizada", 0, 1)
	grava(func(i *provision.Image) { i.Media += "\nVersion : 10.0.26100" }) // conferir a mídia não muda o que se instala: a revisão fica
	provada("com a mídia conferida", 0, 1)
	grava(func(i *provision.Image) {
		i.Edition, i.Kind, i.OS, i.Product = "", provision.KindUbuntu, provision.Linux, "ubuntu"
	})
	provada("a revisão nova ainda não foi usada", 0, 0)
	l := revisoes()
	if len(l) != 2 || l[0].Number != 2 || l[0].Content.Kind != provision.KindUbuntu || l[1].Content.Edition != "Windows 11 Pro" || l[1].Content.Kind != provision.KindWindows || l[1].Content.Product != "windows-11" || l[0].Content.Product != "ubuntu" {
		t.Fatalf("revisões: %+v", l)
	}
	if o := um(); o.State != provision.Authorized || o.ImageRevision != 1 || o.ImageLatest != 2 || o.ImageOS != provision.Windows || o.ImageKind != provision.KindWindows {
		t.Errorf("a autorizada mudou com a imagem: %+v", o)
	}
	if o := dois(); o.ImageOS != provision.Linux || o.UpdatedAt.Equal(lida.UpdatedAt) {
		t.Errorf("a que não foi autorizada segue a imagem: %+v", o)
	}
	if autoriza(lida) {
		t.Error("autorizou o que a pessoa não leu: a imagem mudou no meio")
	}
	ev, _ := st.ProvisionEvents(ctx, lida.ID)
	if n := len(ev); n != 2 || ev[1].Kind != provision.EventImage || ev[1].Detail != "Congelada, revisão 2" || ev[1].By != "ana" {
		t.Errorf("a história não diz que a imagem mudou: %+v", ev)
	}
	if !autoriza(dois()) || dois().ImageRevision != 2 {
		t.Errorf("lida de novo: %+v", dois())
	}
	// Desfazer a autorização solta a ficha: a próxima pega a de agora.
	if ok, err := st.RevokeProvisionOrder(ctx, um().ID, "bia", "", agora.Add(2*time.Minute)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if o := um(); o.ImageRevision != 0 || o.ImageKind != provision.KindUbuntu {
		t.Errorf("desautorizada: %+v", o)
	}
	if l, err := st.ProvisionRevisions(ctx, 99999); len(l) != 0 || err != nil {
		t.Errorf("imagem que não existe: %v %v", l, err)
	}
}

// Apagar sem perguntar vale uma vez por partida do computador, mesmo com pedidos ao mesmo tempo; liberar, ou outro pen drive, dá outra.
func testarApagarUmaVez(t *testing.T, st contratoProvisionamento) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	img, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "Uma vez só", OS: provision.Linux, Kind: provision.KindDebian, Arch: "amd64", Active: true, UpdatedAt: agora, UpdatedBy: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateProvisionOrder(ctx, provision.Order{Tombo: "53001", Serial: "S53001", ImageID: img, ImageName: "x", Hostname: "PC-53001", CreatedAt: agora, CreatedBy: "rui"}, "")
	if err != nil {
		t.Fatal(err)
	}
	ficha := func() provision.Order {
		l, err := st.ProvisionOrders(ctx, ProvisionFilter{ID: id})
		if err != nil || len(l) != 1 {
			t.Fatalf("ficha: %v %v", l, err)
		}
		return l[0]
	}
	token := func() []byte {
		_, h := identity.NewSecret(identity.EnrollmentPrefix)
		if n, err := st.CreateProvisionToken(ctx, id, h, "ficha", agora.Add(48*time.Hour), 3); n == 0 || err != nil {
			t.Fatal(n, err)
		}
		return h
	}
	h := token()
	pede := func(apaga bool, partida string, em time.Time) string {
		_, r, known, err := st.StageProvisionOrder(ctx, h, provision.Signal{Stage: provision.StageStarted, Wipe: apaga, Boot: partida}, em)
		if err != nil || !known {
			t.Errorf("sinal: %v %v", known, err)
		}
		return r
	}
	quer := func(quando, veio, certo string) {
		t.Helper()
		if veio != certo {
			t.Errorf("%s: %q, quero %q", quando, veio, certo)
		}
	}
	quer("sem autorização", pede(true, "p0", agora), provision.StageMayNot)
	if ficha().WipeAt != nil {
		t.Error("gastou a permissão sem ter autorização")
	}
	if ok, err := st.AuthorizeProvisionOrder(ctx, id, ficha().UpdatedAt, "ana", "", nil, agora, agora.Add(24*time.Hour)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	// Dois computadores com o mesmo pen drive, no mesmo instante: um só ouve que pode.
	respostas := make(chan string, 8)
	for i := range 8 {
		go func() {
			respostas <- pede(true, []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8"}[i], agora.Add(time.Minute))
		}()
	}
	podem := 0
	for range 8 {
		if <-respostas == provision.StageMay {
			podem++
		}
	}
	if podem != 1 {
		t.Fatalf("%d partidas podem apagar ao mesmo tempo", podem)
	}
	partida := ficha().WipeBoot
	quer("o mesmo pedido, repetido", pede(true, partida, agora.Add(2*time.Minute)), provision.StageMay)
	quer("outra partida", pede(true, "outra", agora.Add(3*time.Minute)), provision.StageMayOnce)
	quer("sem dizer a partida", pede(true, "", agora.Add(3*time.Minute)), provision.StageMayOnce)
	quer("quem escolhe o disco na tela", pede(false, "outra", agora.Add(20*time.Minute)), provision.StageMay)
	quer("e de novo a outra", pede(true, "outra", agora.Add(21*time.Minute)), provision.StageMayOnce)
	antes, _ := st.ProvisionEvents(ctx, id)
	if o := ficha(); o.Stage != provision.StageAgain || antes[len(antes)-1].Kind != provision.EventStage+provision.StageAgain {
		t.Errorf("a ficha não diz que ele parou: %s %+v", o.Stage, antes[len(antes)-1])
	}
	quer("ele pergunta de novo, sozinho", pede(true, "outra", agora.Add(3*time.Hour)), provision.StageMayOnce)
	if depois, _ := st.ProvisionEvents(ctx, id); len(depois) != len(antes) {
		t.Error("cada pergunta virou uma linha na história")
	}
	// Liberar dá mais uma, e só uma.
	if ok, err := st.ReleaseProvisionWipe(ctx, id, "bia", agora.Add(4*time.Hour)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, _ := st.ReleaseProvisionWipe(ctx, id, "bia", agora.Add(4*time.Hour)); ok {
		t.Error("liberou o que não tinha sido usado")
	}
	quer("liberada", pede(true, "outra", agora.Add(4*time.Hour)), provision.StageMay)
	// O instalador que para com erro fica na história, e o que apagou pode ser liberado dali.
	if _, _, _, err := st.StageProvisionOrder(ctx, h, provision.Signal{Stage: provision.StageFailed, Detail: "mkfs failed"}, agora.Add(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if o := ficha(); o.Stage != provision.StageFailed || o.State != provision.Installing || !provision.Troubled(o.Stage) {
		t.Errorf("a falha: %s %s", o.Stage, o.State)
	}
	if l, err := st.ProvisionAttempts(ctx); err != nil || l[id] != (provision.Attempt{Began: true, Stops: 1}) {
		t.Errorf("o que houve na instalação: %+v %v", l[id], err)
	}
	if ok, err := st.ReleaseProvisionWipe(ctx, id, "bia", agora.Add(4*time.Hour)); !ok || err != nil {
		t.Errorf("liberar depois da falha: %v %v", ok, err)
	}
	quer("depois da falha", pede(true, "outra", agora.Add(4*time.Hour)), provision.StageMay)
	quer("a de antes, depois de liberar", pede(true, partida, agora.Add(4*time.Hour)), provision.StageMayOnce)
	// Depois de o computador voltar, o pen drive esquecido também não apaga, e o estado da ficha fica.
	if ok, err := st.ArriveProvisionOrder(ctx, id, "nova", "", "", agora.Add(5*time.Hour)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	quer("pen drive esquecido", pede(true, "p9", agora.Add(6*time.Hour)), provision.StageMayOnce)
	if o := ficha(); o.State != provision.Installed {
		t.Errorf("o pen drive esquecido mexeu no estado: %s", o.State)
	}
	// Outro pen drive é outra permissão.
	h = token()
	if o := ficha(); o.WipeAt != nil || o.Stage != "" {
		t.Errorf("o pen drive novo: %+v", o)
	}
	quer("pen drive novo", pede(true, "p10", agora.Add(7*time.Hour)), provision.StageMay)
	if ok, _ := st.ReleaseProvisionWipe(ctx, id, "bia", agora.Add(25*time.Hour)); ok {
		t.Error("liberou com a autorização vencida")
	}
	quer("vencida", pede(true, "p10", agora.Add(25*time.Hour)), provision.StageMayNot)

	// O disco: o que o parque conhecia vai com a autorização, o que o pen drive achou fica na ficha, e liberar vale para aquele.
	if ok, err := st.RevokeProvisionOrder(ctx, id, "ana", "de novo", agora.Add(25*time.Hour)); ok || err != nil {
		t.Fatal("a instalada não se desfaz", ok, err)
	}
	id, err = st.CreateProvisionOrder(ctx, provision.Order{Tombo: "53002", Serial: "S53002", ImageID: img, ImageName: "x", Hostname: "PC-53002", CreatedAt: agora, CreatedBy: "rui"}, "")
	if err != nil {
		t.Fatal(err)
	}
	conhecidos := []provision.Disk{{Model: "SAMSUNG MZVLB512HBJQ", Bytes: 500e9}}
	if ok, err := st.AuthorizeProvisionOrder(ctx, id, ficha().UpdatedAt, "ana", "", conhecidos, agora, agora.Add(24*time.Hour)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	h = token()
	outro := provision.Disk{ID: "naa.2", Model: "KINGSTON SA400", Bytes: 240e9}
	comDisco := func() string {
		_, r, _, err := st.StageProvisionOrder(ctx, h, provision.Signal{Stage: provision.StageStarted, Wipe: true, Boot: "d1", Disk: outro}, agora.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	quer("outro disco", comDisco(), provision.StageMayDisk)
	if o := ficha(); o.Stage != provision.StageDisk || !slices.Equal(o.Disks, conhecidos) || o.DiskSeen == nil || *o.DiskSeen != outro || o.WipeAt != nil || o.State != provision.Authorized {
		t.Errorf("a ficha com o disco trocado: %+v", o)
	}
	if ok, err := st.ReleaseProvisionWipe(ctx, id, "bia", agora.Add(time.Hour)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	quer("o disco liberado", comDisco(), provision.StageMay)
	if o := ficha(); o.DiskID != "naa.2" || o.WipeAt == nil || o.State != provision.Installing {
		t.Errorf("depois de liberar o disco: %+v", o)
	}
	if ok, err := st.RevokeProvisionOrder(ctx, id, "ana", "", agora.Add(2*time.Hour)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if o := ficha(); len(o.Disks) != 0 || o.DiskID != "" || o.DiskSeen != nil || o.WipeAt != nil {
		t.Errorf("desfeita, a ficha guarda o disco: %+v", o)
	}

	// Ligado depois do prazo: nada começou, e a autorização seguinte começa limpa.
	venceu := agora.Add(26 * time.Hour)
	if ok, err := st.AuthorizeProvisionOrder(ctx, id, ficha().UpdatedAt, "ana", "", nil, agora.Add(2*time.Hour), venceu); !ok || err != nil {
		t.Fatal(ok, err)
	}
	h = token()
	quer("depois do prazo", pede(true, "v1", venceu.Add(time.Hour)), provision.StageMayNot)
	if o := ficha(); o.Stage != provision.StageDenied || o.State != provision.Authorized || o.WipeAt != nil {
		t.Errorf("ligado depois do prazo: %+v", o)
	}
	if ok, err := st.AuthorizeProvisionOrder(ctx, id, ficha().UpdatedAt, "ana", "", nil, venceu.Add(2*time.Hour), venceu.Add(24*time.Hour)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if o := ficha(); o.Stage != "" || o.StageAt != nil {
		t.Errorf("autorizada de novo, ainda conta a parada de antes: %+v", o)
	}
	// O pen drive da autorização que venceu tem a imagem e o disco dela: a autorização nova não o faz valer de novo.
	quer("o pen drive de antes, com a autorização nova", pede(true, "v2", venceu.Add(3*time.Hour)), provision.StageMayNot)
	if o := ficha(); o.WipeAt != nil || o.State != provision.Authorized {
		t.Errorf("o pen drive de antes mexeu na ficha: %+v", o)
	}
	h = token()
	quer("o pen drive novo", pede(true, "v2", venceu.Add(4*time.Hour)), provision.StageMay)
}

// As sequências, as pastas e o disco escolhido no painel (docs/provisionamento-iso.md).
func testarISO(t *testing.T, st contratoProvisionamento) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	img, _, err := st.SaveProvisionImage(ctx, provision.Image{Name: "Da ISO", OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Answer: provision.Answer{Own: true, Index: 1}, Active: true, UpdatedAt: agora, UpdatedBy: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	seq := provision.Sequence{Name: "Padrão", ImageID: img, File: `win11\padrao.wim`, Drivers: true, Standards: []int64{3, 1}, Active: true, UpdatedAt: agora, UpdatedBy: "ana"}
	if seq.ID, err = st.SaveProvisionSequence(ctx, seq); err != nil || seq.ID == 0 {
		t.Fatal(seq.ID, err)
	}
	outra := provision.Sequence{Name: "Laboratório", ImageID: img, File: "lab.wim", UpdatedAt: agora, UpdatedBy: "rui"}
	if outra.ID, err = st.SaveProvisionSequence(ctx, outra); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveProvisionSequence(ctx, provision.Sequence{Name: "PADRãO", ImageID: img, File: "x.wim", UpdatedAt: agora}); !errors.Is(err, ErrProvisionSameName) {
		t.Errorf("nome repetido: %v", err)
	}
	repetida := outra
	if repetida.Name = "Padrão"; true {
		if _, err := st.SaveProvisionSequence(ctx, repetida); !errors.Is(err, ErrProvisionSameName) {
			t.Errorf("trocar para um nome repetido: %v", err)
		}
	}
	seq.File, seq.Standards = `win11\nova.wim`, nil
	if id, err := st.SaveProvisionSequence(ctx, seq); id != seq.ID || err != nil {
		t.Errorf("alterar: %d %v", id, err)
	}
	if id, err := st.SaveProvisionSequence(ctx, provision.Sequence{ID: 9999, Name: "Nenhuma", ImageID: img, File: "x.wim", UpdatedAt: agora}); id != 0 || err != nil {
		t.Errorf("alterar o que não existe: %d %v", id, err)
	}
	l, err := st.ProvisionSequences(ctx)
	if err != nil || len(l) != 2 || l[0].Name != "Laboratório" || l[1].File != `win11\nova.wim` || len(l[1].Standards) != 0 || !l[1].Drivers || !l[1].UpdatedAt.Equal(agora) {
		t.Errorf("sequências: %+v %v", l, err)
	}
	pasta := provision.Share{Name: "Sede", Path: `\\s.exemplo.local\i`, Networks: []string{"192.0.2.0/24"}, User: `EXEMPLO\leitura`, Sealed: []byte{0, 255, 7}, Active: true, UpdatedAt: agora, UpdatedBy: "ana"}
	if pasta.ID, err = st.SaveProvisionShare(ctx, pasta); err != nil || pasta.ID == 0 {
		t.Fatal(pasta.ID, err)
	}
	if _, err := st.SaveProvisionShare(ctx, provision.Share{Name: "SEDE", Path: `\\a\b`, User: "a@b", Sealed: []byte{1}, UpdatedAt: agora}); !errors.Is(err, ErrProvisionSameName) {
		t.Errorf("pasta repetida: %v", err)
	}
	pasta.Networks, pasta.Active = nil, false
	if id, err := st.SaveProvisionShare(ctx, pasta); id != pasta.ID || err != nil {
		t.Errorf("alterar a pasta: %d %v", id, err)
	}
	if id, err := st.SaveProvisionShare(ctx, provision.Share{ID: 9999, Name: "Nenhuma", Path: `\\a\b`, User: "a@b", Sealed: []byte{1}, UpdatedAt: agora}); id != 0 || err != nil {
		t.Errorf("alterar a pasta que não existe: %d %v", id, err)
	}
	if p, err := st.ProvisionShares(ctx); err != nil || len(p) != 1 || p[0].Active || len(p[0].Networks) != 0 || string(p[0].Sealed) != string(pasta.Sealed) || p[0].Path != pasta.Path {
		t.Errorf("pastas: %+v %v", p, err)
	}
	// O disco: só numa ficha que pode formatar.
	id, err := st.CreateProvisionOrder(ctx, provision.Order{Tombo: "54001", Serial: "S54001", ImageID: img, ImageName: "x", Hostname: "PC-54001", CreatedAt: agora, CreatedBy: "rui"}, "")
	if err != nil {
		t.Fatal(err)
	}
	d := provision.Disk{Model: "SSD Exemplo", ID: "SN 1", Bytes: 512e9}
	if ok, err := st.ChooseProvisionDisk(ctx, id, d, agora); ok || err != nil {
		t.Errorf("sem autorização: %v %v", ok, err)
	}
	if ok, err := st.ChooseProvisionDisk(ctx, 9999, d, agora); ok || err != nil {
		t.Errorf("ficha que não existe: %v %v", ok, err)
	}
	o, _ := st.ProvisionOrders(ctx, ProvisionFilter{ID: id})
	if ok, err := st.AuthorizeProvisionOrder(ctx, id, o[0].UpdatedAt, "ana", "", nil, agora, agora.Add(24*time.Hour)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := st.ChooseProvisionDisk(ctx, id, d, agora.Add(time.Minute)); !ok || err != nil {
		t.Errorf("autorizada: %v %v", ok, err)
	}
	if o, _ = st.ProvisionOrders(ctx, ProvisionFilter{ID: id}); o[0].DiskID == "" || o[0].DiskSeen == nil || o[0].DiskSeen.Model != d.Model {
		t.Errorf("o disco não ficou: %+v", o[0])
	}
	if ok, _ := st.ChooseProvisionDisk(ctx, id, d, agora.Add(48*time.Hour)); ok {
		t.Error("com a autorização vencida")
	}
}
