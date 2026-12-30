# Relatório do dia: a janela da conversa, para quem trabalha com três monitores

O relatório anterior, das campanhas pelo robô, está em [RELATORIO-2026-12-30-campanhas.md](RELATORIO-2026-12-30-campanhas.md).

## 1. Resumo

- **Pronto, no Windows:** a conversa com a TI abre numa janela perto do relógio, no lugar do navegador.
- **Três monitores:** a borda de todos acende em laranja, e cada um dos outros mostra um cartão com **Responder aqui**.
- **O pedido para ver a tela** também chama assim, com conversa ou sem ela.
- **O técnico** sabe se a pessoa viu a conversa, e tem o botão **Chamar a atenção**.
- **Nada foi implantado.** Falta publicar uma versão e atualizar os agentes.
- **Falta conferir num computador de vocês**, com o Trend Micro e três monitores físicos.

## 2. O que a pessoa vê

| Situação | O que acontece |
| --- | --- |
| O técnico escreve | A janela aparece no monitor em que a pessoa está, sem tirar o teclado do que ela digita |
| Nos outros monitores | Um cartão com o nome do técnico, o começo da mensagem e **Responder aqui** |
| Em todos | A borda acende devagar por uns 4 segundos, toca o som de mensagem do Windows e o botão pisca na barra |
| Ela não percebeu | Chama de novo aos 25 segundos, 1 minuto depois e 2 minutos depois. Os cartões ficam |
| Ela saiu da mesa | É chamada quando volta a mexer no computador |
| Está apresentando em tela cheia | Nada aparece por cima. A conversa espera |
| Minimizou | Vira uma bolinha com as iniciais do técnico |

Há três respostas prontas: "Pode falar", "Só um minuto" e "Pode me ligar?". O detalhe está em
[docs/conversa.md](docs/conversa.md#a-janela-perto-do-relógio-windows).

## 3. O que o técnico vê

- **"Viu a conversa"** aparece quando a pessoa mexe na janela, mesmo sem responder.
- **Chamar a atenção** repete a chamada na hora, uma vez a cada 15 segundos. Fica na auditoria.
- No Mac e no Linux, a conversa continua na página do navegador, e o botão a abre de novo.

## 4. Defeitos corrigidos

| Problema | Solução | Commit |
| --- | --- | --- |
| Cada conversa deixava um objeto do Windows para trás na Central. Só apareceu no Windows de verdade | Letras e cores são feitas uma vez e reaproveitadas | `149f542c` |
| Em *Conversa* e em *Não autorizados*, o mesmo erro aparecia duas vezes na página | Aparece uma vez, e um teste confere todas as páginas | `8a14ffe8` |

## 5. Testes

| Categoria | Aprovados | Falhas | Não executados |
| --- | --- | --- | --- |
| Painel e robô | 910 | 0 | 7 |
| Banco, em memória e no PostgreSQL | 321 | 0 | 0 |
| Os outros pacotes | 2.705 | 0 | 17 |

Os não executados pedem Windows, Mac ou instalar o agente de verdade na máquina.

- **A janela, num Windows Server 2025 de verdade** (CI do GitHub): a conversa inteira, com um monitor e com a tela repartida em três. Conferi as fotos.
- **Compilação, `go vet` (Linux, Windows e Mac), `gofmt`, `staticcheck` e `gosec`:** sem avisos.

**Não foi testado:** três monitores físicos com zoom diferente em cada um, o som, o leitor de tela e o Trend Micro.

## 6. O que decidi na dúvida

| Decisão | Motivo |
| --- | --- |
| A borda pulsa devagar | Luz que pisca depressa faz mal a algumas pessoas |
| A resposta ao pedido da tela continua só na pergunta do Windows | A autorização não muda. A janela e os cartões só apontam para ela |
| Se a janela não abrir, volta a página no navegador | A pessoa nunca fica sem a conversa |
| Nenhum programa nem biblioteca nova no computador | Evitar alarme falso do antivírus |

## 7. Como experimentar

1. Publique uma versão e atualize o servidor. O banco ganha três colunas sozinho (migração 0175).
2. Atualize o agente de um computador de teste, de preferência com três monitores.
3. Na página dele, abra **Conversar com a pessoa** e deixe a janela sem resposta por meio minuto.
4. Clique em **Chamar a atenção**, e depois peça a tela.
5. Olhe a console do Trend Micro no dia seguinte, antes de publicar para todos.

## 8. Estado final

- **Branch:** `main`, igual ao do GitHub. Commits em grupos, sem versão publicada.
- **Serviços locais:** nenhum em execução.
- **Risco:** a mudança no banco só acrescenta colunas, e a assinatura dos pedidos aos computadores não mudou.
