# Antes de formatar

*"Formataram meu computador e sumiu tudo."* O que está no servidor não se perde. O que se perde é o que ninguém lembrou que estava só ali: a
pasta no disco C, o correio antigo guardado num arquivo, o banco do Access do setor, o certificado digital instalado por arquivo.

Na aba **Diagnóstico** do computador, *Vai formatar ou trocar este computador?* abre a folha **Antes de formatar**. O botão **Ler o computador**
pede a leitura; com ele ligado, leva de alguns segundos a três minutos. A folha sai no papel (Ctrl+P), com um quadrinho para marcar o que já foi
guardado.

## O que a folha traz

| Parte | O que é |
|---|---|
| **Por pessoa** | Cada pasta da conta com arquivos: quantos, quanto ocupam e de quando é o mais novo. Quem tem mais vem primeiro |
| Correio guardado no computador | Cada `.pst`: o arquivo do Outlook que não está no servidor |
| Banco de dados | Cada arquivo do Access e do Firebird (`.mdb`, `.accdb`, `.fdb`, `.gdb`) |
| Certificado digital | O de quem está com a sessão aberta (Windows). No token ou no cartão, não se perde; instalado por arquivo, é preciso ter o arquivo e a senha |
| **Fora das pastas das pessoas** | As pastas que alguém criou na raiz dos discos, e as de dados do Linux (`/srv`, `/var/www`, os bancos) |
| **Pergunte à pessoa** | O que o patchd não lê: favoritos do navegador, notas autoadesivas, licença presa ao computador |
| **Refazer depois** | As pastas de rede e as impressoras de hoje, pelo diagnóstico, que é pedido junto |
| Programas e anotações | O que está instalado hoje, e o que a equipe fixou sobre o computador |

## O que não aparece, e por quê

- **A pasta que mora na rede:** a folha diz de quem é, e que não se perde.
- **O arquivo que está só na nuvem** (o OneDrive "sob demanda"): entra na contagem à parte. Pasta do OneDrive traz o lembrete de conferir se ele
  terminou de sincronizar.
- **Atalhos** e os arquivos que o sistema põe em toda pasta. Uma Área de Trabalho só com atalhos não aparece.
- **As pastas dos programas** (`AppData`, `Library`): só o correio é procurado ali.

## O que é lido

Nomes de pasta, tamanhos, quantidades e datas. **Nenhum arquivo é aberto nem copiado**, nenhum atalho é seguido e nada na rede é lido. Dos
arquivos, só aparecem os nomes dos `.pst` e dos bancos. Nada disso roda sozinho: só quando alguém pede, e o pedido fica na auditoria
(`formatar.ler`).

Quem vê: atendimento e administrador ([perfis.md](perfis.md)).

## Limites

- Precisa do agente desta versão; o anterior é avisado na folha.
- **A leitura é de um momento.** A folha avisa quando ela não é do dia. Leia de novo antes de apagar.
- Para em três minutos ou um milhão e meio de arquivos, e diz que parou.
- No Mac, sem o Acesso Total ao Disco ([macos.md](macos.md)), o sistema não deixa ler a pasta das pessoas, e a folha diz isso.
- Outro disco ou partição (`D:`) aparece com o aviso de que formatar o do sistema não o apaga.
- **Ela não faz a cópia.** Diz o que copiar.
