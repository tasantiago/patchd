# Investigar um computador

Alguém clicou onde não devia, ou deixou um estranho entrar pelo telefone. Antes de formatar, três
perguntas mostram se ficou alguma coisa. O agente só lê; nada é executado, aberto ou apagado.

Na aba **Segurança** da máquina, em **Investigar** (só o admin):

| Botão | O que mostra |
|---|---|
| O que inicia sozinho | tudo o que abre com o computador ou com a conta |
| Extensões dos navegadores | de todas as contas, com o que cada uma pode ler |
| Pastas compartilhadas | e quem alcança cada uma |
| Certificados digitais | de quem está conectado e do computador, com a validade (Windows) |

A mesma pergunta vai ao parque inteiro ou a um prédio em **Ferramentas avançadas › Perguntas ao parque**: achou algo
estranho numa máquina, veja quem mais tem.

## O que inicia sozinho

É onde um golpe se instala para voltar depois do reinício.

| Sistema | Onde o agente olha |
|---|---|
| Windows | as chaves `Run` e `RunOnce` (da máquina e de cada conta), a pasta Inicializar, as tarefas agendadas que não vieram com o Windows, o `Shell` e o `Userinit` do Winlogon quando estão trocados |
| Linux | `/etc/xdg/autostart`, o autostart e o systemd de cada conta, os serviços postos à mão em `/etc/systemd/system`, o cron |
| macOS | os `LaunchDaemons` e `LaunchAgents` de `/Library` e de cada conta |

**Atenção** marca o que vale olhar primeiro:

- roda de uma pasta temporária ou de downloads;
- chama um interpretador com um comando (powershell, wscript, mshta, rundll32, sh, python...);
- troca o que o Windows abre ao entrar;
- no cron, baixa da internet e roda, ou esconde o comando em base64.

Atenção não é vírus: há programa legítimo que faz isso. Na tela, *Em menos máquinas primeiro* traz para
cima o que só uma ou duas têm.

## Certificados digitais: renovar antes do chamado

Para o parque, em **Ferramentas avançadas › Perguntas ao parque** › *Certificados digitais*: quem tem o certificado
(e-CPF, e-CNPJ) vencido ou vencendo em 60 dias, e os computadores com o certificado da VPN ou do Wi-Fi no
mesmo caso. Filtre por `vencido` ou `vence em`, ou baixe o CSV. Responde quem estiver com a sessão aberta
na hora; pergunte num horário de trabalho, e de novo outro dia. O CPF e o CNPJ não saem da máquina, o já
renovado não aparece, e o certificado em token só é visto onde já foi ligado. O agente anuncia
`perguntas-certificados-v1`.

## O que não sai da máquina

- Os argumentos dos programas comuns: podem ter o nome ou a conta de alguém. Só os dos interpretadores e
  do cron aparecem, porque ali o argumento é o que roda.
- O que parece senha num argumento (`-senha x`, `--token=x`, `https://conta:senha@...`) vira `***`.

## Limites

- No Windows, as chaves `Run` de uma conta só existem com a sessão dela aberta. Das outras contas, vão a
  pasta Inicializar e as tarefas, e o detalhe diz quantas ficaram assim.
- Os serviços do Windows não entram na lista: são muitos. A pergunta *Serviço* responde sobre um.
- No macOS, os itens de Início de Sessão dos Ajustes não entram.
- O agente anuncia `perguntas-inicializacao-v1`; o anterior fica de fora, e a tela diz quantos.
- Cada pergunta fica na auditoria (`pergunta.criar`), com quem perguntou e a que máquina.
