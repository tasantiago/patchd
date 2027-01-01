# O antivírus e o patchd

O agente é uma ferramenta de administração: roda como SYSTEM, instala programas, executa comandos da TI. Um antivírus pode estranhar isso, com
razão. Esta página diz o que fazer quando ele acusa, e o que o projeto faz para não ser confundido com um vírus.

## O antivírus acusou. E agora?

1. **Não restaure ainda.** Compare o SHA-256 do arquivo que ele segurou com o do publicado:

   | Arquivo | Onde está o SHA-256 certo |
   |---|---|
   | `patchd-agent.exe` | no servidor, em `releases/VERSÃO/manifest.json`, assinado |
   | `patchd-app.exe` (a Central) | no fim do `deploy/agente.sh`, e em `dist/SHA256SUMS` |

   No computador: `Get-FileHash "C:\Program Files\patchd\patchd-agent.exe"`.
2. **É diferente**: não é o nosso arquivo. [Isole o computador](isolar.md) e trate como incidente.
3. **É igual**: alarme falso. Quem decide a exceção é a equipe de segurança. Mande a amostra ao fabricante como falso positivo, que ele corrige
   para todos, e avise o projeto do nome da detecção: ela costuma apontar o que confundiu o antivírus.

Com a exceção feita, o agente põe a Central de volta sozinho, em até um dia. Para já, abra o instalador por cima.

## O patchd avisa

**A Central.** Se o `patchd-app.exe` some do computador, o agente conta ao servidor no contato seguinte, em até uma hora:

- em **Computadores › Inventário e programas › Sem o agente**, no quadro *Com o agente, e sem a Central*: quais computadores, desde quando, com qual
  versão do agente e, se ele tentou pôr de volta e não conseguiu, o que o Windows disse;
- na página do computador, na página inicial, no `/maquina` e no `/resumo` do robô;
- no canal e por e-mail, no aviso `registros`, quando some de **três ou mais** em uma semana. Um computador só costuma ser um caso à parte. Muitos de
  uma vez, logo depois de publicar uma versão, são quase sempre um alarme falso: **não publique para mais gente** até resolver.

O agente a põe de volta no máximo **uma vez por dia**, e não a cada partida, para o antivírus não acusar a cada vez que o computador liga. Uma versão
nova do agente leva a dela na hora. Só o SYSTEM e os administradores escrevem naquela pasta: se não foi o antivírus, foi um deles.

