# Relatório da tarde: o que a TI descobre tarde demais (25/12/2026)

**O patchd ganhou quatro respostas que nenhuma tela dava:** se uma atualização fez mal, o que se perde ao formatar, quais computadores trocar primeiro
e o que a TI fez no mês. Também corrigi sete defeitos. O pior deles podia avisar "queda de rede" no canal quando o próprio patchd reiniciava um prédio.

Você não deu tema, então escolhi suporte. Nada foi instalado em produção, e o `.env` não foi tocado.

## O que você precisa fazer

1. **Atualizar o servidor.** As três migrações do banco (0146 a 0148) rodam sozinhas. Três das quatro novidades já funcionam com os agentes de hoje.
2. **Depois, publicar o agente novo.** Só a folha *Antes de formatar* precisa dele.

## O que há de novo

| Onde | O que responde |
|---|---|
| **Lentidão e quedas** | **A atualização fez mal?** Quando um programa começa a fechar, ou a tela azul começa a aparecer, em vários computadores depois da mesma atualização, o canal avisa uma vez e a página da atualização mostra quem. [docs/lentidao.md](docs/lentidao.md) |
| **Página do computador › Diagnóstico › Antes de formatar** | **O que só existe ali:** pastas fora do servidor, correio guardado no disco, bancos de dados, certificados digitais, impressoras e pastas de rede. Sai em folha para marcar. [docs/antes-de-formatar.md](docs/antes-de-formatar.md) |
| **Computadores › Renovação** | **Qual trocar primeiro:** quem não compensa consertar, quem um SSD ou memória resolve e quem está parado, com o motivo e a soma do que comprar. Filtra por prédio e baixa em planilha. [docs/renovacao.md](docs/renovacao.md) |
| **Início › Relatório do mês** | **O que a TI fez,** numa folha A4 para a chefia, ao lado do mês anterior. [docs/relatorio-do-mes.md](docs/relatorio-do-mes.md) |

## O que estava errado, e foi corrigido

- **Alarme falso de queda em massa.** O canal ignora quem foi mandado reiniciar, mas só olhava os 1.000 trabalhos mais novos do parque. Reiniciar um
  prédio num dia cheio virava "computadores perderam o contato".
- **A senha da BIOS podia ficar sem par.** Se alguém fechasse a página no instante do pedido, o computador trocava a senha e o patchd continuava
  dizendo "pendente". A senha não se perdia, mas a troca seguinte falharia. O mesmo risco existia ao aprovar um programa pedido pela Central.
- **O relatório da semana e o `/resumo` do robô contavam a menos** num parque grande, pelo mesmo motivo.
- **O canal podia não avisar que um alerta antigo foi resolvido.**
- **A Visita ao prédio, no papel, saía com o fim da lista cortado.**
- **O teste do antivírus no CI:** uma varredura que falhava podia passar como "limpo", e o Defender parado derrubava tudo. Agora ele diz quando não
  olhou.

## Como foi testado

- Cada novidade e cada conserto tem teste, na memória e no PostgreSQL. O alarme falso foi reproduzido com o código antigo antes do conserto.
- **"A atualização fez mal"** foi simulada: uma que estraga 15% dos computadores foi achada em todos os parques de 300 e de 2.000. Com 30 computadores,
  só em 1 de cada 4. Alarme falso, menos de 1 em cada 20 parques.
- Um servidor de verdade, com 300 computadores inventados no banco, foi atualizado da versão da manhã para a nova. As migrações rodaram sozinhas, e as
  páginas abriram certo para os perfis leitura e admin.
- As páginas novas abrem em cerca de 0,1 s com 2.000 computadores e 400 mil trabalhos guardados.

## O que não foi testado

- **Uma queda de verdade, causada por uma atualização de verdade.** Só a simulação.
- **A leitura *Antes de formatar* num Windows ou Mac em uso.** Ela rodou nas máquinas do CI e num Linux. Compare a primeira folha com o computador.
- **A lista de renovação com o parque real.** Os nomes de processador vieram de 34 exemplos; confira os primeiros da lista antes do pedido de compra.
- **O CI do Mac com Apple Silicon no `main`** foi cancelado: o GitHub não tinha uma máquina livre.

## O que decidi sozinho

- **A atualização suspeita só gera aviso; a entrega não para sozinha.** Parar por coincidência deixaria o parque sem correção de segurança.
- **O perfil atendimento pode usar o *Antes de formatar*.** Ele vê nomes de pastas, tamanhos e datas; de arquivo, só o nome dos de correio e de banco de
  dados. O pedido fica na auditoria.
- **Senhas e favoritos do navegador não são lidos.** A folha só lembra de conferir. Ler essa pasta é o que um ladrão de senhas faz, e o antivírus
  podia reagir.
- **Um processador de 10 anos ou mais vai para "Trocar"** mesmo sem dar problema.

Para continuar, apaguei arquivos velhos do cache de compilação e rascunhos meus, porque o disco desta máquina de trabalho encheu. Nenhum arquivo do
projeto foi apagado.

## Para você decidir

1. **Assinar o agente:** qual é o seu token (e-CNPJ, e-CPF, outro)? Vocês têm uma autoridade certificadora no AD? Com ela dá para assinar para os
   computadores do domínio sem comprar nada, e o antivírus desconfia menos.
2. **Proteger o ramo `main` no GitHub** (Settings › Branches). Só você pode fazer.
3. **Apagar quatro ramos de teste** (`inst/sonda`, `inst/sonda-arm`, `av/sonda` e `linux/sonda`)? Não servem para mais nada, e não apago sem você dizer.
4. **O SIEM continua desligado** até você pôr o endereço do coletor.
