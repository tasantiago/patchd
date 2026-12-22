package jobs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
)

// TypeQuickFix (docs/correcoes-rapidas.md): as correções que o atendimento repete todo dia, de
// um catálogo fechado. O job leva o nome da correção, nunca um comando, um caminho ou um nome
// de serviço: o que cada uma faz é fixo no agente (internal/quickfix).
const TypeQuickFix = "correcao"

// As correções do catálogo.
const (
	QuickFixDNS       = "dns"            // limpa o cache de nomes da máquina
	QuickFixPrint     = "impressao"      // esvazia a fila e reinicia o serviço de impressão
	QuickFixClock     = "relogio"        // acerta o relógio com a fonte de hora configurada
	QuickFixPolicy    = "politica"       // Windows: reaplica as políticas de grupo da máquina
	QuickFixServices  = "servicos"       // inicia os serviços essenciais que estão parados
	QuickFixWinUpdate = "windows-update" // Windows: recria a pasta de trabalho do Windows Update
)

// QuickFix descreve uma correção para a tela.
type QuickFix struct {
	ID, Label string
	Hint      string // o que faz
	Effect    string // o que quem usa a máquina sente; vazio: nada
	OS        []string
}

// QuickFixes: o catálogo, na ordem da tela.
var QuickFixes = []QuickFix{
	{QuickFixPrint, "Destravar a impressão", "Esvazia a fila de impressão e reinicia o serviço.",
		"O que estava na fila se perde: quem imprimiu manda de novo.", []string{"windows", "linux", "darwin"}},
	{QuickFixDNS, "Limpar o cache de DNS", "Faz a máquina perguntar os nomes de novo ao DNS.", "", []string{"windows", "linux", "darwin"}},
	{QuickFixClock, "Acertar o relógio", "Sincroniza com a fonte de hora já configurada (no domínio, o controlador).", "", []string{"windows", "linux", "darwin"}},
	{QuickFixServices, "Iniciar serviços essenciais parados", "Inicia os serviços do sistema que deveriam estar rodando (rede, DNS, impressão, hora, firewall).", "", []string{"windows", "linux"}},
	{QuickFixPolicy, "Reaplicar as políticas de grupo", "gpupdate das políticas da máquina.", "", []string{"windows"}},
	{QuickFixWinUpdate, "Reparar o Windows Update", "Para o serviço, troca a pasta de trabalho dele (SoftwareDistribution) por uma nova e inicia de novo.",
		"A lista de histórico do Windows Update fica vazia; nenhuma atualização é removida.", []string{"windows"}},
}

// QuickFixByID: a correção pelo nome.
func QuickFixByID(id string) (QuickFix, bool) {
	i := slices.IndexFunc(QuickFixes, func(q QuickFix) bool { return q.ID == id })
	if i < 0 {
		return QuickFix{}, false
	}
	return QuickFixes[i], true
}

// QuickFixesFor: as correções que servem ao sistema (windows, linux ou darwin).
func QuickFixesFor(os string) []QuickFix {
	var out []QuickFix
	for _, q := range QuickFixes {
		if slices.Contains(q.OS, os) {
			out = append(out, q)
		}
	}
	return out
}

// QuickFixParams: a correção pedida.
type QuickFixParams struct {
	Fix string `json:"fix"`
}

// ParseQuickFixParams lê e confere.
func ParseQuickFixParams(raw json.RawMessage) (QuickFixParams, error) {
	var p QuickFixParams
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return p, fmt.Errorf("parâmetros da correção ilegíveis: %w", err)
	}
	if _, ok := QuickFixByID(p.Fix); !ok {
		return p, fmt.Errorf("correção desconhecida %q", p.Fix)
	}
	return p, nil
}
