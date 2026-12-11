package jobs

// TypeNeighbors (docs/vizinhos.md): o agente varre a própria rede (até 1.024 endereços em
// volta dele, nas portas de protocol.NeighborPorts) e manda os vizinhos que responderam no
// próximo check-in. Sem parâmetros: a rede é a da máquina, nunca uma faixa vinda do servidor.
const TypeNeighbors = "vizinhos"
