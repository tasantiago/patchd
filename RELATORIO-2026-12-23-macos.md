# Relatório do dia: Macs sem o Apple Business (23/12/2026)

**Dá para cuidar dos Macs só com o agente do patchd: sem Apple Business, sem outro MDM e sem conta na Apple.** Instalar o agente,
atualizar o macOS e os programas, reiniciar, remover, cifrar o disco e guardar a chave, dar administrador por um tempo, isolar da
rede: tudo pelo painel. O que a Apple reserva ao MDM está dito com todas as letras, com o caminho que sobra.

Nada foi instalado em produção: vale depois que você atualizar o servidor e os agentes. O módulo do Apple Business continua lá,
opcional.

## O que você precisa fazer

1. **Atualizar o servidor primeiro, depois os agentes.** Há três migrações de banco (0136 a 0138), que só acrescentam.
2. **Escolher a conta de suporte dos Macs** (Parâmetros › Segurança dos dispositivos, *Conta de suporte dos Macs*). Se vocês já têm uma igual em
   todos, o patchd a assume com a senha de hoje, sem ninguém ir até eles, e cada Mac fica com uma senha só dele.
3. **Dar ao agente o Acesso Total ao Disco em cada Mac, uma vez**, depois de ele estar na versão nova. É a única permissão que o
   macOS só dá com a mão de alguém, no próprio Mac. Antes, ela se perdia a cada atualização do agente; agora fica.
4. **Abrir Computadores › Macs.** O quadro *Cuidar de longe* diz o que falta em cada Mac, e o CSV leva a mesma lista.
5. **Aprovar os programas dos Macs** em *Macs › Programas*. O patchd passa a conhecer 50 programas, e não três: **a nota dos Macs no
   Shield pode cair no dia da atualização**, porque ele passa a ver o que antes não via. Na mesma página, *Incluir outro programa*
   mostra o que mais os seus Macs têm.
6. **Gastar meia hora num Mac de verdade**, com a lista do fim deste relatório. É o que o CI não consegue provar.

## O que há de novo

| Antes, só com MDM | Agora, com o agente |
|---|---|
| Pôr um Mac na gestão | O painel monta o instalador (`.pkg`), já com o token e a CA. O Mac aparece em menos de um minuto |
| Atualizar o macOS | O agente baixa e instala. No Mac com Intel, sozinho, sem ninguém com a sessão aberta. No Apple Silicon também, se a conta de suporte abre o disco; senão, a pessoa escolhe a hora e a Central lembra |
| Saber quem está atrasado, e por quê | *Computadores › Macs*: a versão, o que falta, com quem está, o pedido em lote e o CSV |
| Reiniciar | Com aviso. Se houver algo por salvar, o reinício é cancelado |
| Instalar e atualizar programas | *Macs › Programas*: aprova e pede, sem guardar instalador. 50 já vêm prontos; os outros se incluem ali mesmo, sem editar arquivo no servidor |
| Atualizar o programa que a pessoa nunca fecha | A campanha com horário pode *fechar com aviso*, como no Windows, e o programa abre de novo depois. No Mac nada fecha à força: com algo por salvar, ele fica aberto, e o pedido é adiado |
| Remover programa | A mesma tela dos outros sistemas, com os serviços que eram só dele |
| FileVault com a chave guardada | Liga a distância, ou na próxima entrada da pessoa. A chave é conferida todo mês e trocada depois de vista |
| Senha de administrador por Mac | Uma para cada um, guardada cifrada e trocada depois de revelada |
| Administrador por um tempo | O direito sai na hora marcada, com o Mac na rede ou fora dela |
| Isolar da rede | Só o patchd e o DNS passam, com prazo |
| Bloqueio de Ativação | O agente diz quais Macs estão presos à Conta Apple de alguém, **antes** de a pessoa sair |

E as correções rápidas no Mac: bloquear a tela, destravar som, Bluetooth e Finder, reparar a Atualização de Software, ligar as
proteções automáticas da Apple.

## O que a Apple continua reservando ao MDM

- **Atualizar o Apple Silicon sem nenhuma conta que abra o disco.** Só um MDM recebe da Apple esse direito. Com a conta de suporte,
  o patchd não precisa dele.
- **Conceder permissões de longe** (o Acesso Total ao Disco) e **esconder a versão principal seguinte** do macOS.
- **Tirar o Bloqueio de Ativação de quem já saiu.** Resta a pessoa, ou o suporte da Apple com a nota fiscal. Guarde as notas.
- **Registrar sozinho um Mac que sai da caixa.** Aqui, alguém instala o `.pkg`.

## Defeitos achados e corrigidos

