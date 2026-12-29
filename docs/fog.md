# O que aproveitamos do FOG Project

O [FOG Project](https://fogproject.org/) é um servidor livre de imagens de disco: o computador inicia pela rede, e o servidor grava, aplica e apaga imagens, para um ou para
uma sala inteira. A ideia de olhar para ele veio do pedido de 28/12/2026. Li a [documentação](https://github.com/FOGProject/fog-docs) como estava naquele dia (`95c5a2b`).

Os dois resolvem coisas diferentes. O FOG cuida do disco **antes** de haver um sistema, e pede uma rede preparada para isso. O patchd cuida do computador **depois**, e na
formatação usa a mídia oficial e uma pessoa na frente. Copiei as ideias, não o código.

## O que veio de lá

| Ideia do FOG | Como ficou aqui |
|---|---|
| **Versão mínima do firmware por modelo**: a implantação é recusada abaixo dela | [Versões da BIOS](bios-versoes.md): a mínima por modelo, e o item na entrega. Aqui não recusa: avisa, e quem entrega decide |
| **Modelos de hardware**: o fabricante escreve o próprio nome de vários jeitos | O modelo com um nome só, sem regras para cadastrar ("Hewlett-Packard" e "HP" são o mesmo) |
| **Ler a BIOS** de Lenovo, Dell e HP sem ferramenta do fabricante | O patchd já lia e mudava, pelo Windows. Faltava comparar: [os iguais](bios-config.md#12-deixar-os-iguais-com-a-bios-de-um-computador) e [o que mudou](bios-mudancas.md) |
| **Imagem WIM pelo WinPE e pelo DISM**, em vez do instalador | [A imagem de vocês](provisionamento.md) no pen drive da ficha, pelo mesmo caminho |
| **Iniciar sem achar a tecla nem mexer na ordem de partida** | [Iniciar uma vez pelo pen drive ou pela rede, pedido no painel](bios-inicializacao.md), ou [parar na tela da BIOS](bios-config.md#11-abrir-a-bios-sem-procurar-a-tecla) |
| **Secure Boot ligado durante a implantação**, com o cuidado dos certificados | [Os certificados que venceram em 2026](bios-certificados.md) |
| **BitLocker e TPM depois da imagem**: a de um disco cifrado não abre em outro computador | O passo a passo manda desligar a criptografia antes de capturar |

Já existia aqui, com outro nome: acordar um computador pelo vizinho que está ligado ([wake-on-lan.md](wake-on-lan.md)), inventário, prédios e grupos, instalar programa depois da
formatação, muitos computadores de uma vez.

## O que ficou de fora, e por quê

| | Por quê |
|---|---|
| **Apagar o disco com segurança**, a distância | O patchd não apaga disco de longe. Quem formata está na frente do computador, com a ficha autorizada |
| **Atualizar o firmware sozinho** | Uma gravação interrompida mata a placa. O patchd diz quem está atrasado; quem grava é o Windows Update ou a ferramenta do fabricante |
| **Guardar imagens no servidor** | São dezenas de GB por modelo, com cópia para cada prédio. O `.wim` fica na pasta de vocês |
| **Partida pela rede** | Ver abaixo |

## Instalar sem pen drive: o estudo

É a parte mais atraente do FOG, e a que mais estudei. Há três caminhos. No estudo, nenhum entrou; **o terceiro entrou em 29/12/2026**, de outro jeito, a
pedido: [Instalar pela ISO](provisionamento-iso.md).

**1. Partida pela rede (PXE), como o FOG.** O computador pede um endereço, a rede diz onde está o iniciador (opções 66 e 67 do DHCP), ele baixa o ambiente de instalação e segue.

- Mexe no **DHCP de todas as redes** e nos roteadores entre os prédios. Quem decide isso é a infra, não o patchd.
- O iniciador precisa ser **assinado** para funcionar com o Secure Boot. O FOG usa um assinado pela Microsoft e pede para cadastrar uma chave em cada computador.
- O pior: **a rede não prova quem é o computador**. A resposta da ficha tem a senha da conta local e o token do agente. Hoje ela está num pen drive na mão do técnico. Pela rede,
  bastaria alguém dizer que tem a série de outro.

**2. O agente prepara a instalação de dentro do Windows**, grava o instalador no próprio disco e reinicia nele.

- É formatar de longe, sem ninguém na frente: o que o patchd promete não fazer.
- E mudar a partida para um sistema que está escondido no disco é o que um vírus de resgate faz. O antivírus daria o alarme, com razão.

**3. Um pen drive único, que busca a ficha pela rede.** O técnico digitaria um código que aparece no painel, e a ficha viria pela rede.

- Resolve o problema de quem é o computador, e não depende da infra.
- Mas pede um programa que baixa e executa coisas dentro do pen drive. No computador de quem o grava, o antivírus vê exatamente isso.
- O ganho parecia pequeno: o [pen drive para vários](provisionamento.md) já leva todas as fichas da bancada, e cada computador acha a sua.

O que mudou: o código aparece **na tela do computador**, e é escrito no painel. O programa só recebe dados, e não outro programa para executar. E quem monta a ISO são vocês, com
as ferramentas da Microsoft. O ganho é não preparar pen drive por computador, e escolher na hora.

**O que eu faria se um dia fizer falta**: o primeiro caminho, com a infra. Uma rede só para a bancada, isolada, onde só entra computador para formatar, e o servidor de imagens que
vocês escolherem (o próprio FOG, ou o WDS). O patchd continua com a ficha, a autorização, a BIOS, a entrega e o histórico. O pacote da ficha serve igual: o `autounattend.xml` e
a pasta `patchd` ficam ao lado da mídia, venha ela de onde vier. Isso não foi testado.
