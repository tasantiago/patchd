package hoststate

import (
	"sync"
	"time"
)

// O cache das sondas dos volumes do Windows (P6). Saber se uma letra é volume local de verdade,
// e o barramento e o modelo do disco, custa abrir o volume e duas perguntas ao dispositivo
// (disks_windows.go, probeVolume), e a sentinela lê os discos a cada minuto. A resposta não
// muda enquanto o volume é o mesmo: guardada por letra, vale enquanto o número de série do
// volume (que GetVolumeInformation devolve junto com o sistema de arquivos) for o mesmo, e por
// no máximo probeTTL. Outro disco na mesma letra tem outro número de série: pergunta de novo.

type volumeProbe struct {
	local      bool
	bus, model string
}

type probeEntry struct {
	serial uint32
	probe  volumeProbe
	at     time.Time
}

type probeCache struct {
	mu sync.Mutex
	m  map[string]probeEntry
}

// probeTTL: mesmo com o número de série igual, pergunta de novo depois disto.
const probeTTL = 6 * time.Hour

// get devolve a sonda da letra: a guardada (mesma série, dentro do prazo) ou uma nova.
// hasSerial false (o volume não disse o número de série): pergunta sempre e não guarda.
func (c *probeCache) get(letter string, serial uint32, hasSerial bool, now time.Time, probe func() volumeProbe) volumeProbe {
	if !hasSerial {
		return probe()
	}
	c.mu.Lock()
	e, ok := c.m[letter]
	c.mu.Unlock()
	if ok && e.serial == serial && now.Sub(e.at) >= 0 && now.Sub(e.at) < probeTTL {
		return e.probe
	}
	p := probe()
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]probeEntry{}
	}
	c.m[letter] = probeEntry{serial: serial, probe: p, at: now}
	c.mu.Unlock()
	return p
}