| O que acontecia | Agora |
|---|---|
| **A atualização de programas no Mac podia esperar para sempre.** Qualquer processo que segurasse a tela acesa contava como apresentação. No CI, os 59 programas testados foram recusados assim | Só um aplicativo mostrando algo segura, por até 4 horas |
| Um programa recém-instalado podia não aparecer, e a instalação contar como falha; o removido continuava lá. O macOS tira a lista de um índice que se atrasa | A lista é conferida com o disco |
| **O instalador do Mac que eu entreguei de tarde falhava em todo servidor com CA própria.** Meu teste usava um agente de mentira | Corrigido horas depois; um teste instala o de verdade num Mac a cada mudança |
| Remover um programa mal-intencionado podia desligar o próprio agente | Os serviços do agente, do macOS e de outros programas ficam de fora |
| Um programa já removido continuava como *não autorizado*, por causa do recibo que o macOS guarda | O recibo não conta como programa |
| O computador recém-instalado, em qualquer sistema, levava até 5 minutos para dar sinal | Até 30 segundos |
| A versão do Windows, quando maior, fazia o Mac recém-atualizado contar como falha | Cada sistema tem a sua versão |
| **A atualização do Firefox no Mac o passava para o inglês**, mesmo quando a pessoa o usava em português | Vem no idioma que já está no Mac. O Thunderbird, que entrou hoje, também |
| **O GIMP e o Inkscape podiam ser trocados com a pessoa dentro deles.** O Installomator procura o programa aberto por um nome, e o processo desses dois tem outro. Num Mac do CI, o GIMP 3.0.4 virou o 3.2.8 aberto | O agente confere pelo próprio programa, e espera ele fechar |
| O nome de um programa com ponto chegava cortado: o `draw.io` virava *draw* | O nome inteiro, e o patchd reconhece o programa pelo arquivo, que é igual em qualquer idioma |

## Como foi testado

- **209 testes novos.** Antes de entrar no main, cada entrega passou pela verificação completa aqui, com PostgreSQL e o lint dos três
  sistemas, e pelo CI no Linux, no Windows e no Mac.
- **Macs de verdade do CI, descartáveis** (macOS 26.7.3, Intel e Apple Silicon): o agente como serviço, contra um servidor de verdade.
  Do instalador baixado do painel até a versão seguinte do agente, que se instalou sozinha; o FileVault ligado e com a chave trocada; a
  conta de suporte assumida; um programa removido; a mensagem na tela.
- **Cada programa da lista, um a um, num Mac do CI, em inglês e em português:** instalar pelo Installomator como o agente faz, reler o
  inventário e conferir que o patchd o reconhece na versão do fabricante. Foi assim que apareceram o Zoom, que instalava e não era
  reconhecido, e o Firefox em inglês.
- **O caminho inteiro, com programas em versão velha:** aprovar no painel, adiar com o Firefox aberto, atualizar sozinho quando ele fecha;
  e incluir pelo painel um que não vem pronto (o BBEdit) e atualizá-lo. Com o *fechar com aviso*, o GIMP e o Firefox abertos fecharam,
  foram para a versão nova e abriram de novo.
- Conferência dos testes por mutação: troquei trechos do código e conferi que algum teste percebe.

## O que não foi testado de verdade

- **A instalação do macOS até o fim.** O download vai a 100%, e a máquina virtual para na última etapa, que ela não tem como fazer.
- **Um Mac com a proteção de integridade (SIP) ligada**, como os das pessoas: no CI ela vem desligada, e as recusas por falta do
  Acesso Total ao Disco não aparecem.
- A janela do FileVault na entrada da pessoa, os dois cliques no `.pkg`, e o Bloqueio de Ativação saindo num Mac físico.

**Meia hora num Mac de verdade, de preferência com Apple Silicon:** (1) baixe o instalador no painel e dê dois cliques nele, vindo de
um pen drive; (2) assuma a conta de suporte e ligue o FileVault; (3) dê o Acesso Total ao Disco e publique uma versão nova do agente:
o quadro tem de continuar dizendo que ele tem a permissão; (4) aprove o Chrome em *Macs › Programas* e atualize, com ele aberto e
fechado; (5) saia da conta, deixe na tomada e peça a atualização do macOS com a caixa *pode instalar sozinho*; (6) peça um reinício
com um texto por salvar: ele tem de ser cancelado. Se algo sair errado, me mande o que `sudo patchd-agent -state` escreve no fim.

## Escolhas que fiz sozinho

- **O patchd nunca pede a senha do Mac.** Uma tela dele pedindo a senha é golpe: diga isso à equipe.
- **Nada reinicia um Mac em uso** para atualizar, e vencido o prazo nada é forçado: o Mac aparece como atrasado, para alguém procurar a
  pessoa.
- O Acesso Total ao Disco vale para tudo o que o agente roda, inclusive o Terminal remoto. Quem não quer isso pode não o conceder: só a
  troca e a remoção de programas podem falhar.
- O agente do Mac é assinado com uma identidade que sai da chave de release. Não há chave nova para guardar; ao trocar a de release, a
  permissão tem de ser dada de novo.
- A aprovação dos Macs é à parte da do Windows, porque o fabricante usa números diferentes. A do Windows vale para os dois.
- O robô só avisa de versão nova dos programas que vocês já aprovaram uma vez nos Macs: o que ninguém gerencia não vira aviso.
- **O LibreOffice ficou de fora da lista dos Macs.** Lá, o português é um pacote à parte, que mora dentro do programa e se perde a cada
  troca: a pessoa abriria o LibreOffice em inglês. Dá para incluir pelo painel, que avisa disso antes.
- Outros sete também ficaram de fora depois do teste, entre eles o TeamViewer, o Docker e o Brave: um não baixa, e nos outros a versão
  publicada não se compara com a que o Mac mostra. O motivo de cada um está em [docs/macos.md](docs/macos.md#programas-dos-macs).
- O teste em Apple Silicon do main depende de o GitHub ter um Mac livre. Se aparecer com falha ou cancelado sem nenhum teste ter
  rodado, é isso: repita a execução.

As entregas são as PRs #154 a #173. A documentação está em [docs/macos.md](docs/macos.md), [docs/filevault.md](docs/filevault.md) e
[docs/admin-local.md](docs/admin-local.md).
