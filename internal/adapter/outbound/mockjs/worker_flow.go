package mockjs

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
)

// Este arquivo é o lado do trabalhador das respostas em fluxo (SSE), do
// WebSocket e dos temporizadores. O trabalhador continua sem relógio próprio
// e sem escrever nada que o pai não pediu: o pai entrega um lote de eventos —
// um temporizador venceu, uma mensagem chegou, uma conexão fechou — e recebe
// as ações que os callbacks pediram. As closures moram no runtime
// persistente da coleção; as conexões e os relógios, no pai (flow.go).

// pendente é um handle async cuja promessa espera um temporizador que ele
// armou. nome é o da fonte do mock, para a posição de um erro.
type pendingCall struct {
	promise *goja.Promise
	name    string
}

// conversationEnd é o que fecha uma conversa com o pai, seja ela um chamar ou
// um lote: as ações (as do prelúdio, e depois as respostas dos handle
// pendentes que se resolveram), os logs, quantos temporizadores caíram com a
// resposta de um handle e se ficaram respostas para o próximo lote.
type conversationEnd struct {
	actions   []action
	logs      []string
	discarded int
	more      bool
}

// batchResult é o que um lote de eventos produz.
type batchResult struct {
	deferred int
	done     conversationEnd
}

// pendingPromise diz se v é uma promessa ainda pendente (o handle async
// que espera um temporizador). Como em resolver, o tipo interno é o que
// decide, e não a forma do objeto.
func pendingPromise(v goja.Value) (*goja.Promise, bool) {
	obj, ok := v.(*goja.Object)
	if !ok || obj.ExportType() != promiseType {
		return nil, false
	}
	p, ok := obj.Export().(*goja.Promise)
	if !ok || p.State() != goja.PromiseStatePending {
		return nil, false
	}
	return p, true
}

// hostBytes é host.bytes(texto): o tamanho do texto em UTF-8, que é o que o
// pai confere — a mensagem de 1 MiB e o teto de bytes das ações de uma
// conversa. Como o texto vai na linha (com escapes ou em base64) é assunto
// do protocolo, que garante que ele cabe (useBase64). O prelúdio só o chama
// depois de conferir o .length (o texto inteiro é lido aqui).
func (m *engine) hostBytes(call goja.FunctionCall) goja.Value {
	return m.vm.ToValue(len(call.Argument(0).String()))
}

// hostBase64 é host.base64(binario): os bytes de um ArrayBuffer ou de uma
// vista dele (Uint8Array, DataView...) em base64, para viajar na linha JSON.
// O ExportTo para []byte do goja devolve a fatia que a vista enxerga, sem
// copiar e respeitando o deslocamento; o prelúdio só chama com um binário de
// verdade, já conferido no teto pelos getters originais.
func (m *engine) hostBase64(call goja.FunctionCall) goja.Value {
	var b []byte
	if err := m.vm.ExportTo(call.Argument(0), &b); err != nil || len(b) > maxStreamMessage {
		// TypeError do próprio runtime, e não vm.NewGoError: este penduraria
		// o erro de Go no objeto.
		panic(m.vm.NewTypeError("expected an ArrayBuffer or a view of one, up to %d bytes", maxStreamMessage))
	}
	return m.vm.ToValue(base64.StdEncoding.EncodeToString(b))
}

// hostMotivo é host.motivo(texto): a mensagem de um callback que falhou,
// cortada como o motivo do quadro 1011 — em maxFailureReason caracteres e
// no teto do quadro em bytes, sem partir um caractere.
func (m *engine) hostMotivo(call goja.FunctionCall) goja.Value {
	return m.vm.ToValue(failureReason(call.Argument(0).String()))
}

// failureReason corta a mensagem de um callback que falhou para o motivo do
// quadro de fechamento.
func failureReason(msgText string) string {
	cut := 0
	for n := 0; cut < len(msgText) && n < maxFailureReason; n++ {
		_, size := utf8.DecodeRuneInString(msgText[cut:])
		cut += size
	}
	return truncateUTF8(strings.ToValidUTF8(msgText[:cut], "�"), maxCloseReason)
}

