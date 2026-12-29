# Provisionamento de computadores

Formatar um computador envolve muita coisa que hoje mora na cabeça de quem faz: qual imagem ele leva, com que nome volta para a rede, para qual
setor vai, se alguém já guardou os arquivos. **Gerenciar › Provisionamento** põe isso numa **ficha** por computador, que vai do pedido à entrega.

**O patchd não apaga disco nenhum, nem à distância nem sozinho.** Quem formata é o técnico, na frente do computador, com o instalador do Windows
ou do Linux, ou com a ferramenta que vocês já usam (Clonezilla, FOG, WDS). O patchd diz o que instalar e para onde vai, e guarda a história.

Para começar a usar, leia primeiro [o passo a passo](provisionamento-passo-a-passo.md). Esta página tem os detalhes.

## A tela

A página inicial responde a duas perguntas: **onde está cada computador** e **o que fazer com ele agora**.

- Para **preparar um computador**, escreva o tombo, a série ou o nome na busca. Também é possível usar o leitor de código de barras da bancada.
- Escolha uma das **quatro etapas** para filtrar a fila. As cores acompanham as colunas da **Bancada**. Use **Ver todos** para limpar o filtro.
- A barra acima da lista reúne as ações disponíveis para sua conta. Ao filtrar, ficam apenas as ações da etapa selecionada.
- **Em andamento** mostra o caminho de cada computador em cinco traços, o destino e o próximo passo. Os avisos aparecem primeiro.
- **A ficha** de cada computador tem o caminho inteiro no alto, com quem fez e quando, e **um cartão só, com o que fazer agora**: ele começa dizendo de quem é a vez
  (a sua, a do técnico, a de quem autoriza, a de quem entrega, ou só esperar). O resumo e a história ficam ao lado; cancelar, desfazer a autorização e apontar o
  computador à mão ficam em *Se algo mudou*. Os passos do roteiro que são para depois da volta aparecem recolhidos até ele voltar.
- As abas de cima são as mesmas em todo o módulo: *Computadores*, *Bancada*, *Histórico*, *Imagens* e *Roteiro da casa*.

## 1. As imagens

**Provisionamento › Imagens** é a lista do que vocês usam para instalar: a ISO do Windows, a do Ubuntu, a imagem pronta do
Clonezilla. Todos podem consultar as imagens. O administrador pode cadastrar uma imagem ou selecionar **Editar** no cartão dela.

