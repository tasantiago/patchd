# Resolver um problema

*"A impressora não imprime." "O sistema não abre." "Sumiu a minha pasta."* Quem atende faz sempre as mesmas
perguntas antes de começar. Na Central, a aba **Resolver um problema** faz essas perguntas ao computador: a pessoa diz
o que não funciona com as palavras dela, ele confere em segundos, diz o que achou e o que fazer, corrige o que a TI
liberou e, se não bastar, deixa o chamado escrito.

Não é uma fila. Funciona com os [pedidos de ajuda](pedir-ajuda.md) do patchd desligados, ao lado do
[ITSM da instituição](itsm.md).

## O que ela confere

| A pessoa escolhe | O computador confere |
|---|---|
| Um site ou sistema não abre | O caminho inteiro: a rede, o nome, a conexão, o certificado do site e a resposta. Compara com a lista de [Sistemas](sistemas.md): *está fora para todo mundo*, *está em manutenção até as 22:00* ou *só não abre daqui* |
| Estou sem internet, ou ela cai | O cabo (e a velocidade dele) ou o Wi-Fi (e o sinal), o roteador, os servidores de nomes, o servidor da TI, o relógio, **se a rede pede uma confirmação antes** (hotel, visitantes) ou está sem internet, e **quantas vezes ela caiu em 7 dias**, com a hora de cada queda no chamado |
| A VPN não conecta | A internet de quem está em casa, o servidor da VPN, se o programa dela está parado, a última tentativa e o que o erro quer dizer. Dentro da instituição, avisa que ela não é necessária |
| O computador está lento, ou travou | O que parou de responder (Windows), quem usa o processador e a memória, há quantos dias ele não reinicia, reinício pendente, disco cheio. O que é do sistema é dito pelo que é: *o antivírus está conferindo os arquivos* |
| A impressora não imprime | O serviço de impressão, a impressora padrão e o que ela avisa, a fila presa, o servidor de impressão, a padrão que falta ou que grava PDF |
| Uma pasta de rede não abre | Cada pasta mapeada na conta: servidor, permissão, senha trocada, conta bloqueada, letra desligada |
| Não acho um arquivo | Os últimos abertos e onde estão, o que foi para a Lixeira, o que o Word e o Excel guardaram sem a pessoa salvar e, com um pedaço do nome, as pastas dela |
| Um arquivo só abre para leitura, ou está em uso | Os últimos que a pessoa abriu: **quem está com cada um e desde quando**, se é a própria conta que só pode ler, se está marcado como somente leitura, se é um anexo aberto de dentro do e-mail |
| Minha senha não é aceita | Conta bloqueada ou vencida, senha vencida, relógio errado, fora da rede sem VPN, **Caps Lock ligado e teclado em inglês** (os símbolos da senha saem trocados) |
| O certificado digital ou o token não funciona | A validade do certificado, se o computador vê o token ou a leitora, se há cartão nela, o relógio |
| Não ouço nada, ou ninguém me ouve | Por onde o som sai e por onde entra, o que está mudo ou baixo demais (o aparelho e, no Windows, cada programa no mixer), microfone proibido nas configurações |
| A câmera não aparece | Se o computador vê a câmera, se ela está desativada ou proibida, e quem a está usando agora |
| O projetor ou o segundo monitor não aparece | Se o computador vê a outra tela, por qual cabo, e se a usa repetindo ou estendendo |
| O teclado ou o mouse está estranho | O que um atalho sem querer liga: teclas de filtragem ("o teclado parou") e de aderência, setinha no teclado numérico, Caps Lock, botões trocados; em que língua o teclado está; se o computador vê algum teclado |
| A tela ficou estranha | Virada, em tamanho menor que o dela, com a Lupa, em preto e branco ou outro filtro, em alto contraste, com o leitor de tela falando, sem os ícones da área de trabalho, com a barra de tarefas escondida ou em outro lugar |
| O pen drive não aparece | Se a TI o permite neste computador, se o computador o vê, onde ele está, se dá para ler, se está protegido por senha |
| Um programa fecha sozinho ou não abre | O que parou de responder agora, o que fechou, travou ou ficou sem memória em 7 dias, versão nova na Central, reinício pendente, disco cheio |

