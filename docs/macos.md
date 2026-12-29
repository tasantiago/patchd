# Macs sem o Apple Business

O patchd cuida dos Macs só com o agente dele. Não é preciso conta na Apple, perfil de configuração nem MDM. O módulo do
[Apple Business](apple-business.md) continua existindo, opcional, para quem já usa o MDM da Apple.

## Pôr um Mac no patchd

1. No painel, em **Configuração › Agente**, crie um token de registro: a validade e para quantos Macs.
2. Na página do token, clique em **Baixar o instalador para Mac (.pkg)**. Ele serve para Intel e Apple Silicon e leva dentro o
   agente, a CA do servidor e o token. **Trate o arquivo como o token**: quem o tem registra um Mac.
3. Instale:

| Como o arquivo chegou ao Mac | Como instalar |
|---|---|
| pen drive ou pasta da rede | dois cliques, e a senha de um administrador do Mac |
| navegador, e-mail ou AirDrop | no Terminal, na pasta do arquivo: `sudo installer -pkg patchd-0.90.0.pkg -target /` |
| a distância, com o Acesso Remoto ligado em Compartilhamento | `scp` do arquivo, e o mesmo comando pelo `ssh` |

O pacote não é assinado na Apple, porque isso exige uma conta paga de desenvolvedor. O macOS não abre com dois cliques o que veio
da internet sem essa assinatura; pelo Terminal, instala.

O macOS avisa que um item em segundo plano foi adicionado: é o agente. Depois do registro, avisa de mais um: a [recuperação](recuperacao.md), que o põe de volta se alguém o parar ou apagar. Quem
desligar o agente em Ajustes do Sistema › Geral › Itens de Início de Sessão e Extensões tira o Mac do patchd: disso a recuperação não cuida.

**Confira no painel** se o Mac apareceu no Inventário. Sem rede na hora, ou com o token vencido, o Instalador diz que deu certo,
porque o agente ficou instalado; o Mac entra sozinho quando alcançar o servidor, ou em até 5 minutos depois que alguém
[renovar o token](registros-recusados.md). Em Configuração › Agente, o painel diz quem ele recusou.

**Falhou?** O Instalador só diz que falhou. O motivo está em `/Library/Logs/patchd-instalacao.log`. Corrija e instale de novo: o Mac
já registrado não gasta outro uso do token.

## Um Mac novo, do zero

Uma vez por Mac, com ele na mesa. Depois disso, a TI faz o resto de longe.

1. **Crie a primeira conta: a de suporte.** No assistente que aparece ao ligar, use o nome curto que está em Parâmetros › Conta de
   suporte dos Macs (`suporte`, por exemplo) e uma senha provisória. A primeira conta é a que abre o disco e autoriza a
   atualização do macOS. Pule a conta Apple. Se ele oferecer o FileVault, recuse: ligado depois, a chave vai para a guarda.
2. **Instale o agente**, como acima. O Mac aparece no painel na hora, e o inventário chega em um ou dois minutos.
3. **Crie a conta da pessoa**, sem direito de administrador, em Ajustes do Sistema › Usuários e Grupos. Criada com a conta de
   suporte aberta, ela também abre o disco.
