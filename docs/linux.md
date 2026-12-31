# Computadores com Linux

O que o patchd faz num computador com Linux, em que distribuições, e o que fica de fora. As perguntas de instalação estão no
[README](../README.md); as campanhas e as aprovações, em [operacao.md](operacao.md).

## Pôr um computador no patchd

1. No painel, em **Configuração › Agente**, crie um token de registro: a validade, e para quantos computadores.
2. Na página do token, no quadro **Linux**, baixe o instalador. Ele leva dentro o agente, a CA do servidor e o token. **Trate o arquivo como
   o token**: quem o tem registra um computador.
3. Instale:

| Sistema | Como instalar |
|---|---|
| Ubuntu, Debian, Mint, Zorin e os outros derivados | `sudo apt install ./patchd-agente_0.90.0_amd64.deb` |
| Fedora, RHEL, Rocky, Alma, Oracle | `sudo dnf install ./patchd-agente-0.90.0.x86_64.rpm` |
| openSUSE | `sudo zypper install --allow-unsigned-rpm ./patchd-agente-0.90.0.x86_64.rpm` |
| muitos de uma vez | o mesmo arquivo, pela ferramenta que a equipe já usa. No Ansible, os módulos `apt` (`deb:`) e `dnf` (`disable_gpg_check: true`) |

O computador aparece no painel na hora, e o inventário chega em um ou dois minutos. O token sai do disco assim que serviu.

**Sem rede na hora, ou com o token vencido**, o agente fica instalado, e o `apt`, o `dnf` ou o `zypper` diz por que o computador ainda não apareceu.
Ele entra sozinho quando alcançar o servidor, ou em até 5 minutos depois que alguém [renovar o token](registros-recusados.md). O token revogado não
volta: instale por cima o arquivo de um token novo.

**Falhou?** O motivo aparece na hora e fica inteiro em `/var/log/patchd-instalacao.log`. Resolvido, `sudo /usr/lib/patchd-instalador/instalar.sh` tenta
de novo, com o mesmo token.

**Atualizar** não passa pelo pacote: o agente se atualiza sozinho, pela versão publicada no painel. Por isso o gerenciador de pacotes continua
mostrando o número da versão com que o computador entrou.

**Tirar o agente** é tirar o pacote: `sudo apt remove patchd-agente` (ou com o `dnf` ou o `zypper` no lugar). A identidade do computador fica em
`/var/lib/patchd`: instalado de novo, ele volta como o mesmo. O painel não oferece remover esse pacote, porque o computador deixaria de
responder no meio do pedido.

O arquivo não tem assinatura GPG. O `apt` e o `dnf` não a exigem de um arquivo local, e o `zypper` pergunta: por isso o `--allow-unsigned-rpm`.
Onde a equipe exige a assinatura, use o comando de terminal, na página que abre ao criar o token.

## Distribuições

| Família | Distribuições conferidas | Atualizações |
|---|---|---|
| Debian | **Ubuntu 22.04, 24.04 e 26.04**, **Debian 12 e 13**, e os derivados abaixo | `apt` |
| Red Hat | RHEL 9, **Rocky 8, 9 e 10**, AlmaLinux 9 e 10, Oracle Linux 9 | `dnf` 4 |
| Fedora | Fedora 42, **43, 44 e 45** | `dnf` 5 |
| SUSE | **openSUSE Leap 15.6 e 16.0**, **openSUSE Tumbleweed** | `zypper` |

Conferido em 24/12/2026: o agente lê os pacotes, busca as correções de segurança, instala as pedidas e busca de novo para provar que saíram da
lista. **As em negrito, em máquina virtual**, com o núcleo, o SELinux ou o AppArmor e o reinício de verdade: o agente entrou pelo pacote do
painel, e os pedidos saíram do painel. As outras, num contêiner com o `systemd`.

As outras da família do RHEL (CentOS Stream) e o SUSE Linux Enterprise seguem o mesmo caminho dos parentes, porque o agente decide pelo `ID` e pelo
`ID_LIKE` do `/etc/os-release`. O Arch não tem inventário nem busca.

### Os derivados do Debian e do Ubuntu

