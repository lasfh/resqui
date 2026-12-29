package grpcclient

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/bufbuild/protocompile"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection/grpc_reflection_v1"
	"google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const maxReflectedFiles = 256

// Reflect descobre serviços e métodos gRPC via arquivos .proto enviados (sem
// rede) ou por Server Reflection (v1 com fallback para v1alpha).
func (c *Client) Reflect(ctx context.Context, spec httpclient.Spec) (domgrpc.ReflectResult, error) {
	if g := spec.Body.GRPC; g != nil && len(g.ProtoFileIDs) > 0 {
		files, err := compileProtos(ctx, spec.Files, g.ProtoFileIDs)
		if err != nil {
			return domgrpc.ReflectResult{}, err
		}
		return domgrpc.ReflectResult{
			Source:   domgrpc.SourceProto,
			Services: extractServices(files),
		}, nil
	}

	prep, err := c.tr.PrepareGRPC(ctx, spec)
	if err != nil {
		return domgrpc.ReflectResult{}, err
	}
	if timeout := prep.Options.TimeoutSeconds; timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
		defer cancel()
	}

	conn, err := c.dial(prep.Target, prep.UseTLS, prep.Options)
	if err != nil {
		return domgrpc.ReflectResult{}, err
	}
	defer conn.Close()

	md := metadataFromHeaders(prep.Metadata)
	outCtx := metadata.NewOutgoingContext(ctx, md)
	services, err := reflectServices(outCtx, conn)
	if err != nil {
		return domgrpc.ReflectResult{}, err
	}
	return domgrpc.ReflectResult{
		Source:   domgrpc.SourceReflection,
		Services: services,
	}, nil
}

func compileProtos(ctx context.Context, uploaded map[string]httpclient.File, ids []string) (*protoregistry.Files, error) {
	sources := make(map[string]string, len(ids))
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		f, ok := uploaded[id]
		if !ok {
			return nil, i18n.Errorf("arquivo .proto não encontrado: %s", id)
		}
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = id + ".proto"
		}
		if _, dup := sources[name]; !dup {
			names = append(names, name)
		}
		sources[name] = string(f.Content)
	}
	if len(names) == 0 {
		return nil, i18n.New("nenhum arquivo .proto válido foi informado")
	}

	compiler := protocompile.Compiler{
		Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{
			Accessor: protocompile.SourceAccessorFromMap(sources),
		}),
	}
	compiled, err := compiler.Compile(ctx, names...)
	if err != nil {
		return nil, i18n.Errorf("compilar arquivo .proto: %w", err)
	}

	var files protoregistry.Files
	for _, f := range compiled {
		if err := registerFileRecursive(&files, f); err != nil {
			return nil, i18n.Errorf("registrar descritor .proto: %w", err)
		}
	}
	return &files, nil
}

func registerFileRecursive(reg *protoregistry.Files, f protoreflect.FileDescriptor) error {
	if _, err := reg.FindFileByPath(f.Path()); err == nil {
		return nil
	}
	imports := f.Imports()
	for i := range imports.Len() {
		if err := registerFileRecursive(reg, imports.Get(i).FileDescriptor); err != nil {
			return err
		}
	}
	return reg.RegisterFile(f)
}

