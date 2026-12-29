# Quando a instalação não termina

O que fazer, conforme o ponto em que ela parou. Vale para o computador que está numa [ficha de provisionamento](provisionamento.md).

**Antes de tudo: o disco já foi tocado?** A ficha responde. Se a história diz *A instalação começou*, *O sistema está no disco* ou *O instalador parou com erro*, trate o disco
como apagado. Se não diz, o pen drive parou antes; no Windows, que não tem rede nessa hora, quem responde é a tela: *Nada foi apagado*.

## Em que ponto parou

| O que se vê | O disco | O que fazer |
|---|---|---|
| *Este não é o computador da ficha* | Como estava | Tire o pen drive. Confira a etiqueta; se a ficha está com a série errada, corrija-a e gere outro pen drive |
| *O pen drive não está como saiu do painel*, ou *não está inteiro* | Como estava | Copie os arquivos de novo. Se repetir, troque o pen drive |
| *A autorização venceu*, ou *não está mais autorizada* | Como estava | Se a data que a tela mostra está errada, acerte-a na BIOS. Se está certa, autorize de novo na ficha e gere outro pen drive |
| *O servidor do patchd não responde* | Como estava | Faça o que a tela diz: ela separa a falta de endereço de rede, o relógio errado e o servidor que não se alcança. Ele pergunta de novo sozinho |
| *O espelho dos pacotes não respondeu* | Como estava | Abra o endereço dele noutro computador da mesma rede. Fora do ar por muito tempo: tire o espelho da imagem, autorize de novo e gere outro pen drive |
| *Não enxerga nenhum disco interno* | Como estava | Na BIOS, mude VMD, RST ou RAID para AHCI (ou NVMe). No Windows, ou [leve o driver](provisionamento.md#4-o-pen-drive-de-instalação) |
| *Este computador tem 2 discos internos* | Como estava | Gere o pen drive com o disco escolhido na tela |
| *O disco não é o que se esperava* | Como estava | Trocaram o disco? Libere na ficha. Não trocaram? Confira se é o computador certo |
| *Já apagou este computador uma vez* | Já instalado, ou pela metade | O sistema novo liga sem o pen drive? Então terminou. Se não liga, libere na ficha e deixe instalar de novo |
| *O instalador parou com erro* | Pela metade | Leia na ficha o que ele escreveu. Disco com defeito: troque. Rede ou pacote: resolva, libere na ficha e deixe instalar de novo |
| A tela parou, e a ficha diz que faz tempo que ele não dá sinal | Pela metade | Veja se há uma pergunta na tela. Se travou, desligue, e siga a linha de cima |
| Faltou energia no meio | Pela metade | Ligue pelo pen drive de novo. Ele para e pede para liberar: é de propósito |
| O sistema novo liga, e a ficha não percebeu | Instalado | Espere dez minutos com rede. Depois, em *O computador já voltou, e a ficha não percebeu?*, diga o nome dele; ou [instale o agente à mão](computador-novo.md) |
| *O domínio recusou o arquivo* (no `instalacao.txt` do pen drive) | Instalado | Entre no domínio à mão, ou gere outro arquivo com o `djoin` |

## O que continua valendo

- **Cancelar a ficha não traz nada de volta.** Depois de começar, os arquivos antigos só existem na cópia feita [antes de formatar](antes-de-formatar.md). Se faltou alguma coisa e ninguém
  copiou, pare de usar o disco: cada gravação diminui a chance de quem faz recuperação.
- **Instalar de novo pede uma decisão.** Libere na ficha, ou autorize outra vez. Um pen drive esquecido no computador não apaga sozinho.
- **Pela terceira vez no mesmo ponto, não insista.** Veja em [Resultados por modelo](provisionamento.md#que-imagem-deu-certo-em-que-modelo) se a imagem já deu certo naquele modelo. Se não deu, o
  problema é da imagem ou do driver, e não daquele computador.

## Pôr o computador para trabalhar hoje

1. Entregue outro à pessoa, e abra a ficha dele como [troca](provisionamento.md#trocar-um-computador-por-outro): a entrega compara com o que ela tinha.
2. Devolva os arquivos a partir da cópia feita antes.
3. O que falhou volta à bancada, sem pressa.

Deixe na bancada um pen drive com a mídia oficial do sistema, sem os arquivos do patchd: ele liga qualquer computador da casa, abre um terminal para olhar o disco e não apaga nada sozinho.

## Isto não foi provado em equipamento

Cada mensagem da tabela tem teste, e os scripts do Linux rodam de verdade nele. A recuperação inteira, num computador interrompido no meio da instalação, ainda precisa ser feita uma vez
na bancada, com cada sistema.
