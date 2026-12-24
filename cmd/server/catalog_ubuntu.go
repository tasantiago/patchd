package main

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/catalog/osv"
	"github.com/tasantiago/patchd/internal/safego"
)

// ubuntuSource e ubuntuStore são o que a sincronização do Ubuntu usa; os testes passam
// versões falsas.
type ubuntuSource interface {
	ModifiedIDs(ctx context.Context, prefix string) ([]osv.Entry, error)
	Record(ctx context.Context, id string) (osv.Record, error)
}

type ubuntuStore interface {
	UbuntuVersions(ctx context.Context) (map[string]string, error)
	SaveUbuntuUSN(ctx context.Context, r osv.Record, modified string) error
}

// ubuntuResult resume uma sincronização.
type ubuntuResult struct {
	Listed    int // USNs na lista do OSV
	Pending   int // novas ou com data diferente da guardada
	Saved     int
	Withdrawn int // retiradas pelo Ubuntu: guardadas sem correções, fora das consultas
	Failed    int
	Missing   int // guardadas no banco e ausentes da lista: mantidas e avisadas
}

// osvFamily é um conjunto de avisos do OSV que o servidor guarda, todos na mesma tabela: o ecossistema de cada correção diz de quem é.
type osvFamily struct {
	name   string // o da fonte: ubuntu, debian
	prefix string // o começo dos IDs, para a lista já vir menor; vazio: todos
	keep   func(id string) bool
}

var (
	ubuntuFamily = osvFamily{"ubuntu", "USN-", func(id string) bool { return strings.HasPrefix(id, "USN-") }}
	debianFamily = osvFamily{"debian", "", debianAdvisory}
)

// Os avisos do Debian são numerados em ordem. Os de antes destes são de antes do Debian 11 (agosto de 2021), a versão mais velha que ainda recebeu
// correções em 2026: não servem a ninguém, e seriam mais 8 mil arquivos para baixar.
const (
	firstDSA = 4950
	firstDLA = 2735
)

var debianID = regexp.MustCompile(`^(DSA|DLA)-([0-9]{1,6})(-[0-9]+)?$`)

func debianAdvisory(id string) bool {
	m := debianID.FindStringSubmatch(id)
	if m == nil {
		return false
	}
	n, _ := strconv.Atoi(m[2])
	return m[1] == "DSA" && n >= firstDSA || m[1] == "DLA" && n >= firstDLA
}

// maxShownFailures limita as falhas impressas: numa primeira carga com a rede instável,
// milhares de linhas iguais esconderiam o resumo.
const maxShownFailures = 10

// syncUbuntu sincroniza as USNs.
func syncUbuntu(ctx context.Context, src ubuntuSource, st ubuntuStore, limit, workers int, out io.Writer) (ubuntuResult, error) {
	return syncOSV(ctx, ubuntuFamily, src, st, limit, workers, out)
}

// syncOSV baixa o modified_id.csv da distribuição e, dos avisos dela, só os novos ou com data
// diferente da guardada, na ordem da lista (as mais recentes primeiro). limit > 0 limita
// quantos são baixados nesta execução; o resto fica para a próxima. Os downloads correm
// em paralelo (workers); cada aviso é gravado na sua própria transação, e um que falha não
// impede os outros. Um aviso retirado é gravado como retirado.
func syncOSV(ctx context.Context, fam osvFamily, src ubuntuSource, st ubuntuStore, limit, workers int, out io.Writer) (ubuntuResult, error) {
	var res ubuntuResult
	list, err := src.ModifiedIDs(ctx, fam.prefix)
	if err != nil {
		return res, fmt.Errorf("lista do OSV (%s): %w", fam.name, err)
	}
	list = slices.DeleteFunc(list, func(e osv.Entry) bool { return !fam.keep(e.ID) })
	known, err := st.UbuntuVersions(ctx)
	if err != nil {
		return res, err
	}
	res.Listed = len(list)
	listed := make(map[string]bool, len(list))
	for _, e := range list {
		listed[e.ID] = true
	}
	for id := range known {
		if fam.keep(id) && !listed[id] {
			res.Missing++
		}
	}

	var todo []osv.Entry
	for _, e := range list {
		if known[e.ID] != e.Modified {
			todo = append(todo, e)
		}
	}
	res.Pending = len(todo)
	if limit > 0 && len(todo) > limit {
		todo = todo[:limit]
	}
	fmt.Fprintf(out, "  %s: %d avisos na lista, %d novos ou alterados, baixando %d\n", fam.name, res.Listed, res.Pending, len(todo))
	if res.Missing > 0 {
		fmt.Fprintf(out, "  %s: %d aviso(s) guardado(s) AUSENTE(S) da lista: mantido(s) no banco\n", fam.name, res.Missing)
	}
	if len(todo) == 0 {
		return res, nil
	}

	var (
		mu    sync.Mutex
		done  int
		start = time.Now()
		jobs  = make(chan osv.Entry)
		wg    sync.WaitGroup
	)
	report := func(e osv.Entry, withdrawn bool, err error) {
		mu.Lock()
		defer mu.Unlock()
		done++
		switch {
		case err != nil:
			res.Failed++
			if res.Failed <= maxShownFailures {
				fmt.Fprintf(out, "  %s FALHOU: %v\n", e.ID, err)
			}
		case withdrawn:
			res.Withdrawn++
		default:
			res.Saved++
		}
		if done%500 == 0 {
			fmt.Fprintf(out, "  %s: %d/%d em %s\n", fam.name, done, len(todo), time.Since(start).Round(time.Second))
		}
	}

	for range max(workers, 1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for e := range jobs {
				var r osv.Record
				err := safego.Try(func() (err error) { r, err = src.Record(ctx, e.ID); return err })
				if err != nil {
					report(e, false, err)
					continue
				}
				// A retirada também é gravada (sem correções): sem a linha guardada, ela
				// voltaria como "nova" na próxima execução.
				report(e, !r.Withdrawn.IsZero(), st.SaveUbuntuUSN(ctx, r, e.Modified))
			}
		}()
	}
	for _, e := range todo {
		select {
		case jobs <- e:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
	}
	close(jobs)
	wg.Wait()

	if res.Failed > maxShownFailures {
		fmt.Fprintf(out, "  ... e mais %d falhas\n", res.Failed-maxShownFailures)
	}
	fmt.Fprintf(out, "  %s: %d gravados, %d retirados, %d com falha, em %s\n",
		fam.name, res.Saved, res.Withdrawn, res.Failed, time.Since(start).Round(100*time.Millisecond))
	if ctx.Err() != nil {
		return res, fmt.Errorf("sincronização interrompida (%s): %w", fam.name, ctx.Err())
	}
	return res, nil
}
