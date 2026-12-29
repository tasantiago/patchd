# O que mudou na BIOS, e quem mudou

A BIOS é a porta que o Windows não vigia: quem entra nela tira a senha, desliga o Secure Boot ou volta a permitir o pen drive, e nada disso aparece no sistema. O
patchd já lê a BIOS a cada inventário. Agora ele compara com o anterior e guarda a diferença.

**Onde ver**

| Lugar | O que mostra |
|---|---|
| Computadores › Versões da BIOS › **Ver o que mudou na BIOS** | o parque, 90 dias: *Por fora do patchd*, *Ficou menos protegido*, *Todas* |
| O computador, aba **BIOS** | as últimas mudanças dele |
| O computador, **Linha do tempo**, filtro *BIOS* | a mudança no meio do resto: programas, reinícios, tarefas |

## De onde veio

| | Quer dizer |
|---|---|
| **pelo patchd**, com o número da tarefa | um pedido do painel, dos últimos 60 dias, já entregue ao computador, tinha esse nome e esse valor |
| **junto com a BIOS nova** | a versão da BIOS mudou no mesmo inventário. A atualização costuma trazer opções de volta ao padrão de fábrica |
| **por fora do patchd** | nada acima explica: alguém mexeu na tela da BIOS, ou outro programa gravou |

"Por fora" não é acusação. Pode ter sido a própria equipe, na bancada. E uma placa às vezes muda sozinha uma opção que depende de outra que o patchd pediu.

## O aviso

Vão para o canal e para o e-mail, no tipo **dispositivos** (o mesmo do firewall desligado), só as mudanças que **tiraram uma proteção** sem o patchd pedir:

- a senha de administrador sumiu;
- o Secure Boot foi desligado;
- o computador voltou a iniciar por pen drive.

É um aviso só, com os computadores juntos. As outras mudanças ficam na página, sem barulho. No SIEM, o evento é `maquina.bios_aberta_por_fora`
([siem.md](siem.md)).

## O que não conta

- O **primeiro inventário** depois de instalar ou de formatar: não há com o que comparar.
- O que faltou numa das duas leituras: não se sabe se mudou.
- Textos, números, opções só de leitura e a **ordem de inicialização**: mudam sozinhos (um pen drive ligado entra na lista).
- Outra placa-mãe, com outro número de série.
- Mais de 200 mudanças de uma vez: a BIOS voltou ao padrão de fábrica, e as 200 primeiras já contam a história.

A mudança aparece quando chega o inventário seguinte, em geral no mesmo dia. O registro fica por 400 dias, e some com o computador quando ele é excluído. As opções
do fabricante só existem em HP, Dell e Lenovo com a interface de gestão; a senha, onde ela responde; o Secure Boot e a versão, em qualquer computador com Windows ou
Linux.

**Por dentro**: `internal/bioschange` compara e atribui; a tabela é `bios_changes` (migração 0162).
