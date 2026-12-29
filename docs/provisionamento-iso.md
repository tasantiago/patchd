# Instalar pela ISO, escolhendo a sequência

Uma ISO só, para todos os computadores. O técnico liga o computador por ela, a tela mostra um código, ele escreve o código no painel, escolhe a sequência e o disco, e a
instalação segue sozinha: a imagem de vocês (`.wim`) vem da pasta de rede do prédio, com os drivers do modelo, o nome, a conta, o domínio e o agente. É a ideia da *task
sequence* do Ivanti e do SCCM, dentro do [provisionamento](provisionamento.md) que já existe. Não mexe no DHCP.

**Ainda não foi testado com uma ISO de verdade.** Leia [o que foi conferido e o que não foi](#o-que-foi-conferido-e-o-que-não-foi) antes de levar à bancada.

## Preparar, uma vez

Só o administrador, em **Provisionamento › ISO › Ajustes da ISO**. Antes, o servidor precisa de:

- um endereço público em `https` ([operacao.md](operacao.md));
- a chave mestra das integrações (`PATCHD_INTEGRATIONS_KEY_FILE`), a mesma do Telegram: ela fecha a senha da pasta no banco;
- a imagem cadastrada em **Imagens**, como *A nossa, já personalizada (.wim)*. Como capturar está em [A imagem de vocês](provisionamento.md#a-imagem-de-vocês-wim).

### 1. A pasta de imagens

Uma por prédio, com os mesmos nomes dentro:

```
\\servidor.exemplo.local\imagens
   win11\padrao.wim
   drivers\Fabricante\Modelo\   (opcional: os .inf dos drivers daquele modelo)
```

**Crie uma conta só para isto**, que só leia esta pasta e não entre em mais nada. O computador recebe a senha dela para abrir a pasta, e quem está na frente dele, com
conhecimento, consegue vê-la. Não use a conta de uma pessoa nem uma de administrador.

Em **Redes**, escreva as do prédio (`192.0.2.0/24`): o computador dessas redes já vem com a pasta marcada. Quem instala ainda pode trocar.

A pasta de drivers usa o fabricante e o modelo como o próprio computador os diz, só com letras sem acento, números, espaço, ponto, hífen e sublinhado. Se a pasta não existir, a
tela dele mostra o nome que procurou, e a instalação segue sem eles.

### 2. A sequência

O nome que o técnico vai ver, a imagem, o arquivo `.wim`, se põe os drivers do modelo e os programas do setor (os grupos da [Padronização](padronizacao.md)). Os passos e
a ordem são sempre estes, e não há campo para escrever um comando:

1. conferir o disco, a pasta, o arquivo e o número da imagem;
2. pedir ao servidor a permissão de apagar, que vale uma vez;
3. preparar o disco (partida, Windows e recuperação) e aplicar a imagem;
4. pôr os drivers do modelo, as respostas da ficha e o agente;
5. preparar a partida e reiniciar;
6. já no Windows, o agente se registra, e instala os programas do setor.

### 3. Montar a ISO

O patchd não distribui o ambiente que ela usa (o Windows PE), que é da Microsoft. Vocês a montam, num Windows de vocês:

1. Instale o [Windows ADK](https://learn.microsoft.com/windows-hardware/get-started/adk-install) e o complemento do Windows PE, da mesma versão, com a correção mais nova dele.
2. **Baixar os arquivos da ISO (.zip)** e extraia num caminho curto, como `C:\iso`.
3. Se a placa de rede ou o disco de algum modelo não aparecer, ponha o driver dele (Windows PE, 64 bits) na pasta `drivers`.
4. Abra como administrador o *Ambiente de Ferramentas de Implantação e Imagens* e rode `C:\iso\monta-iso.cmd`. Sai o `patchd.iso`.

`monta-iso.cmd 2023` monta a que é assinada com o certificado novo do Secure Boot, para o computador que já recusa o de 2011 ([certificados](bios-certificados.md)). Ela pede um
ADK 10.1.26100.2454 ou mais novo.

O roteiro não apaga nada: se a pasta de trabalho (`C:\patchd-iso`) ou o `patchd.iso` já existem, ele para e diz.

Refaça a ISO quando mudar o endereço ou o certificado do servidor, ou quando faltar um driver. Mudar a imagem ou a sequência **não** pede outra.

## Instalar um computador

1. Ligue-o pela ISO, com o cabo de rede. Nada é apagado ao ligar. A tela mostra um código, como `KTRM-7W4C`.
2. No painel, **Provisionamento › ISO**, escreva o código. A tela do computador mostra que você está escolhendo.
3. Se ele ainda não tem ficha, escolha a sequência, o nome, o tombo e o setor. Se já tem, ela aparece, achada pelo número de série.
4. Leia as conferências, as mesmas de [autorizar a formatação](provisionamento.md#3-autorizar-a-formatação). Escolha o disco e escreva o tombo (ou a série) do equipamento.
5. **Apagar o disco e instalar**. A página mostra a conta local e a senha dela, uma vez, para quem mandou. Anote.
6. Quando ele pedir, tire o pen drive.

**Quem já pode autorizar uma formatação faz tudo na hora**, como no Ivanti: a autorização é registrada junto, no nome dela. Quem não pode precisa que a ficha esteja
autorizada; o computador espera na tela até lá.

## Quando não dá certo

A tela do computador sempre diz se o disco já tinha sido tocado: **NADA FOI APAGADO**, ou **O DISCO JÁ FOI APAGADO**. O motivo vai também para a ficha.

| Na tela | O que fazer |
|---|---|
| *Procurando o servidor* | O cabo, o driver da placa de rede (ponha na ISO), ou o relógio da placa-mãe, que ele mostra: com a data errada, o certificado não vale |
| *A pasta não abriu* | A conta ou a senha nos ajustes, ou a permissão de leitura. Do prédio, a rede precisa alcançar o servidor de arquivos |
| *Falta o arquivo* | O caminho do `.wim` na sequência, ou a cópia que falta naquele prédio |
| *Os discos não são os que o painel mostrou* | Alguém trocou ou tirou um disco. Religue e comece de novo |
| *O servidor não deixou apagar* | A autorização foi desfeita, venceu ou já foi usada. Veja a ficha |
| No painel, *nenhum computador está com esse código* | O código muda a cada vez que o computador liga, e quando o servidor é reiniciado. Escreva o que está na tela agora |
| No painel, *só entra em UEFI* | Na configuração da placa, tire o modo antigo (CSM ou Legacy) |
| Nenhum disco aparece | VMD, RST ou RAID na placa: mude para AHCI ou NVMe, ou ponha o driver na ISO |

Se faltar luz no meio, religue pela ISO: o código novo leva à mesma ficha. Outros casos: [recuperação](provisionamento-recuperacao.md).

## A segurança

- **A ISO não tem segredo**: só o endereço e o certificado do servidor. Perder o pen drive não é um incidente.
- **A rede não prova quem é o computador, o código prova.** Quem finge ser um computador recebe um código e mais nada. A senha da pasta, o token do agente e as respostas só
  saem depois que alguém com conta escreve, no painel, o código que está vendo na tela, e só para aquele computador. **Nunca escreva um código que alguém passou por telefone.**
- O código dura duas horas, ou dois minutos depois de o computador ser desligado. Outra pessoa não entra na escolha de quem o escreveu, a não ser escrevendo-o também.
- Só o disco confirmado pode ser apagado, uma vez. O servidor confere o modelo, a série e o tamanho dele de novo, na hora.
- O programa da ISO só recebe **dados** do servidor. O que ele faz com o disco está todo no `inicio.ps1`, às claras, dentro do pacote.
- A senha da pasta fica cifrada, presa ao caminho e à conta: trocar um dos dois pede a senha de novo. Ela não aparece no painel, no registro nem na tela do computador.
- No Histórico de alterações: `provisionamento.iso` (quem mandou, qual disco), `provisionamento.iso-sequencia` e `provisionamento.iso-pasta`.

Sobre os antivírus, ver [antivirus.md](antivirus.md#para-a-equipe-de-segurança).

## O que foi conferido, e o que não foi

**Conferido em 29/12/2026, em teste automático:** o painel, as permissões e o banco; e o `inicio.ps1` de verdade, no PowerShell 7 para Linux, conversando com o servidor de verdade, do
código ao fim, inclusive sem o arquivo, com a pasta fechada, com o disco trocado e com a cópia que falha no meio (`TestISOProgramaDeVerdade`). Nesse teste, o `diskpart`, o DISM, o `bcdboot` e os
discos são **de mentira**: ele prova a conversa e a ordem dos passos.

**Não conferido:** o `monta-iso.cmd`, que nunca rodou num ADK; a ISO ligando um computador ou uma máquina virtual; o PowerShell 5.1 do Windows PE; e uma instalação inteira por
este caminho. As partições e a ordem são as do [pen drive da imagem de vocês](provisionamento.md#a-imagem-de-vocês-wim), que foi até o fim numa máquina virtual.

**Faça nesta ordem:** monte a ISO, instale uma máquina virtual em UEFI com um disco vazio, depois um computador da bancada sem nada a perder, um de cada modelo.

## O que ficou para depois

- **Linux** pela ISO: precisa de outra. Hoje, o [pen drive do Linux](provisionamento.md#4-o-pen-drive-de-instalação).
- Computadores ARM.
- Sequências com passos à escolha, e uma pessoa mandar instalar em vários de uma vez.
