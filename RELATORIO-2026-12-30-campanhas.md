# 🌅 Relatório da noite: campanhas pelo robô do Telegram

O relatório anterior, do painel mais rápido, está em [RELATORIO-2026-12-30-desempenho.md](RELATORIO-2026-12-30-desempenho.md).

## 1. Resumo

- **Campanhas pelo robô do Telegram: pronto.** Dá para criar, acompanhar, pausar, retomar, reenviar, cancelar, arquivar, repetir e executar de novo.
- **Conversa antes do acesso remoto** (o pedido que você pôs na fila): **pronta**. O técnico conversa com quem está no computador, pelo painel, antes de pedir a tela.
- **Defeitos corrigidos na caça:** 10, na seção 4.
- **Testes:** 3.923 aprovados, nenhum com falha, 24 não executados aqui. 39 funções de teste novas.
- **Nada foi implantado.** Para usar, falta publicar uma versão. A conversa precisa também do agente novo nos computadores.
- **Início:** 30/12/2026, 03:26 UTC (23:26 de 29/12 no horário do servidor). **Última atualização:** 06:37 UTC.

## 2. Campanhas pelo robô

Só o administrador cria e comanda; o atendimento só vê. Tudo o que muda alguma coisa pede confirmação e o código do autenticador.

| No Telegram | O que acontece |
| --- | --- |
| `/campanhas` | A lista, com as pausadas primeiro, e quantos computadores já receberam |
| `/campanhas dezembro` ou `/campanhas 42` | Abre uma: cada etapa, cada prédio, e quem falhou com o motivo |
| **➕ Nova campanha** | Quatro perguntas, quase tudo com toques: o que leva, onde, piloto e quando |
| **Pausar, Retomar, Reenviar, Cancelar, Arquivar** | Como no painel |
| **Executar de novo**, **Repetir**, **Parar de repetir** | Refaz com os computadores de hoje, ou liga e desliga a repetição |

- **Antes de criar**, o robô mostra a mesma conferência do painel: quantos computadores, e os avisos do que está sem aprovação ou sem piloto.
- **Se um computador entrar ou sair do escopo** entre a conferência e o código, nada é criado, e a conferência volta com a conta nova.
- **Quem criou recebe um aviso no privado** quando a campanha para ou termina. No canal, o aviso de campanha pausada ganhou o botão **Ver a campanha**.