// hasTimer diz se o pedido (ou a conexão) con tem temporizador armado.
func (m *engine) hasTimer(con uint64) bool {
	v, err := m.prelude.timersOf(goja.Undefined(), m.vm.ToValue(con))
	return err == nil && v.ToInteger() > 0
}

// conversa decide quais chamadas de código do mock começam numa conversa
// com o pai — o handle, um callback de evento, um onClose, o toJSON da
// resposta de um handle pendente. A regra:
//
//   - toda chamada que começa tem o prazo INTEIRO dela (callTimeout). Um
//     prazo comum dividido entre as chamadas dava a cada uma o que a anterior
//     deixou: três callbacks honestos de 300 ms de uma conexão deixavam
//     100 ms ao de 300 ms de outra, que era interrompido e fechava com 1011
//     sem ter passado do prazo de 1 s que a documentação promete;
//   - a primeira chamada de uma conversa sempre começa: é o que garante que
//     cada conversa anda (roda um onClose que esperava, ou um evento, ou uma
//     resposta pendente), por mais que o pai insista;
//   - as seguintes só começam antes de ate (batchTimeout depois do começo do
//     lote) e abaixo do limiar dele (isBatchFull: as ações juntadas e o corpo
//     das respostas dos pendentes). O que não começa fica para a próxima conversa: os eventos
//     voltam ao pai como adiados, e os onClose e as respostas pendentes, com
//     mais.
//
// Assim o código do mock acaba, no pior caso, um callTimeout depois de
// ate — é a conta de doneTimeout, em limits.go. QUAL fila de trabalho vai
// primeiro numa conversa de lote é a regra de justiça de fila, abaixo; a
// conversa só decide se a próxima chamada começa.
type conversation struct {
	m        *engine
	deadline time.Time
	calls    int
	// rodou conta, por fila, as chamadas que começaram nesta conversa (os
	// eventos contam os consumidos, que é o que o jejum deles mede).
	ran [numQueues]int
	// esperando diz, por fila, se ela terminou a conversa com trabalho que
	// não começou (closeConversation e eventos o anotam).
	waiting [numQueues]bool
	// corpo e respondidas são a conta do teto de corpo das respostas dos
	// pendentes nesta conversa (responderResolvidos): valem para as duas
	// passadas, a do começo e a do fechamento.
	bodyBytes, responded int
}

// comecou anota que uma chamada da fila f começa nesta conversa.
func (c *conversation) started(f queue) {
	c.calls++
	c.ran[f]++
}

// fila identifica as três filas de trabalho de uma conversa de lote. O motor
// registra o jejum de cada fila (quantas conversas seguidas terminaram com
// trabalho pendente sem rodar nenhuma chamada dela; zera ao rodar ou esvaziar)
// e ordena por maior jejum (desempate: respostas, onClose, eventos).
// No fechamento, uma segunda passada tenta drenar o que nasceu na conversa e
// sempre confere pendentes sem temporizador.
//
// Invariante: cada fila com trabalho roda ao menos uma chamada a cada 3
// conversas de lote (jejum ≤ 2), mantendo o limite de doneTimeout e da linha.
type queue int

const (
	queueResponses queue = iota
	queueOnClose
	queueEvents
	numQueues
)

// queueOrder é a ordem das filas numa conversa de lote: do maior jejum
// para o menor, e no empate respostas, onClose, eventos (fila).
func (m *engine) queueOrder() [numQueues]queue {
	order := [numQueues]queue{queueResponses, queueOnClose, queueEvents}
	slices.SortStableFunc(order[:], func(a, b queue) int { return m.starvation[b] - m.starvation[a] })
	return order
}

// recordStarvation atualiza o jejum de cada fila no fim de uma conversa de lote
// (a regra está em fila).
func (m *engine) recordStarvation(cv *conversation) {
	for f := range numQueues {
		if cv.waiting[f] && cv.ran[f] == 0 {
			m.starvation[f]++
		} else {
			m.starvation[f] = 0
		}
	}
}

// newBatchConversation é a de um lote de eventos: as chamadas começam até
// batchTimeout depois de agora.
func newBatchConversation(m *engine) *conversation {
	return &conversation{m: m, deadline: time.Now().Add(batchTimeout)}
}

