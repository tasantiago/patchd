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
	// As que só o Mac tem (docs/macos.md): só para agentes com protocol.CapabilityMacFixes.
	QuickFixMacUpdate    = "atualizacao-mac"
	QuickFixMacAuto      = "protecoes-mac"
	QuickFixMacSound     = "som-mac"
	QuickFixMacDesk      = "mesa-mac"
	QuickFixMacBluetooth = "bluetooth-mac"
	// As que só o Linux tem (docs/linux.md): só para agentes com protocol.CapabilityLinuxFixes.
	QuickFixPackages       = "pacotes-linux"
	QuickFixLinuxSound     = "som-linux"
	QuickFixLinuxBluetooth = "bluetooth-linux"
	QuickFixLinuxDesk      = "mesa-linux"
	QuickFixDomainLogin    = "dominio-linux"
	QuickFixUnlockAccount  = "conta-linux"
	QuickFixStores         = "lojas-linux"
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
		"Quem está usando digita a senha para voltar. Nada se fecha.", []string{"windows", "linux", "darwin"}, ""},
	{QuickFixPackages, "Reparar o gerenciador de pacotes", "Termina a instalação que ficou pela metade, acerta as dependências, abre espaço no /boot e confere os repositórios.",
		"Nenhum programa é removido. Kernels antigos saem só se o /boot estiver cheio. Pode levar alguns minutos.", []string{"linux"}, ""},
	{QuickFixStores, "Atualizar os programas do Snap e do Flatpak", "Traz a versão nova do que veio das lojas, e não dos pacotes do sistema. O Flatpak não se atualiza sozinho em toda distribuição.",
		"O programa aberto continua na versão antiga até a pessoa fechar e abrir. Pode baixar bastante coisa e levar vários minutos.", []string{"linux"}, ""},
	{QuickFixLinuxSound, "Destravar o som", "Reinicia o serviço de som (PipeWire ou PulseAudio) de quem está no computador.",
		"O som para por alguns segundos. Numa chamada, pode ser preciso escolher o fone de novo.", []string{"linux"}, ""},
	{QuickFixLinuxBluetooth, "Destravar o Bluetooth", "Religa o rádio, se alguém o desligou, e reinicia o serviço de Bluetooth.",
		"Mouse, teclado e fone sem fio param por alguns segundos e voltam sozinhos.", []string{"linux"}, ""},
	{QuickFixLinuxDesk, "Destravar a barra e a área de trabalho", "Reinicia a barra e os ícones na sessão de quem está usando (KDE, XFCE, MATE, Cinnamon, e o GNOME no X11).",
		"A tela pisca. Os programas abertos continuam abertos. No GNOME com Wayland não dá para fazer sem fechar tudo: ela explica, e não faz.", []string{"linux"}, ""},
	{QuickFixDomainLogin, "Renovar o login do domínio", "O computador pergunta de novo ao domínio quem é quem: a senha trocada, o grupo novo, a conta que não entra (SSSD ou Winbind).",
		"Quem está usando continua. Longe da rede, quem já entrou aqui antes continua entrando.", []string{"linux"}, ""},
	{QuickFixUnlockAccount, "Destravar a conta por senha errada", "Zera a contagem de senhas erradas deste computador (faillock). A conta do domínio trava no controlador, e não aqui.", "", []string{"linux"}, ""},
	{QuickFixMacSound, "Destravar o som", "Reinicia o serviço de som do macOS.",
		"O som para por alguns segundos. Numa chamada, pode ser preciso escolher o fone de novo.", []string{"darwin"}, ""},
	{QuickFixMacBluetooth, "Destravar o Bluetooth", "Reinicia o serviço de Bluetooth do macOS.",
		"Mouse, teclado e fone sem fio param por alguns segundos e voltam sozinhos.", []string{"darwin"}, ""},
	{QuickFixMacDesk, "Destravar o Finder, o Dock e a barra de menus", "Reinicia os três, na sessão de quem está usando.",
		"As janelas do Finder fecham, e uma cópia de arquivos em andamento é interrompida. Os outros programas continuam abertos.", []string{"darwin"}, ""},
	{QuickFixMacUpdate, "Reparar a Atualização de Software", "Reinicia o serviço de atualização do macOS e procura de novo.",
		"Um download da Apple em andamento pode recomeçar.", []string{"darwin"}, ""},
	{QuickFixMacAuto, "Ligar as proteções automáticas da Apple", "O Mac volta a procurar atualização sozinho e a instalar as Proteções Rápidas e os arquivos de segurança.",
		"Nenhuma versão nova do macOS entra por causa disto.", []string{"darwin"}, ""},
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

// MacFixes: as que só o Mac tem.
var MacFixes = []string{QuickFixMacUpdate, QuickFixMacAuto, QuickFixMacSound, QuickFixMacDesk, QuickFixMacBluetooth}

// LinuxFixes: as que só o Linux tem.
var LinuxFixes = []string{QuickFixPackages, QuickFixStores, QuickFixLinuxSound, QuickFixLinuxBluetooth, QuickFixLinuxDesk, QuickFixDomainLogin, QuickFixUnlockAccount}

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
