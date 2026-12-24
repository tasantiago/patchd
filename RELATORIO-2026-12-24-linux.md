# Relatório da noite: suporte aos computadores com Linux (24/12/2026)

**Quem atende passa a cuidar de um computador com Linux como já cuidava de um com Windows:** ver o que falta, instalar um programa, atualizar,
consertar o que trava, ver a tela da pessoa, dar administrador por um tempo. E a pessoa resolve mais coisas sozinha pela Central.

Metade do trabalho foi consertar o que já existia e não funcionava. No RHEL, no Rocky, no Alma e no Fedora, nenhuma atualização pedida pelo
painel chegava a ser instalada; no Debian e no Mint, o painel não dizia o que faltava.

Nada foi instalado em produção: vale depois que você atualizar o servidor e os agentes.

## O que você precisa fazer

1. **Atualizar o servidor, e depois publicar a versão nova do agente.** Não há migração de banco.
2. **Se houver RHEL, Rocky, Alma ou Fedora com o agente de hoje: rodar um comando neles, uma vez.** Com o SELinux ligado, o padrão deles, o agente
   baixa a versão nova e não consegue se trocar. A página *Computadores › Linux* diz quais estão presos e traz o comando, que vai pelo terminal do
   painel ou por um pacote de scripts. Daí em diante, eles se atualizam sozinhos.
3. **Abrir Computadores › Linux.** É a página nova: cada computador com o que ele precisa, quem mais precisa de alguém primeiro. Alguns vão
   aparecer como *Faltando* sem nada pendente: são os de versão sem suporte, que antes apareciam em dia.
4. **Escolher a conta de suporte do Linux** (Parâmetros › Segurança dos dispositivos, *Conta de suporte dos computadores com Linux*). O patchd a
   cria e põe uma senha diferente em cada computador.
5. **Ligar a Tela remota**, se quiserem usá-la (Parâmetros › Acesso remoto). Ela vem desligada, e no Linux funciona também no Wayland do GNOME.
6. **Cadastrar o endereço das impressoras** (`ipp://192.0.2.10`), para a aba Impressoras aparecer na Central do Linux.
7. **Saber que um parâmetro ligado passa a valer para o Linux também:** *Atualizações do sistema na Central de software*. A pessoa só instala o que
   vocês já aprovaram em Patch.

## O que há de novo

| Antes | Agora, no Linux |
|---|---|
| Pôr um computador no patchd pedia copiar arquivos e um comando | O painel monta o `.deb` ou o `.rpm`, com o token e a CA dentro |
| Não havia onde ver todos | *Computadores › Linux*: a versão, até quando ela recebe correções, o que falta, o reinício e o CSV |
| Debian, Mint, RHEL, Rocky, Alma e Oracle apareciam como *desconhecido* | O painel diz o que falta, aprova, atualiza e faz campanha, como no Ubuntu |
| **Os derivados do Debian e do Ubuntu** eram desconhecidos, ou tinham o prazo de suporte errado | Mint, LMDE, Zorin, Pop!_OS, elementary, KDE neon, TUXEDO OS, Parrot, Raspberry Pi OS, Kali e Deepin, reconhecidos um a um |
| No Debian e nos derivados, só se sabia que era *correção de segurança* | O número do aviso, as CVEs e se já são exploradas |
| Instalar um programa era pelo terminal | Um clique, por campanha, pela Central ou pelo robô. A lista vem com 49 programas, dos repositórios que o computador já tem |
| O Firefox do Ubuntu nem aparecia no inventário | Snap e Flatpak entram, atualizam e saem pelo painel. A lista usa o nome do menu, e não o do pacote |
| Pacote pela metade, dependência quebrada ou `/boot` cheio travavam tudo, sem aviso | O diagnóstico diz, e um botão conserta |
| Som, Bluetooth, barra travada, login do domínio, conta travada: visita ou terminal | Um botão para cada, no painel e no robô |
| Ver a tela da pessoa | Tela remota, com o aceite dela: X11 e o Wayland do GNOME, o padrão do Ubuntu, do Debian, do Fedora e do RHEL |
| Dar `sudo` a alguém e lembrar de tirar | Administrador por um tempo: o prazo vai escrito na própria regra, e vale mesmo sem rede |
| A mesma senha de administrador em todos | Conta de suporte com senha única por computador, guardada e trocada. A janela do GNOME que pede a senha a aceita |
| A impressora do andar pedia um técnico | A pessoa adiciona pela Central |
| O reinício pedido pela TI só avisava os terminais | Uma janela avisa na hora e cinco minutos antes, e a pessoa escolhe a hora pela Central |
| "Um programa fecha sozinho" e "desliga sozinho" não tinham resposta | O painel e a Central contam as quedas de programa e de energia, com a hora |

## Defeitos achados e corrigidos

