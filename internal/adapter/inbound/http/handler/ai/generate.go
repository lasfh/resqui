package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	httpdto "github.com/lasfh/resqui/internal/adapter/inbound/http/dto"
	"github.com/lasfh/resqui/internal/adapter/inbound/http/handler"
	svcai "github.com/lasfh/resqui/internal/application/ai"
	"github.com/lasfh/resqui/internal/application/llm"
	"github.com/lasfh/resqui/internal/domain/ai"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

// progressInterval limita eventos status SSE a no máximo 4/s.
const progressInterval = 250 * time.Millisecond

// defaultStreamWriteTimeout é o prazo padrão por escrita SSE porque o servidor HTTP
// não usa WriteTimeout global em rotas de geração longas.
const defaultStreamWriteTimeout = 30 * time.Second

// GenerationService é o contrato de geração de mocks/corpos por IA consumido por
// este handler. Antes do primeiro callback de progresso, GenerateMocks retorna
// erros comuns (JSON); depois, apenas *svcai.Error/*svcai.InvalidOutput ou
// *svcai.AbortedError.
type GenerationService interface {
	CheckClient(ctx context.Context, fromMCP bool) error
	PreviewMockGeneration(ctx context.Context, collectionID string, req ai.MockGenerationRequest, fromMCP bool) (ai.MockGenerationPreview, error)
	GenerateMocks(ctx context.Context, collectionID string, req ai.MockGenerationRequest, fromMCP bool, onProgress func(llm.Progress)) (ai.MockGenerationResult, error)
	GenerateBody(ctx context.Context, requestID string, req ai.BodyGenerationRequest, fromMCP bool) (ai.BodyGenerationResult, error)
}

func (h *Handler) emitWithDeadline(stream *handler.SSEStream, name string, v any) error {
	// Ignora erro quando o ResponseWriter não suporta deadline de escrita.
	_ = stream.SetWriteDeadline(time.Now().Add(h.writeTimeout))
	return stream.Emit(name, v)
}

// readGenerationRequest drena o corpo inteiro até o fim para que o net/http passe
// a detectar desconexão do cliente durante a geração.
func readGenerationRequest(w http.ResponseWriter, r *http.Request) (ai.MockGenerationRequest, error) {
	var body httpdto.MockGenerationRequest
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, handler.MaxRequestBody))
	if err != nil {
		return ai.MockGenerationRequest{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		return ai.MockGenerationRequest{}, err
	}
	return httpdto.MockGenerationRequestToDomain(body), nil
}

// PreviewMockGeneration atende POST /api/collections/{id}/mocks/generate/preview.
func (h *Handler) PreviewMockGeneration(w http.ResponseWriter, r *http.Request) {
	// Recusa MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.gen.CheckClient(r.Context(), fromMCP); err != nil {
		h.fail(w, r, err)
		return
	}
	req, err := readGenerationRequest(w, r)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}
	prev, err := h.gen.PreviewMockGeneration(r.Context(), r.PathValue("id"), req, fromMCP)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, httpdto.MockGenerationPreviewFromDomain(prev))
}

// GenerateMocks atende POST /api/collections/{id}/mocks/generate via SSE
// (eventos status, result e error). Falhas antes do primeiro evento saem como JSON.
func (h *Handler) GenerateMocks(w http.ResponseWriter, r *http.Request) {
	// Recusa MCP antes de ler o corpo.
	fromMCP := handler.IsMCPRequest(r)
	if err := h.gen.CheckClient(r.Context(), fromMCP); err != nil {
		h.fail(w, r, err)
		return
	}
	req, err := readGenerationRequest(w, r)
	if err != nil {
		handler.WriteInvalidBody(w, r, err)
		return
	}

	// Cancela a geração se o cliente desconectar ou parar de ler no prazo.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	// O fluxo abre só no primeiro progresso para que recusas prévias ainda saiam em JSON.
	stream := handler.NewSSEStream(w)
	// Renova o prazo para o flush final do chunked body feito pelo net/http após o retorno.
	// O net/http limpa o deadline da conexão antes de reutilizá-la.
	defer func() { _ = stream.SetWriteDeadline(time.Now().Add(h.writeTimeout)) }()
	var lastEmit time.Time
	// A primeira ocorrência de cada etapa ignora o throttle para não atrasar transições
	// (ex.: sending -> waiting), sem permitir bypass por alternância contínua.
	seenStages := map[string]bool{}
	onProgress := func(p llm.Progress) {
		now := time.Now()
		firstInStage := !seenStages[p.Stage]
		seenStages[p.Stage] = true
		if stream.IsOpen() && !firstInStage && now.Sub(lastEmit) < progressInterval {
			return
		}
		stream.Open()
		lastEmit = now
		if err := h.emitWithDeadline(stream, ai.MockGenerationEventStatus, httpdto.MockGenerationStatus{Stage: p.Stage, Chars: p.Chars}); err != nil {
			cancel()
		}
	}
	result, err := h.gen.GenerateMocks(ctx, r.PathValue("id"), req, fromMCP, onProgress)
	if _, aborted := errors.AsType[*svcai.AbortedError](err); aborted {
		return
	}
	l := i18n.FromContext(r.Context())
	if err != nil {
		aiErr, isAI := errors.AsType[*svcai.Error](err)
		_, isInvalidOutput := errors.AsType[*svcai.InvalidOutput](err)
		switch {
		case isAI && (stream.IsOpen() || isInvalidOutput):
			// Saída inválida sempre vai por SSE (a geração já ocorreu), mesmo sem progresso prévio.
			stream.Open()
			_ = h.emitWithDeadline(stream, ai.MockGenerationEventError, httpdto.AIError{Error: aiErr.Reason(l), Kind: aiErr.Kind})
		case !stream.IsOpen():
			h.fail(w, r, err)
		}
		return
	}
	stream.Open()
	if err := h.emitWithDeadline(stream, ai.MockGenerationEventResult, httpdto.MockGenerationResultFromDomain(result)); err != nil && !errors.Is(err, context.Canceled) {
		h.log.DebugContext(ctx, "não foi possível entregar o resultado da geração", "error", err)
	}
}
