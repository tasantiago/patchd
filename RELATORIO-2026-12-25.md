# Relatório do dia: pentest e SIEM (25/12/2026)

**Achei oito falhas atacando o patchd, e corrigi as oito.** A mais grave: quem copiasse o instalador da rede podia registrar um Mac inventado e receber
a senha de administrador de todos os Macs. O patchd também passou a mandar os eventos de segurança ao SIEM, mas isso só começa quando você ligar.

O ataque foi só contra um servidor de teste. Nada foi instalado em produção, e o `.env` não foi tocado. As correções valem depois que você atualizar o
servidor e publicar a versão nova do agente.

## O que você precisa fazer

1. **Atualizar o servidor e publicar o agente novo.** A migração do banco (0145) roda sozinha.
2. **Só se a senha de suporte comum dos Macs está guardada no patchd:** procure Macs que ninguém reconhece em Computadores, porque um deles pode tê-la
   recebido. Eu não tenho como saber, sem acesso à produção. Depois, em *Assumir a conta de suporte*, marque os Macs certos: cada um ganha uma senha só
   dele, e a comum deixa de valer.
3. **Ligar o envio ao SIEM**, em Configuração › Parâmetros › SIEM, com o endereço do coletor (`tls://servidor:6514`). O botão **Mandar um evento de
   teste** fica em Configuração › Auditoria. O passo a passo e as 33 regras de detecção estão em [docs/siem.md](docs/siem.md).
4. **Proteger o ramo `main` no GitHub** (Settings › Branches: exigir PR com o CI verde, proibir o push forçado). Hoje, uma credencial vazada muda o
   código direto. Só você pode fazer isso.

## As falhas

| Nº | Gravidade | O que dava para fazer | Agora |
|---|---|---|---|
| W26 | **Alta** | Registrar um Mac inventado e receber a senha de administrador comum dos Macs | A senha só vai para o Mac que uma pessoa marcou |
| W24 | Média | Encher o disco do servidor pela internet, sem token | O pedido e o log têm tamanho máximo |
| W25 | Média | Registrar milhares de computadores falsos com um instalador copiado | No máximo 200 a cada 15 minutos por endereço, e pelo relé; o excesso gera aviso |
| W27 | Média | No Linux, um usuário comum parar o inventário e as atualizações do próprio computador | O agente não espera mais por um arquivo que não é comum |
| W28 | Média | Invadir o servidor e apagar a única cópia da trilha de auditoria | Com o SIEM ligado, há uma cópia fora |
| W29 | Média | Registrar um computador falso com o nome de um verdadeiro, sem a TI perceber | O painel e o robô avisam que há dois, com serial e data |
| W30 | Baixa | Um texto enorme num formulário fazia a página não abrir | O endereço de volta tem tamanho máximo, em todo o painel |
| W31 | Baixa | Um caractere inválido na descrição de um script dava erro e deixava um arquivo perdido no disco | O texto é conferido antes |

Cada uma tem um teste, para não voltar. Os detalhes, com a categoria da OWASP, estão em [docs/seguranca-owasp.md](docs/seguranca-owasp.md).

Também corrigi dois defeitos que não eram de segurança: a fila do SIEM crescia sem limite quando ele ficava fora do ar, e a leitura do estado do Mac
parava com uma resposta estranha do sistema.

## O que foi atacado

- **O painel:** quase 6 mil páginas e perto de 30 mil envios de formulário, um campo de cada vez, com os três perfis e sem login. Nenhum perfil alcançou o
  que não devia, e nenhum texto de um computador virou código na tela.
- **Os agentes:** mais de 13 mil pedidos malformados. Nenhum derrubou o servidor.
- **O servidor em si:** ataque automático com o OWASP ZAP, acessos simultâneos com detector de erro de memória, e o banco caindo no meio do uso. Ele
  recusa tudo sem o banco e volta sozinho.
- **O SIEM:** o envio foi testado com um servidor de syslog de verdade (rsyslog). Derrubado no meio, os eventos esperaram e chegaram uma vez só.

## O que não foi testado

- **O Vision One, o QRadar e o Elastic.** O formato segue o padrão deles, e as regras passam no validador oficial, mas nenhum recebeu um evento.
- **O Windows e o Mac** só foram testados pelas máquinas do CI, não atacados à mão.
- **O ZAP parou no limite de 25 minutos**, sem percorrer tudo.

## O que ainda dá para fazer contra o patchd

- **Quem tem o instalador ainda registra um computador falso**, enquanto o token valer. É o preço do token único, que você escolheu. O falso não recebe
  mais a senha dos Macs, e aparece no painel. Token com prazo curto diminui o risco.
- **A senha padrão da BIOS em lote** vai para os computadores que aparecem na prévia. Confira a lista antes de confirmar.

## Para você decidir

- **O certificado para assinar os programas.** Faltou dizer uma coisa na minha resposta de hoje: ele **não tira na hora** o aviso azul do Windows
  (SmartScreen), que só some quando o arquivo ganha reputação. O que ele melhora logo é o alarme falso do antivírus. Para a rede interna, o
  certificado feito pelo próprio AD, de graça, costuma bastar. Para eu dizer se o seu token serve, preciso saber de qual tipo ele é e se vocês têm o
  AD CS.
- **Quatro ramos de teste no GitHub** (`inst/sonda`, `inst/sonda-arm`, `av/sonda` e `linux/sonda`) podem ser apagados. Não apaguei, pela sua regra.

As entregas são as PRs #220 a #225. O plano está na fase 19 do [PLANO.md](PLANO.md).
