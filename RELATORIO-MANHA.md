<<<<<<< HEAD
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

@@WIM@@

## Defeitos que achei e consertei

- **A página com erro escondia os botões, no painel inteiro.** Se a entrega era recusada, a página voltava sem o formulário, e o que a pessoa escreveu se perdia. A causa
  era uma só, e a correção vale para todas as ações do painel.
- **A planilha chamava de "computador novo" um que está no parque**, quando o patrimônio não foi importado. Agora ela o acha pelo tombo que está no nome, e a busca também.
- **Sem nenhuma imagem cadastrada**, dava para chegar a um formulário impossível de gravar. Agora a tela diz o que falta.
- Nomes muito compridos alargavam a página em quatro lugares novos, e o verde de "feito" tinha pouco contraste. Os testes pegaram antes do `main`.

@@TESTE@@
=======
# Relatório da manhã: a BIOS sob controle, e a sua imagem no pen drive (28 e 29/12/2026)

**Está tudo no `main`.** A sua imagem personalizada (`.wim`) funciona no pen drive da ficha. A BIOS ganhou seis telas novas. E as telas do provisionamento, refeitas no dia 28, já estavam lá.

Nada foi instalado em produção, nenhum arquivo seu foi apagado e o `.env` não foi tocado.

## O que você precisa fazer

1. **Atualizar o servidor.** O banco ganha duas tabelas (migrações 0161 e 0162). Elas entram sozinhas.
2. **Deixar o agente se atualizar.** Ele é quem abre a BIOS sem a tecla e lê os certificados. Até lá, os computadores aparecem em *Não se sabe*.
3. **Olhar duas listas novas** em Computadores › Versões da BIOS: *Certificados do Secure Boot* e *O que mudou na BIOS*.
4. **Testar num computador de bancada**, um de cada fabricante, a sua imagem e a parada na BIOS. O que está aqui foi provado em máquina virtual.
5. **Decidir sobre a sua PR #267**, que mexe nas mesmas telas do provisionamento. Ela passou a ter conflito com o que entrou. Deixei a junção pronta e testada no ramo `juntar/267`; não juntei, porque a PR é sua.

## A sua imagem (.wim)

**Funciona.** Fiz o caminho inteiro numa máquina virtual: um Windows 11 com um programa a mais, generalizado, capturado (7 GB) e dividido no pen drive. Em 16 minutos o computador
estava pronto, com o nome da ficha, o seu programa e o agente registrado. Nenhuma senha sobrou no disco.

Três cuidados, que a própria tela ensina: prepare o computador de referência **sem internet**, **sem o agente** e com a **criptografia desligada**.

O patchd não recebe nem guarda o arquivo. Ele continua na pasta de vocês.

O caminho inteiro, tela por tela, está em `docs/provisionamento-passo-a-passo.md`.

## A BIOS

| O que há de novo | Para quê |
|---|---|
| **Reiniciar e parar na tela da BIOS** | Ninguém mais procura F2, F10 ou Del. É para quem está na frente do computador |
| **Versões da BIOS por modelo** | Quem está atrasado em relação aos iguais. Você pode dizer a mínima que a casa exige |
| **A BIOS na ficha** | Antes de formatar, libera o pen drive. Na entrega, bloqueia de novo, traz a senha da placa e confere o resto |
| **Deixar os iguais com a BIOS deste** | Acerte um computador na mão e leve aos outros do mesmo modelo, com conferência antes |
| **O que mudou na BIOS, e quem mudou** | Pelo patchd ou por fora. O canal avisa se alguém tirar a senha, desligar o Secure Boot ou liberar o pen drive |
| **Certificados do Secure Boot** | Os da Microsoft de 2011 venceram este ano. A lista mostra quem já recebeu os novos e onde a troca falhou |

Dois avisos:

- O padrão da BIOS ganhou um item, *Volta a ligar depois de faltar luz*. Computadores que estavam conformes podem aparecer com ele a corrigir. Nada muda até você aplicar.
- *Por fora do patchd* não é acusação: pode ter sido a própria equipe, na bancada.

## O FOG Project

Li a documentação dele. Vieram de lá a versão mínima por modelo, a imagem aplicada pelo DISM e a ideia de não depender da tecla. A análise está em `docs/fog.md`.

**Instalar sem pen drive não entrou.** Pela rede, qualquer um que dissesse a série de um computador receberia a senha dele, e é preciso mexer no DHCP da casa. De dentro do Windows,
seria formatar de longe, do jeito que um vírus de resgate faz, e a Trend acusaria. O documento diz o que eu faria se um dia fizer falta.

## Defeitos que achei e consertei

Os três primeiros eram meus, e só as provas em máquina virtual os mostraram:

- **A parada na BIOS não funcionava no Windows.** O comando do sistema falha na primeira vez e, mesmo assim, deixa a placa programada: o próximo reinício pararia na BIOS sem
  ninguém na frente. Agora o agente trata os dois casos, e um teste roda o comando de verdade a cada mudança.
- **A imagem da casa parava antes de começar**, com "nada foi apagado".
- **A comparação da BIOS levaria um minuto e meio** com 3.500 computadores. Leva um segundo e meio, e a tela *Padrão da BIOS*, que você já usava, ficou dez vezes mais rápida.
- **A página com erro escondia os botões, no painel inteiro.** Se a entrega era recusada, o que a pessoa escreveu se perdia.
- **A planilha chamava de "computador novo" um que está no parque.** Agora ela o acha pelo tombo que está no nome.
- **"HP HP ProDesk"** virou "HP ProDesk", em todas as telas.
- **Em Campanhas, um prédio de nome comprido alargava a página inteira**, no celular e no computador. As telas da BIOS entraram no teste que pega isso; nenhuma estava lá.

## O que tirei, e o que ficou por fazer

- **Parar nas opções de inicialização do Windows** saiu: o Windows não deixa o agente pedir isso. A tela ensina o atalho que faz o mesmo: Shift + Reiniciar, na tela de entrada.
- **Nada disto rodou numa BIOS de verdade** (HP, Dell, Lenovo).
- **O patchd mostra os certificados, mas não os troca**: numa placa com defeito, não dá para desfazer de longe. O caminho da Microsoft está em `docs/bios-certificados.md`.
- O meu ambiente foi trocado no meio da noite. Refiz o que ainda não estava no GitHub; nenhum código se perdeu.

## Como foi testado

Cada PR passou pelos testes do servidor e do agente, com PostgreSQL, em Linux, Windows e Mac, pela análise de segurança e pelos antivírus do CI (Defender e ClamAV). As telas foram
conferidas no navegador, no computador e no celular, com nomes longos e acessibilidade. As consultas novas foram medidas com 3.500 computadores.

Em máquina virtual, do pen drive ao computador registrado: a imagem capturada, a imagem que veio com o agente dentro por
engano (a identidade dele saiu), um pen drive para vários e o disco escolhido na tela.

A parada na BIOS, no Windows e no Linux: o pedido no painel, o aviso na tela, o computador parado na BIOS e a volta ao sistema. O cancelamento foi conferido com o comando de verdade
em dois Windows do CI: o recado sai da placa.
>>>>>>> cb/boot