// newHandleConversation é a de um chamar, depois do handle: ele já foi a chamada
// da conversa, e nenhuma outra começa nela (ate é o instante zero). O porquê
// está em chamar.
func newHandleConversation(m *engine) *conversation {
	return &conversation{m: m, calls: 1}
}

// canStart diz se a próxima chamada começa nesta conversa: a primeira
// sempre; as seguintes, antes de ate e abaixo do limiar do lote. O limiar
// vale para as três filas, porque tudo o que elas juntam divide a mesma
// linha: as ações dos eventos e dos onClose e o corpo das respostas dos
// pendentes (o prelúdio o soma em responder). Quando as respostas não
// passavam pelo limiar, um corpo de quase 4 MiB e um evento que manda 4 MiB
// na mesma conversa passavam da linha, e a resposta válida virava o erro de
// corpo (responseLine).
func (c *conversation) canStart() (bool, error) {
	if c.calls == 0 {
		return true, nil
	}
	if !time.Now().Before(c.deadline) {
		return false, nil
	}
	full, err := c.m.isBatchFull()
	return !full, err
}

// closeConversation termina a conversa com o pai: larga os temporizadores do
// handle que respondeu (con, no modo dado; con 0 é um lote), faz a segunda
// passada — responde os handle pendentes que se resolveram e roda os
// onClose agendados que couberem na conversa (cv) —, confere os pendentes
// sem temporizador e junta as ações e os logs. O que não couber fica para a
// próxima, que o pai pede na hora (mais). Juntar as ações tem prazo próprio:
// é código do prelúdio, sem nada do mock, e sem ele as ações da conversa se
// perderiam.
func (m *engine) closeConversation(con uint64, mode string, cv *conversation) (end conversationEnd, fatal error) {
	if con != 0 {
		err := m.withTimeout(closeTimeout, func() error {
			n, err := m.prelude.endCall(goja.Undefined(), m.vm.ToValue(con), m.vm.ToValue(mode))
			if err == nil {
				end.discarded = int(n.ToInteger())
			}
			return nil
		})
		if err != nil {
			return end, err
		}
	}
	// A segunda passada, em ordem fixa: o que nasceu nesta conversa (as
	// promessas que se resolveram, as conexões que fecharam) roda no fim
	// dela, se ainda couber. O que já esperava teve a vez na primeira
	// passada, e a recusa dela não se desfaz (ate e o teto de corpo só
	// andam para a frente).
	responses, discarded, err := m.respondResolved(cv)
	if err != nil {
		return end, err
	}
	end.discarded += discarded
	leftover, err := m.drainCloses(cv)
	if err != nil {
		return end, err
	}
	noTimer, err := m.checkPending()
	if err != nil {
		return end, err
	}
	responses = append(responses, noTimer...)
	// O que ficou (o limiar do lote, o prazo, o teto de corpo) vai na
	// próxima conversa; mais faz o pai pedir uma, mesmo sem evento. As
	// respostas são conferidas aqui no fim, e não pela recusa da passada:
	// uma promessa que um onClose da passada resolveu também conta.
	cv.waiting[queueResponses] = m.hasPendingResponse()
	cv.waiting[queueOnClose] = leftover
	end.more = cv.waiting[queueResponses] || leftover
	var collectErr error
	err = m.withTimeout(closeTimeout, func() error {
		end.actions, collectErr = m.collectActions()
		return nil
	})
	var interrupted *goja.InterruptedError
	if err == nil && errors.As(collectErr, &interrupted) {
		// Juntar as ações é só do prelúdio (stringify não altera a lista),
		// então em máquina lenta vale tentar de novo com callTimeout.
		err = m.withTimeout(callTimeout, func() error {
			end.actions, collectErr = m.collectActions()
			return nil
		})
	}
	if err == nil {
		err = collectErr
	}
	if err == nil {
		err = m.withTimeout(closeTimeout, func() error {
			if t, err := m.prelude.logs(goja.Undefined()); err == nil {
				_ = json.Unmarshal([]byte(t.String()), &end.logs)
			}
			return nil
		})
	}
	end.actions = append(end.actions, responses...)
	return end, err
}

