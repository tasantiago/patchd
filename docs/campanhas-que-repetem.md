# Campanhas que repetem

*Todo mês eu monto a mesma campanha.* Não precisa mais. A campanha que já existe pode ser **executada de novo** com um botão, ou
**repetir** sozinha: toda semana, todo mês ou alguns dias depois das atualizações da Microsoft.

É tudo no servidor: vale com os agentes que já estão nos computadores.

## Executar de novo

**Gerenciar › Campanhas**, abra a campanha que terminou (ou foi cancelada) e clique em **Executar de novo**. Abre a conferência de
sempre, já preenchida com o nome, o tipo, os prédios, o piloto, o horário e as outras escolhas. **Criar campanha** executa;
**Corrigir** volta ao formulário, para mudar algo antes. Nada sai sem a conferência.

Os equipamentos são os de hoje: quem entrou nos prédios depois da primeira vez também recebe. Se um prédio ou andar do escopo não
tem mais equipamentos, a conferência diz que ele ficou de fora.

## Repetir

Ligue ao criar a campanha, no campo **Repetir**, ou depois, na página dela, em **Repetir esta campanha**.

| Escolha | Exemplo |
|---|---|
| **Toda semana**, nos dias marcados | todo domingo, às 22:00. Com os sete dias marcados, é todo dia |
| **Todo mês**, num dia de 1 a 28 | todo dia 5, às 08:00 |
| **Todo mês, depois das atualizações da Microsoft** | 3 dias depois da segunda terça-feira do mês, que é quando elas saem |

- **A hora** é quando a nova execução é criada, no fuso do painel. Cada computador recebe na hora escolhida em *Quando*: com
  prazo, na janela do prédio ou em horário fixo.
- **Não executar agora** guarda a campanha: a primeira execução sai na data. Sem marcar, a primeira sai na hora, e as outras, nas
  datas.
- **Levar também os prédios que ainda não estão no escopo** acrescenta, a cada vez, todo prédio que tiver equipamentos no dia. Sem
  marcar, valem os prédios e andares escolhidos, com os equipamentos que estiverem neles no dia.

**Qual tipo escolher.** Para manter o parque em dia, use *Todas as atualizações do sistema* ou *Todos os programas de terceiros
aprovados*: a cada vez, vai o que estiver aprovado até o dia. Com pacotes, KBs ou uma versão fixa, a repetição leva sempre os mesmos,
o que só serve a computadores que chegaram depois. A conferência avisa. Em todos os tipos, só vai o que está aprovado.

## O que acontece na data

Nasce uma campanha com os mesmos dados, ligada às anteriores e criada por *repetição · quem ligou*. Ela passa pelas mesmas etapas,
piloto e observação. A anterior vai para as arquivadas, para a lista não encher.

| Como está a anterior | O que acontece |
|---|---|
| terminou, ou foi cancelada | a nova sai |
| em andamento | a nova espera até 6 horas; se a anterior não terminar, fica para a próxima data |
| pausada **pelo servidor**, por uma falha | a anterior é encerrada, com o motivo da pausa guardado, e a nova sai: ela refaz a conta de cada computador e recomeça pelo piloto |
| pausada **por uma pessoa** | a nova não sai: retome ou cancele a anterior |

A nova também não sai se o servidor ficou fora do ar por mais de 6 horas depois da hora marcada (ela não aparece atrasada num dia que
ninguém escolheu), se o escopo ou o piloto estiver sem equipamentos, ou se um prédio estiver sem janela numa campanha que vai pela
janela. Em todos esses casos a página da campanha e a lista dizem o motivo, e o canal do Telegram e o e-mail avisam, no tipo
`campanhas`. A repetição continua ligada.

Com piloto, uma execução em que ninguém do piloto precisa de nada pausa e espera alguém, como em qualquer campanha: sem nenhum
sucesso no piloto, não há prova para seguir. Escolha um piloto com computadores de uso variado.

## Mudar e parar

- A lista de campanhas começa por **Campanhas que repetem**: o ritmo, a próxima data e a última execução.
- **Mudar a repetição** e **Parar de repetir** ficam na página de qualquer execução. Parar não mexe na que está em andamento.
- **As próximas levam os dados da execução mais nova.** Para mudar os prédios, o horário ou o tipo, use *Executar de novo*,
  **Corrigir** e crie: daí em diante, vale o corrigido. Para uma execução diferente que não mude as próximas, crie uma campanha nova.
- **Execuções**, na página da campanha, põe todas lado a lado: quantos equipamentos, quantos deram certo e quantos falharam.
- A última execução de uma repetição ligada não pode ser excluída, e a limpeza do histórico não a apaga: é dela que sai a próxima.

Pelo robô do Telegram também dá para ver as que repetem, executar de novo, repetir ao criar e parar
([telegram.md](telegram.md#campanhas-pelo-robô)).

Só administradores ligam, mudam e param. A auditoria guarda quem fez, e cada execução que saiu ou não saiu. As campanhas do Apple
Business não repetem.