No alto da aba, a pessoa também pode escrever ("o wi-fi cai toda hora"): a busca acha o problema, os guias
[Como fazer](como-fazer.md) e os sistemas que combinam. Colar a mensagem de erro também vale: a Central diz
[o que o código quer dizer](codigos.md), e o chamado já abre com ela.

A resposta tem três partes:

1. **O que explica**, numa frase, com o que fazer. O botão leva ao lugar certo: Impressoras, Reinício, Liberar espaço, a
   atualização do programa.
2. **O que tentar**, em ordem, quando nada explica: a janela anônima do navegador, sair da sessão e entrar de novo.
3. **Não resolveu?** O chamado, já com o que foi visto e tentado.

## Resolver agora

Quando a causa é uma das [correções rápidas](correcoes-rapidas.md) que a TI liberou, aparece o botão **Resolver agora**: o
agente corrige e a Central **confere de novo sozinha**, para dizer se deu certo mesmo.

Em Configuração › Parâmetros › Atendimento, **Correções que a pessoa pode pedir** (`PATCHD_AJUDA_CORRECOES`) vem sem
nenhuma marcada. Podem ser liberadas: destravar a impressão, limpar o cache de DNS, acertar o relógio e religar os serviços
essenciais. As regras (até 4 por hora em cada computador, uma por vez, na trilha como `ajuda.corrigir`) são as de
[pedir-ajuda.md](pedir-ajuda.md). Sem nenhuma, a Central diz o que achou e manda abrir o chamado.

A pasta que está desligada mas responde ganha **Ligar de novo** (Windows): é a própria conta da pessoa que religa, e só uma
letra que ela já tinha.

## O que se resolve com um clique

Isto não depende de a TI liberar nada: é o que a pessoa já pode fazer na conta dela, sem achar o lugar certo.

| Botão | O que faz |
|---|---|
| **Ligar o som**, **Ligar o microfone** | Tira do mudo (o aparelho e os programas silenciados no mixer) e, se o volume está perto de zero, sobe até dar para ouvir. A Central confere de novo |
| **Escolher a saída**, **Abrir as configurações** | Abre a tela do próprio sistema, no lugar certo (Windows e macOS) |
| **Repetir a tela**, **Estender a tela** | O mesmo que o Windows+P. *A outra tela mostra só o fundo* é a tela estendida: repetir resolve. A tela da pessoa nunca é desligada (Windows) |
| **Desvirar a tela** | Põe em pé a tela que virou (Windows) |
| **Desligar as teclas de filtragem**, **as de aderência**, **Destrocar os botões**… | Desliga o que um atalho ligou, e deixa assim para os próximos inícios (Windows e GNOME). São recursos de acessibilidade: a Central diz o que está ligado e o que ele faz, e quem precisa dele não clica |
| **Trocar o teclado** | Passa para outro teclado que a conta já tem, o do Brasil na frente, como o Windows+Espaço. A página tem uma caixa para experimentar o Ç e o ? (Windows) |
| **Abrir o teclado virtual** | Para escrever com o mouse enquanto o teclado não volta (Windows) |
| **Fechar Excel** | O mesmo que o X da janela: o programa ainda pergunta se é para salvar (Windows) |
| **Fechar Excel…** | Só para o que parou de responder, e depois de uma pergunta: o que não foi salvo nele se perde (Windows) |

A Central só fecha programa com janela na tela da própria pessoa. O navegador não ganha botão (ela pode estar aberta nele), nem
o Explorador de Arquivos, que é também a barra de tarefas.

## A VPN não conecta

A Central acha sozinha as VPNs do computador e testa o servidor de cada uma, sem senha e sem conectar:

| De onde | O que ela lê |
|---|---|
| VPN do próprio Windows | As conexões da pessoa e as do computador, e a última tentativa: *parou no erro 691: não aceitou o usuário ou a senha* |
| FortiClient, GlobalProtect, Cisco Secure Client (AnyConnect), OpenVPN | O servidor configurado, se está ligada e se o serviço do programa parou |
| WireGuard, Check Point, Ivanti, SonicWall, Sophos, F5 | Se está ligada; de alguns, se o serviço parou |
| Linux (NetworkManager) e macOS | As conexões da tela de redes do sistema |