| O que acontecia | Agora |
|---|---|
| **No RHEL, no Rocky, no Alma e no Oracle, a busca de atualizações falhava sempre:** usava um comando que só o Fedora tem. No Fedora de hoje também falhava | Funciona nos seis testados |
| **Com o SELinux ligado, o agente não instalava, não atualizava, não removia, e não trocava a própria versão.** Achei só no fim, ao trocar os contêineres por máquinas virtuais | Faz tudo, com o SELinux ligado e sem mexer na política dele |
| No Linux, o terminal e os scripts rodavam presos: a pasta das pessoas só para leitura, o `/tmp` vazio | Alcançam o computador inteiro |
| A Central nunca aparecia no menu nem abria sozinha no Linux | Aparece e abre |
| O Kali e o Deepin apareciam em dia com atualizações à espera, e o Deepin nem tinha inventário | Contam todas, e a página explica por quê |
| Um repositório de fora que não respondia deixava o computador sem atualização nenhuma | Só ele fica de fora, e a página diz qual |
| **A imagem da Tela remota caía para um quadro a cada 5 segundos depois do primeiro minuto. No Windows também** | Fluida até o fim |
| Na Tela remota do Fedora, o texto digitado parava no meio | Sai inteiro, com acentos e símbolos |
| O Fedora e o RHEL 10 não trazem a janela de avisos. Instalada pelo painel, a Tela remota continuava dizendo que faltava | Vale no contato seguinte, e o cartão traz o botão que a instala |
| *Iniciar serviços parados* falhava em todo RHEL e Fedora fora de domínio | O serviço do domínio, sem domínio, não conta como defeito |
| No RHEL e no Fedora, só o núcleo pedia reinício | A biblioteca trocada também, pelo que o próprio sistema diz |
| O guia de som da Central dizia "em ordem" sem nenhuma placa de som, e o de teclado não sabia o arranjo | Dizem o que o computador tem |

## Como foi testado

- **TESTES testes novos.** Cada entrega passou pela verificação completa aqui, com PostgreSQL e o lint dos três sistemas, e pelo CI no Linux, no
  Windows e no Mac antes de entrar no main.
- **9 versões em máquina virtual**, com o núcleo, o `systemd` e o SELinux de cada uma: Ubuntu 22.04, 24.04 e 26.04, Debian 12 e 13, Fedora 43,
  Rocky 8, 9 e 10. O agente entrou pelo pacote baixado do painel, e os pedidos saíram do painel.
- **No RHEL 8, 9 e 10 (pelo Rocky) e no Fedora 43, com o SELinux ligado:** instalar, remover, atualizar, conta de suporte, terminal, reiniciar e o
  agente se trocar sozinho.
- **7 derivados com o sistema de cada um ligado**, tudo pedido pelo painel, com os avisos de verdade: Mint 27, Zorin 18, Pop!_OS 26.04,
  elementary 8, LMDE 7, Kali e Deepin 25. Toda pendência dos cinco primeiros saiu com o número do aviso.
- **A Tela remota do começo ao fim em cinco máquinas virtuais com o GNOME no Wayland** (Ubuntu 26.04, Debian 13, Fedora 43, Rocky 9 e 10): a pessoa
  aceita, o vídeo chega, e um texto com acentos, símbolos e emoji sai igual em três arranjos de teclado.
MINTZORIN

## O que não foi testado de verdade

- **Um domínio de verdade** (SSSD ou Winbind contra um Active Directory), uma impressora de verdade, placa de som e Bluetooth.
- **KDE, Cinnamon e MATE** com alguém usando: só conferi os nomes e os comandos nos pacotes deles. A Tela remota não funciona no KDE com Wayland
  nem no COSMIC do Pop!_OS, e o cartão diz.
- **Computador físico.** Tudo foi em contêiner e em máquina virtual.
- O openSUSE continua sem inventário nem busca: ficou por último e não deu tempo.

**Meia hora num computador de verdade, de preferência do domínio:** (1) baixe o instalador no painel e instale; (2) peça uma atualização e veja o
resultado; (3) abra a Tela remota com alguém na frente, digite um texto com acento e abra uma janela que peça a senha de administrador; (4) adicione
uma impressora pela Central e imprima; (5) peça um reinício com um texto aberto: a janela tem de aparecer. Se algo sair errado, me mande o que
`journalctl -u patchd-agent -n 100` mostra.

## Escolhas que fiz sozinho

- **Nada vem de fora:** programas e correções saem só dos repositórios que o computador já tem, com a assinatura da distribuição.
- **Nenhum programa sai para outro entrar.** Se a instalação exigir isso, ela não acontece, e o resultado diz qual seria.
- **Ninguém vê a tela sem a pessoa aceitar**, também no Linux.
- **A fila de pedidos de ajuda não ganhou nada novo**, porque vocês têm o ITSM.
- O instalador não tem assinatura GPG. O `apt` e o `dnf` não a exigem de um arquivo local.
- **Fiquei parado das 08h16 às 12h23 (UTC)**, e um agendamento de segurança me trouxe de volta. Por isso o relatório sai mais tarde que o combinado.
  Os derivados do Debian, que você pediu às 13h13, entraram logo depois.

As entregas são as PRs #174 a #PRFIM. A documentação está em [docs/linux.md](docs/linux.md).
