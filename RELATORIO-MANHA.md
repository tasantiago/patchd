# Relatório da manhã: a BIOS sob controle, e a sua imagem no pen drive (28 e 29/12/2026)

@@RESUMO@@

Nada foi instalado em produção, nenhum arquivo seu foi apagado e o `.env` não foi tocado.

## O que você precisa fazer

1. **Atualizar o servidor.** O banco ganha duas tabelas (migrações 0161 e 0162). Elas entram sozinhas.
2. **Deixar o agente se atualizar.** Ele é quem abre a BIOS sem a tecla e lê os certificados. Até lá, os computadores aparecem em *Não se sabe*.
3. **Olhar duas listas novas** em Computadores › Versões da BIOS: *Certificados do Secure Boot* e *Mudanças na BIOS*.
4. **Testar com um computador de bancada** a sua imagem e a parada na BIOS. O que está aqui foi provado em máquina virtual, não numa HP, Dell ou Lenovo de verdade.
5. **Decidir sobre a sua PR #267**, que mexe nas mesmas telas. @@267@@

## A BIOS

| O que há de novo | Para quê |
|---|---|
| **Reiniciar e parar na tela da BIOS**, ou na escolha do pen drive | Ninguém mais procura F2, F10 ou F12. É para quem está na frente do computador |
| **Versões da BIOS por modelo** | Quem está atrasado em relação aos iguais. Você pode dizer a mínima que a casa exige |
| **A BIOS na ficha** | Antes de formatar, libera o pen drive. Na entrega, bloqueia de novo, traz a senha da placa e confere o resto |
| **Deixar os iguais com a BIOS deste** | Acerte um computador na mão e leve aos outros do mesmo modelo, com conferência antes |
| **O que mudou na BIOS, e quem mudou** | Pelo patchd ou por fora. O canal avisa se alguém tirar a senha, desligar o Secure Boot ou liberar o pen drive |
| **Voltar a ligar depois de faltar luz** | Entrou no padrão da BIOS. Só vale quando você aplicar |
| **Certificados do Secure Boot** | Os da Microsoft de 2011 venceram este ano. A lista mostra quem já recebeu os novos e onde a troca falhou |

Dois cuidados:

- O padrão da BIOS ganhou um item. Computadores que estavam *conformes* podem aparecer com *Volta a ligar depois de faltar luz* a corrigir.
- *Por fora do patchd* não é acusação: pode ter sido a própria equipe, na bancada.

## O provisionamento

As telas foram todas refeitas: cada uma diz onde o computador está e o que fazer agora, com um botão principal só. No celular, nada mais fica cortado.

@@WIM@@

O caminho inteiro, tela por tela, está em `docs/provisionamento-passo-a-passo.md`.

## O FOG Project

Li a documentação dele. Vieram de lá a versão mínima por modelo, a imagem aplicada pelo DISM e a ideia de não depender da tecla. A análise está em `docs/fog.md`.

**Instalar sem pen drive não entrou.** Pela rede, qualquer um que dissesse a série de um computador receberia a senha dele, e é preciso mexer no DHCP da casa. De dentro do
Windows, seria formatar de longe, do jeito que um vírus de resgate faz, e a Trend acusaria. O documento diz o que eu faria se um dia fizer falta.

## Defeitos que achei e consertei

- **A página com erro escondia os botões, no painel inteiro.** Se a entrega era recusada, o que a pessoa escreveu se perdia.
- **A planilha chamava de "computador novo" um que está no parque**, quando o patrimônio não foi importado. Agora ela o acha pelo tombo que está no nome.
- **"HP HP ProDesk"** virou "HP ProDesk", em todas as telas.
- **Sem nenhuma imagem cadastrada**, dava para chegar a um formulário impossível de gravar.

## O que ficou por fazer

- Nada disto rodou numa BIOS de verdade. Comece por um computador de cada fabricante.
- O patchd **mostra** os certificados, mas não os troca: numa placa com defeito, não dá para desfazer de longe. O caminho da Microsoft está em `docs/bios-certificados.md`.
- O contêiner em que trabalho foi trocado no meio da noite. Refiz o que ainda não estava no GitHub; nada se perdeu do código.

@@TESTE@@