Cada um conferido em 24/12/2026 com o sistema dele, da imagem oficial ou do próprio ISO: o inventário, a busca e quais dos programas prontos os
repositórios oferecem (perto de 40 dos 49; os outros, pelo Snap ou pelo Flatpak). O Mint 27, o Zorin, o Pop!_OS, o elementary, o LMDE, o Kali e o
Deepin também **ligados**, com o agente posto pelo pacote do painel: diagnóstico, instalar, buscar, aprovar, atualizar e remover.

| Derivado | Feito de | O que muda |
|---|---|---|
| Linux Mint 22 e 27 | Ubuntu 24.04 e 26.04 | nada |
| Zorin OS 18 | Ubuntu 24.04 | nada |
| Pop!_OS 26.04 | Ubuntu 26.04 | a área de trabalho é o COSMIC, no Wayland: a Tela remota não funciona, e o cartão diz |
| elementary OS 8 | Ubuntu 24.04 | nada |
| KDE neon, TUXEDO OS | Ubuntu 24.04 (o neon antigo, 22.04) | a área de trabalho é o KDE: no Wayland, sem a Tela remota |
| LMDE 7 (o Mint feito do Debian) | Debian 13 | nada |
| Parrot 7 | Debian 13 | nada |
| Linux Lite 8, Kubuntu, Xubuntu, Lubuntu | — | apresentam-se como Ubuntu, e são tratados como ele |
| Raspberry Pi OS de 64 bits | — | apresenta-se como Debian 13. No Wayland (o padrão), sem a Tela remota |
| Kali, Deepin 25 | — | não têm repositório só de correções de segurança: contam **todas** as atualizações, e a página do computador avisa |
| Devuan 6 | Debian 13 | o inventário funciona; o serviço, não, porque ele não usa o `systemd` |

**Quem publica as correções** de um derivado é, quase sempre, o Ubuntu ou o Debian de que ele é feito. O agente informa essa base; a página do
computador e a lista mostram (*base Ubuntu 24.04*), e o prazo de suporte é o dela, quando o derivado não publica o próprio.

**Um derivado que não está na tabela** também funciona, mesmo que não diga de quem é parente: vale o `dpkg` que se instalou por si. As imutáveis,
que não se atualizam pelo `apt` (Endless OS, Vanilla OS), ficam de fora.

**Há dois `dnf`, com o mesmo nome.** O 5 é o da Fedora; o 4, o do RHEL e dos parentes dele. Os comandos e as respostas são diferentes, e o
agente pergunta a versão antes. Os agentes de antes de
24/12/2026 só falam com o 5: neles, a busca falha sempre no RHEL, no Rocky, no Alma e no Oracle.

### O openSUSE

O agente de antes de 24/12/2026 não o conhece: publique a versão nova. Daí em diante, tudo o que se faz num Ubuntu ou num Fedora vale nele. O que
muda:

| | Leap (15.6, 16.0) | Tumbleweed |
|---|---|---|
| O que falta | os avisos do próprio openSUSE, com número, CVEs e gravidade, e as versões novas que não têm aviso | não há avisos: contam **todas** as atualizações, e a página do computador diz |
| Como atualiza | só os pacotes aprovados (`zypper update`) | aprovou tudo: o computador vai inteiro para o dia de hoje (`zypper dup`), como a distribuição manda. Aprovou uma parte: só ela |
| Suporte | 15.6 até 30/04/2026; 16.0 até 31/10/2027 | não acaba |

- **No Tumbleweed, aprove tudo de uma vez.** Ele se publica inteiro, a cada dia, e um pacote novo no meio dos antigos é o jeito mais comum de
  quebrar um.
- **Pacote travado** (`zypper addlock`): alguém decidiu que ele fica onde está. O agente não o destrava; a recusa diz qual é, e o comando que
  solta.
- **A loja de programas da área de trabalho** segura o gerenciador enquanto está aberta. O agente pede que ela o largue e espera até 5 minutos.
- **Um programa que só entra tirando outro** não entra: o resultado diz qual sairia. É assim também no conserto de dependências.
- **"O zypper terminou, mas não trocou"**: a versão nova é de outro fornecedor (o Packman, por exemplo), e ele não troca de fornecedor sozinho.
- **Os nomes dos pacotes são outros** (`MozillaFirefox`, `NetworkManager-applet-openvpn`). A lista pronta já os tem; para um programa da sua
  instituição, há um campo à parte, e vazio ele usa os nomes do `dnf`.
