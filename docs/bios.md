# Controle da BIOS

**Computadores › Controle da BIOS** (`/painel/bios`) é a entrada de tudo o que o patchd faz na BIOS: parâmetros, senha e por onde o computador inicia.

## Um computador

Escreva o nome, o tombo ou a série. A aba **BIOS** dele abre com tudo numa página:

| Cartão | O que faz | Como funciona |
|---|---|---|
| **Resumo** | os mesmos itens para qualquer marca, com o que está fora do padrão | [bios-config.md](bios-config.md) |
| **Por onde este computador inicia** | mostra e muda a ordem; inicia **uma vez** pelo pen drive ou pela rede | [bios-inicializacao.md](bios-inicializacao.md) |
| **Senha** | sorteia, grava, guarda cifrada, revela com motivo | [bios-senha.md](bios-senha.md) |
| **Parâmetros** | muda as configurações, em português, com o nome da BIOS ao lado | [bios-config.md](bios-config.md) |
| **Abrir a BIOS sem procurar a tecla** | reinicia e para na tela da BIOS | [bios-config.md](bios-config.md), seção 11 |
| **O que mudou nesta BIOS** | quando, e se foi pelo patchd | [bios-mudancas.md](bios-mudancas.md) |

## Vários de uma vez

| Quero | Página | Serve para |
|---|---|---|
| Mudar **uma** configuração | *Parâmetros* (`/painel/bios/parametros`) | um valor, por prédio ou por modelo: [bios-config.md](bios-config.md), seção 13 |
| Uma **senha** diferente em cada um | *Senha* (`/painel/bios/lote`) | [bios-senha.md](bios-senha.md), seção 12 |
| A senha que **troca sozinha** | *Rotação das senhas* (`/painel/bios/rotacao`) | por prazo, ou depois de alguém ver: [bios-rotacao.md](bios-rotacao.md) |
| O **disco** antes do pen drive e da rede | *Inicialização* (`/painel/bios/inicializacao`) | [bios-inicializacao.md](bios-inicializacao.md) |
| O **padrão** da casa em todo o parque | *Padrão* (`/painel/bios/padrao`) | senha, ligar pela rede, boot por USB, volta da energia: [bios-config.md](bios-config.md), seção 9 |
| Os do mesmo modelo **iguais a um** que já está certo | na aba BIOS dele, *Deixar os iguais com a BIOS deste* | [bios-config.md](bios-config.md), seção 12 |

Todas seguem o mesmo caminho: escolher, **conferir** a lista, escrever o motivo, aplicar. Comece por um computador. Se a lista mudar entre a conferência e o
pedido, nada é enviado.

## O que vale em qualquer marca, e o que depende dela

| | HP, Dell e Lenovo | Outras marcas |
|---|---|---|
| Ordem de inicialização, iniciar uma vez pelo pen drive, abrir a BIOS | sim, em UEFI | sim, em UEFI |
| Ler e mudar parâmetros, definir a senha | sim, com Windows | não: a placa não oferece isso ao sistema |

Na Dell e na Lenovo há um limite para a **primeira** senha, que depende do modelo: [bios-senha.md](bios-senha.md).

## Quem pode

As máquinas virtuais ficam fora de tudo isso sozinhas, e um administrador pode pôr fora um servidor físico: [excecoes.md](excecoes.md).

Quem só lê vê o resumo, a ordem de inicialização e as consultas. Mudar qualquer coisa é do administrador, com motivo e registro na trilha.
