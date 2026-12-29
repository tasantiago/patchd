# Relatório da manhã: o provisionamento ficou mais bonito e mais simples (28/12/2026)

**Todas as telas do módulo foram refeitas, e estão no `main`.** Cada tela diz onde o computador está e **o que fazer agora**, com um botão principal só.
A sua imagem personalizada (`.wim`) também passa a servir.

Nada foi instalado em produção, e o `.env` não foi tocado.

## O que você precisa fazer

1. **Atualizar o servidor.** Não há migração do banco, e o agente não mudou.
2. **Cadastrar a sua imagem**, em Provisionamento › Imagens: escolha *A nossa, já personalizada (.wim)*. A própria tela explica como capturar.
3. **Testar com um computador de bancada.** O que instala foi provado só em máquina virtual.

O caminho inteiro, tela por tela, está em `docs/provisionamento-passo-a-passo.md`.

## O que mudou nas telas

| Tela | Antes | Agora |
|---|---|---|
| **Página inicial** | Oito botões iguais e duas tabelas | As quatro etapas, com quantos há em cada uma, e um botão por computador: o do próximo passo |
| **A ficha** | Tudo empilhado, com o mesmo peso | O caminho no alto e um cartão que diz de quem é a vez. O resumo e a história ao lado |
| **Preparar um computador** | Treze campos numa coluna | Três blocos, com a imagem em cartões e a sugestão marcada. O que é opcional fica recolhido |
| **Pen drive** | Os passos de um lado, o formulário de outro | Uma sequência só: confira, baixe, copie, ligue |
| **Entrega** | Uma tabela com tudo misturado | O que falta vem primeiro, cada item com o botão para resolver. A folha A4 continua em uma página |
| **Bancada e modo TV** | Letras pequenas, até sete linhas por cartão | Cartões curtos. Na TV, as letras crescem com a tela, e quem precisa de alguém vem à frente |
| **Imagens, histórico, planilha e roteiro** | Tabelas cortadas no celular | Cartões e listas que cabem em qualquer largura |

Tudo funciona no claro, no escuro e no celular, sem JavaScript e sem nada de fora.

## Defeitos que achei e consertei

- **A página com erro escondia os botões, no painel inteiro.** Se a entrega era recusada, a página voltava sem o formulário, e o que a pessoa escreveu se perdia. A causa
  era uma só, e a correção vale para todas as ações do painel.
- **A planilha chamava de "computador novo" um que está no parque**, quando o patrimônio não foi importado. Agora ela o acha pelo tombo que está no nome, e a busca também.
- **Sem nenhuma imagem cadastrada**, dava para chegar a um formulário impossível de gravar. Agora a tela diz o que falta.
- Nomes muito compridos alargavam a página em quatro lugares novos, e o verde de "feito" tinha pouco contraste. Os testes pegaram antes do `main`.

O relatório completo, com a BIOS e as provas, vem na PR seguinte.
