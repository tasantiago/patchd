package protocol

// CapabilityRestartInto (docs/bios-config.md, seção 11): o agente reinicia o computador e o deixa numa tela, em vez de voltar ao sistema: a da BIOS
// ou, no Windows, as opções de inicialização. Os anteriores recusam o job, por causa do campo novo.
const CapabilityRestartInto = "reiniciar-tela-v1"
