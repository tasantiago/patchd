# Relatório da manhã: a BIOS sob controle, e a sua imagem no pen drive (28 e 29/12/2026)

**Está tudo no `main`.** A sua imagem personalizada (`.wim`) funciona no pen drive da ficha. E a BIOS tem agora uma página só, **Computadores › Controle da BIOS**, para parâmetros, senha e inicialização, num computador ou em vários.

Nada foi instalado em produção, nenhum arquivo seu foi apagado e o `.env` não foi tocado.

## O que você precisa fazer

1. **Atualizar o servidor.** O banco ganha duas tabelas (migrações 0161 e 0162). Elas entram sozinhas.
2. **Deixar o agente se atualizar.** Ele é quem lê e muda a ordem de inicialização, abre a BIOS sem a tecla e lê os certificados. Até lá, os computadores aparecem em *Não se sabe*.
3. **Abrir Computadores › Controle da BIOS** e olhar os números: quem está sem senha, quem tenta um pen drive antes do disco, quem ainda só tem os certificados de 2011.
4. **Testar num computador de bancada**, um de cada fabricante, a sua imagem, a troca da ordem de inicialização e a parada na BIOS. O que está aqui foi provado em máquina virtual.
5. **Decidir sobre a sua PR #267**, que mexe nas mesmas telas do provisionamento. Ela passou a ter conflito com o que entrou. Deixei a junção pronta e testada no ramo `juntar/267`; não juntei, porque a PR é sua.

## A sua imagem (.wim)

**Funciona.** Fiz o caminho inteiro numa máquina virtual: um Windows 11 com um programa a mais, generalizado, capturado (7 GB) e dividido no pen drive. Em 16 minutos o computador
estava pronto, com o nome da ficha, o seu programa e o agente registrado. Nenhuma senha sobrou no disco.

Três cuidados, que a própria tela ensina: prepare o computador de referência **sem internet**, **sem o agente** e com a **criptografia desligada**.

O patchd não recebe nem guarda o arquivo. Ele continua na pasta de vocês.

O caminho inteiro, tela por tela, está em `docs/provisionamento-passo-a-passo.md`.

## O Controle da BIOS

Era isto que você tinha pedido, e na primeira parte da noite eu tinha entendido outra coisa: telas de consulta. Agora há o controle.

| Quero | Num computador | Em vários |
|---|---|---|
| **Mudar um parâmetro** | já existia; ficou junto do resto | **novo**: escolha a configuração, veja como ela está no parque, e mude por prédio ou por modelo |
| **Senha** | já existia; o cartão saiu de *Hardware* e veio para a aba **BIOS** | já existia; **novo**: trocar de uma vez as senhas que alguém já viu |
| **Por onde inicia (boot)** | **novo**: ver a ordem, mudá-la, pôr o disco primeiro, ou iniciar **uma vez** pelo pen drive, sem F12 | **novo**: quem tenta um pen drive ou a rede antes do disco, e a correção em lote |

- O boot vale para **qualquer marca**, no Windows e no Linux, e não usa a senha da BIOS. Parâmetros e senha continuam sendo HP, Dell e Lenovo, com Windows.
- Em lote, o caminho é sempre o mesmo: conferir a lista, escrever o motivo, aplicar. Comece por um.
- Mudar a ordem suspende o BitLocker até o próximo reinício: combine o reinício para logo.
- **Tirar a senha da BIOS pelo painel continua não existindo.** Foi uma decisão sua, de quando a guarda nasceu, e eu a mantive. Se quiser, por exemplo para devolver um computador, é só pedir.

O guia está em `docs/bios.md`.

## O resto da BIOS

| O que há de novo | Para quê |
|---|---|
| **Reiniciar e parar na tela da BIOS** | Ninguém mais procura F2, F10 ou Del. É para quem está na frente do computador |
| **Versões da BIOS por modelo** | Quem está atrasado em relação aos iguais. Você pode dizer a mínima que a casa exige |
| **A BIOS na ficha** | Antes de formatar, libera o pen drive. Na entrega, bloqueia de novo, traz a senha da placa e confere o resto |
| **Deixar os iguais com a BIOS deste** | Acerte um computador na mão e leve aos outros do mesmo modelo, com conferência antes |
| **O que mudou na BIOS, e quem mudou** | Pelo patchd ou por fora. O canal avisa se alguém tirar a senha, desligar o Secure Boot ou liberar o pen drive |
| **Certificados do Secure Boot** | Os da Microsoft de 2011 venceram este ano. A lista mostra quem já recebeu os novos e onde a troca falhou |

Dois avisos:

- O padrão da BIOS ganhou um item, *Volta a ligar depois de faltar luz*. Computadores que estavam conformes podem aparecer com ele a corrigir. Nada muda até você aplicar.
- *Por fora do patchd* não é acusação: pode ter sido a própria equipe, na bancada.