| Campo | Para quê |
|---|---|
| **Nome** | Como ela aparece para escolher na ficha. Não se repete |
| **Instalador** | De que família é: Windows, Ubuntu, Fedora e RHEL, Debian. *Outra ferramenta* serve para o que já tem o próprio jeito de instalar, e aí o sistema é escolhido à parte. A tela só mostra os campos que servem para ele |
| **Sistema** | Qual é, na lista: Windows 11, Ubuntu Desktop, Debian, Rocky... Precisa combinar com o instalador, e a tela recusa o que não funciona (veja abaixo) |
| **Versão** e **Edição** | "25H2", "Windows 11 Pro" |
| **Onde está o arquivo** | O caminho na rede, o endereço ou a gaveta do pen drive. O arquivo não é enviado ao patchd |
| **SHA-256** | Opcional: para o técnico conferir que o arquivo é o certo |
| **O que a mídia diz** | Opcional: o patchd confere o cadastro contra ela, e recusa o que ela não tem (veja abaixo) |
| **Observações** | O que ela já traz e o que falta fazer depois. Nada de senhas |
| **Idioma da mídia**, **Teclado** e **Conta local** | O que o [pen drive de instalação](#4-o-pen-drive-de-instalação) responde ao instalador |
| **Espelho da casa** | Só no Linux: de onde vêm os pacotes (veja abaixo) |
| **Ativação por volume** | Só no Windows: a chave pública da edição, para quem ativa por KMS ou pelo Active Directory |

### O sistema e o instalador combinam

Cada instalador lê um arquivo de resposta diferente. O Ubuntu não lê o do Debian, e o Mint não lê nenhum dos dois. Antes isso só aparecia na bancada; agora o
cadastro recusa a combinação, e diz qual seria a certa:

| Sistema | Instalador | Desde a versão |
|---|---|---|
| Windows 10, 11 e Server | Windows | — |
| Ubuntu Desktop | Ubuntu | 23.04 (antes, a mídia da área de trabalho trazia outro instalador) |
| Ubuntu Server | Ubuntu | 20.04 |
| Debian | Debian | 11 |
| Fedora | Fedora e RHEL | 38 |
| RHEL, Rocky, Alma, Oracle | Fedora e RHEL | 8 |
| CentOS Stream | Fedora e RHEL | 9 |
| Mint, Zorin, Pop!_OS, openSUSE e outros | *Outra ferramenta* | O patchd acompanha a ficha, e não gera o pen drive |

As imagens cadastradas antes ganham o sistema pelo nome, na próxima vez que forem gravadas; se o nome não disser, a tela pergunta.

**Experimental ou provada.** A imagem é *experimental* até um computador ser entregue com a revisão dela que está valendo. Ao lado dela aparece quantos já foram. A
ficha e a tela de autorizar vários lembram de começar por um. É um aviso, e não impede: quem decide é a pessoa.

### Conferir contra a mídia

Uma edição escrita errada, ou um número que não existe no `.wim`, só apareceria na bancada, com o disco já apagado. O patchd não recebe a ISO, que tem vários GB: ele lê
**o que a própria mídia diz**, colado no cadastro.

| Mídia | O que colar |
|---|---|
| Windows | A saída de `dism /Get-ImageInfo /ImageFile:D:\sources\install.wim`, com a ISO aberta em D:. Com `/Index:6` no fim, colada embaixo, vem também a arquitetura e a versão |
| Ubuntu, Debian | O conteúdo do arquivo `.disk/info`, de dentro da ISO |
| Fedora, RHEL, Rocky, Alma | O conteúdo do `.treeinfo`, de dentro da ISO |

- **Recusa** a edição ou o número que a mídia não tem, dizendo quais tem; outra arquitetura; outra versão; outro sistema.
- **Preenche** o que ficou em branco: a versão, o sistema do Linux, e a edição quando há uma só.
- Depois de lida, a edição e o número se escolhem pelo nome.
- Colar ou tirar o texto não cria revisão: ele confere o cadastro, e não muda o que se instala. Trocou de mídia, cole o da nova.

### O espelho dos pacotes (Linux)

Em branco, os pacotes vêm da mídia e do servidor da distribuição. Quem tem um espelho escreve o endereço, e ele vale na instalação; no Ubuntu e no Debian, continua no
sistema instalado.

| Instalador | Que pasta | Endereço |
|---|---|---|
| Ubuntu, Debian | A que tem `dists` e `pool` | `http://` ou `https://`: o APT confere a assinatura do arquivo da distribuição, venha de onde vier |
| Fedora, RHEL, Rocky, Alma | A que tem o arquivo `.treeinfo` | Só `https://`: o instalador deles não confere a assinatura dos pacotes, e por `http` qualquer um no caminho poderia trocá-los |

- **Se o espelho não responde, nada é apagado.** No Fedora e no RHEL, o pen drive confere antes do disco, avisa na tela e conta à ficha. No Ubuntu, a instalação para, em
  vez de instalar só o que há na mídia sem dizer. No Debian, o instalador pergunta, também antes do disco.
- **Nenhuma conferência é desligada.** No Fedora e no RHEL, o certificado do espelho pode ser da CA interna, a mesma do patchd: ela se junta às do instalador. No
  Ubuntu e no Debian ela não é conhecida nessa hora: use `http`, ou um certificado público.
- Usuário e senha não entram no endereço.
- **O RHEL instalado precisa da assinatura da Red Hat para se atualizar depois.** O patchd não faz esse registro: a chave dele é um segredo que o pen drive não deve levar.

### A imagem de vocês (.wim)

Quem já tem um Windows **personalizado e capturado** usa o próprio arquivo: no cadastro, em *Que imagem*, escolha *A nossa, já personalizada (.wim)*. O pen drive é o
oficial da Microsoft com o `install.wim` trocado, e a ficha faz o resto: confere o computador, dá o nome, a conta, o domínio e o agente.

- **O número da imagem dentro do `.wim`** diz qual instalar. É 1 quando há uma só; `dism /Get-ImageInfo /ImageFile:install.wim` mostra. O nome que a captura recebeu
  não importa.
- **A edição** continua sendo a do Windows (*Windows 11 Pro*): serve para a chave de volume e para a conferência da entrega.
- **Trabalhe sem internet no computador de referência.** Conectado, o Windows se atualiza sozinho no meio: a loja faz o sysprep recusar, e o Edge recém-atualizado faz a
  captura parar com *Erro 6: o identificador é inválido*.
- **Rode `reagentc /disable` antes de generalizar.** O Windows em uso guarda o ambiente de recuperação (`Winre.wim`) numa partição à parte, que a captura não leva. O
  comando o devolve para dentro da imagem, e a ficha o põe na partição dele em cada computador. Sem isso, o Windows funciona, mas sem o *Restaurar o PC*.
- **Generalize antes de capturar** (`sysprep /generalize /oobe /shutdown`). Sem isso, todos saem com a mesma identidade, e a ficha avisa que a imagem é clonada.
- **Não ponha o agente do patchd na imagem**, nem o computador de referência no domínio. Se o agente for junto por engano, a ficha tira a identidade dele antes de pôr a do
  computador.
- **Mais de 4 GB** não cabem num arquivo do pen drive, que é FAT32: o LEIA-ME do pacote dá o comando que divide o `.wim` em partes. Ele as acha sozinho.
- A mídia da Microsoft tem de ser da mesma versão da imagem, ou mais nova.

**Quem põe a imagem no disco é o DISM, e não o instalador.** O instalador que vem com o Windows 11 desde a versão 24H2 copia uma imagem capturada e desiste depois, com *A
instalação do Windows 11 falhou*, sem dizer por quê. O registro dele diz: a imagem capturada já traz o
`Windows\Panther\unattend-original.xml` do computador de referência, e ele não aceita que o arquivo exista (erro `0x80070050`). Por isso a ficha segue o caminho que a
Microsoft documenta para esse caso, com os programas que já estão na mídia dela: o `aplica.cmd` prepara o disco (partida, Windows e recuperação), aplica a imagem, deixa lá as respostas da ficha e reinicia. Muda para o técnico:

- **O disco escolhido é apagado inteiro.** Em *O técnico escolhe na tela*, a caixa mostra o modelo e o tamanho de cada disco, e confirma antes. Uma partição só, não dá.
- **Só em UEFI**, como o Windows 11 exige.
- Nada é apagado antes de a imagem abrir: sem o arquivo, ou com o número errado, ele para e diz.
- Se algo falhar depois, a tela diz em que ponto, e o registro fica no pen drive, em `patchd\dism.log`.
- **A janela do instalador pode ficar em branco na frente do aviso** enquanto a imagem é copiada. É assim mesmo: não a feche. O computador reinicia sozinho.

**Conferido em 29/12/2026, numa máquina virtual**: um Windows 11 Pro 25H2 com um programa a mais, generalizado, capturado com o DISM (7 GB) e dividido em dois arquivos no
pen drive. Do pen drive ao computador registrado, com o nome da ficha: 16 minutos. O programa veio junto, e não sobrou no disco nem a senha da ficha nem a do computador de
referência. Com o agente dentro da imagem, por engano, a ficha tirou a identidade dele antes de pôr a nova. Num computador de verdade, ainda não.

**Cada mudança cria uma revisão.** Alterar o que se instala (a edição, a conta, o domínio, onde está o arquivo) não troca o que já foi autorizado: a ficha guarda a revisão
que a pessoa autorizou, e o pen drive sai dela, mesmo que a imagem mude depois. A ficha avisa quando há uma mais nova; para usá-la, desfaça a autorização e autorize de novo.
Quem estava lendo a ficha para autorizar bem na hora da mudança é avisado para ler outra vez. Na página da imagem, **Revisões** mostra quem mudou o quê, e *Usar esta de
novo* volta a uma anterior, para as próximas fichas. Mudar as observações, ou tirar de uso, não cria revisão.

A imagem que deixou de ser usada não se apaga: desmarque **Em uso**. Ela some das escolhas e continua nas fichas antigas.

## 2. Preparar um computador

Em **Provisionamento**, escreva o **tombo**, o **número de série** ou o **nome**. O patchd procura no parque e no patrimônio, e preenche o que já
sabe: a série, o setor, a sala, o prédio, quem usa.

- **A imagem** vem sugerida: a última que aquele setor recebeu; se o setor nunca recebeu nenhuma, a mais usada do sistema que o computador tem.
- **Sem o patrimônio importado**, o tombo que está no nome do computador também serve para achá-lo: 41200 encontra o `PC-041200`.
- **O nome na rede** também: o computador do parque fica com o que já tem; o novo ganha um no costume da casa. Se o parque é `PC-041200`,
  `PC-041201`…, o tombo 50300 vira `PC-050300`. Tudo pode ser trocado antes de gravar.
- **Já tem ficha aberta?** A busca leva a ela. Um computador só está numa ficha aberta por vez, e um nome não vai para dois ao mesmo tempo.
- **O computador novo**, que não está em lugar nenhum, entra com o tombo e a série da etiqueta.
- **Combinam vários?** Eles aparecem em ordem, com a série e o lugar: clique em *É este*.

- **Os programas do setor** são os grupos da [Padronização](padronizacao.md): a ficha começa com os que o computador já tinha, ou com os da última ficha do
  setor. Quando ele volta, com um registro novo, entra neles, e o agente instala o que eles pedem.

A **série** é o que faz o patchd reconhecer o computador depois de formatado, porque é o que não muda. Há fabricantes que gravam ali um texto igual
em todos ("Default string", "To be filled by O.E.M."): esse não serve, e o patchd avisa. Sem a série, o nome na rede precisa ter o tombo.

Se o computador já está em uso, a ficha lembra da folha [Antes de formatar](antes-de-formatar.md): o que só existe nele e se perderia.

### Trocar um computador por outro

O caso mais comum não é formatar: é o computador novo que vai para o lugar do antigo. Comece pelo antigo, em **Preparar a troca** (na página dele, em
Diagnóstico, ou no [plano de renovação](renovacao.md)), e diga qual é o novo. Ou, numa ficha qualquer, abra *Troca, chamado e motivo* e preencha *No lugar de qual computador*.

- **O destino vem do antigo**: o setor, a sala, o prédio, quem usa e os programas do setor. O patrimônio ainda diz que o novo está no depósito, e isso não atrapalha.
- **A entrega compara os dois**: os programas que o antigo tinha e o novo não tem, e as impressoras e pastas de rede para refazer.
- **O antigo tem um destino**: ao entregar, diga se ele foi recolhido, se falta recolher ou se continua em uso de propósito. Fica no relatório e na Linha do tempo dele.
- **Trocados, e ainda em uso**: se o antigo continua ligado na rede um dia depois da entrega, ele aparece na página do Provisionamento, com quem o usa, por 90 dias.
  *Preparar para outra pessoa* abre a ficha dele e o tira da lista.

Um computador só é trocado por uma ficha aberta de cada vez.

### Vários de uma vez

Em **Preparar vários**, cole até 200 linhas com os títulos das colunas (Tombo, Série, Nome, Setor, Sala, Prédio, Pessoa, Chamado, Imagem e Antigo, em qualquer ordem)
ou escreva um computador por linha. Basta informar o tombo, a série ou o nome. O PatchD completa o que encontrar no parque e no patrimônio.
Em **Dados em comum**, defina os valores compartilhados. Selecione **Conferir lista** para revisar os avisos antes de abrir as fichas válidas.

**Autorizar vários**, do administrador, libera juntos os computadores **sem aviso nenhum** (os novos, em geral): marque, e escreva quantos marcou. O que tem
algum aviso continua sendo autorizado um a um, na página dele, depois de lido.

**Etiquetas** imprime a etiqueta de cada computador com ficha aberta: na bancada, a câmera do celular abre a ficha, com o que falta nele
([etiquetas.md](etiquetas.md)).

### O roteiro da casa e o termo

Pôr no domínio, entrar com a pessoa, instalar o certificado digital, ligar a impressora do andar: cada lugar tem os seus passos, e sempre alguém esquece um. Em
**Provisionamento › Roteiro da casa**, o administrador escreve os passos, um por linha:

- **Antes de formatar**: o que falta marcar aparece como aviso na hora de autorizar. Só para o computador que já está no parque: o novo não tem o que guardar.
- **Depois que ele voltar**: o que falta aparece na conferência da entrega.

Comece com `Windows:` ou `Linux:` o passo que só vale para um deles. Na ficha, quem faz marca, e fica escrito quem foi e quando. O relatório de entrega leva o
roteiro como ele estava.

O **termo de responsabilidade** é o texto que a pessoa assina ao receber. Ele sai no relatório, acima das assinaturas, com os campos preenchidos: `{pessoa}`,
`{computador}`, `{modelo}`, `{tombo}`, `{serie}`, `{setor}`, `{sala}`, `{predio}`, `{sistema}`, `{data}` e `{ficha}`. O campo que a ficha não tiver sai como uma
linha, para preencher à mão.

## 3. Autorizar a formatação

Formatar não tem volta. Por isso a ficha nasce como **falta autorizar**, e mostra o que o patchd sabe do computador antes de alguém apagar o disco:

| Conferência | O que ela pega |
|---|---|
| **Caso aberto** | O computador marcado como roubado, perdido ou não localizado. Este **não deixa autorizar**: encerre o caso antes |
| **Antes de formatar** | Ninguém leu o que só existe nele, a leitura tem mais de 7 dias, ou há arquivos que se perderiam |
| **Em uso agora** | Alguém está com a sessão aberta neste momento, e quem |
| **Servidor** | O Windows Server, ou o Linux sem área de trabalho conhecida |
| **Tombo e série não batem** | A série é de outro computador do parque: digitação errada, ou plaqueta trocada |
| **Número de série** | Mais de um computador do parque com a mesma série, ou a série da ficha é a de outro: é ele que seria apagado |
| **Nome na rede** | Já há outro computador com o nome escolhido |
| **Roteiro da casa** | Falta marcar um passo de *Antes de formatar* |
| **Imagem** | Ela saiu de uso depois que a ficha foi feita |

Quem autoriza escreve o **tombo** (ou a série) do computador, diz por quantos dias vale (1, 3, 7 ou 15) e, se houver avisos, marca que leu. O que foi
avisado fica na história da ficha. Se alguém mudar a ficha enquanto a pessoa lê, a autorização não vale: ela leu outra coisa.

Autorizada, a ficha diz **pode formatar**, até quando, e o que o técnico faz na frente do computador. Ela não pode mais ser alterada; para isso,
**Desfazer a autorização**. Se o prazo passar sem o computador dar sinal, a autorização vence sozinha e a ficha volta a pedir outra.

**Quem autoriza** é o administrador. Em Configuração › Parâmetros › Provisionamento, *Quem autoriza formatar um computador* deixa também o atendimento
(`PATCHD_PROVISION_N1=1`, desligado de fábrica).

A autorização é um combinado entre pessoas: o patchd não tem como impedir que alguém formate um computador com um pen drive. Ela serve para que a
pessoa certa saiba, antes, e para que fique escrito.

## 4. O pen drive de instalação

Para instalar a imagem de vocês escolhendo a sequência no painel, com uma ISO só e a imagem vindo da rede, veja [Instalar pela ISO](provisionamento-iso.md).

Com a formatação autorizada, a ficha mostra os passos na ordem: conferir o equipamento, **Baixar os arquivos (.zip)**, pôr no pen drive e ligar o computador por ele. O patchd **não distribui o Windows nem o Linux**: o pacote tem só o que se põe
ao lado da mídia oficial, para o instalador não perguntar nada e o computador voltar já com o agente.

| Imagem | A resposta | Onde pôr os arquivos |
|---|---|---|
| **Windows** 10 e 11 | `autounattend.xml` | Na raiz do pen drive oficial, o que a ferramenta da Microsoft faz |
| **Ubuntu** | `user-data` (autoinstall) | Num **segundo pen drive** em FAT32, com o rótulo **CIDATA**. O instalador pergunta *Continue with autoinstall?*: responda `yes` |
| **Fedora, RHEL, Rocky, Alma, Oracle** | `ks.cfg` (kickstart) | Num **segundo pen drive** em FAT32, com o rótulo **OEMDRV**. Serve a ISO de DVD ou a de rede; a *Live* não lê respostas |
| **Debian** | `preseed.cfg` e o menu | Na raiz do pen drive do Debian gravado em FAT32 (o modo *ISO* do Rufus), em UEFI |

O pen drive é **de um computador só**. A pasta `patchd` leva a conferência, o agente com o **token desta ficha** e um `LEIA-ME.txt` com o passo a passo e a
senha da conta local. Se a série não for a da ficha, a instalação **para antes de tocar no disco** e avisa na tela. Sem a série na ficha não há conferência.

**O disco.** De costume, *o técnico escolhe na tela* em que disco e partição instalar. *Apagar o disco interno inteiro, sem perguntar* pede o tombo escrito
outra vez, só existe para a ficha que tem a série, e só vale para o computador de **um disco só**: com dois, a instalação para e avisa.
No Windows, também para se o computador ligou no modo antigo (BIOS ou *Legacy*): as partições são as do UEFI.

**Nenhum disco aparece.** Nos computadores com o disco atrás do Intel VMD ou RST, o instalador do Windows não o enxerga sem o driver do fabricante: a conferência
para e diz isso. Há dois caminhos:

1. Na configuração da placa, mudar VMD, RST ou RAID para **AHCI** (ou NVMe). É o mais simples.
2. Baixar o driver no site do fabricante, extrair, e pôr a pasta dele dentro de uma pasta chamada **`$WinPEDriver$`** na raiz do pen drive, com o pacote de **disco
   escolhido na tela**. O instalador da Microsoft lê essa pasta sozinho, e o driver vai também para o Windows instalado. *Apagar sem perguntar* não vale aqui: o disco
   só aparece depois do pen drive, e a conferência se recusa.

O mesmo vale para a placa de rede que o Windows não conhece.

**De volta ao instalador.** O computador que dá a partida pelo pen drive antes do disco volta ao começo quando reinicia no meio da instalação. O pen drive percebe
que já passou por ali e pergunta antes de refazer: responda *Não*, tire o pen drive e ligue de novo.

**A conta local** é a da imagem, com uma senha sorteada para cada ficha. Sem conta na imagem, o instalador pede para criar uma. Se a
[troca automática da senha do administrador local](admin-local.md) está ligada, ela assume dali em diante. No Linux a conta entra no `sudo`, e o `root` fica
sem senha.

**O agente** se instala no fim: no Windows, antes da tela de entrada (o `SetupComplete.cmd`, da Microsoft) ou, se o fabricante o desligou, na primeira entrada
da conta local; no Linux, na primeira partida (`journalctl -u patchd-primeira-partida`). Antes disso o sistema ainda não tem identidade própria.

**A ativação do Windows.** Com *Ativação por volume* marcada, vai a chave de cliente KMS que a Microsoft publica para aquela edição: ela não ativa nada
sozinha, a ativação vem do servidor KMS, do Active Directory ou da licença do próprio computador. Sem ela, vale a
chave gravada na placa pelo fabricante; no computador que não tem uma, o instalador pergunta: *Não tenho a chave do produto*, e depois a edição.

**O token** registra até 3 vezes, para o caso de refazer a instalação, e vence 3 dias depois da autorização. Baixar de novo invalida o anterior; alterar ou
cancelar a ficha e desfazer a autorização também. Ele não aparece na lista de Configuração › Agente. **Guarde o pen drive como uma senha** e apague os arquivos depois
de usar.

### Ver antes: a simulação

**Simular o pen drive**, no alto da ficha, mostra o que ele vai fazer, na ordem, e cada arquivo que vai nele, como o instalador vai ler. Serve para conferir uma imagem
nova sem gastar uma bancada, e para mostrar a quem autoriza o que está autorizando.

- Nada é gerado e nada muda: nem o pen drive que já existe, nem a ficha. O token e a senha que aparecem são de mentira.
- Funciona antes da autorização, e diz se o pen drive pararia, se fosse ligado agora, e por quê.
- As duas abas são os dois jeitos do disco: *o técnico escolhe* e *apagar sem perguntar*.

### Um pen drive para vários

Para uma bancada cheia, em Provisionamento › **Um pen drive para vários** saem num pacote só até 30 computadores com a formatação autorizada e a **mesma imagem**, na mesma revisão.
Cada um acha a própria ficha pelo número de série e recebe o nome, a senha, o token e, se houver, o arquivo do domínio dele. Quem não está na lista para antes
de tocar no disco e mostra a série na tela.

- A ficha precisa ter a **série**. As que não têm ficam de fora, e a página diz quais são.
- *Apagar o disco inteiro, sem perguntar* vale para todos os marcados, e pede que se escreva quantos são.
- No domínio, a página dá as linhas do `djoin` de todos, para rodar de uma vez; escolha os arquivos juntos, e o patchd acha de quem é cada um.
- Um pen drive serve a um computador por vez. Para fazer vários ao mesmo tempo, copie o mesmo pacote para outros.
- **No Windows, não tire o pen drive no primeiro reinício**: é depois dele que o computador recebe o nome, a conta e o agente. Tire na tela de entrada, ou quando a
  ficha disser que o sistema está no disco. Tirado antes, o Windows pergunta tudo, como numa instalação comum, e fica sem o agente: refaça a instalação.
- O pen drive para vários do Windows precisa aceitar gravação: a resposta de cada computador é posta na raiz na hora da instalação dele.
- As senhas das contas locais ficam em `patchd/fichas/<ficha>/patchd/LEIA-ME.txt`.
- Baixar de novo, por esta página ou pela da ficha, invalida o pacote anterior daqueles computadores.

### Entrar no domínio (Windows)

O pen drive põe o computador no domínio **sem levar a senha de ninguém** que possa criar computadores no Active Directory. Quem faz isso é o `djoin`, o
ingresso *offline* da Microsoft:

1. Na imagem, em Provisionamento › **Imagens**, escreva o **domínio** (`exemplo.local`) e, se quiser, a **unidade organizacional**.
2. Na ficha autorizada, o passo de baixar os arquivos tem *Já entrar no domínio*, com o comando pronto. Rode-o num computador do domínio, com a conta de quem pode criar computadores nele:

   ```
   djoin /provision /domain exemplo.local /machine PC-041200 /machineou "OU=Computadores,DC=exemplo,DC=local" /reuse /savefile PC-041200.txt
   ```

3. Escolha o `PC-041200.txt` ali mesmo e baixe o pacote. O patchd confere se ele é daquele computador e daquele domínio, e não guarda cópia.

- O arquivo tem a **senha inicial da conta daquele computador**, e nada mais: guarde-o como o pen drive. Ele sai do pen drive depois de usado, e no fim da
  instalação o computador troca essa senha no controlador. Sem o controlador por perto nessa hora, o Windows a troca sozinho, em até 30 dias.
- O `/reuse` aproveita a conta que já existe com aquele nome, o que é comum ao formatar. Se um **outro** computador ainda usa esse nome, ele sai do domínio.
- Na tela de entrada, a conta local passa a se escrever `.\suporte`: sem o `.\`, o Windows a procura no domínio.
- O arquivo serve **uma vez**: para refazer a instalação, rode o comando de novo e baixe outro pacote.
- Sem rede até o controlador, o computador entra no domínio do mesmo jeito, mas a primeira entrada com uma conta do domínio precisa dele.
- Sem o arquivo, pôr no domínio continua sendo um passo do técnico, e pode ficar no [roteiro da casa](#o-roteiro-da-casa-e-o-termo).
- Na conferência da entrega aparece **Domínio**, com o que o último diagnóstico do computador viu: em qual ele está, e se o controlador o reconhece.

### Acompanhar a instalação

Se a rede já funciona durante a instalação, o pen drive conta ao servidor em que ponto está, e a ficha e a mensagem do canal acompanham:

| Sinal | O que quer dizer |
|---|---|
| **A instalação começou** | É o computador certo, e o disco vai ser usado. A ficha passa a *instalando* |
| **O sistema está no disco** | Falta a primeira partida, em que o agente se instala |
| **Ligado em outro computador** | A série não é a da ficha. Ele parou sem tocar no disco, e a ficha diz qual era a série. Sai uma mensagem nova no canal |
| **Parou antes de tocar no disco** | Era para apagar sem perguntar, e o computador tem mais de um disco, ou nenhum |
| **Ia apagar o computador outra vez, e parou** | O pen drive já apagou este computador uma vez. Veja [Apagar sem perguntar vale uma vez](#apagar-sem-perguntar-vale-uma-vez) |
| **O disco não é o que se esperava, e o pen drive parou** | O modelo ou o tamanho não é o que o patchd conhecia neste computador. Veja [O disco autorizado](#o-disco-autorizado) |

Antes de tocar no disco, o pen drive confere também **se a formatação ainda está autorizada**:

- **pelo relógio do computador**, em todos: vencida há mais de um dia, ele para e avisa;
- **perguntando ao servidor**, no Linux: se a autorização foi desfeita, a ficha foi cancelada ou entregue, ou há um pen drive mais novo dela, ele para. Sem
  resposta, depende de quem escolhe o disco: com **uma pessoa escolhendo na tela**, ele segue, porque a rede de uma sala nova pode não estar pronta; para
  **apagar sem perguntar**, ele avisa na tela, espera e pergunta de novo a cada 10 segundos. O disco fica como estava até o servidor responder.

O instalador do **Windows** ainda não tem rede nessa hora. Por isso, nele, a ficha só sabe da instalação quando o sistema já está no disco, e o computador errado
aparece na tela dele, e não na ficha. No Windows 10 nem esse sinal costuma chegar: a ficha vai direto para *voltou*.

### Quando o instalador para com erro

No Linux, o pen drive conta ao servidor, com as últimas linhas que o instalador escreveu sobre o erro. A ficha, a bancada e o canal dizem *O instalador parou com erro*, e a
ficha mostra o texto. O que fala de senha ou de token fica de fora, no pen drive e outra vez no servidor.

| Instalador | Como ele percebe |
|---|---|
| Ubuntu | `error-commands`, que o próprio instalador chama |
| Fedora, RHEL, Rocky, Alma | `%onerror`, idem |
| Debian | Ele não chama ninguém: um vigia lê no registro que um passo falhou, e avisa se em uns dois minutos ele não se resolver |
| Windows | Ainda não avisa. Depois de 3 horas sem sinal, a ficha pede para alguém olhar; na imagem da casa, o motivo fica em `patchd\dism.log`, no pen drive |

Precisa de rede na hora da falha. **O disco pode estar pela metade.** Resolvido o motivo, o pen drive que apaga sem perguntar se libera na ficha; o outro é só ligar de novo.

**Cancelar a ficha** diz a diferença: se nenhum sinal chegou, o disco ficou como estava, até onde o patchd sabe; se a instalação tinha começado, ele pode estar pela metade.

*Conferido com o `sh` de verdade e com as ferramentas oficiais que leem as respostas (pykickstart, do RHEL 8 ao 10 e no Fedora 42, e o esquema do Ubuntu). Uma instalação que
falha de propósito, numa máquina, ainda não.*

O que fazer em cada caso está em [Quando a instalação não termina](provisionamento-recuperacao.md).

### O pen drive confere a si mesmo

Antes de tocar no disco, o pen drive confere se os arquivos do pacote chegaram inteiros. Uma cópia pela metade, ou uma resposta mudada à mão, para ali e diz qual é o arquivo.

- **No Linux**, pelo conteúdo (SHA-256, na lista `patchd/conferencia.txt`). **No Windows**, pelo tamanho: o instalador dele não traz com que conferir o conteúdo.
- **Quer mudar uma resposta?** Mude a imagem no painel e gere outro pen drive. O arquivo editado no pen drive é recusado.
- A conferência protege do engano. Quem trocasse os arquivos e também a lista passaria por ela: guarde o pen drive.
- A ISO não é conferida por aqui: compare o SHA-256 dela com o do cadastro, ao gravar.

### Apagar sem perguntar vale uma vez

O pen drive esquecido no computador é o caso comum: ele reinicia, liga de novo pelo pen drive, e apagaria o que acabou de ser instalado. Por isso a permissão
para apagar **sem perguntar** é gasta antes de o disco ser tocado, e vale uma vez.

- **No Linux**, quem guarda isso é o servidor. O mesmo pedido, repetido porque a resposta se perdeu, continua valendo: ele vem da mesma partida do computador. Se o
  computador reiniciou, é outra partida, e o pen drive para, avisa na tela e espera. A ficha e o canal dizem *ia apagar o computador outra vez*.
- **No Windows**, sem rede nessa hora, quem guarda é o próprio pen drive (`patchd\inicio.txt`, escrito antes de apagar). Na vez seguinte ele pergunta a quem está
  na frente, com o *Não* já escolhido. Um pen drive protegido contra gravação não apaga sozinho.

O que fazer quando a ficha avisar:

1. **A instalação terminou?** Tire o pen drive e ligue de novo. Nada foi apagado.
2. **Faltou energia no meio, ou é para refazer?** Na ficha, escreva o tombo e use **Liberar para apagar outra vez**. O pen drive que está esperando segue sozinho em
   alguns segundos. Baixar outro pen drive, ou autorizar de novo, também dá uma permissão nova.

Os pen drives baixados antes desta versão continuam como eram: eles não dizem ao servidor que vão apagar sem perguntar. Baixe outro.

### O disco autorizado

Antes de autorizar, a ficha mostra os discos que o patchd conhece no computador (o que o agente informou no último contato, sem os de USB). Eles vão com a
autorização. O pen drive de **apagar sem perguntar** compara o disco que encontrou com eles:

| O disco encontrado | O que acontece |
|---|---|
| É do modelo conhecido, e cabe nele o que havia | Segue |
| Está vazio (sem nada gravado no começo) | Segue: é o disco novo, no lugar do que deu defeito |
| O computador é novo, e não há disco conhecido | Segue |
| É outro, e tem alguma coisa | Para, sem apagar. No Linux, a ficha diz qual é, e alguém o libera escrevendo o tombo; no Windows, o pen drive pergunta a quem está na frente |

- O disco usado fica na história da ficha: modelo, tamanho e o identificador que o fabricante gravou nele.
- Liberar vale para **aquele** disco. Se ele for trocado de novo antes de apagar, o pen drive para outra vez.
- O agente do Linux e o do Mac não informam o modelo. Neles só se percebe um disco menor do que o que havia.
- Com o disco escolhido na tela, quem confere é a pessoa.

## 5. O computador volta

Quando o agente se registra depois da formatação, o patchd reconhece de qual ficha ele é e a põe em **pronto para entregar**, sozinho. Não importa com
que ferramenta ele foi formatado: basta o agente estar na imagem, ou ser instalado depois.

- **Pelo pen drive da ficha**: quem se registra com o token dela é o computador dela.
- **Pela série**, mesmo que ele ainda esteja com o nome provisório do instalador (`WIN-7H2K9QX1P3L`).
- **Sem a série**, pelo tombo no nome, ou pelo nome escolhido na ficha.

Não conta como volta o computador que já estava no parque antes da ficha, nem a mesma instalação que só se registrou outra vez. A série e o nome são o
que o computador declara: servem para acompanhar, e não dão acesso a nada.

A ficha compara o que voltou com o que foi pedido e avisa: o **nome** diferente, o **sistema** trocado, e a **imagem clonada** sem gerar identidade nova
(sysprep no Windows, `/etc/machine-id` no Linux), que confunde dois computadores num só. Se ninguém tinha autorizado, ou se a autorização já tinha
vencido, isso fica escrito na história.

**Deu errado, e o técnico refez a instalação** com o mesmo pen drive? A ficha segue com o registro novo, e o relatório sai dele.

O registro de antes continua no parque, parado. O administrador o incorpora ao novo por um link na própria ficha, e a história do equipamento fica num
lugar só.

**A ficha não percebeu?** Em *O computador já voltou, e a ficha não percebeu?*, diga o nome dele no parque. Acontece quando o fabricante não gravou a série
e o computador ainda está com o nome provisório.

## 6. O relatório de entrega e conformidade

Com o computador de volta, a ficha oferece **Conferir e entregar**. O relatório compara o que foi pedido com o que o computador é agora:

| Item | Conforme quando |
|---|---|
| **Nome na rede** | É o da ficha |
| **Sistema** | É o da imagem: a edição, no Windows; a distribuição e a versão principal, no Linux |
| **Contato com o patchd** | O agente falou nas últimas 24 horas |
| **Atualizações** | Nenhuma correção faltando, nem reinício pendente |
| **Segurança** | Cada defesa fora do lugar é uma linha: cifra do disco, firewall, antivírus ([seguranca-dispositivos.md](seguranca-dispositivos.md)) |
| **Antivírus no Vision One** | O computador aparece no console, onde a integração está ligada |
| **Programas do setor** | O que a [Padronização](padronizacao.md) pede está instalado, onde ela é usada |
| **Roteiro da casa** | Todos os passos de *Depois que ele voltar* estão marcados |
| **Senha do administrador local** | É única e está guardada, onde a troca automática está ligada |

O que falta vem primeiro, e cada item tem o atalho para a página em que se resolve; o que está conforme fica logo abaixo.
O que ainda não dá para saber aparece como *não conferido*, e nunca como conforme.

**Ele tinha antes, e não tem agora** compara os programas com os do computador antes de formatar: a pergunta a fazer a quem vai usar.

Na troca, os dois quadros comparam com o computador antigo.

**Para refazer com a pessoa** lista as impressoras e as pastas de rede que o último diagnóstico viu no computador de antes, e que ainda não estão neste. É o que
ela vai procurar primeiro. Para a lista existir, faça o [diagnóstico](diagnostico.md) antes de formatar.

**Registrar a entrega** pede quem recebeu e confirma o destino. Se algo não está conforme, é preciso marcar que a entrega sai assim mesmo, e isso fica
escrito. O relatório é **guardado como estava** naquela hora: o que o computador virar depois não o muda.

A folha sai no papel (Ctrl+P), com o lugar das assinaturas de quem entregou e de quem recebeu.

## A BIOS

O [padrão da BIOS](bios-config.md) bloqueia a partida por pen drive, e a formatação precisa dela. A ficha cuida das duas pontas, nos computadores em que o patchd lê a BIOS (HP, Dell
e Lenovo de linha corporativa):

1. **Antes de formatar.** Se o computador não inicia por pen drive, o passo *Formatar* avisa e oferece **Liberar o pen drive na BIOS**. Peça antes de ir até ele: o agente grava no
   próximo contato, e vale quando reiniciar.
2. **Na hora.** Não acha a tecla? Se o Windows ainda liga, segure Shift e clique em Reiniciar, na tela de entrada; ou [peça que ele pare na tela da BIOS](bios-config.md#11-abrir-a-bios-sem-procurar-a-tecla).
3. **Está sem senha?** Na ficha autorizada, **Gerar a senha para digitar**: uma senha fácil, com a tecla e o campo daquela marca. O técnico a põe na BIOS, antes ou depois de formatar, e o
   patchd a [troca sozinho pela definitiva](bios-senha.md#15-a-primeira-senha-digitada-na-bancada) quando o computador volta.
4. **Na entrega.** O item **BIOS** confere: a senha está na guarda, o pen drive voltou a ser bloqueado, o computador liga pela rede e volta a ligar depois de faltar luz. **Aplicar o padrão** acerta o que
   faltar de uma vez, e traz a [senha que ficou no registro de antes](bios-senha.md#13-o-computador-formatado).
5. **A versão.** Se a casa exige uma [mínima](bios-versoes.md) daquele modelo, a entrega diz se ele está abaixo.

Só o administrador muda a BIOS; quem atende vê o aviso, e a senha para digitar. Uma casa sem a chave de guarda não é cobrada da senha.

## 7. O histórico de formatações

**Provisionamento › Histórico** junta duas coisas:

- as formatações **com ficha**: a imagem, o que o computador era antes, para onde foi e quem autorizou;
- as **sem ficha**, que ninguém registrou: o mesmo equipamento voltou com outra instalação. Vale também para trás, com o que o parque já sabia.

Dá para procurar por tombo, série, nome, setor ou imagem, escolher o período e baixar a planilha. O computador **formatado três vezes ou mais** aparece em
destaque: formatar pode não estar resolvendo o problema dele. A formatação também entra na Linha do tempo do computador.

*Sem ficha* não é acusação: um computador com dois sistemas (dual boot) e a troca do disco também aparecem assim.

### Que imagem deu certo em que modelo

**Histórico › Que imagem deu certo em que modelo** soma as fichas: quantas instalações deram certo, e em que modelo cada imagem já foi entregue. Escolha o período e o prédio, e baixe a planilha.

- **A taxa** é *entregues ÷ (entregues + as que falharam)*. Falha é a ficha cancelada depois de a instalação começar, sem o computador ter voltado. Canceladas antes disso e em andamento
  aparecem à parte, e sem nenhuma terminada não há taxa.
- **O instalador do Windows não avisa que começou**: a ficha dele que falhou e foi cancelada conta como cancelada.
- **Na autorização**, a imagem que já falhou naquele modelo e nunca foi entregue nele vira aviso, que a pessoa precisa dizer que leu. A que nunca foi vista nele só é dita.

### A bancada

**Provisionamento › Bancada** põe todos os computadores em andamento numa tela só, cada um na coluna do ponto em que está: falta autorizar, pode formatar,
instalando, entregar, e os entregues de hoje. O que precisa de alguém vem primeiro, com o motivo: a autorização que venceu, a instalação há mais de 3
horas sem sinal, o pen drive ligado no computador errado, a ficha esperando há mais de 3 dias. A página se atualiza a cada minuto.

O **Modo TV** é para a tela da oficina: letras que crescem com a tela, até seis computadores por coluna, com quem precisa de alguém à frente, e a hora da última
leitura no canto. Se essa hora parar, a tela deixou de se atualizar.

Embaixo, **Quanto tempo leva**: a mediana dos últimos 90 dias, da ficha à autorização, da autorização à volta e da volta à entrega. É por aí que se vê onde o
trabalho espera.

## 8. Acompanhar pelo Telegram

**No canal**, cada computador tem uma mensagem só, que se atualiza no lugar: falta autorizar, pode formatar até quando, entregue. Quando ele **volta**, sai uma
mensagem nova, porque é a hora de alguém agir. Também sai uma nova se o pen drive foi ligado no computador errado, ou se a
instalação ficou mais de 3 horas sem dar sinal. O botão abre a ficha na conversa privada com o robô. É o aviso `provisionamento`, ligado de fábrica no canal;
quem já escolheu os avisos do canal o marca em Configuração › Parâmetros › Telegram › *Avisos no canal*.

**No robô**:

- `/fichas` lista os computadores em andamento, com o que pede atenção no alto; `/fichas 41200` abre um, pelo tombo, pela série ou pelo nome;
- na que falta autorizar, os avisos das conferências e **Autorizar a formatação**, por 3 dias, com o código do autenticador;
- na autorizada, **Desfazer a autorização**, com o porquê;
- na que voltou, a conferência inteira e **Registrar a entrega**: escreva quem recebeu, e o código. Dá para fazer do lado da mesa da pessoa. O relatório para
  assinar fica na ficha, no painel.

Os limites são os do painel: autorizar é do administrador, e do atendimento só com o parâmetro ligado. O `/maquina` mostra a ficha aberta do computador, e o
relatório da semana, quantos voltaram e quantos foram entregues.

## 9. A ficha

Mostra o computador, o que ele vai ser, a imagem e a **história**: quem abriu, quem mudou o quê, quem autorizou, e quando. **Cancelar** pede o porquê e
libera o computador para outra ficha.

As fichas não entram na limpeza automática do banco: são a memória do que foi feito em cada equipamento.

## Consultar por outro programa

A API responde em JSON, com a sessão do painel, e só consulta: [openapi-provisionamento.json](openapi-provisionamento.json) descreve cada campo, e um teste compara o documento com
as respostas de verdade.

| Endereço | O que diz |
|---|---|
| `/api/v1/provision/platforms` | O que se sabe instalar, e as imagens de cada um, *provada* ou *experimental* |
| `/api/v1/provision/orders` | As fichas abertas (`?todas=sim`, com as encerradas; `desde` e `limite`) |
| `/api/v1/provision/orders/7` | A ficha, com a história |
| `/api/v1/provision/orders/7/preview` | A simulação do pen drive |

Não há endereço que autorize formatar: isso se faz no painel, depois de ver as conferências.

## Quem pode

| | Leitura | Atendimento | Administrador |
|---|---|---|---|
| Ver as fichas e as imagens | sim | sim | sim |
| Abrir, alterar e cancelar uma ficha | não | sim | sim |
| Autorizar a formatação | não | só com o parâmetro ligado | sim |
| Desfazer a autorização; apontar o computador que voltou | não | sim | sim |
| Preparar vários, por planilha | não | sim | sim |
| Autorizar vários de uma vez | não | não | sim |
| Marcar os passos do roteiro | não | sim | sim |
| Escrever o roteiro da casa e o termo | não | não | sim |
| Baixar o pen drive de um computador já autorizado | não | sim | sim |
| Liberar o pen drive para apagar outra vez, com a formatação autorizada | não | sim | sim |
| Registrar a entrega | não | sim | sim |
| Ver o histórico de formatações e baixar a planilha | sim | sim | sim |
| [Instalar pela ISO](provisionamento-iso.md) com a formatação já autorizada | não | sim | sim |
| Instalar pela ISO na hora, sem autorização antes | não | só com o parâmetro ligado | sim |
| Cadastrar as sequências e as pastas da ISO | não | não | sim |
| Cadastrar e alterar imagens | não | não | sim |

Tudo fica no Histórico de alterações: `provisionamento.imagem`, `provisionamento.preparar`, `provisionamento.alterar`,
`provisionamento.autorizar`, `provisionamento.desautorizar`, `provisionamento.pendrive`, `provisionamento.liberar`, `provisionamento.roteiro`,
`provisionamento.passos`, `provisionamento.grupos`, `provisionamento.pronto`, `provisionamento.entregar`, `provisionamento.cancelar`,
`provisionamento.iso`, `provisionamento.iso-sequencia`, `provisionamento.iso-pasta`.
