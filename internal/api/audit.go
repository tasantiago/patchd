package api

import (
	"context"
	"net/http"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// Trilha de auditoria (Aula 15.13). Cada ação que muda alguma coisa pelo painel, cada login
// (aceito ou recusado) e cada exportação vira um evento no banco, ao lado da linha de log de
// sempre: o log é para operar (e gira); a trilha é para responder, meses depois, "quem
// aprovou isso?" ou "quem exportou a lista de máquinas?".
//
// A gravação é melhor esforço: se o banco falhar, a ação já aconteceu e não se desfaz; o
// erro vai para o log como ERROR ("auditoria não gravada"), para a monitoração pegar.

// auditTimeout: a gravação não espera o navegador (o contexto da requisição pode ter sido
// cancelado depois da ação), mas também não segura a resposta.
const auditTimeout = 5 * time.Second

// audit registra a ação de quem está na sessão.
func (a *api) audit(r *http.Request, s panel.Session, action, target, detail string) {
	a.auditAs(r, s.Username, s.Source, action, target, detail)
}

// auditAs registra uma ação sem sessão (login recusado, por exemplo).
func (a *api) auditAs(r *http.Request, user, source, action, target, detail string) {
	e := store.AuditEvent{At: a.now(), Username: user, Source: source, Action: action, Target: target, Detail: detail,
		Remote: remoteIP(r), RequestID: RequestID(r.Context())}
	a.record(r.Context(), e)
}

// auditRefusal guarda a recusa de quem ainda não entrou. Cada uma é uma linha no banco, e sem senha
// nenhuma dá para mandar milhares por segundo: passou de refusalsAudited por endereço, o resto fica
// só no log do servidor, e a última linha diz isso.
func (a *api) auditRefusal(r *http.Request, user, source, action, detail string) {
	switch a.limiter.take(a.now(), quota{"aud\x00" + limitAddr(remoteIP(r)), refusalsAudited}) {
	case 0:
		return
	case refusalsAudited:
		detail += " (as próximas recusas deste endereço, por 15 minutos, ficam só no log do servidor)"
	}
	a.auditAs(r, user, source, action, "", detail)
}

// auditTelegram registra uma ação feita pelo robô do Telegram (docs/telegram.md), em nome da
// conta do painel vinculada. Remote diz de onde veio: "telegram".
func (a *api) auditTelegram(ctx context.Context, user, source, action, target, detail string) {
	a.record(ctx, store.AuditEvent{At: a.now(), Username: user, Source: source, Action: action, Target: target, Detail: detail,
		Remote: "telegram"})
}

// auditServer registra o que o próprio servidor fez, sem ninguém pedir na hora.
func (a *api) auditServer(ctx context.Context, action, target, detail string) {
	a.record(ctx, store.AuditEvent{At: a.now(), Username: "patchd", Source: "automático", Action: action, Target: target, Detail: detail})
}

func (a *api) record(ctx context.Context, e store.AuditEvent) {
	if e.Username == "" {
		e.Username = "(desconhecido)"
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), auditTimeout)
	defer cancel()
	if err := a.store.RecordAudit(ctx, e); err != nil {
		a.logger.Error("auditoria não gravada", "action", e.Action, "error", err, "request_id", e.RequestID)
	}
}

