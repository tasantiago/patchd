# Instalar o agente no Windows

Um arquivo só, um `.msi`. O painel o monta na hora: o agente publicado, com o endereço do servidor, a CA e o token ao lado. O Mac tem o `.pkg`
dele ([macos.md](macos.md)) e o Linux, o `.deb` e o `.rpm` ([linux.md](linux.md)).

## Num computador

1. No painel, em **Configuração › Agente**, crie um token de registro: por quanto tempo ele vale e para quantos computadores.
2. Na página do token, no quadro **Windows**, clique em **Baixar o instalador (.msi)**. **Trate o arquivo como o token**: quem o tem
   registra um computador. Há outro para os computadores com processador ARM.
   Não baixou na hora, ou perdeu o arquivo? Clique no token em **Configuração › Agente** e baixe de novo, quantas vezes precisar.
3. No computador, dois cliques no arquivo e **Sim** na pergunta do Windows, que mostra um fornecedor desconhecido. Em menos de um minuto, uma
   janela diz como foi:

| A janela diz | O que aconteceu |
|---|---|
| *Pronto: este computador está registrado* | Ele aparece no painel na hora, e o inventário chega em um ou dois minutos. Não é preciso reiniciar |
| *Já estava registrado* | O agente já estava lá, e funciona. O token não foi gasto |
| *O servidor não respondeu agora* | O agente ficou instalado e se registra sozinho quando alcançar o servidor, se o token ainda valer |
| *O servidor recusou o token* | Ele venceu, foi revogado ou acabou. **Renove-o** no painel, e o computador entra sozinho em até 5 minutos ([registros-recusados.md](registros-recusados.md)). O revogado não volta: crie outro, baixe o instalador de novo e abra-o por cima |
| *Já está registrado em outro servidor* | O computador continua no dele. A janela diz qual arquivo apagar para trazê-lo |
| *O serviço do agente não iniciou, e nada foi instalado* | Em geral, o antivírus segurou o programa: veja [antivirus.md](antivirus.md) |
| *O administrador do sistema definiu diretivas para impedir esta instalação* | Quem abriu não é administrador, e a política não deixa pedir a senha de um. Num Prompt de Comando aberto com a conta dele: `msiexec /i` e o arquivo |

**O Windows protegeu o computador?** É o SmartScreen, com o arquivo que veio pelo navegador ou por e-mail: o instalador não tem a assinatura
de uma empresa que a Microsoft conheça. Clique em **Mais informações** e em **Executar assim mesmo**. Aberto de uma pasta da rede ou
copiado por uma ferramenta da equipe, ele não pergunta.

## Em muitos de uma vez

O mesmo arquivo, com `/qn`: não pergunta e não mostra nada. O token precisa valer para todos eles (**Máquinas**; 0 é sem limite).