func resolveMethod(ctx context.Context, conn *grpc.ClientConn, outCtx context.Context, prep httpclient.GRPCPrepared) (protoreflect.MethodDescriptor, error) {
	if prep.Service == "" || prep.Method == "" {
		return nil, i18n.New("informe o serviço e o método gRPC")
	}

	var files *protoregistry.Files
	var err error
	if len(prep.Files) > 0 {
		ids := make([]string, 0, len(prep.Files))
		for id := range prep.Files {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		files, err = compileProtos(ctx, prep.Files, ids)
		if err != nil {
			return nil, err
		}
	} else {
		files, err = reflectFilesForSymbol(outCtx, conn, prep.Service)
		if err != nil {
			return nil, err
		}
	}

	desc, err := files.FindDescriptorByName(protoreflect.FullName(prep.Service))
	if err != nil {
		return nil, i18n.Errorf("serviço gRPC %q não encontrado: %w", prep.Service, err)
	}
	svcDesc, ok := desc.(protoreflect.ServiceDescriptor)
	if !ok {
		return nil, i18n.Errorf("%q não é um serviço gRPC", prep.Service)
	}
	methodDesc := svcDesc.Methods().ByName(protoreflect.Name(prep.Method))
	if methodDesc == nil {
		return nil, i18n.Errorf("método gRPC %q não encontrado em %q", prep.Method, prep.Service)
	}
	return methodDesc, nil
}

// reflectionSession encapsula v1 e v1alpha para que a descoberta siga um único fluxo.
type reflectionSession struct {
	listServices   func() ([]string, error)
	fileBySymbol   func(symbol string) ([][]byte, error)
	fileByFilename func(name string) ([][]byte, error)
	closeSend      func()
}

func openReflection(ctx context.Context, conn *grpc.ClientConn) (*reflectionSession, error) {
	if s, err := openReflectionV1(ctx, conn); err == nil {
		return s, nil
	} else if status.Code(err) != codes.Unimplemented {
		return nil, err
	}
	return openReflectionV1Alpha(ctx, conn)
}

func openReflectionV1(ctx context.Context, conn *grpc.ClientConn) (*reflectionSession, error) {
	stream, err := grpc_reflection_v1.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		return nil, err
	}
	// Verifica se o servidor implementa v1 listando serviços já na abertura.
	if err := stream.Send(&grpc_reflection_v1.ServerReflectionRequest{
		MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_ListServices{ListServices: ""},
	}); err != nil {
		return nil, err
	}
	resp, err := stream.Recv()
	if err != nil {
		_ = stream.CloseSend()
		return nil, err
	}
	if errResp := resp.GetErrorResponse(); errResp != nil {
		_ = stream.CloseSend()
		return nil, status.Error(codes.Code(errResp.ErrorCode), errResp.ErrorMessage)
	}
	var cachedList []string
	if ls := resp.GetListServicesResponse(); ls != nil {
		for _, s := range ls.Service {
			cachedList = append(cachedList, s.Name)
		}
	}
	listUsed := false
	return &reflectionSession{
		listServices: func() ([]string, error) {
			if !listUsed {
				listUsed = true
				return cachedList, nil
			}
			if err := stream.Send(&grpc_reflection_v1.ServerReflectionRequest{
				MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_ListServices{ListServices: ""},
			}); err != nil {
				return nil, err
			}
			r, err := stream.Recv()
			if err != nil {
				return nil, err
			}
			if e := r.GetErrorResponse(); e != nil {
				return nil, status.Error(codes.Code(e.ErrorCode), e.ErrorMessage)
			}
			var out []string
			if ls := r.GetListServicesResponse(); ls != nil {
				for _, s := range ls.Service {
					out = append(out, s.Name)
				}
			}
			return out, nil
		},
		fileBySymbol: func(symbol string) ([][]byte, error) {
			if err := stream.Send(&grpc_reflection_v1.ServerReflectionRequest{
				MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: symbol},
			}); err != nil {
				return nil, err
			}
			r, err := stream.Recv()
			if err != nil {
				return nil, err
			}
			if e := r.GetErrorResponse(); e != nil {
				return nil, status.Error(codes.Code(e.ErrorCode), e.ErrorMessage)
			}
			if fd := r.GetFileDescriptorResponse(); fd != nil {
				return fd.FileDescriptorProto, nil
			}
			return nil, nil
		},
		fileByFilename: func(name string) ([][]byte, error) {
			if err := stream.Send(&grpc_reflection_v1.ServerReflectionRequest{
				MessageRequest: &grpc_reflection_v1.ServerReflectionRequest_FileByFilename{FileByFilename: name},
			}); err != nil {
				return nil, err
			}
			r, err := stream.Recv()
			if err != nil {
				return nil, err
			}
			if e := r.GetErrorResponse(); e != nil {
				return nil, status.Error(codes.Code(e.ErrorCode), e.ErrorMessage)
			}
			if fd := r.GetFileDescriptorResponse(); fd != nil {
				return fd.FileDescriptorProto, nil
			}
			return nil, nil
		},
		closeSend: func() { _ = stream.CloseSend() },
	}, nil
}

