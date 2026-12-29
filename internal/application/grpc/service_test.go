package grpc

import (
	"context"
	"errors"
	"testing"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/run"
	"github.com/lasfh/resqui/internal/domain/collection"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/shared"
)

type fakePreparer struct {
	called bool
	gotCol string
	spec   httpclient.Spec
	err    error
}

func (f *fakePreparer) Prepare(_ context.Context, req *collection.Request, payload dto.RunPayload) (*run.PreparedRun, error) {
	f.called = true
	f.gotCol = req.CollectionID
	if f.gotCol == "" {
		f.gotCol = payload.CollectionID
	}
	if f.err != nil {
		return nil, f.err
	}
	return &run.PreparedRun{Spec: f.spec}, nil
}

type fakeFiles struct {
	files map[string]httpclient.File
	err   error
}

func (f *fakeFiles) Resolve(_ context.Context, _ collection.Body) (map[string]httpclient.File, error) {
	return f.files, f.err
}

type fakeReflector struct {
	gotSpec httpclient.Spec
	res     domgrpc.ReflectResult
	err     error
}

func (f *fakeReflector) Reflect(_ context.Context, spec httpclient.Spec) (domgrpc.ReflectResult, error) {
	f.gotSpec = spec
	return f.res, f.err
}

func TestReflect(t *testing.T) {
	t.Parallel()

	expected := domgrpc.ReflectResult{
		Source:   domgrpc.SourceProto,
		Services: []domgrpc.ServiceInfo{{Name: "pkg.Echo"}},
	}

	cases := []struct {
		name        string
		req         *collection.Request
		payload     dto.RunPayload
		noReflector bool
		files       *fakeFiles
		prep        *fakePreparer
		ref         *fakeReflector
		wantPrep    bool
		wantKind    apperr.Kind
		wantErr     bool
	}{
		{
			name:     "recusa requisição nula",
			req:      nil,
			wantKind: apperr.InvalidInput,
			wantErr:  true,
		},
		{
			name:        "recusa servidor sem refletor",
			req:         &collection.Request{URL: "grpc://localhost:50051"},
			noReflector: true,
			wantKind:    apperr.ExternalFailure,
			wantErr:     true,
		},
		{
			name: "proto anexado compila sem preparo de rede",
			req: &collection.Request{
				Body: collection.Body{
					Mode: collection.BodyGRPC,
					GRPC: &collection.GRPCBody{ProtoFileIDs: []string{"f1"}},
				},
			},
			files:    &fakeFiles{files: map[string]httpclient.File{"f1": {Name: "echo.proto"}}},
			prep:     &fakePreparer{},
			ref:      &fakeReflector{res: expected},
			wantPrep: false,
		},
		{
			name: "arquivo proto ausente vira erro de repositório",
			req: &collection.Request{
				Body: collection.Body{
					Mode: collection.BodyGRPC,
					GRPC: &collection.GRPCBody{ProtoFileIDs: []string{"sumiu"}},
				},
			},
			files:    &fakeFiles{err: shared.ErrNotFound},
			prep:     &fakePreparer{},
			ref:      &fakeReflector{},
			wantKind: apperr.NotFound,
			wantErr:  true,
		},
		{
			name: "erro de compilação .proto vira InvalidInput",
			req: &collection.Request{
				Body: collection.Body{
					Mode: collection.BodyGRPC,
					GRPC: &collection.GRPCBody{ProtoFileIDs: []string{"f1"}},
				},
			},
			files:    &fakeFiles{files: map[string]httpclient.File{"f1": {Name: "bad.proto"}}},
			prep:     &fakePreparer{},
			ref:      &fakeReflector{err: errors.New("syntax error")},
			wantKind: apperr.InvalidInput,
			wantErr:  true,
		},
		{
			name:     "reflection usa preparo e herda collectionId do payload",
			req:      &collection.Request{URL: "grpc://localhost:50051"},
			payload:  dto.RunPayload{CollectionID: "col-1"},
			files:    &fakeFiles{},
			prep:     &fakePreparer{spec: httpclient.Spec{URL: "grpc://localhost:50051"}},
			ref:      &fakeReflector{res: domgrpc.ReflectResult{Source: domgrpc.SourceReflection}},
			wantPrep: true,
		},
		{
			name:     "falha de reflection vira ExternalFailure",
			req:      &collection.Request{URL: "grpc://localhost:50051"},
			files:    &fakeFiles{},
			prep:     &fakePreparer{spec: httpclient.Spec{URL: "grpc://localhost:50051"}},
			ref:      &fakeReflector{err: errors.New("connection refused")},
			wantPrep: true,
			wantKind: apperr.ExternalFailure,
			wantErr:  true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prep := c.prep
			if prep == nil {
				prep = &fakePreparer{}
			}
			files := c.files
			if files == nil {
				files = &fakeFiles{}
			}
			var ref reflector
			if !c.noReflector {
				if c.ref != nil {
					ref = c.ref
				} else {
					ref = &fakeReflector{}
				}
			}
			svc := NewService(prep, files, ref)
			res, err := svc.Reflect(t.Context(), c.req, c.payload)
			if c.wantErr {
				if err == nil {
					t.Fatalf("esperava erro, obteve resultado %+v", res)
				}
				if got := apperr.KindOf(err); got != c.wantKind {
					t.Fatalf("tipo de erro = %v, quer %v (%v)", got, c.wantKind, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if prep.called != c.wantPrep {
				t.Errorf("Prepare chamado = %v, quer %v", prep.called, c.wantPrep)
			}
			if c.wantPrep && c.payload.CollectionID != "" && c.req.CollectionID != c.payload.CollectionID {
				t.Errorf("req.CollectionID = %q, quer %q", c.req.CollectionID, c.payload.CollectionID)
			}
		})
	}
}