| Por onde | Como |
|---|---|
| GPO | Copie o arquivo para uma pasta da rede que só as contas de computador leiam e só a equipe grave. Ao lado, crie um `instalar.cmd` com a linha abaixo, e ponha-o na GPO da OU, em Configuração do Computador › Políticas › Configurações do Windows › Scripts › Inicialização |
| Intune | Como **aplicativo do Windows (Win32)**. Comando: `msiexec /i patchd-agente-0.90.0.msi /qn` |
| SCCM, a distribuição do ITSM e outras | O mesmo comando, como SYSTEM ou administrador |
| WinRM | O comando pronto de cada computador sem agente está em [Descoberta](operacao.md#descoberta-de-rede-aula-237), que também instala sozinha |

O `instalar.cmd`:

```bat
if exist "%ProgramData%\patchd\credential.json" if exist "%ProgramFiles%\patchd\patchd-agent.exe" sc query patchd-agent >nul 2>&1 && exit /b 0
msiexec /i "\\servidor\pasta\patchd-agente-0.90.0.msi" /qn
```

**A GPO pode ficar.** O computador em que o agente está inteiro nem lê o arquivo. O novo da OU entra sozinho, e o que perdeu o programa ou o serviço é
[consertado](recuperacao.md#a-gpo-que-conserta) na próxima partida. Para ela, crie o token com 30 dias e **Máquinas: 0**:
perto de vencer, o patchd avisa, e renovar é um botão, **sem trocar o arquivo** ([registros-recusados.md](registros-recusados.md)).

**Como a ferramenta sabe que já está instalado:** existe o arquivo `C:\Program Files\patchd\patchd-agent.exe`. Não use o código do produto: o
pacote não se registra no Windows ([por quê](#como-o-arquivo-é-feito)). Pelo mesmo motivo, a parte **Instalação de software** da GPO e o
**aplicativo de linha de negócios** do Intune não servem para ele.

| O `msiexec` termina com | Quer dizer |
|---|---|
| `0` | Instalado. O registro acontece logo depois, ou quando o servidor responder |
| `1603` | Não foi instalado, e nada ficou no computador |
| `1618` | O Windows estava instalando outra coisa. Tente de novo |
| `1625` | Sem permissão de administrador |

## Falhou?

- **Instalou, e não aparece no painel:** veja em **Configuração › Agente** se ele está entre os que não conseguem se registrar: ali está o motivo, e o
  botão que renova o token ([registros-recusados.md](registros-recusados.md)). Se não está, o pedido não chegou ao servidor: o motivo fica no
  computador, em `C:\ProgramData\patchd\logs\agent.log`.
- **Não instalou:** o motivo está no Visualizador de Eventos, em Aplicativo, na fonte *MsiInstaller*. Para o passo a passo, acrescente
  `/l*v C:\Windows\Temp\patchd.log` ao comando. O token não aparece nele.

**Só roda o que está liberado pelo hash?** (AppLocker, WDAC, antivírus) Cada token faz um `.msi` diferente: libere-o pela pasta da rede. O
agente que fica no computador tem sempre o hash do publicado, o que aparece em Configuração › Agente.

## Preparar uma imagem, ou um notebook sem rede

- **Um notebook, sem rede**: o mesmo arquivo. O agente fica instalado e se registra quando a rede aparecer.
- **A imagem padrão**: na referência, no Prompt de Comando como administrador:

  ```bat
  msiexec /i patchd-agente-0.90.0.msi /qn IMAGEM=1
  ```

  O registro só acontece depois do `activate`, em cada computador implantado: o roteiro inteiro está em
  [operacao.md](operacao.md#instalação-offline-e-imagem-padrão-com-sysprep).

## Trocou a CA do servidor?

Baixe o instalador de novo, depois da troca, e rode-o em todos com `msiexec /i … /qn`. Ele nota que a CA é outra e a põe no lugar da antiga; a
identidade do computador continua a mesma. Na GPO, tire a primeira linha (`if exist …`) até todos passarem.

## O que fica no computador

- O agente, em `C:\Program Files\patchd`, igual ao publicado. É o serviço `patchd-agent`.
- Depois do registro, a [recuperação](recuperacao.md): o serviço `patchd-recovery` e uma cópia do agente em `C:\Program Files\patchd\recuperacao`. Ela o põe de volta se alguém o parar ou apagar.
- A identidade do computador e os registros, em `C:\ProgramData\patchd`, que só os administradores abrem.
- O token não fica: o serviço o apaga na primeira partida. O instalador continua onde você o deixou: guarde-o como uma senha, ou apague-o.
- Ele não aparece em *Aplicativos instalados*.

**Atualizar** não passa por aqui: o agente se atualiza sozinho, pela versão publicada no painel. O instalador antigo, aberto por engano, não volta
a versão. O serviço que alguém mudou (com `-no-terminal`, por exemplo) continua como está.

**Tirar o agente**, no PowerShell como administrador:

```powershell
& "C:\Program Files\patchd\patchd-agent.exe" service uninstall
```

Sai a recuperação junto. Onde a GPO de instalação vale, tire antes o computador da OU: senão ela o instala de novo na próxima partida.

A identidade fica: instalado de novo, o computador volta como o mesmo.

## Como o arquivo é feito

É um pacote comum do Windows Installer: quem copia o agente, cria o serviço e o inicia é o próprio Windows. Nenhum programa nosso roda durante a
instalação, e nada é montado no computador. É assim que um antivírus espera ver um serviço chegar ([antivirus.md](antivirus.md)).

O endereço do servidor, a CA e o token vão num arquivo ao lado do agente, numa pasta que só o sistema e os administradores abrem. Ao começar, o
serviço o lê, registra o computador e apaga a pasta. **O token não vai por parâmetro:** no comando, ele apareceria na lista de processos, no script
da GPO e nos registros do Windows.

O pacote não se registra no Windows de propósito. Se o fizesse, o Windows guardaria uma cópia dele, com o token, numa pasta que qualquer usuário lê.

Cada download fica na auditoria (`agente.instalador_windows`), sem o token.

## Baixar de novo o instalador de um token

Em **Configuração › Agente**, clique no número ou na descrição do token. A página traz os instaladores dos três sistemas enquanto ele valer; vencido
ou esgotado, ela pede a renovação; revogado, não volta.

O servidor não guarda o valor do token, só um resumo que não se desfaz. Por isso cada download leva um segredo novo, ligado ao mesmo token:

- o prazo, a contagem de **Máquinas** e a renovação são um só para todos os instaladores dele;
- o que já está na GPO continua servindo;
- **revogar o token derruba todos**, os antigos e os novos. Se um arquivo vazou, é isto que se faz;
- a auditoria diz quem baixou, e de qual token.

O valor escrito, para quem instala com os arquivos separados, só aparece na página que abre ao criar o token.
