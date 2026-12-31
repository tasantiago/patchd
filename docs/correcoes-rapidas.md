# Correções rápidas

O que o atendimento repete todo dia, num botão: sem abrir o terminal, sem conectar na tela e sem
script. Ficam na aba **Diagnóstico** da máquina (ao lado do problema que resolvem) e no robô do
Telegram (`/maquina` › **🔧 Correções rápidas**, ou no fim do diagnóstico).

| Correção | O que faz | Sistemas |
|---|---|---|
| Destravar a impressão | Para o serviço, apaga os arquivos da fila, inicia de novo; no CUPS, religa a impressora que ele tinha desativado. **O que estava na fila se perde** | Windows, Linux, macOS |
| Bloquear a tela | Windows: desconecta a sessão, e a tela volta à de entrada; Linux: pede ao `logind` e confere; macOS: o *Bloquear Tela* do menu Apple, e confere. **Os programas continuam abertos**; quem estava usando digita a senha | Windows, Linux, macOS |
| Limpar o cache de DNS | Windows: `ipconfig /flushdns` e `/registerdns`; Linux: systemd-resolved, nscd ou dnsmasq; macOS: `dscacheutil` e mDNSResponder | Windows, Linux, macOS |
| Acertar o relógio | Sincroniza com a fonte de hora **já configurada** (no domínio, o controlador): W32Time, chrony, systemd-timesyncd, `timed`. Vale mesmo com o relógio horas adiantado ou atrasado, quando os outros pedidos são recusados como vencidos | Windows, Linux, macOS |
| Iniciar serviços essenciais parados | Uma lista fixa (rede, DNS, impressão, hora, firewall, áudio, Wi-Fi...). Só os configurados para iniciar sozinhos: o que o administrador desligou fica desligado | Windows, Linux |
| Reaplicar as políticas de grupo | `gpupdate /target:computer /force` | Windows |
| Reparar o Windows Update | Para o serviço, guarda a pasta `SoftwareDistribution` como `SoftwareDistribution.patchd` (no lugar da vez anterior) e inicia com uma nova. O histórico do Windows Update fica vazio; nenhuma atualização sai. Com a pasta presa por outro programa, insiste por 15 segundos e, se preciso, troca só o banco e o que já foi baixado; se nem isso der, nada muda | Windows |
| Reparar o gerenciador de pacotes | Termina a instalação que ficou pela metade, instala as dependências que faltam, tira os kernels antigos **se o `/boot` estiver cheio** e confere os repositórios ([linux.md](linux.md)). Nenhum programa sai: se o acerto exigir tirar algum, ela diz qual e para. Se alguém está instalando agora, espera até 4 minutos e não toma a vez | Linux |
| Atualizar os programas do Snap e do Flatpak | Traz a versão nova do que veio das duas lojas, que não passa pelas atualizações do sistema, e diz o que mudou de versão. O programa aberto continua na antiga até a pessoa fechar | Linux |
| Destravar o som | Reinicia o serviço de som: `coreaudiod` no Mac; PipeWire ou PulseAudio, na sessão de quem está usando, no Linux. Numa chamada, pode ser preciso escolher o fone de novo | Linux, macOS |
| Destravar o Bluetooth | Reinicia o serviço (`bluetoothd`). No Linux, religa antes o rádio, se alguém o desligou; desligado pela tecla ou pelo modo avião, ela diz. Mouse, teclado e fone param por alguns segundos e voltam | Linux, macOS |
| Destravar a barra e a área de trabalho | Reinicia a barra e os ícones na sessão de quem está usando: KDE, XFCE, MATE, Cinnamon, e o GNOME no X11. **Os programas continuam abertos.** No GNOME com Wayland (o padrão de hoje no Ubuntu e na Fedora), a barra e as janelas são o mesmo processo: ela explica, e não faz | Linux |
| Renovar o login do domínio | O computador pergunta de novo ao domínio quem é quem (SSSD ou Winbind): a senha trocada, o grupo novo, a conta que não entra. O que ele guardava vence, e não se apaga: longe da rede, quem já entrou continua entrando | Linux |
| Destravar a conta por senha errada | Zera a contagem de senhas erradas **deste computador** (`faillock`). A conta do domínio trava no controlador, e não aqui | Linux |
| Destravar o Finder, o Dock e a barra de menus | Reinicia os três na sessão de quem está usando e confere que voltaram. **Uma cópia de arquivos em andamento é interrompida**; os outros programas continuam | macOS |
| Reparar a Atualização de Software | Reinicia o `softwareupdated` e procura de novo; diz quantas atualizações a Apple respondeu | macOS |
| Ligar as proteções automáticas da Apple | Liga a busca automática, as Proteções Rápidas e os arquivos de segurança do sistema. Baixar e instalar versão nova ficam como estão: isso é da aprovação em Patch | macOS |

