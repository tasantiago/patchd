# Terminal do administrador

Pedido de 10/11/2026: um terminal para o perfil administrador rodar comandos nas máquinas,
totalmente auditável. Fica na aba **Terminal** da página de cada máquina.

Nenhum valor real (nome de máquina, IP, usuário) entra aqui.

## 1. O que é (e o que não é)

O painel não tem JavaScript (a CSP não deixa nenhum script rodar), então não há terminal
interativo: nada de cursor, `vim`, `top` ou programa que espere o teclado. É um **console de
comandos**: uma linha por vez, que roda na máquina e devolve a saída em segundos, pelo canal
em tempo real. A aba mostra a transcrição (o comando, quem, quando, o código de saída e a
saída), do mais antigo para o mais novo, como num terminal.

Um admin já roda qualquer coisa como SYSTEM pelas máquinas em Ferramentas avançadas › Pacotes de scripts; o terminal
não abre uma porta nova, só encurta o caminho. Por isso o peso está no registro e nas travas.

## 2. Decisões

| | Decisão | Consequência |
|---|---|---|
| T1 | **Desligado por padrão** | Liga em Configuração › Parâmetros › Agentes › Terminal do administrador (`PATCHD_TERMINAL`). A mudança fica na auditoria dos parâmetros |
| T2 | **Motivo obrigatório por sessão** | De 10 a 200 caracteres; a sessão vale 15 minutos sem comando (cada comando renova) e é de quem abriu, naquela máquina |
| T3 | **Registro por 365 dias** | Comando, saída e sessão saem sozinhos depois disso; pelo painel nada se edita nem se apaga |
| T4 | **PowerShell e cmd no Windows, bash no Linux e no macOS** | Seletor na linha de comando; o que a máquina não tem é recusado pelo agente |
| T5 | **Uma máquina por vez** | Para várias, Ferramentas avançadas › Pacotes de scripts (com conferência) |

## 3. O caminho de um comando

1. O admin abre a aba, diz o **motivo** e abre a sessão. A auditoria (`terminal.abrir`, com o
   motivo) é gravada **antes**; se ela não gravar, a sessão não abre. A lista de notificações
   recebe um e-mail (quem, qual máquina, o motivo; sem comandos).
2. Ele digita o comando, escolhe o interpretador e o tempo máximo (30 s a 10 min; padrão 60 s).
   O servidor confere (uma linha, até 4.000 bytes, sem caracteres de controle) e grava a
   auditoria (`terminal.comando`, com o texto) **antes** de qualquer coisa sair.
3. O comando vira um job assinado `comando` (a mesma chave dos outros jobs), que vale **10
   minutos**: a máquina desligada não roda um comando velho horas depois. O registro do
   terminal (`terminal_commands`) guarda o texto, quem, o IP e o job; se o registro não
   gravar, o job é cancelado.
4. O agente recebe pelo canal em tempo real, confere a assinatura e roda:
   - PowerShell: `powershell.exe -NoProfile -NonInteractive -ExecutionPolicy RemoteSigned
     -Command COMANDO`, com a saída em UTF-8. O texto vai como foi escrito, e não em base64: é o que
     um antivírus espera de uma ferramenta de administração;
   - cmd: `cmd.exe /d /s /c "chcp 65001>nul & COMANDO"`;
   - bash: `bash -c COMANDO` (ou `sh`, onde não há bash).

   Com a conta do agente (SYSTEM ou root), na raiz do disco do sistema, **sem entrada pelo
   teclado** (o programa que lê recebe fim de arquivo), com a árvore de processos encerrada no
   tempo máximo (Job Object no Windows, a unidade do `systemd` no Linux, grupo de processos no
   Mac). No Linux, fora das proteções do serviço ([linux.md](linux.md)). O texto do comando vai
   também para o log do agente: quem administra a máquina vê o que rodou nela.
5. O resultado volta na hora: o código de saída e o **fim da saída, até 64 KiB** (o que
   passar é cortado no começo, com o aviso). O servidor grava no registro uma vez (um segundo
   resultado para o mesmo job não troca o primeiro) e a aba, que se recarrega a cada 3
   segundos enquanto espera (por até 90 segundos), mostra.

Cada comando é independente: não há pasta atual nem variável de um para o outro. Para mudar
de pasta, `cd PASTA; comando` na mesma linha.

## 4. O que fica registrado

| Onde | O quê | Prazo |
|---|---|---|
| `terminal_sessions` | quem abriu, a máquina, o motivo, o IP, quando abriu e até quando vale | 365 dias |
| `terminal_commands` | o texto exato, o interpretador, o tempo máximo, quem, o IP, o job, o código de saída, a saída, se foi cortada e o que o agente disse | 365 dias |
| Auditoria (`terminal.abrir`, `terminal.comando`, `terminal.fechar`) | o mesmo, na trilha geral, com o `request_id` do log | a retenção da auditoria |
| Jobs | o job `comando`, com o estado | a retenção dos jobs |
| Log do servidor e do agente | a sessão e cada comando, com o texto | os logs |

**Consultar:** Configuração › Histórico de alterações › **Comandos do terminal** (`/painel/terminal`, só
admin): todos os comandos, do mais novo para o mais antigo, com o filtro por máquina e por
administrador, e a saída de cada um.

**Não digite senha na linha de comando:** o texto fica guardado em todos esses lugares.

## 5. Travas