- **MicroOS, Aeon e o Leap no modo imutável** são uma imagem que só se lê, e que se troca no reinício. O patchd os mostra e avisa o que falta, e
  recusa instalar e remover.
- O **cache de repositórios** do patchd serve o `apt` e o `dnf`; o `zypper` baixa direto.

## Todos num lugar só

**Computadores › Linux** mostra cada computador com o que ele precisa, quem mais precisa de alguém primeiro. O item só aparece no menu
quando há algum Linux no parque.

| Situação | O que quer dizer | O que fazer |
|---|---|---|
| Precisa da TI | o gerenciador de pacotes está quebrado, ou a busca falhou: nada instala nem atualiza | o nome abre a página certa: a correção rápida, ou o motivo da busca |
| Fim do suporte | a distribuição não manda mais correções para aquela versão | planejar a troca de versão |
| Falta reiniciar | a correção já está instalada e só vale depois | reiniciar com aviso, ou por campanha |
| Falta atualizar | correção já aprovada em Patch | vai sozinha ([entrega automática](entrega-automatica.md)); a aba Pendências diz quando, ou por que ainda não |
| Espera aprovação | correção nova, não aprovada | aprovar em Patch |
| Sem informação | sem contato há mais de 14 dias, ou ainda sem a busca | ver se o computador está em uso |
| Em dia | nada a instalar | |

Dá para filtrar, buscar (também por área de trabalho e domínio) e baixar em CSV.

**Até quando cada versão recebe correções.** Vale o que o próprio sistema diz: a Fedora, o Rocky e o Alma trazem a data no
`/etc/os-release`; o Ubuntu e o Debian, na tabela do `distro-info`, que se atualiza com eles. Para as outras, e para os agentes
anteriores, o servidor tem uma tabela conferida em 24/12/2026. O fim aparece com 180 dias de antecedência.

- **Ubuntu:** o prazo é o comum. Com o **Ubuntu Pro** ligado no computador, vale o estendido.
- **Debian:** vale o LTS, que chega pelos mesmos repositórios.
- Um Linux sem suporte fica **Faltando** na situação do parque, mesmo sem nada pendente: é certo que as próximas correções não chegam. Antes
  ele podia aparecer *em dia*.

**Cuidar de longe.** O que falta para a TI não precisar ir até o computador: o agente atual, e o `zenity`, a janela que mostra o recado, a
pergunta do terminal e o aviso de reinício. Sem ele, o recado e o aviso ainda saem pelo KDE ou como notificação; a pergunta, não. Com a Tela remota ligada, também o leitor da tela do GNOME. O botão ao lado instala o que falta em
todos, por campanha. Num computador só, o próprio cartão (*Tela remota*, *Isolar da rede*, *Administrador por tempo limitado*) diz que programa
falta e traz o botão *Instalar*. O agente confere a cada contato o que o computador passou a ter, e o contato vem logo depois da instalação: não
é preciso reiniciar nada.

**Na página de cada computador**, o quadro *Sistema operacional* diz até quando a versão recebe correções, a área de trabalho, se a sessão é
X11 ou Wayland, e o domínio.

## O serviço, e o que roda fora das proteções dele

O agente é um serviço do `systemd` que roda como root, com proteções na unidade: só lê `/usr`, `/etc`, `/boot` e a pasta das pessoas, e tem
um `/tmp` que é só dele. Um defeito no agente não estraga o que ele não alcança.

Se ele cair, o `systemd` o abre de novo. Se alguém o parar, desativar ou apagar, o `patchd-recovery.timer` o põe de volta em minutos ([recuperacao.md](recuperacao.md)). Para uma parada de propósito:
`sudo patchd-agent service pause 8h`.

O que a TI manda fazer no computador precisa do computador inteiro. Por isso roda **fora** dessas proteções, numa unidade passageira do
`systemd` (`patchd-fora-...` ou `patchd-job-...`), que acaba com o comando e leva junto o que ele deixou rodando:

- os comandos do **terminal** e os **pacotes de scripts**;
- instalar, atualizar e remover pacotes;
- a limpeza dos arquivos temporários;
- pôr a **Central** no menu de programas e no início da sessão, e as iscas na pasta de cada pessoa.

**Antes de 24/12/2026, o terminal e os scripts rodavam presos às proteções.** Apagar ou consertar um arquivo da pasta da pessoa dava
*Read-only file system*, o `/tmp` aparecia vazio, e a Central nunca chegava ao menu nem abria sozinha, embora os guias dissessem que sim.
Basta atualizar o agente: a unidade é refeita na troca de versão.