## As da segurança do dispositivo

Ficam na aba **Segurança** da máquina, no próprio achado, e no `/seguranca NOME` do robô. Depois
da correção, o agente lê a segurança de novo e a aba atualiza sozinha.

| Correção | O que faz | Atenção | Sistemas |
|---|---|---|---|
| Ligar o firewall | Liga nas três redes; se uma GPO o mantém desligado, diz isso e não muda nada | Programa que recebia conexões sem regra para de recebê-las | Windows, macOS |
| Desligar o logon automático | Desliga e **apaga a senha gravada em texto** no Registro | O computador passa a pedir o login; troque a senha da conta | Windows, macOS |
| Desligar a conta convidado | Desativa a conta, achada pelo RID 501 (o nome muda com o idioma) | | Windows, macOS |
| Exigir login na Área de Trabalho Remota | Liga o NLA; se uma GPO o dispensa, diz isso | Cliente muito antigo não conecta | Windows |
| Remover o SMBv1 | Desliga o servidor e remove o recurso | Termina no reinício. Impressora ou servidor antigo só com SMBv1 para de funcionar com o computador | Windows |
| Parar de guardar a senha na memória | `UseLogonCredential` = 0 no WDigest | Vale no próximo logon | Windows |
| Ligar o Controle de Conta de Usuário | `EnableLUA` = 1 | Vale depois de reiniciar | Windows |

Não há botão, de propósito, para: tirar administrador (pode ser a única conta de quem usa), cifrar
o disco (exige guardar a chave de recuperação antes) e ligar o firewall no Linux (pode cortar o
SSH que administra a máquina). Nestes, a aba diz o que fazer.

## Por que é seguro

- **Catálogo fechado.** O job `correcao` leva só o nome da correção. O agente recusa o que não
  está na lista dele; não há campo para comando, caminho, serviço ou parâmetro. Quem controlasse
  o servidor não ganharia por aqui nada além destas ações.
- **Confere o efeito.** O agente só diz que deu certo com o serviço de pé e a fila vazia. Se um
  serviço não para (o Windows Update instalando, por exemplo), nada muda e o que tinha parado
  volta. Se outro programa segura a pasta do Windows Update, o resultado diz qual.
- **Uma por vez** por máquina, com validade de 30 minutos: a máquina desligada não faz a correção
  horas depois.
- **Quem pode:** o atendimento e o admin ([perfis.md](perfis.md)); as de segurança, só o admin. Quem usa o
  computador pede, na Central, só as que o admin liberar ([pedir-ajuda.md](pedir-ajuda.md), nenhuma de fábrica). No robô, o admin, com confirmação e o código do autenticador. Na trilha,
  `correcao.pedir`.
- O agente anuncia `correcao-rapida-v1` (`correcao-seguranca-v1` para as de segurança,
  `correcao-bloquear-v1` para bloquear a tela, `correcao-macos-v1` para as que só o Mac tem e
  `correcao-linux-v1` para as que só o Linux tem); ao
  anterior, o servidor não manda e o botão não aparece.
- **No Mac**, desde o macOS 14.4, a proteção de integridade recusa reiniciar parte dos serviços da Apple pelo
  `launchctl`. O agente então encerra o processo, e o próprio sistema o sobe de novo.

O que não está no catálogo continua em Ferramentas avançadas › Pacotes de scripts (com o pacote conferido) ou no
[terminal](terminal.md).

## Teste

A lógica (a ordem, o que fazer quando algo não para ou não volta) tem teste em qualquer sistema,
com serviços de mentira. No CI, o Windows Server roda de verdade as de DNS, serviços, impressão
e Windows Update, e as de segurança (menos a remoção do SMBv1) (`PATCHD_TEST_CORRECOES=1`, que não deve ser usado numa máquina de trabalho).
Os Macs do CI, o com Intel e o com Apple Silicon, rodam todas as do macOS, como root e com a sessão aberta. Neles a proteção de
integridade está desligada: o caminho de quem a tem ligada (encerrar o processo) só tem o teste de mentira.

As do Linux foram testadas de verdade em contêineres com `systemd`, de dentro das proteções do serviço: a do gerenciador de pacotes (um
pacote sem a dependência, um cujo instalador falhou, e o `/boot` cheio no meio da instalação de um kernel), o som (PipeWire), a barra (XFCE,
Cinnamon e GNOME no X11, com uma janela da pessoa aberta, que ficou), o login do domínio (SSSD, sem controlador por perto) e a conta travada
(Rocky 9, com três senhas erradas).

Não foram testadas de verdade: no Windows, bloquear a tela, relógio e política de grupo (pedem domínio); no Linux, o Bluetooth, o Winbind e
o relógio. No KDE e no MATE foi conferido que a barra volta quando morre, e não a correção inteira.
