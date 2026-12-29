# Linha do tempo e anotações da máquina

A aba **Linha do tempo** da máquina responde a pergunta que abre quase todo atendimento difícil:
**o que mudou antes de o problema começar?** Ela junta, por dia, o que o servidor já sabia e
estava espalhado em várias telas, dos últimos 90 dias:

| Tipo | O que entra | De onde |
|---|---|---|
| Programas | instalado, atualizado (de → para), removido; sistema atualizado | os inventários guardados, comparados um com o seguinte (até 51; num Linux com milhares de pacotes, uns 15) |
| Tarefas | cada job e como terminou | jobs |
| Reinícios | quando o computador iniciou | as buscas de atualização |
| Segurança | proteção que caiu ou voltou; programa não autorizado que apareceu; marcado como [perdido ou roubado](desaparecidos.md); [isolado da rede](isolar.md) e a volta; [iscas](isca.md) mexidas; [pen drive](pen-drives.md) ligado pela primeira vez | [segurança dos dispositivos](seguranca-dispositivos.md) e a [lista](programas-nao-autorizados.md) |
| O agente | parou, por quê, e se voltou sozinho | [recuperação do agente](recuperacao.md) |
| BIOS | o que mudou, e se foi pelo patchd ou por fora | [mudanças na BIOS](bios-mudancas.md) |
| Formatações | autorizada, voltou formatado, entregue, trocado | [provisionamento](provisionamento.md) |
| Desempenho | alertas de CPU, memória e disco | [monitoramento](monitoramento.md) |
| Pedidos de ajuda | aberto e encerrado | [pedir ajuda](pedir-ajuda.md) |
| Anotações | o que a equipe escreveu | abaixo |

A hora do programa é a do inventário que o trouxe (até algumas horas depois da instalação). O
detalhe das tarefas, que pode citar arquivos e contas, só aparece para o atendimento e o admin.

**Programa instalado só para uma pessoa** (Teams, Zoom e outros): o Windows só o mostra com a sessão dela aberta, e ele sai
do inventário toda noite. A comparação é com a última vez em que a conta apareceu: fechar a sessão não é remover. O primeiro
programa de uma conta que nunca tinha aparecido entra pela data que o instalador gravou; sem data, não aparece aqui. A leitura
que falhou no meio também não conta como programa removido.

**No Linux**, os programas aparecem pelo nome do menu, e os pacotes do sistema numa linha só: *37 atualizados, 2 instalados*. Vêm na
frente os que costumam explicar um problema novo: o kernel, o vídeo, a área de trabalho, a rede, o som, o login e a impressão. Para a pessoa,
na Central, aparece só que o sistema se atualizou.

## Anotações

O que o próximo a atender precisa saber: "a placa de rede falha com o cabo original", "a pessoa
usa leitor de tela", "não reiniciar em dia de fechamento". É a passagem do N1 para o N2.

- **Fixar no topo** mostra a anotação em todas as abas da máquina, antes de qualquer coisa.
- No robô, `/maquina` mostra as fixadas (ou a mais nova), e o botão **📝 Anotar** pede o texto e o
  código do autenticador.
- Só a TI vê. Não escreva senhas: a anotação não é cifrada.
- Apagar tira da tela; a linha fica no banco com quem apagou, e a trilha guarda
  (`maquina.anotacao`).
- Quando dois registros da mesma máquina são mesclados, as anotações e os pedidos de ajuda seguem
  com o que ficou.