// collectActions lê e zera as ações do prelúdio. Falha aqui é fatal para não
// dessincronizar pai e trabalhador; o pai fecha as conexões com 1011.
func (m *engine) collectActions() ([]action, error) {
	t, err := m.prelude.actions(goja.Undefined())
	if err != nil {
		return nil, fmt.Errorf("juntar as ações da conversa: %w", err) //i18n:keep sai só na saída de erro do trabalhador, lida no log em português
	}
	var out []action
	if err := json.Unmarshal([]byte(t.String()), &out); err != nil {
		return nil, fmt.Errorf("ler as ações da conversa: %w", err) //i18n:keep sai só na saída de erro do trabalhador, lida no log em português
	}
	return out, nil
}

// drenar roda os onClose agendados, um por vez, enquanto a conversa deixar
// começar outra chamada (cv): cada um com o prazo inteiro e os tetos de uma
// chamada — um onClose preso é interrompido sozinho, e os outros seguem. Os
// que não começarem — o prazo da conversa passou, ou ela chegou ao limiar do
// lote — ficam para a próxima conversa, na vez que o jejum der à fila deles,
// e sobrou diz que há algum esperando.
func (m *engine) drainCloses(cv *conversation) (leftover bool, fatal error) {
	for {
		remaining := false
		err := m.withTimeout(closeTimeout, func() error {
			v, err := m.prelude.hasPendingClose(goja.Undefined())
			remaining = err == nil && v.ToBoolean()
			return nil
		})
		if err != nil || !remaining {
			return false, err
		}
		can, err := cv.canStart()
		if err != nil {
			return false, err
		}
		if !can {
			return true, nil
		}
		cv.started(queueOnClose)
		// Interrompido, aquele já saiu da fila, e o laço segue com o próximo.
		if err := m.withTimeout(callTimeout, func() error {
			_, _ = m.prelude.drainOne(goja.Undefined())
			return nil
		}); err != nil {
			return false, err
		}
	}
}

// hasPendingResponse diz se algum handle pendente já se resolveu e ainda não
// respondeu: é o trabalho da fila das respostas.
func (m *engine) hasPendingResponse() bool {
	for _, p := range m.pending {
		if p.promise.State() != goja.PromiseStatePending {
			return true
		}
	}
	return false
}

// checkPending dá o erro "pendente" ao handle que continua pendente sem
// temporizador nenhum — nada mais vai resolvê-lo. É só do prelúdio (contar
// os temporizadores), e roda sempre, no fim da conversa: depois dos eventos,
// que podem armar um temporizador ou resolver a promessa.
func (m *engine) checkPending() (responses []action, fatal error) {
	for _, con := range slices.Sorted(maps.Keys(m.pending)) {
		if m.pending[con].promise.State() != goja.PromiseStatePending {
			continue
		}
		var without bool
		if err := m.withTimeout(closeTimeout, func() error {
			// Na dúvida (o prazo acabou no meio), tem: o erro "pendente" só
			// sai quando é certo.
			v, err := m.prelude.timersOf(goja.Undefined(), m.vm.ToValue(con))
			without = err == nil && v.ToInteger() == 0
			return nil
		}); err != nil {
			return responses, err
		}
		if without {
			delete(m.pending, con)
			responses = append(responses, action{A: actionRespond, Con: con, Error: &workerError{Kind: errKindPending}})
		}
	}
	return responses, nil
}

