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
	QuickFixLock      = "bloquear-tela"  // só para agentes com protocol.CapabilityLockScreen
	// As da segurança do dispositivo (docs/seguranca-dispositivos.md): só para agentes com
	// protocol.CapabilitySecurityFix. Cada uma fecha uma conferência (Check).
	SecurityFixFirewall = "seg-firewall"
	SecurityFixGuest    = "seg-convidado"
	SecurityFixLogon    = "seg-logon-automatico"
	SecurityFixSMB1     = "seg-smb1"
	SecurityFixNLA      = "seg-nla"
	SecurityFixWDigest  = "seg-wdigest"
	SecurityFixUAC      = "seg-uac"
)

// QuickFix descreve uma correção para a tela.
type QuickFix struct {
	ID, Label string
	Hint      string // o que faz
	Effect    string // o que quem usa a máquina sente; vazio: nada
	OS        []string
	// Check: a conferência de segurança que a correção fecha (internal/posture); vazio: é uma
	// correção do atendimento.
	Check string
}

// QuickFixes: o catálogo, na ordem da tela.
var QuickFixes = []QuickFix{
	{QuickFixPrint, "Destravar a impressão", "Esvazia a fila de impressão e reinicia o serviço.",
		"O que estava na fila se perde: quem imprimiu manda de novo.", []string{"windows", "linux", "darwin"}, ""},
	{QuickFixDNS, "Limpar o cache de DNS", "Faz a máquina perguntar os nomes de novo ao DNS.", "", []string{"windows", "linux", "darwin"}, ""},
	{QuickFixClock, "Acertar o relógio", "Sincroniza com a fonte de hora já configurada (no domínio, o controlador).", "", []string{"windows", "linux", "darwin"}, ""},
	{QuickFixServices, "Iniciar serviços essenciais parados", "Inicia os serviços do sistema que deveriam estar rodando (rede, DNS, impressão, hora, firewall).", "", []string{"windows", "linux"}, ""},
	{QuickFixPolicy, "Reaplicar as políticas de grupo", "gpupdate das políticas da máquina.", "", []string{"windows"}, ""},
	{QuickFixWinUpdate, "Reparar o Windows Update", "Para o serviço, troca a pasta de trabalho dele (SoftwareDistribution) por uma nova e inicia de novo.",
		"A lista de histórico do Windows Update fica vazia; nenhuma atualização é removida.", []string{"windows"}, ""},
	{QuickFixLock, "Bloquear a tela", "Bloqueia a sessão de quem está no computador: a tela ficou aberta sem ninguém, ou alguém está mexendo nela de longe.",
		"Quem está usando digita a senha para voltar. Nada se fecha.", []string{"windows", "linux"}, ""},
	{SecurityFixFirewall, "Ligar o firewall", "Liga o firewall do sistema em todas as redes.",
		"Um programa que recebia conexões sem regra no firewall para de recebê-las.", []string{"windows", "darwin"}, "firewall"},
	{SecurityFixLogon, "Desligar o logon automático", "Tira o logon automático e apaga a senha gravada em texto no Registro.",
		"No próximo início, o computador pede o login. Troque a senha da conta que estava gravada.", []string{"windows", "darwin"}, "logon-automatico"},
	{SecurityFixGuest, "Desligar a conta convidado", "Desativa a conta convidado.", "", []string{"windows", "darwin"}, "convidado"},
	{SecurityFixNLA, "Exigir login na Área de Trabalho Remota (NLA)", "Liga a autenticação em nível de rede.",
		"Um cliente muito antigo de Área de Trabalho Remota não conecta mais.", []string{"windows"}, "acesso-remoto"},
	{SecurityFixSMB1, "Remover o SMBv1", "Desliga o servidor SMBv1 e remove o recurso do Windows.",
		"Termina no próximo reinício. Impressora ou servidor antigo que só fala SMBv1 deixa de funcionar com este computador.", []string{"windows"}, "smb1"},
	{SecurityFixWDigest, "Parar de guardar a senha na memória", "Desliga o UseLogonCredential do WDigest.",
		"Vale a partir do próximo logon.", []string{"windows"}, "senha-na-memoria"},
	{SecurityFixUAC, "Ligar o Controle de Conta de Usuário", "Liga o UAC (EnableLUA).", "Vale depois de reiniciar.", []string{"windows"}, "uac"},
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
