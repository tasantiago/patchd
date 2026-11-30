# Localizações físicas — prédios e andares

Em **Configuração › Localizações**, o administrador vê os prédios do patrimônio
e cadastra, em cada um, as regras de andar: uma expressão regular do IPv4
(Go/RE2) ou uma faixa de IP (`10.1.2.0/24`, `10.1.2.10-50`, `10.1.2.*`), cada
uma com o nome do andar. O prédio continua vindo do patrimônio; a expressão
vale antes da faixa, e entre as faixas do prédio vale a mais específica. O
cadastro independe de ativar o Shield ou de atingir o mínimo de máquinas no
ranking.

Use exatamente o mesmo nome para duas VLANs do mesmo andar. As regras são
específicas do prédio e continuam visíveis mesmo se não houver máquinas nelas
naquele momento; o nome vazio remove a regra.

O Shield usa os nomes na próxima avaliação e agrega as faixas com o mesmo nome
dentro do prédio. A regra de privacidade do ranking permanece. As faixas não
são mostradas na Central. Os nomes legados da política Shield continuam valendo
quando não houver um vínculo novo; o campo vazio remove apenas o novo vínculo.
O cadastro não inicia jobs. (As faixas de IP dos antigos grupos de implantação
saíram com eles, na migração 0094: as já nomeadas por prédio continuam aqui.)

A migração 0084 cria a tabela de vínculos físicos. A alteração é administrativa
e auditada. Os andares cadastrados aqui são os mesmos que as campanhas por prédio e
andar, a página Automação › Prédios e implantação e o Shield usam, pelo mesmo resolvedor
de localização (docs/implantacao-por-predio.md).

## Como os nomes aparecem

Os nomes de prédio e sala vêm do patrimônio, quase sempre em maiúsculas, e as telas os
mostram formatados ("FÓRUM CENTRAL" vira "Fórum Central", "BLOCO A" fica "Bloco A"). A chave
continua sendo o texto do patrimônio, sem mudança: filtros, regras e CSV usam o original.

As siglas que devem ficar em maiúsculas além das genéricas (algarismos romanos e TI) — as da
instituição — ficam em **Configuração › Parâmetros › Aparência › Siglas nos nomes de lugar**
(separadas por vírgula; letras e números, até 12 cada). Nenhuma sigla de instituição é
gravada no código.

## Regras independentes por andar

Todos os prédios do patrimônio são apresentados, mesmo sem equipamentos ou faixas prévias. Em cada prédio, cadastre nome do andar e regex Go/RE2 para o IPv4 principal (ex.: `^10\.12\.1\.[0-9]+$`). Regras iguais em prédios diferentes são independentes. Regras com o mesmo nome agregam; nomes diferentes que correspondem ao mesmo IP deixam o andar sem atribuição. A tela mostra contagens por regra, sem correspondência e conflitos. As contagens por regra podem se sobrepor. Faixas antigas continuam como fallback quando nenhuma regex corresponde. Alterar uma regra não muda campanhas já criadas (os alvos e o andar de cada um ficam gravados na criação); nas próximas liberações, a máquina que saiu do andar escolhido não recebe job. As janelas de manutenção são por prédio, em Automação › Prédios e implantação.
