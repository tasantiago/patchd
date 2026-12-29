# Provisionamento, na prática

O caminho de um computador, do pedido à entrega, com o que cada pessoa faz em cada tela. Os detalhes e os porquês estão em [provisionamento.md](provisionamento.md).

## Antes do primeiro: uma vez só

Quem faz é o administrador do painel.

1. **Tenha o agente publicado.** O pen drive leva o agente da versão que está em Configuração › Agente. Sem ela, a ficha diz por que não gera o pacote.
2. **Cadastre a imagem**, em Provisionamento › **Imagens** › *Cadastrar uma imagem*:
   - escolha o instalador (Windows, Ubuntu, Fedora e RHEL, ou Debian) e o sistema: se um não serve para o outro, o patchd diz;
   - no Windows, diga se é *a da Microsoft, como veio* ou *a nossa, já personalizada (.wim)*;
   - escreva a conta local de administrador (por exemplo, `suporte`). A senha é sorteada para cada computador;
   - se vocês ativam por KMS ou pelo Active Directory, marque *Ativação por volume*;
   - se os computadores entram num domínio, escreva o nome dele;
   - em *O que a mídia diz*, cole a saída do comando que aparece ali: o patchd confere a edição e o número da imagem.
3. **Escreva o roteiro da casa**, na aba do mesmo nome: os passos que só vocês conhecem, e o termo que a pessoa assina. É opcional.
4. **Faça o pen drive de instalação** com a ferramenta da Microsoft (Media Creation Tool). Ele serve para todos os computadores daquela imagem.

### Com a imagem de vocês (.wim)

1. No computador de referência, instale o Windows e os programas. **Não ponha o agente do patchd** nem entre no domínio: a ficha faz isso em cada um.
   Trabalhe **sem internet**: conectado, o Windows atualiza a loja (e o sysprep recusa) e o Edge (e a captura para com o erro 6).
2. Desligue a criptografia do disco. Depois, num Prompt de administrador:
   `reagentc /disable`
   `C:\Windows\System32\Sysprep\sysprep.exe /generalize /oobe /shutdown`
   O primeiro guarda na imagem o ambiente de recuperação: sem ele, os computadores ficam sem o *Restaurar o PC*.
3. Capture, ligando por um pen drive do Windows (Shift+F10):
   `dism /Capture-Image /ImageFile:E:\install.wim /CaptureDir:C:\ /Name:"Padrao da casa" /CheckIntegrity`
4. No pen drive de instalação, na pasta `sources`, apague o `install.esd` (ou `install.wim`) da Microsoft e ponha o de vocês, com o nome `install.wim`.
   Passou de 4 GB, o que é comum? Divida-o:
   `dism /Split-Image /ImageFile:C:\imagens\install.wim /SWMFile:E:\sources\install.swm /FileSize:3800`
5. No cadastro da imagem, escolha *a nossa, já personalizada (.wim)*. O número dentro do arquivo é 1, quando há uma imagem só.

O patchd não recebe nem guarda o `.wim`: ele continua na pasta de vocês, e o cadastro diz onde está.

## Cada computador

### 1. Abrir a ficha (quem atende)

Em **Provisionamento**, escreva o tombo, a série ou o nome no campo do alto. O leitor de código de barras serve.

O que o patchd já sabe vem preenchido. Confira a imagem, o nome na rede, o setor e quem vai usar, e clique em **Abrir a ficha**. Nada é apagado até aqui.

*É uma troca?* Abra *Troca, chamado e motivo* e diga qual computador sai. O setor, a sala e a pessoa vêm dele.

### 2. Autorizar (administrador)

Na ficha, leia as conferências: alguém usando agora, arquivos que só existem nele, tombo que não bate. Escreva o tombo para confirmar e clique em **Autorizar a
formatação**. Vale por alguns dias. Também dá pelo Telegram, com o código do autenticador.

### 3. Fazer o pen drive (técnico)

Quer ver antes o que ele faria? **Simular o pen drive**, no alto da ficha, mostra os passos e não gera nada.

