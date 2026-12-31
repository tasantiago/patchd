# Tela remota (a do próprio patchd)

Pedido de 10/12/2026: "analise o projeto do RustDesk, e tente gerar um clone integrado ao
patchd". Este documento traz a análise do RustDesk, o que dele dá para trazer e o que não dá,
e o desenho da **Tela remota**: ver e controlar a tela de um computador com Windows ou Linux pelo
próprio painel, sem instalar outro programa e sem servidor novo. O [Linux](#8-no-linux) tem uma seção só dele.

Nenhum valor real (nome de máquina, usuário, endereço) entra aqui.

## 1. O RustDesk, em resumo

O RustDesk é um programa de acesso remoto com servidor próprio, escrito em Rust e com
interface em Flutter. A licença é **AGPL-3.0**. Os pedaços que importam aqui:

| Peça | O que faz | Onde, no código dele |
|---|---|---|
| **hbbs** (encontro) | Registra cada cliente pelo ID, entrega a chave pública e intermedeia o "furo" de NAT (UDP/TCP) para a conexão direta | servidor à parte (`rustdesk-server`) |
| **hbbr** (relé) | Repassa o tráfego quando a conexão direta não sai | idem |
| **Captura** (`libs/scrap`) | DXGI Desktop Duplication no Windows (GDI e Magnification como reserva), X11/PipeWire no Linux, Quartz no macOS | `libs/scrap/src/{dxgi,x11,wayland,quartz}` |
| **Codificação** | VP8/VP9/AV1 por software e H.264/H.265 por hardware, com controle de qualidade conforme a rede | `libs/scrap/src/common/{vpx,aom,hwcodec}.rs`, `src/server/video_qos.rs` |
| **Entrada** (`libs/enigo`) | Teclado e mouse injetados (SendInput no Windows, uinput/XTest no Linux) | `src/server/input_service.rs` |
| **Serviço do Windows** | Roda como SYSTEM na sessão 0 e lança um processo **com o token do SYSTEM na sessão do usuário** (`LaunchProcessWin`), o que deixa ver e controlar até a tela do UAC e a de bloqueio | `src/platform/windows.cc` |
| **Protocolo** | Mensagens protobuf (`hbb_common`): login, vídeo, mouse, teclado, área de transferência, arquivos, áudio, terminal, encaminhamento de porta | `src/server/connection.rs` |
| **Segurança** | Chave do servidor (ed25519) contra servidor falso, senha permanente/temporária, aceite na tela, 2FA, dispositivos confiáveis, "modo privacidade" (tela preta para quem está na máquina) | `src/auth_2fa.rs`, `src/privacy_mode/` |

### Por que não um "clone" do código

- **Licença.** A AGPL-3.0 exige que um programa que incorpora código AGPL e é usado pela rede
  publique o próprio código sob a mesma licença. O patchd não tem licença declarada
  (é fechado). Copiar ou traduzir trechos do RustDesk contaminaria o patchd. **Decisão: nada do
  código do RustDesk entra aqui.** A Tela remota foi escrita do zero, aproveitando só **ideias
  de arquitetura** que são de conhecimento geral: o processo do SYSTEM na sessão do usuário, o
  aceite na tela e a captura com envio só do que mudou.
- **Tamanho.** O RustDesk tem centenas de milhares de linhas, bibliotecas nativas (libvpx, aom,
  ffmpeg) e uma interface Flutter. O patchd é Go puro, sem cgo, com um painel sem JavaScript.
- **O RustDesk saiu do patchd** (11/12/2026): a integração que configurava o RustDesk das
  máquinas para um servidor próprio foi removida. A Tela remota é o acesso remoto do patchd,
  **sem instalar nada**, para o suporte do dia a dia.

## 2. O que a Tela remota é

- **Windows e [Linux](#8-no-linux)**. O macOS fica para depois: ele exige a permissão de Gravação de Tela dada à mão em
  cada máquina.
- **Pelo próprio painel**, numa página. Não há programa no computador de quem dá suporte.
- **Pelo caminho que o agente já usa.** O agente fala com o servidor por HTTPS, de dentro
  para fora, na mesma porta, e também pelo relé fora da rede. Nenhuma porta nova é aberta e
  nenhuma conexão de entrada chega na estação.
- **Sempre com o aceite de quem está na máquina.** Sem ninguém logado, não há sessão (o
  patchd não tem acesso a máquina sem ninguém na frente).
- **Ver, ou ver e controlar.** Quem abre escolhe, e o aceite diz qual dos dois.
- **Imagens, não vídeo.** Quadros JPEG, só quando a tela muda (até cerca de 4 por segundo). É
  o bastante para suporte (abrir um programa, ler um erro, mudar uma configuração), mas não
  para vídeo nem jogo.

### O painel continua sem JavaScript

A página da sessão não tem script nenhum, e a CSP do painel continua a mesma:

- **O vídeo** é um `multipart/x-mixed-replace` (MJPEG): o navegador troca a imagem a cada
  quadro que chega, sozinho.
- **O clique** usa a imagem como botão de formulário (`<input type="image">`). Clicar nela
  envia as coordenadas do clique (`t.x`, `t.y`, em pixels da imagem, já contando a rolagem). O
  servidor responde **204 No Content**: o navegador não sai da página e o vídeo continua.
- **Botão do mouse** (esquerdo, direito, duplo): botões de opção no mesmo formulário, que
  ficam marcados entre um clique e outro.
- **Texto**: um campo que envia o texto digitado de uma vez. **Teclas** (Enter, Tab, Esc, setas,
  Ctrl+C...): um botão para cada uma. **Rolagem**: botões para cima e para baixo.

Um detalhe do MJPEG: o navegador só mostra um quadro quando a parte seguinte começa. Por isso
o servidor manda o cabeçalho da parte seguinte logo depois de cada quadro, e cada parte termina
na fronteira (aleatória por conexão), sem `Content-Length`. Assim o quadro aparece na hora, mesmo
com a tela parada.

Tudo isso foi conferido no Chromium antes de começar, com a CSP do painel (`img-src 'self';
form-action 'self'`, sem `script-src`): o vídeo toca dentro do botão de imagem, o clique chega
com as coordenadas certas (também com a imagem rolada) e a página fica onde está.

Quando a sessão acaba (por qualquer lado), o vídeo manda um último quadro, **escurecido**, e
fecha: quem está olhando vê que acabou. O Atualizar mostra como terminou.

Não dá para fazer, sem JavaScript: arrastar, segurar uma tecla, o movimento do mouse sem
clicar e a área de transferência.

## 3. O caminho de uma sessão

1. O admin, na página da máquina, abre o cartão **Tela remota**, informa o **motivo** (de 10 a
   200 caracteres), o modo (ver, ou ver e controlar) e a duração (15, 30 ou 60 minutos). A
   auditoria (`tela.abrir`) é gravada **antes**. Se ela falhar, nada sai.
2. O servidor cria a sessão (na memória do processo) com um identificador aleatório de 128
   bits e manda um **job assinado `tela`** (a mesma chave dos outros jobs), que vale 10 minutos
   e leva o identificador, o modo, o prazo, o nome de quem pediu e o motivo. O canal em tempo
   real acorda o agente.
3. O agente confere a assinatura e mostra a **pergunta na tela** de quem está logado
   (`WTSSendMessage`, por cima de tudo): "*admin* quer ver (e controlar) a tela deste
   computador. Motivo: ... Permitir?". Sem resposta em 60 segundos, a resposta é **não**. Num computador com [exceção](excecoes.md), o job leva a conta autorizada; se for ela que está na
   tela, a pergunta não aparece.
4. Com o sim, o agente abre um **auxiliar** (o próprio `patchd-agent.exe tela-auxiliar`) com o
   token do SYSTEM, colocado na sessão do usuário. Só assim dá para ver a tela dele: o serviço
   roda na sessão 0, que não tem tela. O auxiliar não fala com a rede, só com o agente, por
   stdin e stdout. Ele captura a tela (GDI), a reduz ao tamanho pedido, injeta o mouse e o
   teclado (`SendInput`) e mostra o **aviso fixo** de que a tela está sendo vista, com o botão
   **Encerrar**.
5. O agente manda cada quadro novo (`POST /api/v1/agent/tela/{sessão}`, JPEG no corpo). A
   resposta traz os cliques e as teclas pedidos desde o último quadro. Com a tela parada, o
   agente manda só um "estou aqui", que o servidor segura por até 1 segundo esperando um
   clique: o clique chega rápido mesmo sem quadro novo.
6. A sessão termina quando:
   - o admin clica em **Encerrar**;
   - quem está na máquina clica em **Encerrar** no aviso;
   - o prazo acaba;
   - o agente fica 30 segundos sem falar;
   - ninguém olha a página por 2 minutos.

   O fim fica na auditoria (`tela.encerrar`), com quanto durou e quantos cliques e teclas
   houve. **O texto digitado não fica**, porque pode ser uma senha.

## 4. Decisões

| | Decisão | Por quê |
|---|---|---|
| D1 | **Desligada por padrão** (`PATCHD_TELA`, Configuração › Parâmetros) | É acesso novo à tela das pessoas; liga quem decide |
| D2 | **Aceite na tela**; sem ninguém logado, não abre | A única exceção é a da TV e do painel, sem pessoa para aceitar: por computador, com prazo e só com a conta autorizada na tela ([excecoes.md](excecoes.md), 31/12/2026). Não há acesso a máquina sem ninguém (o RustDesk com senha temporária, que fazia isso, saiu do patchd em 11/12/2026) |
| D3 | **Só admin**, motivo obrigatório, auditoria antes | Como o terminal |
| D4 | **Uma sessão por máquina**, três por admin ao mesmo tempo, e **dez pedidos por admin por hora** | Contra abuso e engano: cada pedido põe uma pergunta na tela de alguém |
| D5 | **Só quem abriu vê**: a página, o vídeo e os comandos conferem o dono da sessão | Um link copiado não serve para outro admin |
| D5b | **Supervisão**: Inventário › Acesso remoto lista as sessões abertas agora (quem, qual máquina, modo, motivo), e qualquer admin encerra uma | Ninguém fica com a tela de alguém sem que os outros possam ver e cortar. O encerramento fica na auditoria (`tela.supervisao_encerrar`) |
| D6 | **O texto digitado não é registrado** (só a contagem) | Pode ser senha |
| D7 | **Nada é gravado**: os quadros ficam só na memória, o último de cada sessão | Gravação é decisão de política; fica para depois, com aviso |
| D8 | **O protocolo do agente ganhou um job e uma rota** (`tela`, `/api/v1/agent/tela/`) | Necessidade técnica do recurso. A assinatura dos jobs não mudou, e agentes antigos não anunciam a capacidade `tela-v1`, então não recebem o job |
| D9 | **A sessão vive na memória do processo** | Com dois servidores atrás de um balanceador, o agente e o navegador podem cair em processos diferentes. Hoje o patchd roda num processo só; com mais de um, a Tela remota pede afinidade de sessão no balanceador |
| D10 | **Nenhum código do RustDesk** | Licença AGPL (seção 1) |

## 5. Limites conhecidos

- **Uma tela**: o monitor principal. Os outros ficam para uma versão seguinte.
- **A tela do UAC e a de bloqueio**: o auxiliar troca para a área de trabalho ativa antes de
  cada captura (`OpenInputDesktop`), então elas aparecem. Ctrl+Alt+Del não é enviado (o Gerenciador de Tarefas sai pelo Ctrl+Shift+Esc; o Ctrl+Alt+Del exige
  `SendSAS` e uma política do Windows).
- **Desempenho**: GDI e JPEG em Go puro. Uma tela de 1920×1080 reduzida para 1280 de largura
  dá cerca de 60 a 150 KB por quadro. Em rede local, 2 a 4 quadros por segundo. Pelo relé,
  menos.
- **Testado aqui**: o servidor, o visualizador (Chromium), o laço da sessão e o auxiliar com uma
  tela falsa, de ponta a ponta (`TestTelaRemotaDePontaAPonta`; com
  `PATCHD_TELA_NAVEGADOR=$PWD/scripts/e2e/tela-navegador.js`, também pelo Chromium, que clica na
  imagem, aperta Enter e digita). **Não testado aqui**: a captura e a injeção de verdade num Windows. Não há
  Windows neste ambiente, e o código do Windows só foi compilado e analisado.

### Revisão de segurança (o que ficou anotado)

- **Três camadas no modo ver**: o servidor recusa o clique, o agente não aplica entrada e o
  auxiliar recusa entrada. Um defeito numa camada não abre o controle.
- **O vídeo não vai para outro site**: `Cross-Origin-Resource-Policy: same-origin` impede outra
  página de embutir o vídeo com o cookie do admin. Os comandos passam pela conferência de
  origem do painel (CSRF).
- **O quadro é conferido**: o servidor só aceita JPEG com o tamanho informado, e só da máquina
  dona da sessão.
- **O aviso na tela é uma janela do SYSTEM** na área de trabalho do usuário, com só um texto e
  um botão. O Windows (UIPI) barra as mensagens de um processo comum para ela. Mesmo assim,
  uma versão seguinte pode abrir o aviso num processo à parte, com o token do próprio
  usuário. Fica anotado como melhoria, não como falha.
- **A sessão vive na memória**: com o servidor reiniciado, o agente recebe 404 e fecha tudo.

## 6. Como ligar

1. Atualize o servidor e os agentes para esta versão. O agente anuncia a
   capacidade `tela-v1`; o anterior não recebe o job.
2. Configuração › Parâmetros › Acesso remoto › **Tela remota do patchd**: ligada.
3. Na página do computador (aba Resumo), cartão **Tela remota**: motivo, modo,
   duração e largura da imagem. **Pedir para ver a tela**.
   Dá também para [conversar com a pessoa](conversa.md) antes e pedir a tela na própria conversa.
4. A página da sessão espera a máquina (ela se recarrega sozinha). Quando a pessoa aceita, a
   imagem aparece. No modo controlar:
   - clique na imagem para clicar na máquina (escolha antes esquerdo, duplo ou direito);
   - use os botões de tecla e de rolagem;
   - para digitar, use o campo de texto.
5. **Encerrar**, na página, ou **Encerrar**, no aviso na tela da máquina, fecham a sessão na
   hora.

Para que uma máquina nunca aceite a Tela remota, mesmo com o parâmetro ligado, instale o
agente com `-no-tela`. A opção fica na linha de comando do serviço, como o `-no-terminal`.

## 7. O que conferir numa máquina de laboratório (não testado aqui)

Este ambiente não tem Windows: o código do Windows foi só compilado (amd64, 386 e arm64) e
analisado. Os testes dele (`device_windows_test.go`) rodam no CI do Windows. Antes de ligar
para todos, confira numa máquina de laboratório:

- **A pergunta aparece** para quem está logado, por cima das janelas. "Não", ou nenhuma
  resposta em 1 minuto, recusa o pedido.
- **A imagem bate com a tela**, inclusive com o zoom do Windows em 125% ou 150% (o auxiliar
  pede o DPI real).
- **O clique cai no lugar certo**, também no duplo e no direito. Teclas, combinações
  (Ctrl+C, Win+R) e acentos digitados no campo de texto chegam certos.
- **A tela do UAC** aparece e aceita o clique.
- **O aviso no alto** aparece, e o Encerrar dele fecha a sessão.
- **Com a máquina bloqueada**, ou sem ninguém logado, a sessão não abre e a página diz o motivo.
- **Sem processo sobrando**: o `patchd-agent.exe tela-auxiliar` não fica rodando depois do fim
  da sessão (o Gerenciador de Tarefas mostra).

## 8. No Linux

É a mesma Tela remota: mesmo cartão, mesma pergunta, mesma auditoria. O Ubuntu já vem com tudo. O que ela usa é o **zenity**, que mostra a
pergunta, e, só no GNOME com Wayland, o **GStreamer com o leitor do PipeWire**, que lê a imagem. A página **Computadores › Linux** diz em quais
falta, com o botão que instala em todos; o cartão *Tela remota* de cada computador também diz, e instala só nele. O Fedora e o RHEL 10 não trazem
o zenity.

| Sessão da pessoa | Funciona? |
|---|---|
| GNOME com Wayland: a padrão do Ubuntu, do Debian, do Fedora e do RHEL | sim |
| X11: Linux Mint, Xfce, MATE, Cinnamon, e GNOME ou KDE com Xorg | sim |
| Wayland de outra área de trabalho, como o KDE Plasma | não: nele, um programa só vê a tela dos outros se a área de trabalho deixar, e só o GNOME deixa. O cartão diz antes de pedir |

**É o KDE com Wayland?** A pessoa sai da conta e, na tela de entrada, escolhe a opção com *X11*. A escolha fica guardada para as próximas vezes.

**O que muda em relação ao Windows:**

- **O aviso** fica logo abaixo da barra do sistema, com o mesmo botão Encerrar.
- **As teclas** são as de lá: *Super*, *Executar* (`Alt+F2`) e *Terminal* (`Ctrl+Alt+T`).
- **Uma janela pediu a senha de administrador?** Ela aparece e aceita a digitação. A senha da [conta de suporte](admin-local.md#no-linux) está em
  cima da imagem: exiba-a, ou use *Digitar na máquina* ([como funciona](#9-a-senha-do-administrador-na-sessão)). Ela é trocada 5 minutos depois, e a conta continua ligada.
- **Os acentos** chegam certos mesmo que o teclado da pessoa não os tenha.
- **No GNOME com Wayland há dois avisos:** o do patchd e, na barra, o indicador laranja com que o próprio GNOME mostra que a tela está sendo
  compartilhada. O botão de parar de qualquer um dos dois encerra a sessão.
- **A pessoa bloqueou a tela?** No Wayland o GNOME corta a imagem, e a sessão acaba dizendo isso. No X11, a tela de bloqueio aparece.

**Como funciona.** O agente abre o próprio executável (`tela-auxiliar`) na sessão da pessoa, como ela, e não como administrador. Ele fala direto com o
servidor X, pelo protocolo dele: copia o monitor principal, imita o mouse e o teclado (extensão XTEST) e desenha o aviso. Por ser um programa
da pessoa, vê o que ela vê: na tela de entrada, ou com a sessão dela em segundo plano, não há imagem.

No **GNOME com Wayland**, o auxiliar pede a imagem e a entrada ao próprio GNOME, pelas interfaces com que ele compartilha a tela
(`org.gnome.Mutter.ScreenCast` e `org.gnome.Mutter.RemoteDesktop`), e lê a imagem com o `gst-launch-1.0`. O GNOME só aperta teclas que existem no
teclado em uso, e por isso o texto vai como uma pessoa o digitaria: a tecla da letra; a do acento e a da letra; ou, para um sinal que o teclado
não tem, `Ctrl+Shift+U` e o número dele. O que cada tecla escreve, o auxiliar pergunta ao próprio Wayland (`wl_keyboard`), antes de cada texto.

**Conferido** num Ubuntu 24.04 com Xfce, pelo painel: a pergunta, a imagem, o clique duplo que abre uma pasta, o atalho que abre o terminal, a
digitação com acentos, e a pessoa encerrando pelo aviso.

## 9. A senha do administrador na sessão

O instalador pediu um administrador no meio do atendimento? A senha está na própria página da sessão, em cima da imagem. É a
[senha do administrador local](admin-local.md): uma sorteada para cada computador.

1. **Borrada até você pedir.** Clique nela para exibir. Ela se cobre sozinha em 2 minutos, ou em *Esconder*.
2. **Fica registrado quem pediu**, com o computador e o motivo da sessão (`admin_local.revelar`), e sai o aviso de ação sensível. Se a
   auditoria não gravar, a senha não aparece.
3. **5 minutos depois, o patchd a troca**, mesmo que a sessão já tenha acabado. O quadro diz a hora. Terminou antes? *Trocar já*.

**Digitar na máquina** (só no modo *ver e controlar*) escreve a senha onde está o cursor, sem mostrá-la a você. Clique antes no campo da
senha, na imagem. Num campo que não esconde o texto, quem está no computador a lê; por isso, digitar também registra e troca.

| O quadro diz | O que fazer |
|---|---|
| Criar uma senha só deste computador | ainda não há senha guardada. Ao criar, a de hoje daquela conta deixa de valer |
| A conta está desligada no computador | é o comum no Windows. Ao exibir ou digitar, o patchd a liga ([abaixo](#a-conta-desligada-do-windows)). Se pedir para atualizar o agente, é porque o daquele computador ainda não sabe |
| Ligando a conta no computador | leva alguns segundos. Espere aparecer *Conta ligada* antes de confirmar a senha |
| A conta não ligou | o motivo vem junto. O mais provável é uma política de grupo que a mantém desligada. *Exibir* de novo tenta outra vez |
| A última troca não foi confirmada | pode valer a anterior: se não entrar, troque |
| Indisponível | controlador de domínio, LAPS da Microsoft, agente antigo, ou Linux sem [conta de suporte](admin-local.md#no-linux) escolhida |

### A conta desligada do Windows

O Windows vem com a conta de administrador de fábrica desligada. Quando você exibe a senha, ou manda digitá-la, o patchd liga a conta naquele
computador e a **desliga na troca da senha**, 5 minutos depois. *Trocar já* desliga na hora.

- **Quem desliga é o próprio computador.** Ele grava o prazo antes de ligar: desliga mesmo sem rede, com o servidor parado ou depois de reiniciar.
- **Conta que já estava ligada fica ligada.** O patchd só desliga a que ele ligou.
- **Fica na auditoria** (`admin_local.ligar`), com quem pediu e o motivo da sessão. O Windows também anota: eventos 4722 (conta habilitada) e 4725
  (desabilitada). Se o antivírus ou o SIEM de vocês avisa disso, esse aviso é esperado.
- **O instalador que já abriu continua.** Desligar a conta não fecha o que foi aberto com ela; feche o que não for mais usar antes de sair.
- Ver a senha na página do computador, fora da Tela remota, não liga a conta.

O quadro só aparece se o servidor tiver a chave de guarda (`PATCHD_BIOS_ESCROW_KEY_FILE`) e com a sessão aceita. Só quem abriu a sessão o
vê. Coberta, a senha não vai para o navegador: o que se vê borrado é um texto qualquer.