func openReflectionV1Alpha(ctx context.Context, conn *grpc.ClientConn) (*reflectionSession, error) {
	stream, err := grpc_reflection_v1alpha.NewServerReflectionClient(conn).ServerReflectionInfo(ctx)
	if err != nil {
		return nil, err
	}
	return &reflectionSession{
		listServices: func() ([]string, error) {
			if err := stream.Send(&grpc_reflection_v1alpha.ServerReflectionRequest{
				MessageRequest: &grpc_reflection_v1alpha.ServerReflectionRequest_ListServices{ListServices: ""},
			}); err != nil {
				return nil, err
			}
			r, err := stream.Recv()
			if err != nil {
				return nil, err
			}
			if e := r.GetErrorResponse(); e != nil {
				return nil, status.Error(codes.Code(e.ErrorCode), e.ErrorMessage)
			}
			var out []string
			if ls := r.GetListServicesResponse(); ls != nil {
				for _, s := range ls.Service {
					out = append(out, s.Name)
				}
			}
			return out, nil
		},
		fileBySymbol: func(symbol string) ([][]byte, error) {
			if err := stream.Send(&grpc_reflection_v1alpha.ServerReflectionRequest{
				MessageRequest: &grpc_reflection_v1alpha.ServerReflectionRequest_FileContainingSymbol{FileContainingSymbol: symbol},
			}); err != nil {
				return nil, err
			}
			r, err := stream.Recv()
			if err != nil {
				return nil, err
			}
			if e := r.GetErrorResponse(); e != nil {
				return nil, status.Error(codes.Code(e.ErrorCode), e.ErrorMessage)
			}
			if fd := r.GetFileDescriptorResponse(); fd != nil {
				return fd.FileDescriptorProto, nil
			}
			return nil, nil
		},
		fileByFilename: func(name string) ([][]byte, error) {
			if err := stream.Send(&grpc_reflection_v1alpha.ServerReflectionRequest{
				MessageRequest: &grpc_reflection_v1alpha.ServerReflectionRequest_FileByFilename{FileByFilename: name},
			}); err != nil {
				return nil, err
			}
			r, err := stream.Recv()
			if err != nil {
				return nil, err
			}
			if e := r.GetErrorResponse(); e != nil {
				return nil, status.Error(codes.Code(e.ErrorCode), e.ErrorMessage)
			}
			if fd := r.GetFileDescriptorResponse(); fd != nil {
				return fd.FileDescriptorProto, nil
			}
			return nil, nil
		},
		closeSend: func() { _ = stream.CloseSend() },
	}, nil
}

func reflectServices(ctx context.Context, conn *grpc.ClientConn) ([]domgrpc.ServiceInfo, error) {
	sess, err := openReflection(ctx, conn)
	if err != nil {
		return nil, i18n.Errorf("abrir Server Reflection gRPC: %w", err)
	}
	defer sess.closeSend()

	names, err := sess.listServices()
	if err != nil {
		return nil, i18n.Errorf("listar serviços gRPC via reflection: %w", err)
	}

	collected := map[string]*descriptorpb.FileDescriptorProto{}
	for _, svc := range names {
		if strings.HasPrefix(svc, "grpc.reflection.") {
			continue
		}
		blobs, err := sess.fileBySymbol(svc)
		if err != nil {
			continue
		}
		if err := collectDescriptorTree(sess, blobs, collected); err != nil {
			return nil, err
		}
	}
	files, err := buildRegistry(collected)
	if err != nil {
		return nil, err
	}
	return extractServices(files), nil
}

func reflectFilesForSymbol(ctx context.Context, conn *grpc.ClientConn, symbol string) (*protoregistry.Files, error) {
	sess, err := openReflection(ctx, conn)
	if err != nil {
		return nil, i18n.Errorf("abrir Server Reflection gRPC: %w", err)
	}
	defer sess.closeSend()

	blobs, err := sess.fileBySymbol(symbol)
	if err != nil {
		return nil, i18n.Errorf("obter descritor de %q via reflection: %w", symbol, err)
	}
	collected := map[string]*descriptorpb.FileDescriptorProto{}
	if err := collectDescriptorTree(sess, blobs, collected); err != nil {
		return nil, err
	}
	return buildRegistry(collected)
}