1. Na ficha, em *Baixe os arquivos da ficha*, escolha o disco: *o técnico escolhe na tela*, ou *apagar o disco interno inteiro, sem perguntar*. Este último vale **uma vez**; no Linux, o
   computador precisa estar na rede.
2. Clique em **Baixar os arquivos (.zip)**.
3. Extraia e copie o `autounattend.xml` e a pasta `patchd` para a **raiz** do pen drive de instalação.

No Ubuntu, no Fedora e no RHEL, os arquivos vão num segundo pen drive; a ficha diz o rótulo que ele precisa ter.

### 4. Instalar (técnico)

*A ficha diz que a BIOS não inicia por pen drive?* O administrador clica em **Liberar o pen drive na BIOS** antes de alguém ir até o computador.

1. Confira o tombo e a série na plaqueta.
2. Ligue o cabo de rede e o pen drive, e abra o menu de inicialização: F12 na maioria; F9, F11 ou Esc em outros. Se ele já está no patchd, nem precisa da tecla: na aba **BIOS**, *Só na próxima vez*, escolha o pen drive.
   Se o Windows ainda liga, é mais fácil: na tela de entrada, segure **Shift**, clique em **Reiniciar** e escolha *Usar um dispositivo*.
3. Espere. Se for o computador errado, ele para **antes de tocar no disco** e avisa na tela.
   Com a imagem de vocês, a janela do instalador pode ficar em branco por alguns minutos: não feche. Ele reinicia sozinho.

O Windows entra com o nome certo, a conta local, o domínio (se for o caso) e o agente. Você pode acompanhar pela ficha, pela **Bancada** ou pelo Telegram.

### 5. Conferir e entregar (quem atende)

Quando o agente fala com o servidor, a ficha passa sozinha para *pronto para entregar*, e o canal avisa.

1. Clique em **Conferir e entregar**. O que falta vem primeiro, cada item com o botão para resolver.
   Em **BIOS**, *Aplicar o padrão* bloqueia o pen drive de novo e traz a senha da placa para o registro novo.
2. Marque os passos do roteiro da casa.
3. Imprima (Ctrl+P), se vocês usam o papel com assinatura.
4. Escreva quem recebeu e clique em **Registrar a entrega**.

O relatório fica guardado como estava naquela hora.

## Muitos de uma vez

1. **Vários, por planilha**: copie as colunas da planilha e cole. O patchd mostra tudo antes de abrir as fichas.
2. **Autorizar vários**: libera juntos os que não têm nenhum aviso.
3. **Um pen drive para vários**: um pacote só para os que recebem a mesma imagem. Cada computador acha a própria ficha pelo número de série.
   Não tire o pen drive no primeiro reinício.
4. **Etiquetas**: imprima e cole no gabinete. O QR abre a ficha.
5. **Bancada › Modo TV**: na tela da oficina.

## Se algo der errado

| O que aparece | O que fazer |
|---|---|
| *A instalação parou. Nada foi apagado* | A tela diz o motivo: não é o computador da ficha (confira a série na etiqueta), o prazo venceu, ou um arquivo não foi copiado inteiro (copie de novo) |
| Nenhum disco na tela do instalador | Falta o driver. Na configuração da placa, mude VMD, RST ou RAID para AHCI |
| O instalador pede a chave do produto | Marque *Ativação por volume* na imagem, ou escolha *Não tenho a chave do produto* |
| O Windows voltou, e a ficha não percebeu | Na ficha, em *Se algo mudou*, diga o nome dele |
| O pen drive fica pronto, mas o prazo venceu | Autorize outra vez e baixe de novo |
| Precisa refazer | O mesmo pen drive serve até 3 vezes. Ele pergunta antes de instalar por cima; no Linux, com *apagar sem perguntar*, quem libera é a ficha |
| Parou no meio, faltou energia, ou o instalador deu erro | Veja em [Quando a instalação não termina](provisionamento-recuperacao.md) |

**Guarde o pen drive como uma senha**: ele tem a senha da conta local e o token do computador. Terminou, apague o `autounattend.xml` e a pasta `patchd`.