**O agente.** Se o antivírus tira o próprio `patchd-agent.exe` e deixa a cópia da recuperação, ele volta no máximo uma vez por dia, e o servidor fica sabendo: de três computadores em diante na
mesma semana, o canal avisa ([recuperacao.md](recuperacao.md)). Se leva os dois, o computador para de falar, e não há quem conte. Ele aparece na mesma página, em *Agente sem contato*, quando a Trend
ou os vizinhos registram atividade posterior ([cobertura.md](cobertura.md)), e a [GPO que conserta](recuperacao.md#a-gpo-que-conserta) o traz de volta na próxima partida, depois da exceção.

O agente não sabe dizer qual antivírus foi, nem o nome da detecção: isso está na console dele.

## Para a equipe de segurança

- A exceção mais estável é a pasta `C:\Program Files\patchd\`: só os administradores e o SYSTEM escrevem nela, e o hash muda a cada versão.
- Com o [vigia da rede](vizinhos.md#2b-está-ligado) ligado, dois agentes por rede pingam os endereços da `/24` deles, um a cada 0,1 s, pela biblioteca do Windows (`iphlpapi`), sem
  abrir o `ping.exe` nem o `arp.exe`. Um sensor de rede pode registrar como varredura: avise antes, ou desligue em **Parâmetros › Agentes**.
- São dois serviços: o `patchd-agent` e o `patchd-recovery`, que olha a cada minuto se o primeiro está funcionando e o inicia ou põe de volta quando não está. É o mesmo arquivo publicado, na
  subpasta `recuperacao`, com nome e descrição que dizem o que ele é. Não se esconde, não tira permissão de ninguém, e `patchd-agent service uninstall` remove os dois ([recuperacao.md](recuperacao.md)).
- Os arquivos são iguais em todos os computadores da mesma versão: nada é montado nem alterado na máquina.
- O instalador (`.msi`) leva o token dentro, e por isso muda a cada download: libere-o pela pasta da rede. O agente que ele põe no computador é o
  publicado.
- O agente não tem assinatura digital de empresa. Um certificado de assinatura de código deixaria o alarme falso mais raro.
- O código é aberto, neste repositório.

- **A janela da conversa** ([conversa.md](conversa.md)) é da própria Central: aparece por cima das outras e acende a borda dos monitores quando a TI chama. Usa só as funções de desenho do Windows, só existe enquanto
  há uma conversa ou um pedido de acesso, e não captura a tela, não escuta o teclado das outras janelas nem cria processo.
- **A conta de administrador de fábrica do Windows** é ligada por até 5 minutos quando um técnico exibe a senha dela na
  [Tela remota](tela-remota.md#a-conta-desligada-do-windows), e desligada em seguida. O agente usa a função do próprio Windows (`NetUserSetInfo`), sem abrir `net.exe` nem
  PowerShell. O Windows registra os eventos 4722 e 4725: compare a hora com `admin_local.ligar` na auditoria do patchd.
- **O pen drive de instalação** ([provisionamento.md](provisionamento.md)) leva dois `.cmd`, um `.vbs` e o `.msi`, às claras, e, no domínio, o arquivo que o `djoin` gravou. Eles rodam dentro do instalador
  do Windows, onde ainda não há antivírus; o `.vbs` só lê o número de série, os discos e o relógio. Quem pode estranhá-los é o antivírus do computador em que o pen
  drive é feito: se acontecer, extraia o `.zip` direto no pen drive, e avise o projeto do nome da detecção. Para entrar no
  domínio ele chama o `djoin.exe` e, na primeira partida, o `nltest.exe`: os dois são do próprio Windows, e nenhuma senha de pessoa passa por eles.
- **A ISO de instalação** ([provisionamento-iso.md](provisionamento-iso.md)) é montada por vocês, com o ADK da Microsoft. Dentro dela roda um script do PowerShell, às claras e sem assinatura, que fala com
  o servidor (`Invoke-RestMethod`), busca os arquivos da ficha e chama o `diskpart`, o DISM e o `bcdboot`. Ele só existe dentro da ISO, onde não há antivírus, e **nunca é instalado num
  computador**. Mas um script que fala com a rede e prepara um disco se parece com o que um antivírus procura, e o computador em que o `.zip` é extraído e a ISO é montada pode acusar. Passe o pacote no de vocês
  antes. Se acusar, monte numa máquina virtual separada e avise o projeto do nome da detecção. Não foi passado no Trend Micro.

## O que o projeto não faz

Vale para tudo o que roda nos computadores, nos três sistemas.

| Não se faz | Por quê | Como se faz |
|---|---|---|
| Instalar com um executável nosso, que se copia e cria um serviço | É o jeito de um *trojan* se instalar | Um `.msi` comum: quem copia o arquivo, cria o serviço e o inicia é o próprio Windows ([instalar-no-windows.md](instalar-no-windows.md)) |
| Montar ou alterar um executável no computador | É o que um *dropper* faz. Em novembro de 2026, o Apex One pôs a Central em quarentena por isso (`Troj.Win32.TRX.XXPE50FFF111`) | O arquivo sai pronto do build |
| Comando do PowerShell em base64, ou com a política em *Bypass* | Quem olha os processos não consegue ler o que roda | O texto vai às claras, e a política é `RemoteSigned` |
| Depender de ferramentas que os antivírus acusam, como o PsExec | O alarme é da ferramenta | O que o Windows já tem: a GPO, o WinRM |
| Abrir o `bcdedit` para mexer na inicialização | É um passo conhecido de *ransomware* e *bootkit* | A função do Windows para isso, e só trocando de lugar o que a placa já tem ([bios-inicializacao.md](bios-inicializacao.md)) |
| Voltar a toda hora depois de apagado, ou guardar uma cópia disfarçada | É como um vírus persiste | Uma cópia só, às claras, ao lado do programa; de volta no máximo uma vez por dia, e o painel conta |
| Escrever na memória de outro programa, escutar o teclado, mexer no antivírus | Não há motivo de suporte que justifique | — |

As palavras que o vigia do que inicia sozinho procura são as dos ataques. Elas vão no agente pelo resumo (SHA-256) de cada uma, com a lista por
extenso no código (`internal/sensor/words.go`).

## Como se confere

- **A cada mudança**, o teste `internal/semvirus` lê os textos do código que entra no agente e na Central.
- **A cada mudança e toda segunda-feira**, o trabalho *antivirus* do CI (`scripts/antivirus.sh`) passa os executáveis e o `.msi` pelo ClamAV, pelas regras
  públicas do YARA Forge e pelo Microsoft Defender. O envio de amostras fica desligado.

A primeira medida, em 25/12/2026:

| Motor | Antes | Depois |
|---|---|---|
| ClamAV 1.5.5, assinaturas de 24/12 | acusava o agente do **Linux** de `Unix.Trojan.Ekoms-1` | nada |
| YARA Forge, umas 11.800 regras | uma regra, a do ataque EternalRomance, casava com o agente do Windows | nada |
| Microsoft Defender, assinaturas 1.467.160.0 | nada | nada |

As duas eram coincidência de texto. O arquivo que põe a Central no menu do Linux tinha as linhas na mesma ordem do que o Ekoms escreve, e a regra
do EternalRomance junta palavras comuns com o nome de um compartilhamento do Windows, que o agente usava para deixá-lo de fora da lista.

**O que não foi conferido:**

- o **Apex One**: só a instituição tem um. Antes de publicar uma versão para todos, publique para um grupo pequeno e olhe a console dele no dia
  seguinte;
- a proteção em tempo real do Defender, que não liga na máquina do CI: ele olhou os arquivos parados.

A Tela remota, o terminal e os scripts são recursos de acesso remoto, e um antivírus rigoroso pode apontá-los pelo que fazem. Onde não forem
usados, o serviço aceita `-no-tela` e `-no-terminal`.