**Com o SELinux ligado**, que é o padrão do RHEL, do Rocky, do Alma, do Fedora, do Leap 16 e do Tumbleweed, os agentes de antes de 24/12/2026 não atualizavam nem removiam
pacote: *Failed to start transient service unit: Connection reset by peer*. O atual faz tudo com o SELinux ligado, sem mexer na política dele.

**Esses agentes também não se atualizam sozinhos.** Eles baixam a versão nova e não conseguem se trocar: o SELinux não deixa o `systemd` abrir um
programa guardado em `/var/lib`. Rode isto uma vez em cada um, no terminal da página dele ou por um pacote de scripts, e publique a versão nova:

```bash
d=/var/lib/patchd/update; mkdir -p -m 700 $d && chcon -t bin_t $d && rm -f $d/attempt.json
```

O agente se troca no contato seguinte, em até uma hora, e daí em diante vai sozinho. **Computadores › Linux** diz quantos ainda faltam. Instalar o
`.rpm` do painel por cima também serve.

Um servidor mínimo sem o D-Bus (o pacote `dbus`) não abre essas unidades: nele, o terminal e os scripts continuam presos às proteções.

## O que falta em cada computador

O patchd diz o que falta de dois jeitos, conforme a distribuição:

| Distribuição | De onde vem a lista | Diz as CVEs exploradas? |
|---|---|---|
| Ubuntu, Fedora | do catálogo do servidor (os avisos do Ubuntu e o Bodhi) | sim |
| RHEL, Rocky, Alma, Oracle, CentOS Stream | da busca da própria máquina (`dnf`) | sim, das que o aviso cita |
| openSUSE Leap | da busca da própria máquina (`zypper`) | sim, das que o aviso cita |
| Debian, LMDE, Parrot, Raspberry Pi OS | da busca da própria máquina (`apt`), com os avisos do Debian | sim |
| Mint, Zorin, Pop!_OS, elementary, KDE neon | da busca da própria máquina (`apt`), com os avisos do Ubuntu de que são feitos | sim |
| Kali, Deepin, openSUSE Tumbleweed | da busca da própria máquina (`apt` ou `zypper`) | não: a distribuição não publica avisos |

Na busca da própria máquina, contam as correções de segurança do que está instalado, nos repositórios que ela já usa. A página da máquina
mostra *busca da própria máquina* no lugar do catálogo; aprovar, atualizar e fazer campanha é igual ao resto. O que a pessoa atualizou por
conta própria depois da busca sai da lista no inventário seguinte.

- **Uma versão do Ubuntu ou do Fedora que não está no catálogo**, porque já saiu de suporte ou porque ele ainda não a trouxe, também usa a
  busca da própria máquina, e a página avisa. Sem suporte, ela continua *Faltando* mesmo com a lista vazia.
- **O `apt` diz o que falta, e não por quê.** O servidor guarda os avisos do Ubuntu (USN) e do Debian (DSA e DLA) e casa cada pendência com os que ela
  resolve: daí vêm o número do aviso, as CVEs e o que já é explorado. O aviso que o repositório do computador ainda não entrega não vira
  pendência. Um derivado só ganha os avisos com o agente atual, que diz de quem ele é feito.
- **Antes de buscar, o agente renova as listas do `apt`** quando elas têm mais de uma hora. O Ubuntu faz isso sozinho todo dia; o Debian e
  o Mint de fábrica, não, e a máquina pareceria em dia para sempre. Sem rede, a busca sai com as listas que há, e a página avisa quando
  elas passam de 7 dias.
- **Um pacote com versão própria é um item à parte**: o `bsdutils` vem do mesmo código do `util-linux`, mas é numerado de outro jeito.
- **"A busca de atualizações da máquina falhou"**: o motivo vem junto. Os mais comuns são o `dpkg` parado no meio de uma instalação e um
  repositório que não responde.

## Quando nada instala nem atualiza

O **diagnóstico** (aba Diagnóstico da máquina, ou o robô) confere o gerenciador de pacotes e diz o que o trava. A correção **Reparar o
gerenciador de pacotes** fica ao lado do achado:

