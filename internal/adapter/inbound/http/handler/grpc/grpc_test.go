package grpc

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type fakeGRPCService struct {
	gotReq     *collection.Request
	gotPayload dto.RunPayload
	res        domgrpc.ReflectResult
	err        error
}

func (f *fakeGRPCService) Reflect(_ context.Context, req *collection.Request, payload dto.RunPayload) (domgrpc.ReflectResult, error) {
	f.gotReq = req
	f.gotPayload = payload
	return f.res, f.err
}

func TestHandlerReflect(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		body       string
		svc        *fakeGRPCService
		wantStatus int
		wantSource string
	}{
		{
			name:       "JSON inválido retorna 400",
			body:       "{invalido",
			svc:        &fakeGRPCService{},
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "sucesso retorna 200 com serviços",
			body: `{"collectionId":"c1","environmentId":"e1","request":{"url":"grpc://localhost:50051","body":{"mode":"grpc","grpc":{"protoFileIds":["f1"]}}}}`,
			svc: &fakeGRPCService{
				res: domgrpc.ReflectResult{
					Source:   domgrpc.SourceProto,
					Services: []domgrpc.ServiceInfo{{Name: "pkg.Echo"}},
				},
			},
			wantStatus: http.StatusOK,
			wantSource: domgrpc.SourceProto,
		},
		{
			name:       "erro de entrada do serviço vira 400",
			body:       `{}`,
			svc:        &fakeGRPCService{err: apperr.Fail(apperr.InvalidInput, i18n.New("informe a requisição gRPC"))},
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := NewHandler(c.svc, slog.New(slog.DiscardHandler))
			req := httptest.NewRequest(http.MethodPost, "/api/grpc/reflect", bytes.NewBufferString(c.body))
			rec := httptest.NewRecorder()
			h.Reflect(rec, req)
			if rec.Code != c.wantStatus {
				t.Fatalf("status = %d, quer %d (corpo: %s)", rec.Code, c.wantStatus, rec.Body.String())
			}
			if c.wantSource != "" {
				var out struct {
					Source   string `json:"source"`
					Services []struct {
						Name string `json:"name"`
					} `json:"services"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
					t.Fatalf("decodificar resposta: %v", err)
				}
				if out.Source != c.wantSource || len(out.Services) != 1 || out.Services[0].Name != "pkg.Echo" {
					t.Errorf("resposta inesperada: %+v", out)
				}
				if c.svc.gotPayload.CollectionID != "c1" || c.svc.gotPayload.EnvironmentID != "e1" {
					t.Errorf("payload inesperado: %+v", c.svc.gotPayload)
				}
			}
		})
	}
}