**Ponha a VPN na lista de [Sistemas](sistemas.md)**, com "VPN" no nome e o endereço que as pessoas usam de casa. Com ela lá, a Central diz *a VPN está fora do ar desde
09h11, para todo mundo* em vez de mandar a pessoa conferir a senha, e usa esse endereço quando o programa não mostra o dele.

A VPN por UDP (IKEv2, L2TP, WireGuard, a do OpenVPN na configuração comum) não responde a quem não é dela: a Central confere
só o nome, e diz isso. O chamado leva o programa, a conexão, o servidor e o motivo.

## Não acho um arquivo

"Apaguei sem querer", "fechei sem salvar", "salvei e não sei onde". A pessoa escreve um pedaço do nome, ou nada, e vê:

- **Guardados pelo programa, sem salvar:** os rascunhos do Word, do Excel e do PowerPoint, e as cópias do LibreOffice.
- **Na Lixeira:** de que pasta saiu e quando, e o botão **Abrir a Lixeira**.
- **Abertos há pouco:** o que o sistema registra ao abrir e salvar, com a pasta. O que não está mais no lugar é dito, e o que
  estava num pen drive que foi tirado também: não se perdeu, está nele.
- **Nas suas pastas:** com o nome, a busca passa por Área de Trabalho, Documentos, Downloads, Imagens e OneDrive, por até 10
  segundos. Se não chegar ao fim, a página diz.

**O anexo aberto direto do e-mail** ganha um aviso no alto: o que se muda nele fica numa pasta temporária, que o computador
limpa. **Abrir a pasta** leva até ele, para copiar enquanto existe.

O que se apaga numa pasta da rede não passa pela Lixeira: a página manda abrir o chamado no mesmo dia, com o nome, a pasta e
quando o arquivo foi visto, que é o que a TI precisa para achá-lo na cópia de segurança.

## Um arquivo só abre para leitura

*"Bloqueado para edição por…"* A Central olha os últimos arquivos que a pessoa abriu, sem perguntar qual é, e diz:

| O que ela acha | O que a página diz |
|---|---|
| A marca que o Word, o Excel, o PowerPoint e o LibreOffice deixam ao lado do arquivo aberto | *Plantão.xlsx está com Ana Souza (EXEMPLO\ana.souza) desde 09:12*, e como seguir enquanto isso |
| A marca é da própria pessoa | Já está aberto por ela, talvez em outro computador; ou ficou presa de quando o programa fechou sozinho |
| Preso, e sem marca (um PDF, por exemplo) | O programa deste computador que está com ele (Windows) ou, se ninguém diz, o que pedir à TI |
| A conta só pode ler a pasta; o arquivo está marcado como somente leitura | A quem pedir o acesso; onde desmarcar |
| Anexo aberto de dentro do e-mail | Que se perde, e para salvar numa pasta antes |
| Baixado da internet | Que o Office abre protegido: *Habilitar Edição* |
| O servidor da pasta não responde | Que não deu para conferir aquele arquivo: nunca que está livre |

O nome é o que o próprio Office mostraria; a conta vem do dono da marca, que numa pasta de rede é quem abriu o arquivo. O
chamado leva o caminho, a conta e desde quando: é o que a TI precisa para soltar o arquivo no servidor. Dos arquivos livres,
nada.

## O pen drive não aparece

