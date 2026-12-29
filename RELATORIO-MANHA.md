# Relatório: controle da BIOS e rotação das senhas

Pedido de 29/12/2026: *"Melhore o controle da Bios, rotacionamento de senha e o que achar de necessário nessa ideia"*. O relatório anterior, do provisionamento, passou a se
chamar `RELATORIO-2026-12-29-provisionamento.md`.

## O que você precisa saber primeiro

- **Nenhuma BIOS de verdade foi tocada.** Não há HP, Dell nem Lenovo neste ambiente. O que o patchd decide está testado; o que cada placa responde, não.
- **Tudo o que muda a BIOS sozinho vem desligado.** Atualizar o servidor não troca senha nenhuma.
- **Antes de ligar a troca automática:** troque à mão a senha de um computador de cada modelo e entre na BIOS dele com a senha revelada. Senha errada repetida trava a placa.
- **Nada foi enviado ao GitHub.** Os commits estão no `main` daqui e no arquivo entregue na conversa. Este ambiente é temporário: guarde o arquivo.
- Falta o CI rodar, inclusive os testes que só existem no Windows.

## O que ficou pronto

| | O que faz | Onde |
|---|---|---|
| Troca automática da senha | Por prazo, depois que alguém a viu, ou em quem está sem nenhuma. Um computador de cada modelo vai antes dos outros, há limite por dia, e ela para quando começa a falhar. Só uma pessoa manda continuar | *Configuração › Parâmetros › Senha da BIOS e padrão* |
| Página *Rotação das senhas* | A idade de cada senha, da BIOS e do administrador local, quem é o próximo, por que alguém espera, o que parou. Com planilha | *Controle da BIOS › Rotação das senhas* |
| A primeira senha, digitada na bancada | BIOS sem senha num computador que vai formatar: a ficha gera uma fácil (`bafe tuka 2749`), o técnico a digita, e o patchd a troca pela definitiva quando ele volta. Vale com a rotação desligada | Ficha do provisionamento |
| Troca em lote pela idade | As da guarda mais velhas que o prazo escolhido | *Controle da BIOS*, no lote da senha |
| Cópia de emergência pelo painel | O arquivo cifrado que antes só saía pelo terminal, agora também com o administrador local e as chaves do FileVault. A página diz quantas senhas mudaram depois da última | *Rotação das senhas*, cartão *Cópia de emergência* |
| Prova da chave do cofre | Diz se a chave guardada abre a cópia, sem mostrar senha | `patchd-server bios check` |
| Trocar a chave de guarda | Se ela vazou ou se saiu alguém que a tinha. Ensaia antes; é tudo ou nada | `patchd-server bios rekey` |
| Padrão mantido sozinho | Wake on LAN ligado, boot por USB desligado e volta depois da falta de luz: quem sai volta, com o mesmo freio | O mesmo grupo de parâmetros; o andamento em *Padrão da casa* |
| Desfazer | A mudança que alguém fez na BIOS volta ao valor de antes, com motivo | O computador, aba *BIOS*, *O que mudou nesta BIOS* |

O guia é o [docs/bios-rotacao.md](docs/bios-rotacao.md). A chave e a cópia estão em [docs/bios-senha.md](docs/bios-senha.md), seções 9 e 14.

## Defeitos corrigidos

| Defeito | Correção | Teste |
|---|---|---|
| A senha que sumiu da BIOS (placa trocada, bateria) aparecia em dia, porque a guarda ainda tinha uma | Aparece como *sumiu*, e entra no lote | em `806d8fd8` |
| O padrão automático refazia, dez minutos depois, a tarefa que alguém cancelou, e desfazia o que o administrador acabara de pedir. Foi achado na releitura, antes de sair daqui | A cancelada só volta um dia depois; o pedido de uma pessoa vale 7 dias | `TestPadraoAutomaticoRespeitaAPessoa` falhou antes e passou depois |
| No celular, o botão do Desfazer sumia pela lateral | Os formulários saíram de dentro da tabela | visto em 390 e 1280 px |