| O que o diagnóstico diz | De onde vem | O que a correção faz |
|---|---|---|
| *N pacotes ficaram pela metade* | O computador desligou, ou o instalador falhou, no meio de uma instalação | Termina a instalação |
| *Falta uma dependência* | Um `.deb` instalado à mão | Instala o que falta. Se o acerto exigir tirar um programa, diz qual e não tira |
| *O gerenciador de pacotes não funciona* | A lista de pacotes se estragou numa queda de energia | Volta com a cópia que o próprio sistema guarda; a estragada fica ao lado, em `/var/lib/dpkg/status.estragado-DATA` |
| *O /boot está quase cheio* | Kernels antigos acumulados | Tira os antigos. Ficam o que está rodando e o mais novo |
| *O gerenciador de pacotes está preso há N horas* | Quase sempre uma pergunta numa janela que ninguém vê | Não encerra o processo dos outros: diz o número dele, e quem atende decide |

O diagnóstico também avisa do que a correção não resolve: o disco que **passou para só leitura** (o sistema achou erro nele: copie os
arquivos antes de tudo) e a partição onde **não cabe mais nenhum arquivo**, embora haja espaço.

**No RHEL, no Rocky, no Alma e na Fedora**, a correção refaz o banco de pacotes quando ele não abre e tira os kernels antigos do `/boot`.
Um pacote em duas versões ao mesmo tempo (uma atualização interrompida) ela só aponta, com o comando que resolve. **No openSUSE**, faz o mesmo, e
ainda termina a atualização interrompida e instala a dependência que falta.

## Um repositório que não responde

O `apt` e o `dnf` se recusam a trabalhar enquanto um repositório qualquer falha (o `zypper` segue sem ele, e não avisa ninguém): basta a chave de um programa de terceiros vencer, ou o
endereço dele mudar. O agente deixa **esse repositório** de fora e segue com os outros. O aviso, com o nome dele e o motivo, aparece na
página da máquina e no resultado da atualização. Os repositórios da própria distribuição são obrigatórios: sem eles, a busca falha, e a
página diz.

## Programas: pacotes, Snap e Flatpak

O inventário do Linux tem três origens. **Pacotes** (`apt`, `dnf` e `zypper`): o sistema inteiro é feito deles, perto de dois mil num computador de
mesa. **Snap**: o padrão do Ubuntu para o Firefox e vários outros. **Flatpak**: a loja do Mint, da Fedora e de quem instala pelo Flathub.

Na aba **Software** da máquina e em **Inventário › Programas instalados**, a lista do Linux abre com **os programas que aparecem no menu**,
pelo nome que a pessoa vê (*Visualizador de documentos*, e não `evince`), com o nome do pacote embaixo e a loja ao lado. Um link mostra
todos os pacotes, e a busca procura em todos. A regra de **Não autorizados** reconhece os dois nomes.

| | Pacotes | Snap | Flatpak |
|---|---|---|---|
| Entra no inventário | sim | sim | sim: os do computador, e os que a pessoa instalou só para ela |
| Atualiza | com as atualizações do sistema, em Patch | sozinho, algumas vezes por dia | sozinho só onde a loja da área de trabalho faz isso |
| Pelo patchd | aprovação e campanha | correção **Atualizar os programas do Snap e do Flatpak** | a mesma correção |
| Remover pelo painel | sim, se nenhum outro pacote sair junto | sim; os dados ficam guardados por 31 dias (`snap saved`) | sim, o do computador; os arquivos ficam em `.var/app`, na pasta de cada pessoa |

- **Peça dos outros programas** (`core24`, `gnome-46-2404`): aparece na lista completa e não se remove. Sai quando nenhum programa precisar.
- **"Ficou para quando fechar"**: o Snap não troca um programa aberto.
- **Disco cheio**: na limpeza dos alertas de disco, o item *componentes antigos do sistema* tira a versão anterior de cada programa do Snap
  e as peças do Flatpak que ninguém usa mais. Costuma ser mais de 1 GB.

## Instalar um programa

Um clique, sem sessão remota e sem terminal. O programa vem **dos repositórios que o computador já tem**: o pacote da distribuição e, se
ela não o tem, o Snap ou o Flatpak. O patchd não leva arquivo nenhum nem acrescenta repositório: quem baixa e confere a assinatura é o
`apt`, o `dnf`, o `zypper` ou a loja, como sempre.