| O que a Central acha | O que ela diz |
|---|---|
| A TI bloqueou, por política do Windows, pelo driver ou, no Linux, pelo `modprobe` | *A TI não permite pen drive neste computador. Não é defeito*, e como passar o arquivo ou pedir a liberação |
| Só leitura, também por política | Que dá para copiar dele, e não para ele |
| O computador o vê, e ele abre | *Kingston está em* `E:\`, com o botão que o mostra |
| Vê, e ninguém o abriu (sem letra) | Pôr de novo; depois, a TI |
| Vê, e não consegue ler | **Não clique em Formatar: apaga tudo** |
| Protegido por senha (BitLocker) | Onde escrever a senha |
| Não vê nenhum | Outra entrada, outro cabo, outro computador, nesta ordem |

Lê só as regras, o nome do aparelho e onde ele está: nenhum arquivo dele é aberto. Não muda o que a TI decidiu.

## Sem falar com o servidor

Quem está sem internet, no Wi-Fi do hotel ou com a VPN fora é quem mais precisa desta aba, e é justo quando o servidor não
responde. A conferência é toda do computador, então **a Central funciona assim mesmo**: abre direto em Resolver um problema, com
um aviso no alto. As outras abas voltam quando ele responder; os guias [Como fazer](como-fazer.md) ficam.

- Do servidor, ela só precisa lembrar se a TI oferece a aba, o nome da Central, o sistema de chamados, o telefone e o nome dos
  sistemas. Fica num arquivo pequeno na pasta da própria pessoa (`central.json`, no cache do usuário), renovado sempre que a loja chega.
- **Os guias da TI** ficam em outro arquivo (`guias.json`), na mesma pasta. A cópia se renova uma vez por dia, mesmo se a pessoa
  nunca abriu a aba: "como ligar a VPN de casa" aparece junto do resultado de *Estou sem internet*. Só não dá para dizer se
  ajudou.
- O estado dos sistemas não é guardado: sem o servidor, não se sabe, e a página não diz.
- O botão **Resolver agora** não aparece: quem manda a correção é o servidor.
- O chamado sai escrito do mesmo jeito. Se o ITSM não abrir, a página manda ligar para a TI e contar o que ela diz. Com
  `PATCHD_SUPORTE_TELEFONE` ([itsm.md](itsm.md)), diz também o número.
- Com o servidor mudo (aceita a conexão e não responde), a página espera até 8 segundos, e não pergunta de novo por 45. **Atualizar**
  pergunta na hora.

Precisa que a Central tenha falado com o servidor pelo menos uma vez nesta conta. Se a TI desligou a aba, ela também não aparece aqui.

## O chamado já escrito

Com o [ITSM configurado](itsm.md), o botão abre o sistema de vocês, e o texto está pronto para colar:

```text
A impressora não imprime
Conferido no computador em 23/12/2026 09:41:
- [problema] 3 documentos na fila, e o mais antigo espera há 45 minutos
- [ok] A sua impressora padrão, Corredor, não avisa de nenhum problema
Já tentado: Destravar a impressão (não deu certo às 09:42)

