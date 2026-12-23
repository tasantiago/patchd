package solve

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/inuse"
)

func TestArquivoEmUso(t *testing.T) {
	desde := agora.Add(-29 * time.Minute) // 09:12
	ontem := agora.Add(-20 * time.Hour)
	const pasta = `\\arquivos.exemplo.local\setor\`
	f := func(nome string, muda func(*inuse.File)) inuse.File {
		x := inuse.File{Path: pasta + nome}
		if muda != nil {
			muda(&x)
		}
		return x
	}
	com := func(m inuse.Mark) func(*inuse.File) { return func(x *inuse.File) { x.Mark, x.Locked = &m, true } }
	ana := inuse.Mark{Name: "Ana Souza", Account: `EXEMPLO\ana.souza`, At: desde}
	eu := inuse.Mark{Name: "Bia Lima", At: ontem, Mine: true}
	lista := func(l ...inuse.File) Evidence { return Evidence{InUseOK: true, InUse: l} }
	confere(t, Busy, []caso{
		{nome: "com outra pessoa", e: lista(f("livre.docx", nil), f("Plantão.xlsx", com(ana))), estado: Bad, cabeca: `Plantão.xlsx está com Ana Souza (EXEMPLO\ana.souza) desde 09:12`, tem: []string{"Peça a essa pessoa que o feche"}, naoTem: []string{"livre.docx"}},
		{nome: "do LibreOffice", e: lista(f("Ata.odt", com(inuse.Mark{Name: "Caio", Host: "PC-9"}))), estado: Bad, cabeca: "Ata.odt está com Caio", naoTem: []string{"desde"}},
		{nome: "aberto por mim", e: lista(f("a.docx", com(eu))), estado: Warn, cabeca: "a.docx já está aberto por você desde 22/12 13:41", tem: []string{"em outro em que você entrou"}},
		{nome: "marca que ficou", e: lista(f("a.docx", func(x *inuse.File) { m := eu; x.Mark = &m })), estado: Warn, cabeca: "a.docx ficou marcado como aberto por você", tem: []string{"Abra o arquivo mesmo assim"}},
		{nome: "outro programa daqui", e: lista(f("a.pdf", func(x *inuse.File) { x.Locked, x.Programs = true, []string{"Adobe Acrobat", "Outlook"} })), estado: Bad, cabeca: "a.pdf está aberto neste computador, em Adobe Acrobat e Outlook"},
		{nome: "sem dizer por quem", e: lista(f("a.pdf", func(x *inuse.File) { x.Locked = true })), estado: Bad, cabeca: "o arquivo não diz por quem", tem: []string{"a TI vê quem está com ele"}},
		{nome: "só leitura na pasta", e: lista(f("a.xlsx", func(x *inuse.File) { x.Denied = true })), estado: Warn, cabeca: "A sua conta só pode ler a.xlsx", tem: []string{"Peça o acesso"}},
		{nome: "marcado", e: lista(f("a.xlsx", func(x *inuse.File) { x.ReadOnly, x.Web = true, true })), estado: Warn, cabeca: "a.xlsx está marcado como somente leitura", naoTem: []string{"Veio da internet"}},
		{nome: "anexo", e: lista(f("a.xlsx", func(x *inuse.File) { x.ReadOnly, x.Temp = true, true })), estado: Warn, cabeca: "a.xlsx é o anexo aberto de dentro do e-mail", tem: []string{"Salvar como"}},
		{nome: "da internet", e: lista(f("a.xlsx", func(x *inuse.File) { x.Web = true }), f("b.docx", func(x *inuse.File) { x.Web = true })), estado: OK, cabeca: "estão livres para mudar", tem: []string{"ok: Veio da internet ou do e-mail: a.xlsx e b.docx", "Habilitar Edição"}},
		{nome: "servidor mudo", e: lista(f("a.xlsx", func(x *inuse.File) { x.Silent = true })), estado: Unknown, cabeca: "Não deu para conferir a.xlsx", tem: []string{"Uma pasta de rede não abre"}, naoTem: []string{"livres"}},
		{nome: "um servidor mudo", e: lista(f("a.xlsx", func(x *inuse.File) { x.Silent = true }), f("b.xlsx", nil)), estado: OK, cabeca: "Os outros que você abriu há pouco estão livres", tem: []string{"nao-sei: Não deu para conferir a.xlsx"}},
		{nome: "nada aberto", e: lista(), estado: OK, cabeca: "Você não abriu nenhum arquivo há pouco", tem: []string{"Abra-o uma vez"}},
		{nome: "o que sumiu não conta", e: lista(f("a.xlsx", func(x *inuse.File) { x.Gone = true }), f("b.xlsx", nil)), estado: OK, cabeca: "livres"},
		{nome: "todos sumiram", e: lista(f("a.xlsx", func(x *inuse.File) { x.Gone = true })), estado: OK, cabeca: "não estão mais onde estavam", tem: []string{"Confira “Não acho um arquivo”"}, naoTem: []string{"livres"}},
		{nome: "um sumiu, e o outro não respondeu", e: lista(f("a.xlsx", func(x *inuse.File) { x.Gone = true }), f("b.xlsx", func(x *inuse.File) { x.Silent = true })), estado: Unknown, cabeca: "Não deu para conferir b.xlsx", naoTem: []string{"livres"}},
		{nome: "sem leitura", e: Evidence{}, estado: Unknown, cabeca: "não vê os arquivos que você abriu", tem: []string{"bloqueado para edição por"}},
	})
	// Para quem atende: onde está e quem está com ele. Dos livres, nada.
	r := Judge(Busy, Evidence{Now: agora, Loc: agora.Location(), InUseOK: true, InUse: []inuse.File{f("Pessoal.docx", nil), f("Plantão.xlsx", com(inuse.Mark{Name: "Ana Souza", Host: "PC-9", At: desde}))}})
	if s := r.Text(agora.Location()); !strings.Contains(s, `- [problema] Plantão.xlsx está com Ana Souza desde 09:12 (no computador PC-9, `+pasta+`Plantão.xlsx)`) || strings.Contains(s, "Pessoal") {
		t.Errorf("o chamado: %s", s)
	}
	var muitos []inuse.File
	for range 12 {
		muitos = append(muitos, f("a.xlsx", com(ana)))
	}
	if r := Judge(Busy, Evidence{Now: agora, InUseOK: true, InUse: muitos}); len(r.Checks) != maxBusy {
		t.Errorf("%d", len(r.Checks))
	}
	for busca, quer := range map[string]string{"a planilha só abre para leitura": Busy, "arquivo em uso por outro usuário": Busy, "bloqueado para edição": Busy, "não acho um arquivo": File, "apaguei um arquivo": File, "sumiu a minha planilha": File} {
		if l := Find(busca); len(l) == 0 || l[0].ID != quer {
			t.Errorf("%q: %v", busca, l)
		}
	}
}