4. **Saia da conta de suporte.** No painel, na aba Segurança do Mac, escreva a senha provisória e clique em **Cuidar da conta
   suporte neste Mac**. A provisória deixa de valer: a nova é só daquele Mac e fica na [guarda](admin-local.md#nos-macs).
5. **Ligue o FileVault** no mesmo lugar, com **Ligar agora**. A chave de recuperação também vai para a [guarda](filevault.md).
6. **Dê ao agente o Acesso Total ao Disco** ([por quê e como](#o-que-falta-para-cuidar-de-longe)), e confira no painel que nada falta.
7. Entregue o Mac à pessoa.

## O que falta para cuidar de longe

Em **Computadores › Macs**, o quadro *Cuidar de longe* diz quantos Macs a TI já cuida sem precisar ir até eles, e o que falta nos
outros. Cada linha filtra a lista, e o CSV leva a mesma coluna. Na página de um Mac, aba **Segurança**, o mesmo quadro diz como
resolver.

| Falta | Sem isso |
|---|---|
| agente atual | ele não faz tudo o que está aqui |
| [conta de suporte na guarda](admin-local.md#nos-macs) | a TI não entra no Mac, nem liga o FileVault ou atualiza o macOS sem a pessoa |
| conta de suporte que abra o disco | o FileVault e, no Apple Silicon, a atualização do macOS dependem da pessoa |
| [FileVault com a chave na guarda](filevault.md) | quem levar o Mac lê o disco, ou uma senha esquecida leva os arquivos |
| [Acesso Total ao Disco para o agente](#acesso-total-ao-disco) | o macOS pode recusar a troca e a remoção de programas |
| proteções automáticas da Apple | as correções rápidas de segurança não entram sozinhas |
| [soltar o Bloqueio de Ativação](#bloqueio-de-ativação) | se a pessoa sair ou o Mac for apagado, só a senha da Conta Apple dela o libera |
| sair do outro MDM | dois cuidam do mesmo Mac, e um troca a chave do FileVault do outro |

### Acesso Total ao Disco

É a única permissão que o macOS só dá com a mão de alguém, no próprio Mac. Só um MDM a concederia de longe.

1. Abra Ajustes do Sistema › Privacidade e Segurança › **Acesso Total ao Disco**, com um administrador.
2. Se o `patchd-agent` já está na lista, ligue a chave dele. Senão, clique em **+**, tecle ⇧⌘G, digite
   `/usr/local/sbin/patchd-agent` e confirme.
3. O painel mostra no próximo contato.

Sem ela, a atualização do macOS, a conta de suporte, o FileVault, o isolamento da rede e as correções rápidas devem continuar
funcionando: nada disso lê os arquivos das pessoas.

**Pense antes de dar.** A permissão vale para tudo o que o agente roda. Com ela, um comando do Terminal remoto ou um pacote de scripts
da TI também alcança as pastas que o macOS protege: Mail, Mensagens, Documentos. Se a instituição não quer isso, não a conceda:
atualizar ou remover um programa pode falhar, e o resto segue. O meio-termo é ligar o `patchd-agent` só em Privacidade e Segurança ›
**Gerenciamento de Apps**; ele aparece nessa lista depois da primeira recusa.

**A permissão continua depois de o agente se atualizar.** O macOS a guarda pela assinatura do programa, e o `patchd-release sign`
assina o agente do Mac sempre com a mesma identidade. Ela sai da chave de release: não há conta de desenvolvedor na Apple, nem
outra chave para guardar. Para conferir num Mac, a linha tem de ser a que o `sign` escreveu ao publicar:

```bash
codesign -d -r- /usr/local/sbin/patchd-agent
# designated => identifier "patchd-agent" and certificate leaf = H"…"
```

Só é preciso dar a permissão de novo em dois casos: ao sair de um agente anterior a esta assinatura, e ao
[trocar a chave de release](operacao.md#troca-das-chaves-de-jobs-e-de-release-aula-207).

### Bloqueio de Ativação

Quem entra no iCloud com a própria Conta Apple e liga o **Buscar Mac** prende o Mac a ela. Apagado, ele só volta a funcionar com a
senha dessa conta. Com o Apple Business, a TI tira o bloqueio de longe; sem ele, é preciso descobrir **antes** de a pessoa sair. O
quadro diz quais Macs estão presos. Um Mac antigo, sem o chip de segurança da Apple, não tem o bloqueio.

- **Com a pessoa:** Ajustes do Sistema › o nome dela › iCloud › Ver Tudo › **Buscar Mac** › Desativar. O macOS pede a senha da
  Conta Apple.
- **Ela já saiu:** peça que tire o Mac da conta em `icloud.com/find`, de qualquer lugar.
- **Sem ela:** só o suporte da Apple, com a nota fiscal em nome da instituição. Guarde as notas dos Macs.

### Tirar um Mac de outro MDM

O quadro diz em que servidor ele está. Tire o registro **lá**, no MDM antigo: é o caminho que também leva os perfis embora. Se o Mac
foi comprado com registro automático no Apple Business, libere-o também lá, ou ele volta a se registrar quando for apagado.

Enquanto os dois convivem, deixe o FileVault com um só: `PATCHD_FILEVAULT` em *só a pedido*, e sem *Guardar a chave* neste Mac.

## Passar o Mac para outra pessoa

1. **Com quem devolve:** copie o que for dela, tire o [Bloqueio de Ativação](#bloqueio-de-ativação) e a Conta Apple. No painel, a
   linha do bloqueio some no contato seguinte (o agente lê uma vez por hora).
2. Confira na aba Segurança que a senha da conta de suporte está na guarda, e entre com ela.
3. Em Ajustes do Sistema › Geral › **Transferir ou Redefinir**, apague o conteúdo e os ajustes. Vale para os Macs com Apple Silicon
   ou com o chip T2; nos outros, reinstale o macOS pela recuperação. Apagar também tira o agente.
4. Siga [Um Mac novo, do zero](#um-mac-novo-do-zero).
5. O Mac volta ao painel com um registro novo. Para manter a história num só,
   [mescle os dois](operacao.md#mesclar-registros-duplicados-de-um-equipamento).

## Atualizar o macOS

Na página do Mac, aba **Pendências › Atualizações do macOS**: o que a Apple oferece àquele Mac, quantas CVEs de cada
versão já foram aprovadas em [Patch](operacao.md) e o que a segura. O que é aprovado já vai sozinho a cada Mac que precisa
([entrega automática](entrega-automatica.md)); por aqui, marque, escolha quando e peça. Para ir aos poucos, a campanha
**Todas as atualizações do sistema** leva os Macs junto com o Windows e o Linux.

O pedido é uma **encomenda**: o Mac a guarda e cuida dela, mesmo desligando no meio e sem falar com o servidor.

| O quê | Quem faz |
|---|---|
| Safari, ferramentas de linha de comando e o mais que não reinicia | o agente instala na hora |
| Versão nova do macOS, Mac com **Intel** | o agente baixa. Com permissão sua (na janela do prédio, ou marcando a caixa), instala e reinicia se **ninguém** estiver com a sessão aberta. Senão, a pessoa escolhe a hora |
| Versão nova do macOS, **Apple Silicon** com a [conta de suporte](#apple-silicon-sem-ninguém-na-frente) | o mesmo do Intel: quem autoriza é a conta de suporte |
| Versão nova do macOS, **Apple Silicon** sem ela | o agente baixa antes. A pessoa escolhe a hora e digita a senha dela **na janela do próprio macOS** |
| Outra versão principal (do 26 para o 27) | ninguém: o patchd só mostra que existe |

A senha é exigência da Apple: no Apple Silicon, só um *dono do volume* autoriza a atualização, e nem o root nem o
administrador passam por cima disso. Qualquer conta com o *token seguro* serve; não precisa ser administradora. O cartão diz
quais contas daquele Mac podem.

### Apple Silicon sem ninguém na frente

O patchd autoriza pela TI, com a [conta de suporte](admin-local.md#nos-macs) de que ele cuida. Precisa de três coisas: a conta
escolhida em Parâmetros, a senha dela na guarda, e o token seguro (é a conta que abre o disco). Quando o Mac tem as três, o cartão
diz **o patchd autoriza com a conta suporte**, e valem as mesmas escolhas do Intel: marcar a caixa, ou esperar a janela do prédio.
Na campanha com janela, é automático.

- O Mac só instala e reinicia **sem ninguém com a sessão aberta**, na tomada e com espaço. Ninguém perde trabalho.
- A permissão da caixa dura 6 horas. Se a conta de quem usa o Mac não autoriza a atualização, dura até o prazo: a vez da pessoa não
  resolveria nada. Peça a ela que saia da conta no fim do dia e deixe o Mac na tomada; a Central também diz isso.
- A senha vai fechada para aquele Mac. Fica no disco dele, fechada, só enquanto ele pode instalar sozinho, e entra pela entrada do
  comando, nunca nos argumentos. Trocada no meio do caminho, a encomenda segue com a nova.
- Se a conta não servir (sem o token, ou com a senha trocada à mão), a resposta do pedido diz, e a vez passa para a pessoa.
- **Com o FileVault ligado**, o Mac atualizado para na tela de entrada, fora da rede, até alguém digitar a senha. Até lá, o painel
  mostra *instalando*.

### O que segura a encomenda

| Aparece | Quer dizer |
|---|---|
| a janela de manutenção | espera a hora; o Mac de mesa acorda sozinho para ela |
| o Mac na tomada | na bateria, o agente não baixa nem instala |
| espaço no disco | precisa de 15 GiB livres, ou mais, conforme o tamanho da versão |
| uma rede que não seja a do celular | a internet vem do Acesso Pessoal de um iPhone: o agente não gasta a franquia da pessoa |
| ninguém com a sessão aberta | só enquanto ele pode instalar e reiniciar sozinho. Sessão bloqueada conta como aberta |
| uma conta que possa autorizar | nenhuma conta do Mac tem o token seguro: veja abaixo |
| uma pessoa que possa autorizar | há contas com o token seguro, e quem está usando o Mac não é nenhuma delas |

Baixar antes é só um adianto. Se falhar quatro vezes, ou se o Mac passar um dia sem condição, a vez passa para a pessoa do
mesmo jeito, e o macOS baixa na hora.

O prazo da pessoa é de 7 dias (Configuração › Parâmetros › Agentes, `PATCHD_MAC_PRAZO_DIAS`). **Depois dele nada é forçado**:
o Mac aparece como atrasado, para alguém procurar a pessoa.

### O que a pessoa vê

Na Central, a aba **Atualizar o Mac** existe enquanto há uma encomenda. Ela diz em que pé está e, quando é a vez da pessoa:

- o que resolver antes (a tomada, o espaço no disco com o caminho para liberar, salvar o que está aberto);
- o botão que abre a **Atualização de Software** na tela certa, e os passos até o fim;
- quando ser lembrada: daqui a 1 hora, no fim do dia ou amanhã cedo.

A página conversa só com o agente: funciona sem o servidor e com o autoatendimento desligado.

O ícone lembra uma vez por dia. Faltando 3 dias, a cada 8 horas; no último, a cada 2; vencido o prazo, a cada 4. O lembrete
espera a reunião ou a apresentação acabar e não aparece na sessão de quem não está na tela. Quem não pode autorizar é avisado
uma vez só, com o nome de quem pode.

**A versão principal seguinte.** No macOS em português, o botão é o mesmo, *Atualizar Agora*, para a versão que a TI pediu e
para a principal seguinte (do 26 para o 27). A página avisa para olhar o número. Sem MDM, não há como esconder a outra.

### Nenhuma conta pode autorizar

Acontece quando as contas foram criadas por script ou por um domínio, sem passar por alguém que já tivesse o token. Num
Terminal daquele Mac, com uma conta que o tenha:

```bash
sudo sysadminctl -secureTokenOn CONTA -password - -adminUser QUEM_TEM -adminPassword -
```

Os traços fazem o macOS perguntar as senhas, em vez de deixá-las no histórico. Se nenhuma conta do Mac tem o token, siga o
[guia da Apple](https://support.apple.com/pt-br/guide/deployment/dep24dbdcf9e/web).

## Todos os Macs num lugar só

**Computadores › Macs** mostra cada Mac do parque: a versão, o que falta, com quem está e por que ainda não atualizou. O item
só aparece no menu quando há algum Mac.

| Situação | Quer dizer |
|---|---|
| Precisa da TI | a atualização falhou, nenhuma conta do Mac pode autorizar, ou o agente é anterior |
| Passou do prazo | é a vez da pessoa, e o prazo acabou: vale procurá-la |
| Falta pedir | pode ir, e ninguém pediu |
| Com a pessoa | ela escolhe a hora e autoriza; a Central lembra |
| Espera aprovação | saiu versão nova, e ela não foi aprovada em Patch |
| Em andamento | o Mac está cuidando: na janela, baixando ou instalando |
| Sem informação | sem contato há mais de 14 dias, sem busca, ou a busca falhou |
| Em dia | a Apple não oferece nada da versão dele |

Quem administra marca os que faltam pedir e pede de uma vez: do sistema, vai só a versão aprovada para cada um; o que não
reinicia (Safari, ferramentas) vai junto, se a caixa ficar marcada. Para o parque todo, com piloto e etapas, use uma campanha.

*Aceita a 27.3.1* quer dizer que a Apple oferece aquela versão principal ao modelo. Um Mac sem essa linha, com os outros já
nela, é um Mac que a Apple não leva adiante: entra na conta da próxima compra.

O CSV leva o mesmo filtro, com quem autoriza e o prazo de cada um.

## Programas dos Macs

Computadores › Macs › **Programas**: os programas que os Macs têm e o patchd sabe atualizar. Cada Mac baixa a versão mais nova do
próprio fabricante, e o [Installomator](operacao.md#programas-de-terceiros-no-mac-pelo-installomator) confere a assinatura dele antes
de instalar. Não há instalador a guardar no servidor.

1. **Aprovar.** A página mostra a versão do fabricante e quantos Macs ela atualizaria. Marque os programas e clique em **Aprovar a
   versão dos marcados**. A aprovação diz a partir de que versão o Mac conta como em dia, e os que têm uma menor recebem sozinhos
   ([entrega automática](entrega-automatica.md)). A coluna *Aprovada* tem o botão que para, retoma ou liga a entrega de cada um.
2. **Pedir já, ou aos poucos.** **Atualizar agora nos Macs** pede aos que têm uma versão menor que a aprovada, até 200 por vez. Com
   piloto e etapas, use uma [campanha](operacao.md): ela lista o programa com *(só nos Macs)*, e a de todos os
   programas aprovados leva os Macs junto.

**A aprovação dos Macs é à parte da do Windows.** O fabricante usa números diferentes nos dois sistemas: a versão do Mac, aprovada para
os dois, tiraria os Windows de uma campanha. A do Windows, feita em Atualizações, continua valendo também para os Macs, sem passar da
versão que o fabricante publicou para eles.

**O que segura a atualização:**

- **O programa está aberto.** O pedido volta *adiado*; numa campanha, o Mac avisa quando ele fechar, e o pedido vai de novo na hora.
  A campanha com horário também pode **fechar com aviso**: a pessoa vê a hora e tem o prazo para salvar, o programa fecha como o
  *Encerrar* do menu, e abre de novo depois. Com prazo de mais de 10 minutos, o aviso volta 5 minutos antes. Com algo por salvar, ou
  com uma pergunta dele na tela, o programa continua aberto, e o pedido fica adiado. Quem diz se está aberto é o próprio programa, o da
  pasta Aplicativos, em qualquer sessão: o Installomator procura por um nome, e alguns rodam com outro (o GIMP roda como `gimp`). O que
  o Installomator sabe trocar aberto, como uma VPN que roda sempre, não espera.
- **Uma apresentação ou chamada com vídeo.** Espera, por até 4 horas: o Mac que mostra um painel o dia inteiro também se atualiza. Um
  programa que só mantém a tela acesa (Amphetamine, Caffeine) não conta. O servidor não fica sabendo qual é o programa.
- **O programa veio da App Store.** Ela cuida da atualização dele.
- **O macOS não deixou trocar o programa.** Falta o [Acesso Total ao Disco](#acesso-total-ao-disco) do agente.

**Os programas que já vêm prontos**, cada um instalado e reconhecido num Mac de verdade:

| Para | Programas |
|---|---|
| Navegar | Google Chrome, Mozilla Firefox, Microsoft Edge, Opera |
| Escritório | Microsoft Word, Microsoft Excel, Microsoft PowerPoint, Microsoft OneNote, Adobe Acrobat Reader, Foxit PDF Reader, ONLYOFFICE, Notion, draw.io |
| Conversar | Microsoft Teams, Microsoft Outlook, Mozilla Thunderbird, Zoom, Webex, Slack, WhatsApp, Telegram, Signal |
| Arquivos | Microsoft OneDrive, Google Drive, Dropbox, Nextcloud, Cyberduck, Keka, The Unarchiver |
| Senhas | KeePassXC, Bitwarden, 1Password |
| Acesso remoto e VPN | Windows App, Citrix Workspace, AnyDesk, RustDesk, Tailscale |
| Imagem, som e vídeo | VLC, OBS Studio, HandBrake, GIMP, Inkscape, Figma, Canva, Spotify |
| Desenvolvimento | Visual Studio Code, GitHub Desktop, DBeaver, Postman, iTerm2 |

- **O idioma se mantém.** O Firefox e o Thunderbird têm um instalador para cada idioma: a atualização vem no do programa que já está no
  Mac. Num Mac que ainda não tem o Firefox, vem no idioma de quem está com a sessão aberta.
- **O Firefox ESR tem o mesmo nome do Firefox no Mac.** Aprovar o Firefox troca a ESR pela versão comum. Se os seus Macs usam a ESR,
  não aprove o Firefox aqui.
- **O LibreOffice ficou de fora por causa do português.** No Mac, ele é um pacote à parte, que mora dentro do programa e sai a cada
  atualização: a pessoa abriria o LibreOffice em inglês. Atualize-o com ela, e instale o pacote de idioma logo depois.
- **Ficaram de fora depois do teste:** o TeamViewer, porque o rótulo dele no Installomator 10.10 não baixa; Docker, Audacity, Brave,
  Sublime Text, OpenVPN Connect e Logi Options+, porque a versão que o Homebrew publica não é comparável à que o Mac mostra. Eles
  apareceriam desatualizados para sempre, ou nunca.

### Incluir outro programa

O Installomator sabe instalar mais de mil programas, e o patchd traz prontos os que foram conferidos num Mac. Os outros, inclua em
**Macs › Programas › Incluir outro programa**, sem editar arquivo no servidor:

1. **Escolha na lista.** Ela mostra o que os seus Macs têm e o patchd ainda não acompanha. O programa precisa estar na pasta
   *Aplicativos* de pelo menos um Mac: é pela versão que ele mostra que se sabe se dá para comparar com a do fabricante.
2. **Confira.** O patchd procura o programa no Homebrew, de onde vem a versão mais nova, e preenche o formulário. Se não achar, escreva o
   nome dele lá: é o fim do endereço em formulae.brew.sh/cask.
3. **Inclua.** Ele passa a valer na hora, como os que já vêm prontos. Marque *Já aprovar* para os Macs atrasados poderem receber a
   atualização; sem isso, ele entra na lista esperando a aprovação.

Atualize um Mac antes dos outros: a assinatura do fabricante é sempre conferida, mas este programa ninguém testou aqui.

**Quando não dá.** O Brave mostra 159.1.101.68 no Mac, e o Homebrew publica 1.101.68. Comparados, ele nunca apareceria desatualizado. Em
casos assim, ou quando o Homebrew parou de acompanhar o programa, o patchd não inclui e diz por quê.

**Para tirar** um programa que você incluiu, vá ao fim da mesma página. Antes, revogue a aprovação dele e tire-o do autoatendimento e da
Padronização. Nos Macs, nada muda.

## Reiniciar

Na página do Mac, **Pendências › Reiniciar** (ou pelo robô do Telegram). O macOS não diz se há um reinício pendente, então aqui
quem decide é quem pede.

1. O agente mostra o aviso na tela, com a hora, e de novo faltando 5 minutos.
2. Um minuto e meio antes, pede aos programas que fechem, como o *Encerrar* do menu. Quem tem algo por salvar pergunta à pessoa.
3. Tudo fechado, reinicia. **Se algum programa continuar aberto, o reinício é cancelado**, a pessoa é avisada, e o resultado
   diz qual foi. Trabalho de ninguém se perde por um reinício do patchd.

*Reiniciar mesmo com algo por salvar* pula os passos 2 e 3: é para quando não há outro jeito, e fica na auditoria.

**Com o FileVault ligado**, o Mac pede a senha antes de o macOS subir. Até alguém digitá-la, ele fica fora da rede: nem o patchd
nem ninguém o alcança de longe. Por isso, sem ninguém na frente do Mac, o agente recusa e diz por quê.

Para cancelar no próprio Mac: `sudo pkill -x shutdown`.

## Remover um programa

No mesmo lugar dos outros sistemas: o **Remover** da aba Software do Mac, a página do programa (**Inventário › Programas
instalados › macOS**), a campanha de remoção, os duplicados e os não autorizados. Sai o que está na pasta **Aplicativos**.

1. Se o programa estiver aberto, a pessoa é avisada, e ele fecha um minuto depois, como o *Encerrar* do menu. **Com algo por
   salvar, ele continua aberto, nada é removido** e o pedido fica adiado (a campanha tenta de novo mais tarde).
2. O agente desliga os serviços que eram só dele e tira o aplicativo do lugar de uma vez.
3. Apaga os arquivos desses serviços e esquece o recibo de instalação, se nada do pacote sobrou. O que sobrou, a resposta diz.
4. O pedido só conclui quando o inventário seguinte não mostra mais o programa.

São **só dele** os serviços que rodam algo de dentro do aplicativo e os que o fabricante declara serem daquele programa e de
nenhum outro. Um serviço dividido com outros programas do mesmo fabricante fica.

Os documentos e os ajustes das pessoas ficam: reinstalado, o programa volta como estava.

| Não sai | Por quê |
|---|---|
| o que é da Apple e não veio da App Store | pode ser parte do macOS |
| antivírus, VPN e o que mais tiver extensão de sistema | a extensão ficaria para trás: use o desinstalador do fabricante, por um [pacote de scripts](pacotes-de-scripts.md) |
| o instalado na pasta de uma pessoa | como nos outros sistemas, o patchd remove só o que é do computador |
| a versão que não é mais a do pedido | o programa se atualizou no meio do caminho: peça de novo |
| os de iPhone e iPad | tire pelo Finder |

Se a resposta disser que **o macOS não deixou**, falta ao agente o [Acesso Total ao Disco](#acesso-total-ao-disco).

## Administrador, sem dar a senha da TI

- **Para a pessoa, por um tempo:** [administrador por tempo limitado](admin-temporario.md). Ela instala o que precisa com a
  própria senha, e o direito sai na hora marcada, com o Mac na rede ou fora dela.
- **Para a equipe:** uma [conta de suporte em cada Mac](admin-local.md#nos-macs), com senha sorteada, guardada cifrada e trocada
  depois de revelada. É o que um MDM faria com o administrador gerenciado. A conta que você já tem em todos os Macs serve: o
  patchd a assume com a senha de hoje, sem ninguém ir até eles.

## Cifrar o disco, com a chave guardada

O [FileVault](filevault.md), ligado a distância ou pela própria pessoa, e a chave de recuperação de cada Mac guardada cifrada no
patchd. Num MDM, é o perfil de FileVault com a guarda da chave.

## Isolar da rede

Na suspeita de invasão, o Mac passa a falar só com o patchd e com o DNS, por um prazo: [isolar da rede](isolar.md), na aba
Segurança. É o que os outros sistemas já tinham.

## O que o patchd não faz, com ou sem MDM

- **Não pede senha de ninguém.** Uma tela do patchd pedindo a senha do Mac é golpe.
- **Não reinicia um Mac em uso para atualizar.** O reinício que a TI pede é outra coisa: avisa antes e desiste se houver algo por
  salvar.
- **Não troca a versão principal** do macOS.

## Conferido num Mac de verdade

Em Macs descartáveis do CI (macOS 26.7.3, Apple Silicon e Intel, em 23/12/2026), com o serviço rodando como o agente roda:

- `softwareupdate --list` e `--download` funcionam a partir do serviço, sem terminal.
- **Apple Silicon:** o programa escreve *Password:* e segue sem ela. O download foi até 100% e parou na etapa final, que a
  máquina virtual não tem como fazer (falta o volume de recuperação). **Falta conferir num Mac físico** que essa etapa termina
  sem a senha; se não terminar, vale o que está acima: a pessoa atualiza e o macOS baixa na hora.
- **Apple Silicon, com a conta de suporte:** o `softwareupdate` aceita a conta e a senha pela entrada e não pergunta mais nada. Ele
  parou na mesma etapa final da máquina virtual. **Falta conferir num Mac físico** a instalação até o fim: experimente num, com a
  caixa marcada e a sessão fechada, antes de deixar para o parque.
- **Intel:** nem o download nem a instalação pedem senha. O preparo é longo: o `--download` passou de 20 minutos, a maior
  parte parado em 80%, e não é defeito. O próprio macOS calculou perto de 10 GB livres para uma versão de 1,3 GB.
  **Falta conferir** a instalação até o fim, com o reinício: a sonda parou antes para não perder a máquina.
- O Acesso Total ao Disco dado a uma versão do agente vale para a seguinte, e não vale para um programa com o mesmo nome assinado
  por outra chave. Com a assinatura que o compilador do Go põe, ele se perdia na primeira atualização.
- A janela **Atualização de Software** abre dizendo "O Mac está atualizado" mesmo com uma versão nova disponível: é preciso
  clicar em *Buscar Atualizações*. Os nomes dos botões vieram dos textos em português do próprio sistema.

O agente inteiro, instalado como serviço e contra um servidor de verdade, também rodou num Mac do CI (Intel): as correções rápidas, a
conta de suporte assumida em lote, o FileVault ligado, conferido e com a chave trocada, um programa removido, o diagnóstico e a
desinstalação. Também passaram a releitura do inventário, as perguntas ao parque, o comando e o terminal pelo painel, o pacote de
scripts e a mensagem na tela; e o instalador baixado do painel, num servidor com CA própria, é conferido a cada mudança do código.

Os [programas dos Macs](#programas-dos-macs) foram instalados um a um pelo Installomator, como o agente faz, num Mac do CI (Intel), em
inglês e em português. Depois de cada um, o inventário foi lido de novo, e a regra tinha de reconhecer o programa na versão do
fabricante. O Firefox e o Thunderbird em português, atualizados com o Mac em inglês, continuaram em português. Com o *fechar com
aviso*, o GIMP 3.0.4 e o Firefox 160.0 abertos receberam o aviso, fecharam, foram para a versão nova e abriram de novo; o VLC, com uma
pergunta dele na tela, continuou aberto, e o pedido foi adiado.

**Falta conferir** num Mac com a proteção de integridade (SIP) ligada, como os das pessoas. No CI ela vem desligada:
as recusas por falta do Acesso Total ao Disco não aparecem, e o macOS deixa uma biblioteca de fora entrar em qualquer programa, até
nos dele.

Para ver o que o agente lê num Mac: `sudo patchd-agent -state`, no fim da saída, em `mac`.