O teste de layout passou a abrir também as partes recolhidas das páginas, que nunca eram medidas. Nenhuma outra estourou.

## Como foi conferido

A conferência inteira rodou no código do último commit de cada grupo, sempre contra PostgreSQL 16 de teste. A última:

| | Passaram | Falharam | Pulados |
|---|---|---|---|
| Painel e todos os pacotes, menos o do banco | 3.509 | 0 | 21 |
| Banco (`internal/store`) | 314 | 0 | 0 |

A conta inclui os subtestes. São 30 funções de teste novas. Dos 21 pulados, três rodaram à parte e passaram: o layout com nomes longos e a acessibilidade, no Chromium, em 94
páginas cada, e o programa da ISO, no PowerShell. Os outros 18 pedem o que não há aqui (som, placa e teclado de verdade, `rpm`, antivírus) ou são medidas que se ligam à mão.
`gofmt` e `go vet` sem aviso, para Linux, Windows e macOS.

- As duas passadas automáticas rodaram contra o PostgreSQL, com 3.500 computadores fictícios: perto de 0,2 segundo cada uma, e 0,5 para abrir a página da rotação.
- Não foi testado: gravação numa BIOS real, o tempo que cada modelo leva, e o agente no Windows (só `go vet`; os testes dele rodam no CI).

## Commits

| Hash | O que é |
|---|---|
| `806d8fd8` | fix(bios): a senha que sumiu da BIOS deixa de aparecer em dia, e a da guarda troca em lote pela idade |
| `05922fe4` | feat(bios): troca automática da senha da BIOS, por prazo ou depois de vista, com freio |
| `7f147bc3` | feat(bios): página Rotação das senhas com a idade de cada uma, da BIOS e do administrador local, e planilha |
| `8d1bfd35` | feat(bios): cópia de emergência das senhas pelo painel, com o administrador local, e a prova de que a chave do cofre abre |
| `3ac5b8ea` | feat(bios): trocar a chave de guarda sem perder nenhuma senha (bios rekey) |
| `fe31674a` | feat(bios): o padrão da BIOS mantido sozinho, com o mesmo freio |
| `459136d7` | feat(bios): desfazer uma mudança da BIOS pela aba do computador |
| `d7518526` | fix(bios): o padrão automático não desfaz o que uma pessoa acabou de pedir ou cancelar |
| `ee404434` | fix(bios): o botão de desfazer cabe no celular; layout com as partes abertas e o automático no PostgreSQL |
| `73441002` | feat(bios): a cópia de emergência leva também as chaves do FileVault |
| (este) | docs: relatório, contexto e segurança |

## Dúvidas, e o que decidi

- **A parada não passa sozinha.** Podia recomeçar no dia seguinte, mas senha errada repetida trava a placa. Quem solta escreve o que encontrou.
- **O automático não faz mudança de risco alto** (Secure Boot, Wi-Fi, portas USB): pode pedir a chave do BitLocker ou deixar o computador sem rede.
- **O limite por dia nasce em 50.** Para 3.500 computadores em 180 dias, bastam 20.
- **Computador com ficha de provisionamento aberta fica de fora**: há um técnico na frente dele.
- **Tirar a senha da BIOS pelo painel continua sem existir**, como já estava decidido.

## O que fazer agora

1. Guardar o arquivo com os commits. Mandar o `main` para uma branch, abrir o PR e ver o CI.
2. Atualizar um servidor de teste. As migrações vão até a 0171.
3. Baixar a cópia de emergência e conferir com `patchd-server bios check` e a chave que está no cofre.
4. Trocar à mão a senha de um computador de cada modelo.
5. Ligar a troca por prazo com o limite em 10 por dia e olhar a página *Rotação das senhas* na primeira semana.
6. Só depois, ligar o padrão automático, um objetivo por vez.

Continuam esperando vocês, dos dias anteriores: o ensaio do provisionamento e da ISO na bancada, os PRs #241, #258 e #267, a wiki, o certificado com a infra, o coletor do SIEM,
a proteção do `main` e as branches de teste a apagar.
