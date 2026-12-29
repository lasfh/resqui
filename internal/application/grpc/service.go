// Package grpc coordena a descoberta de serviços e métodos gRPC via Server
// Reflection ou arquivos .proto enviados pelo usuário.
package grpc

import (
	"context"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/application/run"
	"github.com/lasfh/resqui/internal/domain/collection"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

type preparer interface {
	Prepare(ctx context.Context, req *collection.Request, payload dto.RunPayload) (*run.PreparedRun, error)
}

type fileLoader interface {
	Resolve(ctx context.Context, body collection.Body) (map[string]httpclient.File, error)
}

type reflector interface {
	Reflect(ctx context.Context, spec httpclient.Spec) (domgrpc.ReflectResult, error)
}

// Service descobre schemas gRPC combinando preparo de variáveis/auth, leitura
// de arquivos .proto e chamada ao adaptador grpcclient.
type Service struct {
	prep      preparer
	files     fileLoader
	reflector reflector
}

// NewService instancia o serviço de reflexão/compilação gRPC.
func NewService(prep preparer, files fileLoader, r reflector) *Service {
	return &Service{prep: prep, files: files, reflector: r}
}

// Reflect descobre serviços e métodos gRPC a partir de arquivos .proto anexados
// (sem rede) ou consultando o servidor gRPC via reflection v1/v1alpha.
func (s *Service) Reflect(ctx context.Context, req *collection.Request, payload dto.RunPayload) (domgrpc.ReflectResult, error) {
	if req == nil {
		return domgrpc.ReflectResult{}, apperr.Fail(apperr.InvalidInput, i18n.New("informe a requisição gRPC"))
	}
	if s.reflector == nil {
		return domgrpc.ReflectResult{}, apperr.Fail(apperr.ExternalFailure, i18n.New("suporte a gRPC não está disponível neste servidor"))
	}

	if req.Body.GRPC != nil && len(req.Body.GRPC.ProtoFileIDs) > 0 {
		files, err := s.files.Resolve(ctx, req.Body)
		if err != nil {
			return domgrpc.ReflectResult{}, apperr.FromRepository(err, i18n.New("carregar os arquivos do corpo"))
		}
		res, err := s.reflector.Reflect(ctx, httpclient.Spec{Body: req.Body, Files: files})
		if err != nil {
			return domgrpc.ReflectResult{}, apperr.Fail(apperr.InvalidInput, err)
		}
		return res, nil
	}

	if req.CollectionID == "" {
		req.CollectionID = payload.CollectionID
	}
	p, err := s.prep.Prepare(ctx, req, payload)
	if err != nil {
		return domgrpc.ReflectResult{}, err
	}
	res, err := s.reflector.Reflect(ctx, p.Spec)
	if err != nil {
		return domgrpc.ReflectResult{}, apperr.Fail(apperr.ExternalFailure, err)
	}
	return res, nil
}