Computador: SALA-900001
Patrimônio: 900001
```

Se o formulário aceitar a descrição no endereço, ponha `{resumo}` nela: ele já abre preenchido.

```text
https://chamados.exemplo.local/novo?equipamento={computador}&descricao={resumo}
```

O texto do endereço é cortado perto de 1.500 letras (há servidor que recusa endereço longo); o inteiro fica na tela. Com os
pedidos do patchd ligados, o botão abre o **Pedir ajuda** já escrito.

## Quem vê a aba

Segue o [Meu computador](meu-computador.md): ligado (o de fábrica), a aba existe; desligado, as duas somem. Só os agentes
desta versão em diante.

## Privacidade e segurança

- **Nada do que é conferido vai ao servidor.** Quem confere é a própria Central, com a conta e as permissões da pessoa; a
  rede e a conta são lidas pelo agente daquele computador. O resultado fica na memória, por 2 horas.
- **O endereço digitado** é usado sem o que vem depois do `?`, que pode ter um dado da pessoa, e sem usuário e senha. A
  Central faz o que o navegador faria: uma visita à página, sem conta, sem cookie e pelo proxy configurado.
- **O que fica guardado no computador** é só o que está em [Sem falar com o servidor](#sem-falar-com-o-servidor), numa pasta que
  só a pessoa abre: nem os pedidos dela, nem os avisos da TI. Da pessoa, só a conta, se o endereço do ITSM a leva (`{usuario}`).
- **O resumo só sai do computador se a pessoa abrir o chamado.** Com `{resumo}`, ele vai no endereço do ITSM de vocês, e
  fica no registro de acesso dele. O servidor do patchd não o recebe.
- O problema, a correção e a letra vêm de listas fechadas; o formulário só vale vindo da própria página.
- Dos arquivos, só o nome, o lugar e a data: nenhum é aberto. A lista fica na tela; o chamado leva o que a pessoa escreveu na
  busca e quantos foram achados, sem o nome deles. O botão só abre a pasta do que está na lista.
- Da VPN, só o nome da conexão e o servidor: nenhuma senha, chave ou certificado é lido.
- Do token, só a presença: nada do cartão é lido, e nenhum PIN é pedido.
- Do som e da câmera, só o estado (nome do aparelho, volume, mudo, em uso): nada é gravado, e nenhum microfone ou câmera é
  aberto para conferir.
- De um arquivo em uso, só a marca ao lado dele e o que o sistema responde a quem pede para gravar: ele não é lido nem mudado.
- Do teclado, só como ele está configurado: nenhuma tecla é lida, e a caixa de experimentar não envia nada.
- O que está aberto e o que pesa fica na tela da pessoa. No chamado, só o que explica o problema: quem travou e os três
  que mais usam a memória, sem o título das janelas.

## Limites

- **Proxy que pede a conta, ou que vem de um script** que não respondeu: a Central diz que não dá para conferir daqui, e não
  que o site caiu.
- **A rede de hotel, e a que está sem internet:** quem diz é o Windows, ou o NetworkManager no Linux, que conferem sozinhos a
  cada mudança de rede; a Central não manda nada para fora. No macOS, essa linha não aparece. Se o firewall da casa barra a
  conferência do Windows, a Central só comenta, porque o servidor da TI responde.
- **Impressora:** o que ela avisa depende do driver; muitas não dizem que estão sem papel.
- **Token:** só no Windows. No Linux e no macOS a linha não aparece.
- **Conta e senha:** quem responde é o controlador de domínio, dentro da rede ou com a VPN.
- **Arquivo em uso:** Windows e Linux, e só dos 12 últimos que o sistema registrou como abertos. Numa pasta do OneDrive ou do
  SharePoint não há marca: quem diz quem está nele é o próprio Office.
- **Teclado e tela estranhos:** a leitura completa é do Windows. No Linux, o GNOME (Wayland ou Xorg) e as áreas de trabalho com
  X11 (Cinnamon, Xfce, MATE, KDE) dizem o arranjo em uso, e um clique o troca por outro que a pessoa já tem; a lupa, o leitor e o
  contraste, só no GNOME. No KDE com Wayland, só o Caps Lock e o Num Lock. No macOS, diz o que está ligado e abre a tela da
  Acessibilidade. Lupa, leitor, contraste e filtro de cores, no Windows, desligam-se pelo atalho que a página
  mostra. O teclado virado para o inglês só se percebe pelo que o sistema diz: ele não sabe o que está desenhado nas teclas.
- **Programa travado e fechar:** só no Windows, onde o sistema diz quem parou de responder. No macOS e no Linux, a Central
  mostra o que pesa.
- **VPN de um programa que não está na lista acima**, ou com o endereço escondido por ele: a Central diz que não a achou, ou
  que não vê o servidor. Os caminhos seguem a documentação dos fabricantes e foram conferidos com configurações de teste, e
  não com os programas instalados.
- **Arquivos:** Windows e Linux. O macOS pergunta à pessoa antes de deixar um programa ver a Mesa, os Documentos e a Lixeira:
  lá a Central não olha, e ensina o Spotlight e os Itens Recentes. O arquivo aberto na rede não é conferido (a resposta
  dependeria do servidor). Com o histórico de documentos abertos desligado, pela pessoa ou pela TI, a Central diz que o
  computador não guarda essa lista, e não que nada foi aberto.
- **A outra tela:** no Linux, a Central diz se o computador a vê e a usa, sem saber se repete ou estende; no macOS, só vê as
  que já estão em uso. Trocar o modo com um clique, só no Windows.
- **Som no Linux:** pelo PulseAudio ou PipeWire (`pactl` ou `wpctl`). Sem eles, a Central diz que não deu para ler. Sem placa de
  som, o sistema mostra uma saída que não toca nada (*Dummy Output*), e a põe também no lugar do microfone: a Central diz que não há.
- **O botão das configurações, no Linux:** abre na tela certa no GNOME, Cinnamon, KDE, Xfce, MATE, LXQt e Budgie. Só aparece quando o
  programa delas está instalado.
- **Permissão do navegador para o microfone e a câmera** é de cada site, e a Central não a vê: a dica do cadeado aparece
  sempre.
- **Programas que fecharam, no Linux:** a Central lê só o que é da pessoa, onde a distribuição guarda ([linux.md](linux.md#programa-que-fecha-e-computador-que-desliga)). No
  Debian sem o `systemd-coredump`, ninguém guarda de um jeito que ela possa ver, e a Central diz que não sabe; o painel vê.
