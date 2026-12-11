# Plano de trabalho autônomo (10 e 11/12/2026)

Criado sem o dono por perto (ele está viajando). Regras: uma tarefa por vez, testar e commitar;
nada de perguntas (na dúvida, o caminho mais seguro, anotado aqui); três tentativas e, se não
der, desfazer e pular; não apagar arquivo, não mexer em `.env`, não publicar nada.

**Onde fica:** branch `autonomo-2026-12-10` (não o `main`), para nada chegar ao servidor por um
`git pull` antes da revisão. O resumo da manhã fica em `RELATORIO-MANHA.md`.

**Referências de mercado consultadas** (ITOM e gestão de endpoints: ManageEngine Endpoint
Central e ITOM, NinjaOne, Automox, Tanium): perfis de acesso, segundo fator, aprovação por
duas pessoas em ações privilegiadas, auditoria de tudo e à prova de adulteração, avisos de
ações sensíveis, visão da frota por recurso. O patchd já tem perfis (admin e leitura),
sessão com prazo de inatividade, auditoria e CSP estrita; as tarefas abaixo fecham o que falta
sem mudar o protocolo dos agentes nem a assinatura dos jobs.

## Tarefas

| # | Tarefa | Tipo | Situação |
|---|---|---|---|
| 1 | Auditoria à prova de adulteração: cada evento leva o hash do anterior; conferência no painel e na linha de comando | segurança | **feito** |
| 2 | Aviso por e-mail das ações sensíveis (senha temporária do RustDesk, senha da BIOS revelada, terminal, usuários, tokens, parâmetros...): tipo novo `seguranca` | segurança | **feito** (fora do padrão: marcar em Parâmetros) |
| 3 | Limite de senhas temporárias do RustDesk por admin (por hora), contra abuso de uma sessão roubada | segurança | **feito** (5 por hora) |
| 4 | Acesso remoto na frota: uma página com o RustDesk de todas as máquinas (pronto, não instalado, com erro, senha temporária aberta) | uso | **feito** (Inventário › Acesso remoto) |
| 5 | Shield: opção de mostrar só as 3 primeiras e o lugar da pessoa também nos rankings de andares e prédios (padrão: como hoje) | uso/privacidade | **feito** (desmarcada por padrão) |
| 6 | Caça a bugs e testes que faltam | qualidade | **feito** (37 rótulos da auditoria com teste; bug da senha sem confirmação no agente; testes do acesso remoto) |
| 7 | `RELATORIO-MANHA.md` | — | **feito** |

## Decisões anotadas

- Branch separado em vez do `main` (acima).
- Nada que mude o comportamento atual sem opção: o que muda o que as pessoas veem entra
  desligado por padrão (tarefa 5).

# Fase 2 (10/12/2026, à tarde em diante): Tela remota própria

Pedido: "analise o projeto do RustDesk, e tente gerar um clone integrado ao patchd". Mesmas
regras da fase 1, mesmo branch. O desenho e a análise estão em `docs/tela-remota.md`.

| # | Tarefa | Situação |
|---|---|---|
| R1 | Análise do RustDesk e desenho (`docs/tela-remota.md`); prova no Chromium do visualizador sem JavaScript | **feito** |
| R2 | Sessões no servidor (`internal/tela`): quadro, fila de entradas, prazos, limites; job `tela` | **feito** |
| R3 | Rotas: a do agente (quadro e entradas) e as do painel (abrir, página, vídeo MJPEG, clique, tecla, texto, rolar, encerrar); parâmetro, auditoria, aviso | **feito** |
| R4 | Agente: o laço da sessão (JPEG, só o que muda), o auxiliar por stdin/stdout, testes com tela falsa | **feito** |
| R5 | Agente Windows: captura GDI, `SendInput`, aceite (`WTSSendMessage`), auxiliar na sessão do usuário, aviso fixo com Encerrar | **feito** (compilado e analisado; os testes do Windows passaram no CI; não rodou numa tela de verdade) |
| R6 | Teste ponta a ponta (servidor + agente falso + Chromium) e relatório | **feito** |

## Decisões anotadas (fase 2)

- **Nada do código do RustDesk** (AGPL-3.0; o patchd é fechado): só ideias de arquitetura,
  escritas do zero em Go.
- **Sem JavaScript no painel**: o vídeo é MJPEG, o clique é um `<input type="image">` e o
  servidor responde 204. Conferido no Chromium com a CSP do painel antes de escrever o código.
- **Desligada por padrão**, aceite na tela sempre, só admin, motivo obrigatório, texto digitado
  fora da auditoria.
- O protocolo do agente ganha um job (`tela`) e uma rota: necessidade técnica do recurso, sem
  mexer na assinatura dos jobs; agente antigo não anuncia a capacidade e não recebe o job.

# Fase 3 (depois da Tela remota): caça a bugs, testes e supervisão

| # | Tarefa | Situação |
|---|---|---|
| F1 | Testes que faltam na Tela remota: os erros do pedido (limite por admin, máquina ocupada, sem chave de jobs, máquina aposentada), as mensagens do cartão, os rótulos do fim | **feito** |
| F2 | Supervisão: as sessões da Tela remota abertas agora na página Inventário › Acesso remoto, e qualquer admin pode encerrar uma (auditado) | **feito** |
| F3 | Revisão de segurança do código novo; anotar o que fica para depois | **feito** (limite de 10 pedidos por hora; notas em docs/tela-remota.md) |

# Fase 4: mais caça a bugs e pequenos ganhos

| # | Tarefa | Situação |
|---|---|---|
| G1 | A suíte inteira com o detector de corrida (`-race`) e o PostgreSQL | **feito** (sem achados) |
| G2 | Tela remota: Ctrl+Shift+Esc (Gerenciador de Tarefas) entre as teclas | **feito** |
| G3 | Conferir o CI das execuções que ficaram na fila e corrigir o que falhar | **feito**: a falha do CI no Windows era um teste antigo instável (TestJanelaDoPredioNoDetalhe, relógio de parede do Windows); corrigido |
| G4 | Todos os alvos de fuzz do projeto (21), 10 s cada | **feito** (sem achados) |
| G5 | O clique da Tela remota não zera a cópia da lista do Inventário (que serve a todos os admins) | **feito** |
| G6 | Testes do que não tinha: `config.Secret` (variável ou arquivo, nunca os dois, arquivo vazio é erro, o erro não mostra o segredo), `String`, `Duration` e `httpx.ExtendReads` (o envio lento passa do ReadTimeout; conferido que falha sem ele) | **feito** |
| G7 | O logger do agente e do servidor (nível, formato, opções inválidas recusadas) com teste próprio; o autoatendimento conferido: 81,8% coberto pelos testes do painel | **feito** |
| G8 | Testes das proteções da limpeza de temporários (a credencial e o estado nunca saem; "pacotes" que é link não é seguida; raiz link, fifo e arquivo em uso pulados) e da credencial (o servidor atual ou anterior; o segredo regravado sem sobras e com permissão só do dono). O `wol` sem teste é só a leitura das interfaces da máquina | **feito** (sem achados) |
| G9 | Canal local do app do usuário (Linux e macOS): o Listen (pasta que outros escrevem, caminho ocupado, socket velho, segundo agente, fim pelo contexto), o cliente que confere que o par é root, o root e a conta sem perfil que não viram usuário da sessão. Os de root rodam aqui (container root) e são pulados no CI | **feito** (sem achados) |
