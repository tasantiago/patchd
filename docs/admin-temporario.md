# Administrador por tempo limitado

A pessoa precisa instalar o driver do scanner, está longe, e o computador pede a senha de um administrador. Dar a
senha da TI pelo telefone é o pior caminho; ir até lá leva a tarde. Aqui, um administrador do painel deixa **a
própria pessoa** ser administradora do computador dela por um tempo, e o computador desfaz sozinho.

## Usar

- **No pedido de ajuda:** o quadro **Administrador por tempo limitado** já vem com a pessoa e o motivo. Escolha de 15
  minutos a 8 horas. A pessoa recebe a explicação no próprio pedido.
- **Na página do computador**, aba Segurança: para quem está com a sessão aberta ali.

Vale no **Windows**, no **macOS** e no **Linux**. Quando o computador pedir a senha de administrador, a pessoa digita **o usuário e a
senha dela**. Não precisa sair da conta. No fim do prazo, volta ao normal; **Tirar agora** acaba antes.

Só o administrador do painel dá. Cada vez fica na trilha (`admin_tempo.dar`, com o motivo) e sai no canal das ações
sensíveis. **Segurança dos dispositivos** mostra quem está administrador agora, no parque.

## Como funciona

1. O servidor manda um job assinado com a conta e os minutos. O computador desligado tem 1 hora para aparecer; depois
   disso, nada acontece.
2. O agente grava o prazo **antes** de pôr a pessoa no grupo local de administradores. Se ele não consegue gravar, ela
   não entra.
3. A cada 30 segundos, e ao ligar, o agente confere o prazo, mesmo sem contato com o servidor. Se o sistema recusar a
   retirada, ele tenta de novo e o painel mostra o motivo.
4. Voltar o relógio não estica o prazo: ele acaba na hora.

**No Linux**, a pessoa não entra em grupo nenhum: o grupo `sudo` ou `wheel` só valeria depois de sair da conta. O agente põe duas regras, com
o prazo dentro delas:

- a do **`sudo`**, em `/etc/sudoers.d/patchd-tempo-<número da conta>`, para o terminal. Ela passa pelo `visudo` antes de valer, e o próprio
  `sudo` a recusa depois da hora, mesmo que o agente tenha parado. O `sudo` do Ubuntu 26.04 (o `sudo-rs`) não conhece o prazo: nele, a regra
  sai quando o agente a apaga;
- a do **polkit**, para as janelas que pedem a senha de um administrador (a loja de programas, os Ajustes). No Ubuntu 22.04, que tem o polkit
  antigo, ela não guarda a hora: sai quando o agente a apaga.

No openSUSE, o `sudo` pede a senha do `root` a todos; a regra diz que, para esta pessoa e só ela, vale a própria senha. Lá, também é o agente que
encerra o prazo.

O agente recusa grupos, contas do sistema e quem já é administrador sem prazo (tiraria um direito que não foi ele quem
deu). Controlador de domínio não participa. Nas conferências de segurança, quem está por tempo limitado não aparece como
administrador fora do esperado.

## Limites

- Durante o prazo, a pessoa é administradora **de verdade**: pode instalar o que quiser, criar outra conta de
  administrador e até parar o agente. Dê o menor tempo que resolve, a quem você confia. Se o prazo passar de 15 minutos
  sem o computador confirmar a saída, o painel alerta; administrador novo que sobrar aparece na conferência de sempre.
- O programa que a pessoa deixou aberto como administrador continua assim até fechar.
- Uma política de grupo que controla os membros do grupo (*Grupos Restritos*) pode tirar a pessoa antes do prazo.
- No Windows, é preciso a sessão aberta com uma conta do domínio ou do computador; a conta só da nuvem (Entra ID) não foi
  testada.
- No Mac, quem já é administrador por um grupo do domínio conta como administrador sem prazo, e o agente recusa.
- No Linux, é preciso o `sudo` instalado, e o `/etc/sudoers` ler a pasta `/etc/sudoers.d` (de fábrica, lê). Sem isso, o agente recusa e diz. Sem o `sudo`, o quadro traz o botão que o instala.