func collectDescriptorTree(sess *reflectionSession, blobs [][]byte, collected map[string]*descriptorpb.FileDescriptorProto) error {
	for _, raw := range blobs {
		if len(collected) >= maxReflectedFiles {
			return nil
		}
		var fdp descriptorpb.FileDescriptorProto
		if err := proto.Unmarshal(raw, &fdp); err != nil {
			return i18n.Errorf("decodificar FileDescriptorProto: %w", err)
		}
		name := fdp.GetName()
		if name == "" || collected[name] != nil {
			continue
		}
		collected[name] = &fdp
		for _, dep := range fdp.GetDependency() {
			if collected[dep] != nil {
				continue
			}
			depBlobs, err := sess.fileByFilename(dep)
			if err != nil {
				// Tenta seguir usando os tipos conhecidos globalmente no processo.
				continue
			}
			if err := collectDescriptorTree(sess, depBlobs, collected); err != nil {
				return err
			}
		}
	}
	return nil
}

func buildRegistry(collected map[string]*descriptorpb.FileDescriptorProto) (*protoregistry.Files, error) {
	fds := &descriptorpb.FileDescriptorSet{File: make([]*descriptorpb.FileDescriptorProto, 0, len(collected))}
	for _, f := range collected {
		fds.File = append(fds.File, f)
	}
	reg, err := protodesc.NewFiles(fds)
	if err == nil {
		return reg, nil
	}
	// Quando um servidor omite um well-known type nas respostas, registra
	// individualmente com fallback em protoregistry.GlobalFiles.
	var fallback protoregistry.Files
	for _, f := range fds.File {
		if _, findErr := fallback.FindFileByPath(f.GetName()); findErr == nil {
			continue
		}
		fd, createErr := protodesc.NewFile(f, globalFallbackResolver{local: &fallback})
		if createErr != nil {
			continue
		}
		_ = fallback.RegisterFile(fd)
	}
	if fallback.NumFiles() == 0 {
		return nil, i18n.Errorf("construir registro protobuf: %w", err)
	}
	return &fallback, nil
}

type globalFallbackResolver struct {
	local *protoregistry.Files
}

func (r globalFallbackResolver) FindFileByPath(path string) (protoreflect.FileDescriptor, error) {
	if fd, err := r.local.FindFileByPath(path); err == nil {
		return fd, nil
	}
	return protoregistry.GlobalFiles.FindFileByPath(path)
}

func (r globalFallbackResolver) FindDescriptorByName(name protoreflect.FullName) (protoreflect.Descriptor, error) {
	if d, err := r.local.FindDescriptorByName(name); err == nil {
		return d, nil
	}
	return protoregistry.GlobalFiles.FindDescriptorByName(name)
}

func extractServices(files *protoregistry.Files) []domgrpc.ServiceInfo {
	out := make([]domgrpc.ServiceInfo, 0)
	files.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		services := fd.Services()
		for i := range services.Len() {
			s := services.Get(i)
			svcName := string(s.FullName())
			if strings.HasPrefix(svcName, "grpc.reflection.") {
				continue
			}
			methods := s.Methods()
			info := domgrpc.ServiceInfo{
				Name:    svcName,
				Methods: make([]domgrpc.MethodInfo, 0, methods.Len()),
			}
			for j := range methods.Len() {
				m := methods.Get(j)
				info.Methods = append(info.Methods, domgrpc.MethodInfo{
					Name:            string(m.Name()),
					FullName:        string(m.FullName()),
					ClientStreaming: m.IsStreamingClient(),
					ServerStreaming: m.IsStreamingServer(),
					InputType:       string(m.Input().FullName()),
					OutputType:      string(m.Output().FullName()),
					SamplePayload:   SamplePayload(m.Input()),
				})
			}
			out = append(out, info)
		}
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