// responderResolvidos é a fila das respostas: o handle pendente que se
// resolveu vira a ação responder (com os temporizadores dele largados, como
// os de qualquer handle que responde). Montar a resposta roda código do
// mock (o toJSON do corpo): é uma chamada, com o prazo inteiro, e só começa
// se a conversa deixar (cv). As respostas de uma conversa somam até
// maxOutputBody de corpo como ele vai na linha, em texto ou em base64, o
// que for menor (wireSize; a primeira da conversa sempre cabe, e a
// que sozinha não couber na linha vira o erro do corpo, em responseLine):
// as que não couberem, ou não começarem, ficam para a próxima conversa
// (hasPendingResponse, e mais avisa o pai).
func (m *engine) respondResolved(cv *conversation) (responses []action, discarded int, fatal error) {
	for _, con := range slices.Sorted(maps.Keys(m.pending)) {
		p := m.pending[con]
		if p.promise.State() == goja.PromiseStatePending {
			continue
		}
		can := cv.responded == 0 || cv.bodyBytes < maxOutputBody
		if can {
			var err error
			if can, err = cv.canStart(); err != nil {
				return responses, discarded, err
			}
		}
		if !can {
			// A recusa vale para as que vêm depois (ate e o teto só andam
			// para a frente): todas voltam na próxima conversa, com o prazo
			// inteiro.
			break
		}
		cv.started(queueResponses)
		cv.responded++
		delete(m.pending, con)
		a := action{A: actionRespond, Con: con}
		mode := modeImmediate
		err := m.withTimeout(callTimeout, func() error {
			if p.promise.State() == goja.PromiseStateRejected {
				a.Error = &workerError{Kind: errKindJS, Mensagem: m.errorText(p.promise.Result())}
			} else {
				a.Res, _, a.Error = m.respondValue(p.promise.Result(), con, p.name, true)
			}
			if a.Error != nil {
				mode = modeFailed
			}
			n, err := m.prelude.endCall(goja.Undefined(), m.vm.ToValue(con), m.vm.ToValue(mode))
			if err == nil {
				discarded += int(n.ToInteger())
			}
			return nil
		})
		if err != nil {
			return responses, discarded, err
		}
		if a.Res == nil && a.Error == nil {
			// O prazo acabou no meio da resposta.
			a.Error = &workerError{Kind: errKindTimeout}
		}
		if a.Res != nil {
			cv.bodyBytes += wireSize(a.Res.Body)
		}
		responses = append(responses, a)
	}
	return responses, discarded, nil
}

// eventos é uma conversa de lote: as três filas de trabalho (as respostas
// dos pendentes que já se resolveram, os onClose agendados e os eventos do
// lote) rodam na ordem que o jejum delas der (fila), e o fechamento faz a
// segunda passada para o que nasceu na conversa. A primeira chamada da
// conversa sempre começa — é da primeira fila da ordem que tiver trabalho —,
// e com ela cada conversa anda.
func (m *engine) handleEvents(list []parentEvent) (r batchResult, fatal error) {
	cv := newBatchConversation(m)
	if err := m.withTimeout(callTimeout, func() error {
		_, err := m.prelude.beginBatch(goja.Undefined())
		return err
	}); err != nil {
		return r, err
	}
	var responses []action
	discarded := 0
	consumed := 0
	for _, f := range m.queueOrder() {
		var rs []action
		var err error
		switch f {
		case queueResponses:
			var d int
			rs, d, err = m.respondResolved(cv)
			discarded += d
		case queueOnClose:
			_, err = m.drainCloses(cv)
		case queueEvents:
			consumed, rs, err = m.runEvents(cv, list)
		}
		if err != nil {
			return r, err
		}
		responses = append(responses, rs...)
	}
	r.deferred = len(list) - consumed
	end, err := m.closeConversation(0, "", cv)
	if err != nil {
		return r, err
	}
	// O jejum dos eventos é o lote não vazio que volta inteiro.
	cv.ran[queueEvents] = consumed
	cv.waiting[queueEvents] = r.deferred > 0
	m.recordStarvation(cv)
	end.discarded += discarded
	// As respostas da primeira passada e as dos pendentes cujo callback
	// falhou vêm depois das que o fechamento juntou; a ordem entre elas não
	// importa ao pai.
	end.actions = append(end.actions, responses...)
	r.done = end
	return r, nil
}

