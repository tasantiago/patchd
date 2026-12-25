# Relatório do mês

"O que a TI fez este mês?" **Início › Relatório do mês** responde numa folha, em palavras de quem não é da área: o que foi
atualizado, o que foi resolvido sem ninguém se levantar, a proteção, as quedas dos sistemas e o que pede decisão.

## Como usar

- Abre no último mês que terminou. O seletor traz até 12 meses para trás, desde que o patchd começou a ser usado.
- **Ctrl+P** (⌘P no Mac) imprime ou salva em PDF, numa folha A4.
- Ao lado de cada número vai o do mês anterior. Um traço quer dizer que não há com o que comparar.
- O mês que ainda corre também abre, com a data até onde ele conta.

## O que cada número conta

| Linha | O que é |
|---|---|
| Computadores que receberam atualização | Computadores diferentes com ao menos uma instalação concluída, do sistema ou de programa |
| Atualizações do sistema; programas | Instalações concluídas pelo patchd. Várias correções juntas, no mesmo computador, contam uma vez. O que o Windows instala por conta própria não entra |
| Instalações que falharam | As que o computador respondeu que falharam. Uma que deu certo depois também conta nas concluídas |
| Problemas corrigidos de longe | [Correções rápidas](correcoes-rapidas.md) e limpezas concluídas |
| Que a própria pessoa resolveu ou instalou | As mesmas, pedidas pela Central, sem chamado |
| Computadores examinados; vendo a tela | [Diagnósticos](diagnostico.md) e [telas remotas](tela-remota.md) concluídos |
| Pedidos de ajuda | Só com a [fila do patchd](pedir-ajuda.md) ligada. Os chamados do ITSM ficam no ITSM |
| Com problema grave de proteção | Quantos havia no fim do mês, refeito do histórico da [Segurança](seguranca-dispositivos.md) |
| Suspeitas de sequestro de arquivos | Os disparos da [isca](isca.md) |
| Sistemas da instituição | As quedas dos [sistemas](sistemas.md), sem a manutenção programada |

O que não aconteceu em nenhum dos dois meses não ocupa linha. **Hoje** mostra o parque na hora em que a página é aberta,
mesmo num mês antigo: em dia, a trocar, parados ([Qual trocar primeiro](renovacao.md)).

## Os limites

- Só entra o que passou pelo patchd. Não é uma medida do trabalho da equipe.
- Um computador excluído leva o histórico dele. Os trabalhos encerrados saem depois do prazo da retenção (400 dias, de
  fábrica): com um prazo menor, os meses antigos encolhem.
- Todos os perfis veem ([perfis.md](perfis.md)): não há nome de pessoa nem de computador.
