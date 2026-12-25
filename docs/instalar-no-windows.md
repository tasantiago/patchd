# Instalar o agente no Windows

Um arquivo só. O painel o monta na hora: o agente publicado, com o endereço do servidor, a CA e o token dentro. O Mac tem o `.pkg` dele
([macos.md](macos.md)) e o Linux, o `.deb` e o `.rpm` ([linux.md](linux.md)).

## Num computador

1. No painel, em **Configuração › Agente**, crie um token de registro: por quanto tempo ele vale e para quantos computadores.
2. Na página do token, no quadro **Windows**, clique em **Baixar o instalador (.exe)**. **Trate o arquivo como o token**: quem o tem
   registra um computador. Há outro para os computadores com processador ARM.
3. No computador, dois cliques no arquivo e **Sim** na pergunta do Windows, que mostra *Agente patchd*, de fornecedor desconhecido. Em
   menos de um minuto, uma janela diz como foi:

| A janela diz | O que aconteceu |
|---|---|
| *Pronto: este computador está registrado* | Ele aparece no painel na hora, e o inventário chega em um ou dois minutos. Não é preciso reiniciar |
| *Já estava registrado* | O agente já estava lá, e funciona. O token não foi gasto |
| *O servidor não respondeu agora* | O agente ficou instalado e se registra sozinho quando alcançar o servidor, se o token ainda valer |
| *O agente não foi instalado* | O motivo e o que fazer vêm logo abaixo: em geral, o token venceu ou acabou |
| *Precisa de um administrador* | Quem abriu não é administrador do computador. Onde a política não deixa nem pedir a senha de um, abra o arquivo com a conta dele: Shift e botão direito mostram essa opção |

**O Windows protegeu o computador?** É o SmartScreen, com o arquivo que veio pelo navegador ou por e-mail: o agente não tem a assinatura
de uma empresa que a Microsoft conheça. Clique em **Mais informações** e em **Executar assim mesmo**. De uma pasta da rede, o Windows pode
só pedir para confirmar. Pela GPO ou por uma ferramenta da equipe, ninguém vê pergunta nenhuma.

## Em muitos de uma vez

O mesmo arquivo, com `/quiet`: não pergunta e não mostra nada. O token precisa valer para todos eles (**Máquinas**; 0 é sem limite).

| Por onde | Como |
|---|---|
| GPO | Copie o arquivo para uma pasta da rede que só as contas de computador leiam e só a equipe grave. Na GPO da OU, em Configuração do Computador › Políticas › Configurações do Windows › Scripts › Inicialização, adicione o arquivo, com o parâmetro `/quiet` |
| Intune e outras ferramentas de distribuição | A linha de instalação é `patchd-agente-0.90.0.exe /quiet`. Já instalado: existe `C:\Program Files\patchd\patchd-agent.exe` |
| PsExec | `PsExec.exe \\COMPUTADOR -h -c patchd-agente-0.90.0.exe /quiet` |
| WinRM | O comando pronto de cada computador sem agente está em [Descoberta](operacao.md#descoberta-de-rede-aula-237) |

**A GPO pode ficar.** Onde o agente já está, o arquivo não muda nada: não registra de novo, não gasta o token e não volta um agente que já
se atualizou. O computador novo da OU entra sozinho. Quando o token vencer, troque o arquivo.

O código de saída diz como foi: `0` é instalado (também quando o servidor não respondeu, e o registro ficou para depois); `1` e `2`, não.

## Falhou?

O passo a passo está em `C:\ProgramData\patchd\logs\instalacao.log`, também com o `/quiet`. Corrigido o motivo, abra o arquivo de novo. Com
um token novo, baixe o arquivo de novo: o token vai dentro dele.

**Só roda o que está liberado pelo hash?** (AppLocker, WDAC, antivírus) Cada token faz um arquivo diferente: libere o instalador pela pasta
da rede. O agente que fica no computador tem sempre o hash do publicado, o que aparece em Configuração › Agente.

## Preparar uma imagem, ou um notebook sem rede

- **Um notebook, sem rede**: o mesmo arquivo. O agente fica instalado e se registra quando a rede aparecer.
- **A imagem padrão**: em vez dos dois cliques, no PowerShell como administrador, na referência:

  ```powershell
  .\patchd-agente-0.90.0.exe install -offline -image
  ```

  O registro só acontece depois do `activate`, em cada computador implantado: o roteiro inteiro está em
  [operacao.md](operacao.md#instalação-offline-e-imagem-padrão-com-sysprep).

## O que fica no computador

- O agente, em `C:\Program Files\patchd`, igual ao publicado: sem o token. É o serviço `patchd-agent`.
- A identidade do computador e os registros, em `C:\ProgramData\patchd`, que só os administradores abrem. O token não fica lá.
- O instalador continua onde você o deixou: guarde-o como uma senha, ou apague-o.

**Atualizar** não passa por ele: o agente se atualiza sozinho, pela versão publicada no painel.

**Tirar o agente**, no PowerShell como administrador:

```powershell
& "C:\Program Files\patchd\patchd-agent.exe" service uninstall
```

A identidade fica: instalado de novo, o computador volta como o mesmo.

## Como o arquivo é feito

É o executável publicado, sem mudar um byte, seguido dos dados da instalação, do SHA-256 deles e de uma marca. O Windows não olha o que passa
do fim do programa; o agente olha, ao abrir. Um arquivo que chegou estragado se recusa a instalar. A cópia que vai para `Program Files` não
leva os dados.

Cada download fica na auditoria (`agente.instalador_windows`), sem o token.