| Por onde | Quem | O quê |
|---|---|---|
| Aba **Software** do computador | atendimento e administrador | um programa da lista |
| A mesma aba, **Outro, pelo nome do pacote** | administrador | qualquer pacote do apt, do dnf, do zypper, do Snap ou do Flatpak |
| **Campanhas**, *instalar um programa no Linux* | administrador | um programa da lista, por prédio; quem já tem, ou não é Linux, fica de fora |
| **Central**, no menu do computador | a pessoa | o que **Atendimento › Pedidos de software** oferece, com ou sem aprovação |
| **Robô** do Telegram | administrador | o que o autoatendimento oferece |

- **Nada sai para o programa entrar.** Se a instalação exigir tirar outro, ela não acontece, e o resultado diz qual.
- **Nada aparece na tela e nada reinicia.** O programa entra no menu quando termina.
- **Outra instalação em andamento** (a automática do Ubuntu, por exemplo): o job espera até 5 minutos. Depois disso fica *adiado*; peça de
  novo mais tarde.
- O resultado diz de onde o programa veio, a versão e quantos pacotes vieram junto. O servidor só dá por concluído quando o inventário
  novo mostra o programa.
- A atualização vem com as do sistema (ou da loja). Não há versão a aprovar.
- O agente anterior não instala: o cartão diz para atualizá-lo, e a Central daquele computador não oferece nada.

**A lista** tem 49 programas prontos, dos que um escritório usa: navegadores, LibreOffice e ONLYOFFICE, GIMP, VLC, Zoom, Remmina, OpenVPN e
OpenConnect no menu de rede, pastas de rede do Windows, fontes compatíveis com o Office, corretor em português, leitor de certificado
digital, drivers da HP. Os nomes foram conferidos nos repositórios do Ubuntu 22.04, 24.04 e 26.04, do Debian 12 e 13, da Fedora 43 e 44, do
Rocky 9 e do Alma 10 (nestes dois, com o EPEL), e do openSUSE Leap 15.6, 16.0 e Tumbleweed. O Google Chrome e o VS Code só existem no
repositório do fabricante, ou no Snap e no Flatpak: sem nenhum deles no computador, o resultado diz onde procurou.

**Incluir o que falta:** *a lista de programas*, no alto do cartão ou em **Computadores › Linux**, abre a página **Programas do Linux**. O administrador diz o nome do
programa e com que nome ele se instala em cada família. Serve também para o pacote da própria instituição, se os computadores já usam o
repositório dela. A página mostra em quantos computadores cada programa está e para quem a Central o oferece. Não se tira da lista um
programa que a Central oferece ou a Padronização exige.

## Atualizar e reiniciar, com a pessoa

- **Pela Central:** na aba **Atualizações**, a pessoa instala na hora que quiser os pacotes que a TI já aprovou em Patch, com um botão. É o mesmo
  job da aba Pendências, e some quando não há nada aprovado. O ícone avisa quando passa a haver. Liga e desliga junto com as do Windows, em
  Configuração › Parâmetros › Agentes › **Atualizações do sistema na Central de software**.
- **A hora de reiniciar:** quando um núcleo ou uma biblioteca nova pede, a aba **Reinício** deixa escolher: agora, daqui a algumas horas, ao
  meio-dia ou às 18h. No RHEL e no Fedora, quem diz é o `dnf needs-restarting`; sem ele, só o núcleo conta. No openSUSE, o próprio `zypper`.
- **O aviso na tela:** antes de qualquer reinício pedido pela TI, uma janela diz a hora e pede para salvar, e volta cinco minutos antes. Até a
  versão anterior, o Linux só avisava os terminais: quem estava na área de trabalho via o computador reiniciar do nada. Um administrador cancela
  com `sudo shutdown -c`.
- **Num servidor** (sem área de trabalho), nada disso aparece: quem atualiza e reinicia é a TI.

## A impressora do andar

Na Central, a aba **Impressoras** mostra as do andar e do prédio da pessoa, e ela adiciona com um clique. No Linux isso pede administrador, e
quem adiciona é o agente. A TI cadastra o endereço de cada uma (`ipp://192.0.2.10`): [impressoras.md](impressoras.md).

## Administrador por um tempo

"O sistema pede a senha do administrador" se resolve na aba **Segurança**: a pessoa administra o próprio computador por 15 minutos a 8 horas,
com a senha dela, no terminal e nas janelas. Veja [admin-temporario.md](admin-temporario.md).