## O FOG Project

Li a documentação dele. Vieram de lá a versão mínima por modelo, a imagem aplicada pelo DISM e a ideia de não depender da tecla. A análise está em `docs/fog.md`.

**Instalar sem pen drive não entrou.** Pela rede, qualquer um que dissesse a série de um computador receberia a senha dele, e é preciso mexer no DHCP da casa. De dentro do Windows,
seria formatar de longe, do jeito que um vírus de resgate faz, e a Trend acusaria. O documento diz o que eu faria se um dia fizer falta.

## Defeitos que achei e consertei

Os três primeiros eram meus, e só as provas em máquina virtual os mostraram:

- **A parada na BIOS não funcionava no Windows.** O comando do sistema falha na primeira vez e, mesmo assim, deixa a placa programada: o próximo reinício pararia na BIOS sem
  ninguém na frente. Agora o agente trata os dois casos, e um teste roda o comando de verdade a cada mudança.
- **A imagem da casa parava antes de começar**, com "nada foi apagado".
- **A comparação da BIOS levaria um minuto e meio** com 3.500 computadores. Leva um segundo e meio, e a tela *Padrão da BIOS*, que você já usava, ficou dez vezes mais rápida.
- **A página com erro escondia os botões, no painel inteiro.** Se a entrega era recusada, o que a pessoa escreveu se perdia.
- **A planilha chamava de "computador novo" um que está no parque.** Agora ela o acha pelo tombo que está no nome.
- **"HP HP ProDesk"** virou "HP ProDesk", em todas as telas.
- **Em Campanhas, um prédio de nome comprido alargava a página inteira**, no celular e no computador. As telas da BIOS entraram no teste que pega isso; nenhuma estava lá.
- **O painel deixaria alguém pôr uma tela da própria placa antes do disco**, e o computador ficaria parado nela. A prova no Linux mostrou. Agora o painel e o agente recusam.
- **"Acertar o relógio" não funcionava justo em quem estava com a hora errada.** O pedido vale meia hora, e quem confere o prazo é o relógio do computador: adiantado, ele recusava
  por "vencido". Agora esse pedido não depende da hora, e as outras recusas dizem que horas o computador acha que são.
- **Reinício "uma vez pelo pen drive" cancelado no computador.** A escolha ficava na placa por mais de 20 minutos: na prova em Windows, o reinício seguinte caiu no pen drive.
  Agora ela sai cinco a seis minutos depois da hora marcada, mesmo sem rede.
- **Sem o fuso definido no painel, o Windows da ficha entrava no fuso do Pacífico**, em silêncio. A ficha agora avisa, com o caminho para acertar.

## O que tirei, e o que ficou por fazer

- **Parar nas opções de inicialização do Windows** saiu: o Windows não deixa o agente pedir isso. A tela ensina o atalho que faz o mesmo: Shift + Reiniciar, na tela de entrada.
- **Nada disto rodou numa BIOS de verdade** (HP, Dell, Lenovo). A suspensão do BitLocker ao mudar a ordem só passou por teste de código: as máquinas virtuais não têm o disco criptografado.
- **O patchd mostra os certificados, mas não os troca**: numa placa com defeito, não dá para desfazer de longe. O caminho da Microsoft está em `docs/bios-certificados.md`.
- O meu ambiente foi trocado no meio da noite. Refiz o que ainda não estava no GitHub; nenhum código se perdeu.

## Como foi testado

Cada PR passou pelos testes do servidor e do agente, com PostgreSQL, em Linux, Windows e Mac, pela análise de segurança e pelos antivírus do CI (Defender e ClamAV). As telas foram
conferidas no navegador, no computador e no celular, com nomes longos e acessibilidade. As consultas novas foram medidas com 3.500 computadores.

Em máquina virtual, do pen drive ao computador registrado: a imagem capturada, a imagem que veio com o agente dentro por
engano (a identidade dele saiu), um pen drive para vários e o disco escolhido na tela.

A ordem de inicialização, num Windows 11 (pelo painel) e num Ubuntu: o disco primeiro, o pen drive primeiro, e uma vez só pelo pen drive e pela rede. Depois da vez única, o
reinício seguinte voltou ao sistema. Cancelado no computador, também: a escolha saiu da placa.

"Acertar o relógio" num computador com a hora errada passou só pelos testes do código. Na máquina virtual a correção rodou, mas o próprio Windows já tinha acertado a hora antes.

A parada na BIOS, no Windows e no Linux: o pedido no painel, o aviso na tela, o computador parado na BIOS e a volta ao sistema. O cancelamento foi conferido com o comando de verdade
em dois Windows do CI: o recado sai da placa.
