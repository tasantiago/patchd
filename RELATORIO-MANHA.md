# Relatório da manhã: provisionamento de computadores (26 e 27/12/2026)

**O módulo está pronto e no `main`, com os sete itens que você pediu.** Cada computador ganha uma ficha, que vai do pedido à entrega: a imagem, o setor, a
autorização para formatar, a instalação, a conferência e a assinatura de quem recebeu. E fui um passo além: a ficha dá os arquivos do **pen drive**, que instala
o Windows ou o Linux, põe o nome e o agente, e o computador volta sozinho para o painel.

Nada foi instalado em produção, e o `.env` não foi tocado. O patchd **não apaga disco nenhum**: quem formata é o técnico, na frente do computador.

## O que você precisa fazer

1. **Atualizar o servidor.** As migrações 0151 a 0158 rodam sozinhas na partida. O agente não mudou; para o pen drive, basta haver uma versão dele publicada.
2. **Cadastrar as imagens** em Gerenciar › Provisionamento › Imagens de instalação: a ISO do Windows e a do Linux que vocês usam, o idioma e a conta local.
   Se vocês ativam o Windows por KMS ou pelo Active Directory, marque *Ativação por volume*.
3. **Decidir quem autoriza a formatação.** Deixei só o administrador. Para o atendimento também poder, ligue *Quem autoriza formatar um computador* em
   Parâmetros › Provisionamento.
4. **Se você já escolheu os avisos do canal pela tela**, marque *provisionamento* em Parâmetros › Telegram.
5. **Testar com um computador de bancada** antes de levar para um setor. Só provei em máquina virtual.

## Os sete itens

| Você pediu | Onde está |
|---|---|
| Cadastro de imagens Windows e Linux | Imagens de instalação, com a origem, a versão e o SHA-256 |
| Imagem pelo patrimônio ou pela série | Escreva o tombo, a série ou o nome: o patchd preenche o que já sabe e sugere a imagem que aquele setor costuma receber |
| Associação prévia ao setor | Na ficha, com a sala, o prédio, quem vai usar e os programas do setor, que se instalam sozinhos |
| Autorização pelo técnico | Com prazo, e depois de ler os avisos: alguém usando agora, caso de roubo aberto, servidor, arquivos que só existem ali |
| Histórico de formatações | Também as que ninguém registrou, e quem já foi formatado três vezes ou mais |
| Acompanhamento pelo Telegram | Uma mensagem por computador, que se atualiza. Pelo robô dá para autorizar, desfazer e entregar (`/fichas`) |
| Relatório de entrega e conformidade | O pedido contra o que ele é agora, com lugar para as assinaturas. Diz também que programas, impressoras e pastas de rede a pessoa tinha antes |

Além disso: **preparar até 200 computadores por uma planilha**, autorizar vários de uma vez e imprimir a etiqueta da bancada com o QR da ficha.

## O pen drive

- Serve só para o computador da ficha. Em outro, ou com a autorização vencida, a instalação **para antes de tocar no disco** e avisa na tela.
- O disco é escolhido na tela. *Apagar sem perguntar* existe, mas pede o tombo escrito outra vez e só vale para quem tem um disco só.
- Leva uma senha sorteada para a conta local e um token que só registra este computador. **Guarde-o como uma senha**, e apague os arquivos depois de usar.
- O domínio continua sendo um passo do técnico: o pen drive não leva a senha de ninguém.

## Como foi testado

Instalações de verdade, em máquinas virtuais, do pen drive até a ficha dizer *pronto para entregar*:

| Sistema | Resultado |
|---|---|
| Windows 11 Pro 25H2 **em português**, por KMS | 14 minutos, sem perguntas. Entrei com a senha do pen drive até a área de trabalho |
| Windows 10 Enterprise 22H2 **em português** (a versão de avaliação) | 5 minutos, também até a área de trabalho |
| Windows 11 Pro 25H2 em inglês, por KMS | 20 minutos |
| O mesmo, com a chave gravada na placa | 25 minutos. Numa tentativa anterior a máquina virtual congelou em 50%; não se repetiu, e não sei a causa |
| Ubuntu 24.04 e 26.04, Fedora 45, Rocky 10 e Debian 13 | De 6 a 9 minutos. Só o Ubuntu pede um `yes` |

- No computador errado, o disco ficou intocado, no Windows e no Linux. Com a autorização vencida, também no Windows; no Linux, testei só o script que confere,
  e não uma instalação inteira.
- Procurei a senha e o token no disco depois da instalação. No Windows, **o instalador da Microsoft guardava a senha às claras** numa cópia das respostas; o pen
  drive agora a apaga.
- Com 3.500 computadores e 5.000 formatações, cada página e cada lote de 200 leva menos de um segundo.
- 46 testes novos. Cada entrega passou pela verificação completa aqui, com PostgreSQL, e pelo CI no Linux, no Windows e no Mac. Os arquivos do pen drive passam
  pelo ClamAV, pelo YARA e pelo Defender, sem alarme.

## Defeitos que achei relendo, e consertei

- Uma ficha vencida e passada para **outro computador** não derrubava o pen drive do primeiro: ele ainda ouviria que podia formatar.
- A ficha de um computador com a **série de outro** não avisava, e quem seria apagado é o da série.
- O mesmo pen drive em dois computadores fazia a ficha trocar de um para o outro sem parar.
- No Fedora e no RHEL, a entrega nunca ficava conforme.
- No Windows, a conferência lia a série de um lugar diferente do agente, e poderia parar no computador certo.
- A instalação que empaca agora vira aviso no canal, depois de 3 horas sem sinal.

## O que não foi testado de verdade

- **Um computador físico**, e processadores arm64. As máquinas virtuais não têm Wi-Fi, nem o disco que pede um driver à parte.
- **O Apex One.** Se ele acusar o `confere.vbs` do pen drive, [docs/antivirus.md](docs/antivirus.md) diz o que fazer.
- O Alma, o Oracle Linux e o RHEL, que usam o mesmo arquivo do Rocky.

## Escolhas que fiz sozinho

- **O servidor nunca apaga um disco à distância**, nem com autorização. Um erro ali não teria volta.
- **O instalador do Windows não pergunta ao servidor se ainda pode**, porque nessa hora não tem rede: ele confere o prazo pelo relógio, com um dia de folga. O Linux
  pergunta.
- **Não fiz a instalação pela rede (PXE) reconhecida pela série.** A série não é segredo, e quem a soubesse receberia a senha e o token da ficha.
- **Autorizar vários de uma vez é só do administrador**, e só para os computadores sem aviso nenhum.
- Limpei de novo partes antigas do cache de compilação do Go **desta máquina de trabalho**. Nenhum arquivo seu.

## Ficou para você decidir

- O certificado para assinar os executáveis, com a infra.
- Os ramos de teste no GitHub (`inst/sonda`, `inst/sonda-arm`, `av/sonda` e `linux/sonda`), que eu não consigo apagar.
- A sua PR #241 continua aberta, e não mexi nela.

As entregas são as PRs #242 a #250. O guia é [docs/provisionamento.md](docs/provisionamento.md), e o plano, a fase 22 do [PLANO.md](PLANO.md). O relatório anterior passou a
se chamar [RELATORIO-2026-12-25-instalacao.md](RELATORIO-2026-12-25-instalacao.md).