## A conta de suporte

A mesma senha de administrador em todos os computadores com Linux é o que deixa quem descobre uma entrar em todos. Escolha a conta (um nome, ou
`root`), e cada computador ganha a própria senha, guardada cifrada e revelada com motivo. É o caminho para entrar quando o domínio está fora ou a
pessoa não está. O quadro fica em **Computadores › Linux**. Veja [admin-local.md](admin-local.md#no-linux).

Quem tem `sudo` às vezes muda a senha do `root` ou da conta de suporte. O agente percebe, o servidor põe outra senha e devolve o acesso sozinho, e o
canal é avisado: [se alguém mexer na conta](admin-local.md#se-alguém-mexer-na-conta).

## Ver a tela da pessoa

A **Tela remota** funciona também no Linux, com a mesma pergunta a quem está na máquina: ver, clicar, digitar e abrir o terminal, pelo painel e sem
instalar nada no Ubuntu. Vale para o GNOME, com Wayland ou Xorg, e para toda sessão X11: Linux Mint, Xfce, MATE, Cinnamon, KDE com X11. Só o
KDE com Wayland fica de fora. Veja [tela-remota.md](tela-remota.md#8-no-linux).

## Programa que fecha, e computador que desliga

O diagnóstico, a página **Lentidão e quedas** e a Central contam as quedas de 7 dias. Quem recebe o programa que caiu muda com a distribuição, e
o agente lê onde ele está:

| | Quem recebe | O que o agente vê | O que a Central vê, com a conta da pessoa |
|---|---|---|---|
| Ubuntu | O apport | Cada queda, em `/var/log/apport.log`, com a versão do pacote (menos no 22.04) | A última de cada programa dela, em `/var/crash` |
| Fedora, RHEL, Rocky, Alma, openSUSE | O `systemd-coredump` | Cada queda, no journal e em `/var/lib/systemd/coredump`, com a versão no RHEL 10 e derivados | As dela |
| Debian | Ninguém | As que o núcleo anota: erro de memória. O programa que desiste sozinho (`abort`) escapa | Nada: diz que não sabe. Com o `systemd-coredump` instalado, as dela |

Também contam, em todas:

- **Falta de memória:** o programa que o núcleo fechou, e o que o `systemd-oomd` fechou. No Ubuntu e no Fedora, é ele quem fecha o navegador de
  repente quando a memória aperta, e a pessoa só sabe que "sumiu".
- **Desligou sem encerrar:** a partida anterior não terminou de encerrar: falta de luz, botão segurado, travamento. Quando a última coisa que o
  computador fez foi suspender, o diagnóstico diz: costuma ser a bateria que acabou. Precisa do journal guardado em disco (o padrão, menos em
  algumas instalações do RHEL).
- **O sistema caiu:** a queda do núcleo que deixou registro (`pstore` ou `kdump`).
- **Placa de vídeo que travou** (AMD e NVIDIA), **calor** e **erro de disco**. O disquete vazio de uma máquina virtual e o CD riscado não contam.

Do programa saem o nome, a versão, quantas vezes e quando. Os argumentos e o ambiente dele, que podem ter senha e que o sistema guarda junto,
nem são pedidos.

## Correções rápidas do Linux

Na aba **Diagnóstico** da máquina e no robô, além das que servem a todos ([correcoes-rapidas.md](correcoes-rapidas.md)):

| Quem liga diz | Correção |
|---|---|
| "Nada instala", "a atualização não vai" | Reparar o gerenciador de pacotes (acima) |
| "Meu Firefox está velho" (do Snap ou do Flatpak) | Atualizar os programas do Snap e do Flatpak |
| "Sumiu o som" | Destravar o som |
| "O fone sem fio não conecta" | Destravar o Bluetooth |
| "A barra sumiu", "a área de trabalho travou" | Destravar a barra e a área de trabalho |
| "Troquei a senha e não entro", "não vejo a pasta do grupo novo" | Renovar o login do domínio |
| "Errei a senha e agora nem a certa entra" (conta deste computador) | Destravar a conta por senha errada |

O som e a barra são de cada pessoa: a correção age na sessão de quem está na tela, e não faz nada sem ninguém lá. O diagnóstico aponta
sozinho a conta local travada e o login do domínio parado, com o botão ao lado.