// auditActions: as ações da trilha, como aparecem no painel (Aula 15.14) e na linha de
// comando. A chave é o que fica no banco; mudar o texto não muda a trilha.
var auditActions = []struct{ Key, Label string }{
	{"login.ok", "Login"},
	{"login.recusado", "Login recusado"},
	{"login.bloqueado", "Login bloqueado (tentativas)"},
	{"login.ataque", "Muitas senhas erradas do mesmo endereço"},
	{"registro.ataque", "Computadores demais registrados do mesmo lugar"},
	{"login.codigo_recusado", "Senha certa, código do autenticador errado"},
	{"login.codigo_bloqueado", "Senha certa, códigos errados demais: travado por 15 minutos"},
	{"login.codigo_reserva", "Login com código de reserva"},
	{"fator.cadastrar", "Segundo fator cadastrado"},
	{"fator.reserva", "Códigos de reserva trocados"},
	{"fator.remover", "Segundo fator removido pela própria pessoa"},
	{"fator.zerar", "Segundo fator de outra conta removido"},
	{"sessao.sair", "Saída"},
	{"sessao.encerrar", "Sessão encerrada"},
	{"conta.bloqueada", "Conta bloqueada: não vale mais no AD"},
	{"conta.liberada", "Conta liberada: voltou a valer no AD"},
	{"conta.conferir", "Contas do AD conferidas pelo painel"},
	{"sessao.encerrar_todas", "Sessões de um usuário encerradas"},
	{"ad.testar", "Teste de login no AD"},
	{"oidc.testar", "Teste do RHBK"},
	{"usuario.criar", "Usuário local criado"},
	{"usuario.senha", "Senha de usuário local trocada"},
	{"usuario.remover", "Usuário local removido"},
	{"token.criar", "Token de registro criado"},
	{"token.renovar", "Token de registro renovado"},
	{"token.revogar", "Token de registro revogado"},
	{"token.recusados_limpar", "Lista de registros recusados limpa"},
	{"agente.baixar", "Agente baixado"},
	{"agente.instalador_windows", "Instalador do Windows baixado"},
	{"agente.instalador_mac", "Instalador do Mac baixado"},
	{"agente.instalador_linux", "Instalador do Linux baixado"},
	{"patch.aprovar", "Item aprovado"},
	{"patch.aprovar_lote", "Lote aprovado"},
	{"patch.aprovar_correcao", "Correção aprovada"},
	{"patch.revogar", "Aprovação revogada"},
	{"terceiros.aprovar", "Instalador aprovado"},
	{"terceiros.revogar", "Aprovação de instalador revogada"},
	{"terceiros.macs", "Atualização de programas pedida aos Macs"},
	{"terceiros.baixar", "Download de instalador pedido"},
	{"terceiros.excluir", "Versão de instalador excluída"},
	{"patrimonio.importar", "Patrimônio importado"},
	{"cobertura.lista", "Lista de computadores conferida"},
	{"cobertura.lista_apagar", "Lista de computadores apagada"},
	{"cobertura.dispensar", "Computador dispensado do agente"},
	{"cobertura.contar", "Computador dispensado volta a contar"},
	{"descoberta.faixa", "Faixa de descoberta alterada"},
	{"descoberta.varrer", "Varredura de rede iniciada"},
	{"descoberta.credencial", "Credencial de instalação Windows alterada"},
	{"descoberta.instalar", "Instalação automática do agente Windows"},
	{"maquina.mesclar", "Registros de equipamento mesclados"},
	{"script.bundle", "Pacote de script alterado"},
	{"script.executar", "Bundle de script executado"},
	{"job.criar", "Job criado"},
	{"correcao.pedir", "Correção rápida pedida"},
	{"job.cancelar", "Job cancelado"},
	{"autoatendimento.oferta", "Oferta do autoatendimento gravada"},
	{"autoatendimento.remover", "Programa fora do autoatendimento"},
	{"autoatendimento.oferta_lote", "Ofertas do autoatendimento gravadas em lote"},
	{"telegram.autenticador", "Autenticador do Telegram cadastrado"},
	{"descoberta.etiqueta", "Endereço da rede etiquetado"},
	{"descoberta.etiqueta_remover", "Etiqueta de endereço removida"},
	{"telegram.codigo", "Código de vínculo do Telegram gerado"},
	{"telegram.canal_teste", "Mensagem de teste no canal do Telegram"},
	{"telegram.vincular", "Telegram vinculado"},
	{"telegram.desvincular", "Vínculo do Telegram desfeito"},
	{"telegram.codigo_errado", "Código do autenticador errado (Telegram)"},
	{"telegram.bloqueado", "Telegram travado (tentativas)"},
	{"autoatendimento.pedido", "Pedido do autoatendimento atendido"},
	{"autoatendimento.recusado", "Pedido do autoatendimento recusado"},
	{"autoatendimento.solicitacao", "Pedido do autoatendimento aguardando a TI"},
	{"autoatendimento.aprovar", "Pedido do autoatendimento aprovado pela TI"},
	{"autoatendimento.reprovar", "Pedido do autoatendimento recusado pela TI"},
	{"autoatendimento.sugestao", "Sugestão de programa do usuário"},
	{"autoatendimento.sugestao_resposta", "Sugestão de programa respondida pela TI"},
	{"campanha.criar", "Campanha criada"},
	{"campanha.alterar", "Campanha alterada"},
	{"campanha.arquivar", "Campanha arquivada"},
	{"campanha.desarquivar", "Campanha de volta à lista"},
	{"campanha.excluir", "Campanha excluída"},
	{"janela.definir", "Janela definida"},
	{"janela.remover", "Janela removida"},
	{"janela.predio", "Janela do prédio gravada"},
	{"janela.predio-remover", "Janela do prédio removida"},
	{"janela.predio-desativar", "Janela do prédio desativada"},
	{"janela.predio-ativar", "Janela do prédio ativada"},
	{"janela.predio-legada", "Janela do grupo antigo aplicada ao prédio"},
	{"janela.lote", "Janelas gravadas em lote"},
	{"janela.lote-remover", "Janelas removidas em lote"},
	{"maquina.anel", "Máquina mudou de grupo de implantação"},
	{"maquina.anel_lote", "Máquinas mudaram de grupo de implantação"},
	{"predio.grupo", "Prédio ligado a grupo de implantação"},
	{"predio.grupo_remover", "Vínculo de prédio removido"},
	{"predio.grupo_excecoes", "Exceções do prédio devolvidas ao vínculo"},
	{"faixa.grupo", "Faixa de IP ligada a grupo de implantação"},
	{"faixa.grupo_remover", "Faixa de IP de grupo removida"},
	{"maquina.anel_devolver", "Máquinas devolvidas às regras dos grupos"},
	{"grupo.nome", "Nome do grupo de implantação"},
	{"maquina.aposentar", "Máquina aposentada"},
	{"maquina.restaurar", "Máquina restaurada"},
	{"bios.senha.preparar", "Senha da BIOS sorteada e guardada"},
	{"bios.senha.revelar", "Senha da BIOS revelada"},
	{"bios.senha.gravar", "Gravação da senha da BIOS pedida"},
	{"bios.senha.resolver", "Senha da BIOS incerta resolvida"},
	{"terminal.pedir", "Terminal: pedido pelo Telegram (a pessoa da máquina decide)"},
	{"terminal.negado", "Terminal: pedido pelo Telegram não permitido"},
	{"terminal.abrir", "Terminal: sessão aberta (com o motivo)"},
	{"terminal.comando", "Terminal: comando enviado"},
	{"terminal.fechar", "Terminal: sessão fechada"},
	{"exportar.csv", "Exportação CSV"}, {"exportar.xlsx", "Exportação Excel"},
	{"acesso.negado", "Acesso negado (perfil)"},
	// Aula 18.1: a linha de comando (patchd-server no terminal) e a retenção da trilha.
	{"cli.job.keygen", "Chave de jobs gerada (terminal)"},
	{"cli.bios.export", "BIOS: cópia de emergência feita (terminal, cifrada)"},
	{"cli.bios.rekey", "Chave da guarda da BIOS trocada (terminal)"},
	{"cli.bios.keygen", "Chave da guarda da BIOS gerada (terminal)"},
	{"cli.job.create", "Job criado (terminal)"},
	{"cli.job.cancel", "Job cancelado (terminal)"},
	{"cli.campaign.create", "Campanha criada (terminal)"},
	{"cli.campaign.pause", "Campanha pausada (terminal)"},
	{"cli.campaign.resume", "Campanha retomada (terminal)"},
	{"cli.campaign.cancel", "Campanha cancelada (terminal)"},
	{"cli.ring.set", "Máquinas mudaram de grupo de implantação (terminal)"},
	{"cli.ring.window", "Janela definida (terminal)"},
	{"cli.building.window", "Janela de prédio alterada (terminal)"},
	{"cli.machine.retire", "Máquina aposentada (terminal)"},
	{"cli.machine.restore", "Máquina restaurada (terminal)"},
	{"cli.token.create", "Token de registro criado (terminal)"},
	{"cli.token.renew", "Token de registro renovado (terminal)"},
	{"cli.token.revoke", "Token de registro revogado (terminal)"},
	{"cli.user.create", "Usuário local criado (terminal)"},
	{"cli.user.password", "Senha de usuário local trocada (terminal)"},
	{"cli.user.factor-reset", "Segundo fator de uma conta removido (terminal)"},
	{"cli.user.delete", "Usuário local removido (terminal)"},
	{"cli.package.fetch", "Instalador baixado (terminal)"},
	{"cli.package.install", "Job de programa criado (terminal)"},
	{"cli.package.approve", "Instalador aprovado (terminal)"},
	{"cli.package.revoke", "Aprovação de instalador revogada (terminal)"},
	{"cli.release.publish", "Versão do agente publicada (terminal)"},
	{"cli.release.withdraw", "Oferta de versão do agente retirada (terminal)"},
	{"cli.retention.apply", "Retenção aplicada (terminal)"},
	{"cli.repo-cache.prune", "Cache de repositórios limpo (terminal)"},
	{"auditoria.retencao", "Eventos antigos da auditoria apagados"},
	// Aula 18.5: notificações por e-mail.
	{"notificacao.teste", "Notificação de teste enviada"},
	{"cli.notify.test", "Notificação de teste enviada (terminal)"},
	{"cli.telegram.test", "Mensagem de teste no canal do Telegram (terminal)"},
	// Aula 19.1: aparência do painel.
	{"aparencia.logo", "Logotipo do painel trocado"},
	{"aparencia.logo_remover", "Logotipo do painel removido"},
	// Aula 19.2: parâmetros pela tela.
	{"parametro.alterar", "Parâmetro alterado pela tela"},
	{"parametro.restaurar", "Parâmetro restaurado para o .env"},
	{"siem.testar", "Envio ao SIEM testado"},
	{"parametro.sessoes", "Sessões encerradas: grupo de acesso tirado da lista"},
	{"cli.settings.reset", "Parâmetro restaurado para o .env (terminal)"},
	{"cli.session.create", "Sessão de varredura aberta (terminal)"}, // Aula 20.4
	{"cli.session.end", "Sessões de varredura encerradas (terminal)"},
	// O RustDesk saiu do patchd em 11/12/2026: os rótulos ficam para os eventos antigos da trilha.
	{"maquina.acesso_remoto", "Acesso remoto pelo RustDesk aberto (removido)"},
	{"maquina.acesso_remoto_senha", "Senha temporária do RustDesk gerada (removido)"},
	{"maquina.acesso_remoto_encerrar", "Senha temporária do RustDesk encerrada (removido)"},
	{"tela.abrir", "Tela remota pedida"},
	{"tela.abrir_sem_pergunta", "Tela remota pedida, sem perguntar (exceção)"},
	{"tela.sem_pergunta.autorizar", "Exceção: a tela deste computador abre sem perguntar"},
	{"tela.sem_pergunta.encerrar", "Exceção da Tela remota encerrada"},
	{"bios.excecao.criar", "Computador posto fora do controle da BIOS"},
	{"bios.excecao.encerrar", "Computador de volta ao controle da BIOS"},
	{"tela.encerrar", "Tela remota encerrada"},
	{"tela.supervisao_encerrar", "Tela remota de outro admin encerrada (supervisão)"},
	{"vizinhos.varrer", "Varredura da rede de uma máquina (vizinhos)"},
	// Integridade da trilha (migração 0097).
	{"auditoria.conferir", "Integridade da auditoria conferida"},
	// As que ficaram sem rótulo (a trilha mostrava a chave crua); o teste das ações confere.
	{"alerta.reconhecer", "Alerta reconhecido"},
	{"alerta.antivirus.reconhecer", "Alerta de computador sem antivírus reconhecido"},
	{"bios.config.job", "Configurações da BIOS: alteração pedida"},
	{"bios.boot.lote", "Disco primeiro na inicialização, em lote"},
	{"bios.parametro.lote", "Um parâmetro da BIOS mudado em lote"},
	{"bios.boot.job", "Ordem de inicialização: mudança pedida"},
	{"bios.senha.herdar", "Senha da BIOS trazida do registro anterior"},
	{"bios.senha.ficha", "Senha da BIOS para digitar mostrada na ficha"},
	{"bios.senha.adotar", "Senha da BIOS digitada na bancada posta na guarda"},
	{"bios.iguais.lote", "BIOS dos iguais ajustada à de um computador"},
	{"bios.minima.definir", "Versão mínima da BIOS definida"},
	{"bios.minima.retirar", "Versão mínima da BIOS retirada"},
	{"bios.padrao.lote", "Padrão da BIOS aplicado em lote"},
	{"bios.copia.baixar", "BIOS: cópia de emergência baixada (cifrada)"},
	{"bios.auto.parar", "BIOS: o automático parou sozinho"},
	{"bios.auto.continuar", "BIOS: o automático mandado continuar"},
	{"bios.senha.lote", "Senhas da BIOS sorteadas em lote"},
	{"bios.senha.padrao", "Senha padrão da BIOS definida"},
	{"bios.senha.padrao.remover", "Senha padrão da BIOS removida"},
	{"campanha.reenviar", "Campanha: reenvio pedido"},
	{"campanha.repetir", "Campanha: repetição ligada ou mudada"},
	{"campanha.repetir.parar", "Campanha: repetição desligada"},
	{"campanha.repeticao.criar", "Campanha criada pela repetição"},
	{"campanha.repeticao.pulada", "Campanha que repete: não executou"},
	{"limpeza.criar", "Limpeza de temporários pedida"},
	{"localizacoes.andares", "Andares dos prédios alterados"},
	{"maquina.aposentar_lote", "Máquinas aposentadas em lote"},
	{"maquina.excluir", "Máquina excluída"},
	{"maquina.ligar", "Máquina ligada pela rede (Wake-on-LAN)"},
	{"entrega.automatica", "Entrega automática: job criado no contato do computador"},
	{"patch.entrega", "Entrega automática de uma correção: ligada, parada ou retomada"},
	{"terceiros.entrega", "Entrega automática de um programa: ligada, parada ou retomada"},
	{"padronizacao.excluir", "Padronização excluída"},
	{"padronizacao.salvar", "Padronização salva"},
	{"pergunta.criar", "Pergunta ao parque feita"},
	{"formatar.ler", "Leitura antes de formatar pedida"},
	{"programa.remover", "Remoção de programa pedida"},
	{"programa.instalar", "Instalação de programa pedida (Linux)"},
	{"maquina.recado", "Recado na tela da máquina"},
	{"conversa.abrir", "Conversa com a pessoa aberta"},
	{"conversa.chamar", "Atenção da pessoa chamada na conversa"},
	{"conversa.encerrar", "Conversa com a pessoa encerrada"},
	{"maquina.anotacao", "Anotação da máquina"},
	{"admin_local.trocar", "Senha do administrador local: troca pedida"},
	{"admin_local.revelar", "Senha do administrador local revelada"},
	{"admin_local.ligar", "Conta do administrador local: ligar para o atendimento"},
	{"admin_local.consertar", "Conta de suporte mexida por fora: conserto pedido pelo patchd"},
	{"admin_local.consertar.parar", "Conta de suporte: o patchd parou de consertar, porque se repetiu"},
	{"admin_local.senha_de_hoje", "Conta de suporte dos Macs: senha de hoje guardada"},
	{"admin_local.senha_de_hoje.apagar", "Conta de suporte dos Macs: senha de hoje apagada"},
	{"admin_local.assumir_lote", "Conta de suporte: assumida em lote"},
	{"filevault.ligar", "FileVault: ligado com a conta de suporte"},
	{"filevault.pedir", "FileVault: pedido à pessoa"},
	{"filevault.cancelar", "FileVault: pedido desfeito"},
	{"filevault.guardar", "FileVault: chave nova pedida para a guarda"},
	{"filevault.conferir", "FileVault: conferência da chave pedida"},
	{"filevault.trocar", "FileVault: troca da chave pedida"},
	{"filevault.revelar", "FileVault: chave de recuperação revelada"},
	{"admin_tempo.dar", "Administrador por tempo limitado: dado a uma pessoa"},
	{"admin_tempo.tirar", "Administrador por tempo limitado: retirado antes do prazo"},
	{"maquina.isolar", "Computador isolado da rede"},
	{"maquina.voltar_rede", "Computador devolvido à rede"},
	{"provisionamento.imagem", "Imagem de instalação cadastrada ou alterada"},
	{"provisionamento.preparar", "Ficha de provisionamento aberta"},
	{"provisionamento.alterar", "Ficha de provisionamento alterada"},
	{"provisionamento.autorizar", "Formatação de um computador autorizada"},
	{"provisionamento.desautorizar", "Autorização de formatação desfeita"},
	{"provisionamento.grupos", "Computador provisionado entrou em grupos da Padronização"},
	{"provisionamento.roteiro", "Roteiro da casa ou termo de entrega alterado"},
	{"provisionamento.passos", "Passos do roteiro da casa marcados numa ficha"},
	{"provisionamento.liberar", "Pen drive liberado para apagar o computador (outra vez, ou outro disco)"},
	{"provisionamento.pendrive", "Pen drive de instalação baixado, com um token da ficha"},
	{"provisionamento.iso", "Instalação pela ISO mandada: apaga o disco de um computador"},
	{"provisionamento.iso-sequencia", "Sequência de instalação da ISO cadastrada ou alterada"},
	{"provisionamento.iso-pasta", "Pasta de imagens da ISO cadastrada ou alterada"},
	{"provisionamento.pronto", "Computador de uma ficha apontado como pronto"},
	{"provisionamento.entregar", "Entrega de um computador registrada"},
	{"provisionamento.cancelar", "Ficha de provisionamento cancelada"},
	{"desaparecido.abrir", "Computador marcado como roubado, perdido ou não localizado"},
	{"desaparecido.encerrar", "Caso de computador desaparecido encerrado"},
	{"ajuda.avaliar", "Atendimento avaliado pela pessoa"},
	{"ajuda.telefone", "Pedido de ajuda aberto pela TI, por telefone"},
	{"ajuda.pedir", "Pedido de ajuda pela Central"},
	{"impressora.cadastro", "Impressora da Central: incluída, alterada ou apagada"},
	{"ajuda.guia", "Guia Como fazer: incluído, alterado ou apagado"},
	{"ajuda.foto", "Foto da tela num pedido de ajuda: mandada ou aberta"},
	{"ajuda.corrigir", "Correção pedida por quem usa o computador, pela Central"},
	{"ajuda.resposta_pronta", "Resposta pronta do atendimento"},
	{"sistema.cadastro", "Sistema da instituição conferido: incluído, alterado ou apagado"},
	{"sistema.manutencao", "Manutenção programada de um sistema: marcada ou cancelada"},
	{"aviso.publicar", "Aviso da TI publicado"},
	{"aviso.encerrar", "Aviso da TI encerrado"},
	{"ajuda.responder", "Resposta de quem pediu ajuda"},
	{"ajuda.encerrar", "Pedido de ajuda encerrado por quem pediu"},
	{"ajuda.atender", "Pedido de ajuda atendido"},
	{"programa.regra_incluir", "Programa posto na lista de não autorizados"},
	{"programa.regra_tirar", "Programa tirado da lista de não autorizados"},
	{"programa.excecao", "Exceção de programa não autorizado numa máquina"},
	{"programa.remover_nao_autorizado", "Remoção de programas não autorizados pedida"},
	{"programa.remover_duplicados", "Remoção de programas duplicados pedida"},
	{"script.configurar", "Pacotes de scripts configurados"},
	{"script.plantao", "Pacotes de scripts liberados ou tirados do plantão"},
	{"shield.ajuste_xp", "Shield: XP ajustado"},
	{"shield.andares", "Shield: nomes dos andares"},
	{"shield.competicao", "Shield: grupo de competição salvo"},
	{"shield.competicao_excluir", "Shield: grupo de competição excluído"},
	{"shield.excecao", "Shield: exceção concedida"},
	{"shield.excecao_revogar", "Shield: exceção revogada"},
	{"shield.missao", "Shield: missão salva"},
	{"shield.missao_estado", "Shield: situação da missão alterada"},
	{"shield.politica", "Shield: política alterada"},
	{"shield.zerar", "Shield: pontuação zerada"},
	{"terceiros.incluir", "Programa de terceiros incluído"},
	{"terceiros.editar", "Programa de terceiros editado"},
	{"terceiros.enviar", "Instalador próprio enviado"},
	{"terceiros.excluir_programa", "Programa de terceiros excluído"},
	{"terceiros.fonte", "Fonte do instalador alterada"},
	{"terceiros.tentar_aberto", "Programa: tentar instalar com ele aberto"},
	{"visionone.config", "Vision One: configuração alterada"},
	{"visionone.sincronizar", "Vision One: sincronização pedida"},
	{"visionone.testar", "Vision One: conexão testada"},
	{"visionone.token_apagado", "Vision One: token apagado"},
}

// AuditLabel: o rótulo da ação; a chave quando não há (ação de uma versão mais nova).
func AuditLabel(key string) string {
	for _, x := range auditActions {
		if x.Key == key {
			return x.Label
		}
	}
	return key
}
