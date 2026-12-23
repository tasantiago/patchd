# Como fazer: os guias da TI na Central

A mesma dúvida chega dez vezes por semana: instalar a impressora do andar, trocar a senha, entrar no
Wi-Fi. Um guia de cinco linhas responde a todas, na hora e fora do expediente.

## Escrever

**Pedidos de ajuda › Como fazer: os guias da Central**, no painel. Só o admin grava e apaga; quem atende e
o perfil leitura leem.

- **Título** (até 80 letras): com as palavras que a pessoa usaria. "Instalar a impressora do corredor", e não
  "Procedimento de mapeamento de fila".
- **Assunto**: os mesmos do pedido de ajuda.
- **Passo a passo** (até 2000 letras): uma linha por passo. Endereços `https://` viram links; o resto é texto.

Por onde começar: o assunto que mais se repete em [Números do atendimento](pedir-ajuda.md#números-do-atendimento).
Num pedido resolvido, **Fazer um guia com esta solução** abre o formulário com o que foi escrito ao resolver.
O texto da pessoa não vai junto: pode ter nome e ramal. Reescreva antes de gravar.

Todos os computadores veem todos os guias: não ponha senha nem dado de ninguém. Cabem até 200.

## Onde a pessoa vê

- Na aba **Como fazer** da Central, com busca. A aba aparece quando há o primeiro guia. A busca é feita no
  próprio computador: o que a pessoa procura não vai ao servidor.
- No **pedido que ninguém assumiu ainda**: até dois guias que combinam com o que ela escreveu.
- Na aba **Pedir ajuda**, um lembrete antes do formulário.
- Em [Resolver um problema](resolver.md), junto do resultado. No *Estou sem internet* e no *A VPN não conecta*, os do assunto
  *Internet ou rede* aparecem mesmo sem palavra em comum.
- **Sem rede:** a Central guarda uma cópia, renovada uma vez por dia, e a aba funciona sem o servidor. Vale escrever ao menos o de
  como ligar a VPN de casa.
- Pelo terminal: `patchd-agent selfservice guides`, ou `guides -name impressora` para buscar.

## Saber se serve

Cada guia pergunta **Resolveu?** O "não" leva direto ao pedido de ajuda. O painel mostra quantas vezes ajudou
e marca **reveja o texto** quando há 3 "não" ou mais, e mais "não" do que "sim". O guia nesse estado deixa de
ser sugerido sozinho; na busca, continua.

- Um voto por conta em cada guia; votar de novo troca o voto. Mudar o texto zera os votos.
- O banco guarda um resumo da conta, para contar uma vez só, e o painel mostra apenas os totais.

## Para quem atende

A página do pedido mostra **Guias que combinam**. **Indicar à pessoa** põe a resposta na caixa, com o nome do
guia, para ajustar e mandar.

Na trilha: `ajuda.guia` (incluído, alterado, apagado).

## Limites

- Só texto e links: sem imagem.
- O que combina é achado por palavras em comum. Um título com as palavras de quem pergunta acerta mais.
- Precisa do agente e do servidor desta versão em diante.