O passo a passo está em [docs/telegram.md](docs/telegram.md#campanhas-pelo-robô).

## 3. Conversa antes do acesso remoto

1. Na página do computador, **Conversar com a pessoa**, e o técnico escreve a primeira mensagem.
2. A conversa abre na tela de quem está com a sessão ativa, com o usuário do técnico e o lembrete de que a TI nunca pede senha.
3. O técnico termina com **Resolvido sem acessar**, ou pede a tela ali mesmo, com o motivo escrito. A pessoa lê o motivo antes da pergunta de sempre.
4. *Inventário › Acesso remoto* conta quantas se resolveram sem acessar.

Conversar não dá acesso: a autorização na tela da pessoa continua igual. No teste com o Chromium, a mensagem chegou em cerca de 1 segundo. Detalhes em [docs/conversa.md](docs/conversa.md).

## 4. Defeitos corrigidos

Os seis últimos já existiam antes desta noite.

| Problema | Solução | Commit |
| --- | --- | --- |
| Na conversa, o pedido de tela que falhava deixava um fim sem começo | O motivo é gravado antes do pedido | `cc6ba460` |
| Com a tela já aberta, dava para marcar "Resolvido sem acessar" | A opção some depois do acesso | `cc6ba460` |
| A mensagem guardada podia voltar como erro, e a pessoa mandaria de novo | A resposta diz que chegou | `cc6ba460` |
| No robô, campanha com o banco falhando dava resposta incompleta ou beco sem saída | Cada passo responde e deixa voltar | `30412493` |
| O vídeo da Tela remota aberto prendia o servidor por 10 segundos ao reiniciar | A espera é solta na hora | `cc6ba460` |
| O resumo para o chamado, o *Ao vivo* e o relatório do mês escondiam o que não deu para ler | Dizem o que faltou | `70ff4e16` |
| Computador aposentado com a página aberta dava "erro interno" | Diz que foi aposentado e que nada foi pedido | `288abf83` |
| *Isolar da rede* prometia o recado na tela mesmo quando ele não saía | A página e o robô pedem para avisar por outro meio | `288abf83` |
| No `/maquina`, sumia calado o aviso de que outro computador tem o mesmo nome; no `/resumo`, sumiam as aprovações pendentes | "Não deu para ler agora", com a lista | `7e47bf80` |
| No Mac, o agente parado bem na hora em que a recuperação agia só voltava 15 minutos depois | Ela confere se ele ficou de pé, e o carrega de novo na hora | `8462e3f1` |

Para achar quase todos, fiz falhar uma consulta por vez em 165 páginas do painel (1.088 falhas) e em 76 formulários do parque de teste, com Windows, Linux e Mac. Nenhuma página caiu.

## 5. Testes

| Categoria | Aprovados | Falhas | Não executados |
| --- | --- | --- | --- |
| Painel e robô | 909 | 0 | 7 |
| Banco, em memória e no PostgreSQL | 321 | 0 | 0 |
| Os outros pacotes | 2.693 | 0 | 17 |

Os não executados pedem Windows, Mac ou instalar o agente de verdade na máquina. À parte, três provas no navegador (nomes longos, acessibilidade e a Central) também passaram.

- **Compilação, `go vet` (Linux, Windows e Mac), `gofmt` e `staticcheck`:** sem avisos.
- **No GitHub, com as duas novidades** (`cc6ba460`): Windows, Ubuntu, PostgreSQL, Mac com Intel, Mac com Apple Silicon e as análises de segurança passaram.
- **No GitHub, com tudo** (`8462e3f1`): Windows, Ubuntu, PostgreSQL, Mac com Intel, Mac com Apple Silicon e as análises de segurança passaram. No Apple Silicon foi na segunda tentativa: na primeira, o GitHub não tinha uma máquina livre e nenhum teste rodou.
- **O defeito da recuperação no Mac** apareceu no Apple Silicon, na versão `7e47bf80`. A coincidência de tempo que o causa é rara, e só um teste simulado a reproduz.
- **Desempenho:** com 3.500 computadores, as páginas continuam rápidas. *Programas instalados* levou 2,3 s na primeira abertura (1,7 s na medida anterior, sem mudança no código dela) e 2 ms na segunda.
- **O que não foi testado:** a conversa num computador da instituição, com o antivírus, o navegador e o ícone de verdade. O Telegram foi simulado: nenhuma mensagem saiu de verdade.

## 6. O que decidi na dúvida

| Decisão | Motivo |
| --- | --- |
| Remover programa em massa, excluir campanha, ligar repetição numa campanha que já existe e o Apple Business continuam só no painel | Não têm volta, ou pedem tela grande |
| O rascunho de campanha no robô vale 30 minutos e some se o servidor reiniciar | Ninguém confirma de manhã uma conta feita ontem |
| Só o técnico começa a conversa | Não cria outra porta de chamado ao lado do ITSM |
| O atendimento conversa; pedir a tela continua só do admin | As permissões ficam como estavam |
| A conversa encerra com 30 minutos parada, e o texto é apagado em 30 dias | Guardar o mínimo. A auditoria guarda quem, quando e como terminou, sem o texto |
| No máximo 30 conversas por hora por técnico | Cada uma abre uma página na tela de alguém |

## 7. Como experimentar

1. Publique uma versão e atualize o servidor. O banco ganha as tabelas da conversa sozinho (migração 0174).
2. No Telegram, mande `/campanhas` e depois **➕ Nova campanha**. Pare na conferência: até o código, nada sai.
3. Crie uma campanha pequena, de **buscar atualizações** num andar só, e acompanhe pelo robô.
4. Atualize o agente de um computador de teste e abra **Conversar com a pessoa** na página dele.
5. Veja se o antivírus fica quieto e se a página abre no navegador padrão.

## 8. Commits

Todos no `main`, em grupos, sem versão publicada.

| Hash | Descrição |
| --- | --- |
| `59312daf` | refactor(campanhas): a conferência e a criação saem da página e servem ao painel e ao robô (TGC1) |
| `808792ec` | feat(telegram): /campanhas mostra as campanhas e o andamento de cada uma (TGC2) |
| `8d780484` | feat(telegram): pausar, retomar, reenviar, cancelar e arquivar campanhas pelo robô (TGC3) |
| `ffa94616` | docs(plano): conversar com a pessoa antes do acesso remoto (Fase 32) |
| `c79b264b` | feat(telegram): criar campanha pelo robô, com a mesma conferência do painel (TGC4) |
| `bde494c6` | feat(telegram): opções e repetição na campanha criada pelo robô (TGC5) |
| `18e75150` | feat(telegram): executar de novo e parar de repetir pelo robô (TGC6) |
| `3e76a01a` | feat(telegram): avisar quem criou quando a campanha para ou termina, e botão no canal (TGC7) |
| `30412493` | fix(telegram): campanhas pelo robô com o banco falhando, becos sem saída e documento (TGC99) |
| `f766f32f` | docs: o desenho da conversa antes do acesso remoto (CHAT0) |
| `82f81af1` | feat(conversa): a conversa com quem está no computador, no servidor e no banco (CHAT1) |
| `56467d21` | feat(conversa): o técnico conversa com a pessoa pelo painel (CHAT2) |
| `3e0ca4ac` | feat(conversa): a conversa abre na tela da pessoa, pela Central (CHAT3) |
| `c4d6710e` | feat(conversa): pedir a tela na própria conversa, com o motivo escrito, e contar o que se resolveu sem acessar (CHAT4) |
| `cc6ba460` | fix(conversa): o motivo antes da pergunta, o acesso contado na hora, e nada de mensagem repetida nem de servidor preso ao desligar (CHAT99) |
| `70ff4e16` | fix(atendimento): o resumo do chamado, o Ao vivo e o relatório do mês dizem o que não deu para ler |
| `288abf83` | fix(painel): o computador aposentado no meio do pedido diz o motivo, e o isolamento avisa quando o recado na tela não saiu |
| `7e47bf80` | fix(telegram): o detalhe do computador e o resumo dizem o que não deu para ler, em vez de esconder a linha |
| `d0d22b67` | test(telegram): a prova do que o robô não leu vale para todos os comandos de consulta |
| `8462e3f1` | fix(mac): pôr o agente de volta enquanto o macOS ainda o descarrega não falha mais por 15 minutos |

## 9. Estado final

- **Branch:** `main`, igual ao do GitHub. Nenhuma alteração pendente.
- **Serviços locais:** nenhum em execução.
- **Risco:** a única mudança no banco são tabelas novas, e a assinatura dos pedidos aos computadores não mudou.
- **Precisa de você:** publicar a versão, quando quiser, e testar a conversa num computador de verdade.
