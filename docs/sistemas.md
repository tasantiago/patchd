# Os sistemas estão no ar?

Quando o processo eletrônico cai, a mesma ligação chega cinquenta vezes, e quem atende descobre a queda pelo
telefone. O servidor do patchd confere os sistemas da casa a cada minuto e conta a quem usa os computadores que
a TI já sabe.

## Cadastrar

**Sistemas**, no menu do painel. Só o admin grava e apaga; todos os perfis veem.

- **Nome:** como as pessoas o chamam ("Processo eletrônico", e não "PRD-APP-01").
- **Endereço:** a página (`https://processo.exemplo.local/`) ou `servidor:porta`, para conferir só se a porta responde
  (um banco, um servidor de arquivos). Use o endereço interno, o que o servidor do patchd alcança.
- **O que fazer enquanto isso** (opcional): uma frase que acompanha o aviso.
- **Mostrar na Central:** desmarque o que só interessa à TI. A Central recebe o nome e só o começo do endereço
  (`https://servidor/`), para dizer se ele também abre daquele computador ([resolver.md](resolver.md)). De uma porta só, não
  recebe nada.
- **Avisar num balão:** quando cair, o ícone perto do relógio também avisa. Vem desmarcado.

Comece pelos três ou quatro que mais geram ligação quando caem. Cabem até 60. Cada mudança fica na trilha
(`sistema.cadastro`).

## Onde aparece

| Quem | Onde | O quê |
|---|---|---|
| Quem usa o computador | Topo da Central | "Processo está fora do ar desde 10:12. A equipe de TI já sabe." Vale também para os agentes das versões anteriores |
| | Aba **Sistemas** da Central | Todos os mostrados: no ar, lento, fora do ar, em manutenção |
| | Balão perto do relógio | Só os marcados, em até 15 minutos |
| Quem atende | Faixa no Início, no computador e nos pedidos; número no menu | O que está fora agora, e por quê |
| | Página Sistemas | Situação, tempo de resposta, 30 dias, certificado e as quedas |
| | [Resumo para o chamado](itsm.md) | Os que estavam fora naquela hora |
| Equipe | Canal do Telegram | Caiu, voltou (e quanto ficou fora), certificado a vencer em 30, 7 e 1 dia; o relatório da semana soma as quedas |
| | Robô | `/sistemas` e `/resumo` |
| | E-mail | Marque *sistemas da instituição* em Parâmetros › Notificações (vem desmarcado) |

No canal, o tipo **sistemas** vem ligado. Quem já gravou a lista de avisos em Parâmetros › Telegram precisa marcá-lo.

Três sistemas ou mais ao mesmo tempo viram um aviso só na Central.

## Manutenção programada

Quando a TI vai mexer num sistema, marque antes: **Sistemas › Alterar › Manutenção programada**, com o começo, o fim e
o que dizer a quem usa ("Volta com a versão nova. Use o plantão nesse período."). Só o admin marca; fica na trilha
(`sistema.manutencao`).

| Quando | Quem usa | Quem atende |
|---|---|---|
| Até 14 dias antes | A aba **Sistemas** da Central conta o dia e a hora | A linha do sistema, no painel e no `/sistemas` do robô |
| Da véspera em diante | Aviso no topo da Central: "manutenção programada amanhã, das 20:00 às 22:00. Salve o que estiver fazendo nele antes disso." Com o balão marcado, também perto do relógio | |
| Durante | "Processo está em manutenção programada até 22:00". Em **Resolver um problema**, a mesma resposta: não é o computador, e não precisa ligar | Faixa amarela, e não vermelha. **O canal e o e-mail não avisam**, e a parada não conta nos 30 dias nem no relatório da semana |
| Passou da hora, e não voltou | "Ainda não voltou: a manutenção passou da hora prevista. A equipe de TI já sabe." | O canal avisa como em qualquer queda, a partir da hora em que devia ter voltado |

- Vale quem cai a partir de **10 minutos antes** da hora: costuma-se derrubar o sistema um pouco antes.
- Vai demorar mais? Remarque o fim, e nada dispara. Terminou antes? **Cancelar a manutenção**, e uma queda volta a ser queda.
- O que já estava fora quando a manutenção foi marcada continua contando como queda: ninguém tinha sido avisado.
- Vai até 14 dias, marcada com até 180 de antecedência. Uma por sistema: a próxima se marca quando a anterior acabar.
- A manutenção **não desliga nada**: quem mexe no sistema é a TI. O patchd só conta.

## O que conta como fora do ar

- **Três falhas seguidas**, com a segunda e a terceira conferidas a cada 15 segundos: cerca de um minuto. Uma falha
  isolada não conta. Volta com duas respostas seguidas.
- Não responder em 10 segundos, recusar a conexão, o nome sumir do DNS, responder com erro 500 ou maior.
- **Certificado vencido ou de outro nome:** o navegador mostra um erro no lugar da página, para todo mundo.
- A tela de login (401, 403) e o redirecionamento para o login único contam como **no ar**. O 404 também, com uma nota
  para conferir o endereço.
- **Lento:** três respostas seguidas de 4 segundos ou mais. Só na página e na aba, sem aviso.

## Sem alarme falso

- **Quando nada chega de nenhum** (com três cadastrados ou mais), quem perdeu a rede foi este servidor: ninguém é avisado,
  e a página diz. Todos respondendo **com erro** é outra coisa: a rede funciona, e o que caiu serve a todos (o banco, o
  balanceador, o certificado da casa que venceu). Aí são quedas, num aviso só.
- **Com o relógio deste servidor errado**, todos os certificados parecem vencidos: também não vira queda.
- **O que nunca respondeu** é um endereço errado, e não uma queda: só a TI vê.
- **Conferência com mais de 5 minutos** não diz nada de agora: a Central mostra "sem informação".
- Trocar o endereço recomeça do zero.

## Segurança

- Só o admin escreve o endereço, e o servidor recusa o próprio endereço e o de metadados das nuvens, também depois do DNS
  ([seguranca-owasp.md](seguranca-owasp.md), W7).
- O pedido não leva senha, cookie nem certificado. O conteúdo da página não é lido nem guardado.
- O endereço não vai para a Central: só o nome, a situação e a frase.
- O certificado de uma CA que este servidor não conhece não derruba o sistema: vira uma nota. A CA da instituição em
  `PATCHD_AGENT_CA_FILE` já conta.

## Limites

- Quem confere é o **servidor**, da rede dele. Um problema só de um prédio não aparece aqui: veja
  [quedas.md](quedas.md).
- Responder não é funcionar: uma página que abre com um erro escrito nela conta como no ar.
- O sistema que só abre com certificado digital é conferido até o ponto em que pede o certificado.
- Com mais de um servidor no mesmo banco, um confere por vez; se ele parar, outro assume em cerca de um minuto.
- Pelo proxy do ambiente (`HTTPS_PROXY`), quem responde é o proxy: ponha os sistemas internos no `NO_PROXY`.

A situação fica em `systems` e as quedas em `system_outages` (migrações 0133 e 0135); a retenção as apaga no prazo dos jobs.
