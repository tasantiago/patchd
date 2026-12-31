# Resumo e planilhas

**Visão geral › Resumo e planilhas** mostra os números do `/resumo` do Telegram. Cada linha baixa, em **Excel** ou **CSV**, os
computadores que ela conta. O `/resumo` e o relatório da semana no canal trazem o atalho **Baixar em Excel ou CSV**, que abre esta página.

## Como usar

1. Use os atalhos no topo para ir a **Computadores**, **Atualizações**, **Agente sem contato** ou **Alertas**. Clique no nome do indicador para investigar no painel.
2. Clique em **Excel** ou **CSV**. O arquivo tem uma linha para cada um que o número conta.
3. **Baixar tudo em Excel** traz uma aba por assunto, com os números na primeira. **Só os números** traz as contagens, com a data e a hora.

No Excel, cada coluna já vem com filtro: para ver só os notebooks de um prédio, filtre *Tipo* e *Prédio*.

## O que vem em cada arquivo

Computador e tipo; as colunas do assunto; e sistema, fabricante, modelo, número de série, tombo, prédio, andar, sala, IP, usuário, último
contato, dias sem contato, versão do agente e o ID no patchd. As horas são as do fuso do painel.

| Assunto | Colunas próprias |
|---|---|
| Agente sem contato, e cada indício | O indício, quando e quem viu o computador depois, e o que conferir ([Sem o agente](cobertura.md)) |
| Atualizações | Quantas pendentes, quantas já exploradas e o motivo |
| Com risco grave | Quais são os riscos ([Segurança dos dispositivos](seguranca-dispositivos.md)) |
| Sem antivírus | Não instalado ou parado, o que se viu, desde quando e quem reconheceu ([O alerta](antivirus-servicos.md#o-alerta-computadores-sem-antivírus)) |
| Alertas de desempenho | A medida, o valor de agora, o pior, desde quando e quem reconheceu |
| Com erro na busca de patches | O erro e a última busca que deu certo |
| Tarefas com falha em 24 h | A tarefa, o resultado, o detalhe, a hora e quem pediu |

- Alertas e tarefas contam ocorrências: o mesmo computador pode aparecer em mais de uma linha.
- *Sem o agente* e *Com registro recusado* têm menos colunas, e o tipo vazio: sem o agente, o patchd não conhece o hardware.
- O tipo vem do gabinete que o fabricante gravou. Quando ele não diz, a tela mostra *Tipo não informado*.

## Quem pode

Todos os perfis. *Com registro recusado* é só do administrador, como a tela dele. Cada arquivo baixado fica na trilha, com quem baixou, o quê
e quantas linhas: `exportar.csv` ou `exportar.xlsx`.

Se a situação das atualizações não puder ser lida, a página avisa e mostra o resto. O arquivo com tudo só volta quando ela voltar.