// runEvents é a fila dos eventos: entrega o lote ao código — um evento
// por chamada do Go ao JavaScript, para a fila de microtarefas de um
// esvaziar antes do próximo, e para um Interrupt descartar só as do evento
// interrompido. Cada callback tem os tetos de uma chamada (o prelúdio os
// zera em evento) e o prazo inteiro dela; o prazo do lote e o limiar dele só
// decidem se o próximo começa (conversa). Devolve quantos eventos do começo
// da lista foram consumidos: os outros voltam ao pai como adiados, o fim da
// lista, na ordem, e o pai os põe de volta à frente da fila. Um callback que
// lança ou passa do prazo desarma o seu temporizador e fecha a conexão dona,
// ou responde o erro ao handle pendente dono.
func (m *engine) runEvents(cv *conversation, list []parentEvent) (consumed int, responses []action, fatal error) {
	for _, ev := range list {
		can, err := cv.canStart()
		if err != nil {
			return consumed, responses, err
		}
		if !can {
			// O prazo do lote passou, ou o que a conversa juntou chegou ao
			// limiar: os que faltam voltam ao pai, adiados, e a resposta fica
			// abaixo do limiar mais uma chamada cheia (limits.go).
			break
		}
		consumed++
		if ev.E == eventClosed {
			if _, ok := m.pending[ev.Con]; ok {
				// O cliente do handle pendente desistiu (ou a espera passou
				// do teto): a promessa fica sem quem a espere. É código só do
				// prelúdio, e não conta como chamada.
				delete(m.pending, ev.Con)
				if err := m.withTimeout(closeTimeout, func() error {
					_, _ = m.prelude.forgetCall(goja.Undefined(), m.vm.ToValue(ev.Con))
					return nil
				}); err != nil {
					return consumed, responses, err
				}
				continue
			}
		}
		var failure *workerError
		cv.started(queueEvents)
		err = m.withTimeout(callTimeout, func() error {
			var rawData goja.Value = goja.Undefined()
			switch {
			case ev.Message != nil:
				rawData = m.vm.ToValue(*ev.Message)
			case ev.Bin != "":
				b, err := base64.StdEncoding.DecodeString(ev.Bin)
				if err != nil {
					return nil
				}
				rawData = m.vm.ToValue(m.vm.NewArrayBuffer(b))
			}
			_, err := m.prelude.event(goja.Undefined(), m.vm.ToValue(ev.E), m.vm.ToValue(ev.Con), m.vm.ToValue(ev.Tid),
				rawData, m.vm.ToValue(ev.Code), m.vm.ToValue(ev.Reason))
			if err != nil {
				failure = m.describeError(err, "")
			}
			return nil
		})
		if err != nil {
			return consumed, responses, err
		}
		if failure != nil {
			a, err := m.callbackFailed(failure)
			if err != nil {
				return consumed, responses, err
			}
			if a != nil {
				responses = append(responses, *a)
			}
		}
	}
	return consumed, responses, nil
}

// isBatchFull pergunta ao prelúdio se a conversa chegou ao limiar do lote. É
// código só do prelúdio, que lê três contadores; na dúvida (o prazo, um
// erro que não devia acontecer), está cheio: cortar o lote é sempre seguro,
// os eventos voltam ao pai.
func (m *engine) isBatchFull() (bool, error) {
	full := true
	err := m.withTimeout(closeTimeout, func() error {
		v, err := m.prelude.batchFull(goja.Undefined())
		full = err != nil || v.ToBoolean()
		return nil
	})
	return full, err
}

// falhou trata o callback que lançou ou passou do prazo: o prelúdio desarma
// o temporizador dele e fecha a conexão dona; se o dono é um handle
// pendente, ele recebe o erro (o cliente vê 500, ou 504 no prazo). No prazo,
// a mensagem dos logs e o motivo do quadro ficam com o pai, que sabe o
// idioma de quem conectou.
func (m *engine) callbackFailed(failure *workerError) (*action, error) {
	interrupted := failure.Kind == errKindTimeout
	msgText := ""
	if !interrupted {
		msgText = failure.Mensagem
	}
	var owner uint64
	err := m.withTimeout(closeTimeout, func() error {
		v, err := m.prelude.failed(goja.Undefined(), m.vm.ToValue(msgText), m.vm.ToValue(failureReason(msgText)),
			m.vm.ToValue(interrupted))
		if err == nil {
			owner = uint64(max(v.ToInteger(), 0))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, ok := m.pending[owner]; !ok || owner == 0 {
		return nil, nil
	}
	delete(m.pending, owner)
	copied := *failure
	err = m.withTimeout(closeTimeout, func() error {
		_, _ = m.prelude.endCall(goja.Undefined(), m.vm.ToValue(owner), m.vm.ToValue(modeFailed))
		return nil
	})
	return &action{A: actionRespond, Con: owner, Error: &copied}, err
}