- Só o perfil **administrador** vê a aba, envia comandos e lê o histórico.
- Só agentes que anunciam `terminal-v1` (desta versão em diante). Instalado com
  **`-no-terminal`**, o agente não anuncia e recusa o job; a opção fica na linha de comando
  do serviço, que só um administrador da própria máquina muda: o servidor não alcança. Use em
  servidores e máquinas sensíveis.
- O comando sem sessão válida não sai (a sessão vencida pede o motivo de novo).
- A resposta vem escapada no HTML (a saída de um comando não vira marcação na página).

## 6. Pelo Telegram, com a permissão do usuário

Pedido de 16/12/2026: o plantonista roda um comando PowerShell ou cmd pelo robô do Telegram e
recebe a saída lá, **com a permissão de quem está na máquina**.

1. No robô, `/maquina NOME` › **Terminal (pede permissão ao usuário)**. O botão só aparece com
   o terminal ligado (T1) e o agente que anuncia `terminal-pergunta-v1` (o do Windows desta
   versão em diante, sem `-no-terminal`).
2. O robô pede o **motivo** (de 10 a 200 caracteres) e o **código do autenticador**. A
   auditoria (`terminal.pedir`) grava antes; sem ela, nada sai.
3. O job assinado `terminal-pergunta` (vale 10 minutos para a máquina pegar) leva quem pede, o
   motivo e o prazo (**15 minutos**). O agente mostra na tela de quem está logado a mesma
   caixa da Tela remota: por cima de tudo, **"Não" como padrão**, 1 minuto para responder;
   sem resposta, ninguém logado ou "Não": nada abre (`terminal.negado`).
4. Com o "Sim", o agente guarda a permissão na memória até o prazo e responde quem permitiu
   (`DOMINIO\usuario` da sessão). O servidor abre a sessão do terminal (§3) para quem pediu,
   até o prazo (`terminal.abrir`, com quem permitiu; e-mail como no painel), e o robô avisa
   no privado.
5. `/ps COMANDO` (PowerShell) ou `/cmd COMANDO`, até 120 s cada: o mesmo caminho do §3
   (auditoria antes, job `comando`, registro do terminal), com a permissão dentro do job. **O
   agente só roda o comando que traz uma permissão dada naquela máquina e ainda no prazo**:
   não basta o servidor dizer (o agente que reiniciou esqueceu a permissão, e o comando é
   recusado). A saída volta no privado assim que o agente responde (o fim dela, até 3.500
   caracteres; a saída inteira, até 64 KiB, fica no registro).
6. `/fim` encerra antes do prazo. Depois do prazo, outro pedido pergunta de novo.

Cada comando não pede o código de novo: o código vale para abrir, e a sessão é curta (15
minutos) e só existe com o "Sim" da pessoa. Os comandos aparecem no histórico (§4) com
`telegram` no lugar do IP.

Em que sistema:

| Sistema | A pergunta | Comandos |
|---|---|---|
| Windows | a caixa do próprio Windows (`WTSSendMessage`), na sessão do console ou na primeira ativa | `/ps`, `/cmd` |
| macOS | `osascript` (`display dialog`) na sessão de quem é dono do `/dev/console`, com `launchctl asuser` | `/sh` (bash) |
| Linux | `zenity --question` na sessão gráfica **ativa e local** do systemd-logind (X11 ou Wayland), como o dono dela (`runuser`), com o `DISPLAY`, o Wayland e o D-Bus dessa sessão | `/sh` (bash) |

No Linux é preciso o pacote **zenity** (vem no GNOME; no KDE, instale). Sem ele o agente não
anuncia a capacidade, o botão não aparece e o log do agente diz por quê; instalado, o botão aparece no contato seguinte. O kdialog não serve:
ele deixa o "Sim" como padrão. Sessão só remota (SSH, xrdp) ou só a tela de login: ninguém
para responder, o pedido falha. O texto vai para o zenity sem marcação (`--no-markup`) e para
o AppleScript escapado: o motivo não vira formatação nem código.

No X11 o zenity precisa do cookie da tela: o agente usa o `XAUTHORITY` do ambiente dos
processos do usuário (o SDDM e o LightDM o guardam em `/tmp/xauth_*` e afins), depois o do GDM
e o `~/.Xauthority`. Usuários do domínio pelo winbind (`EXEMPLO\ana.souza`) ou pelo sssd
(`ana.souza@exemplo.local`) valem. **Recusa é só o "Não", a janela fechada ou o prazo**: a
janela que nem abriu (sem acesso à tela, usuário desconhecido, osascript sem permissão) volta
como "a pergunta não foi feita: a janela não abriu na tela", com o erro, e ninguém é dado como
quem recusou.

Quem pediu pelo Telegram também pode usar a aba Terminal do painel naquela máquina enquanto a
sessão durar (é a mesma sessão, do mesmo administrador). Pelo painel o terminal nunca
perguntou ao usuário (§1).

## 7. O que isto não resolve

- Quem tomar o servidor (a chave de jobs fica nele) já roda o que quiser nas máquinas pelos
  outros tipos de job; o terminal não muda esse limite. O `-no-terminal` protege a máquina
  deste caminho, não dos outros.
- Um admin mal-intencionado tem o registro contra ele, não um bloqueio: o terminal não tem
  lista de comandos proibidos (ela seria contornável e daria falsa segurança).
- A saída além dos 64 KiB não é guardada: para relatórios grandes, grave num arquivo na
  máquina e leia o fim, ou use Scripts.
