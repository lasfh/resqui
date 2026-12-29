package grpcclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/lasfh/resqui/internal/adapter/outbound/httpclient"
	"github.com/lasfh/resqui/internal/domain/execution"
	domgrpc "github.com/lasfh/resqui/internal/domain/grpc"
	"github.com/lasfh/resqui/internal/domain/i18n"
)

const maxServerStreamMessages = 500

var blockedGRPCHeaders = map[string]bool{
	"host":              true,
	"connection":        true,
	"content-length":    true,
	"transfer-encoding": true,
	"keep-alive":        true,
	"upgrade":           true,
	"te":                true,
	"accept-encoding":   true,
	"content-type":      true,
	"accept":            true,
}

func metadataFromHeaders(h map[string][]string) metadata.MD {
	md := metadata.MD{}
	for k, vals := range h {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" || strings.HasPrefix(lk, ":") || blockedGRPCHeaders[lk] {
			continue
		}
		for _, v := range vals {
			md.Append(lk, v)
		}
	}
	return md
}

func headersFromMetadata(md metadata.MD) map[string][]string {
	if len(md) == 0 {
		return map[string][]string{}
	}
	out := make(map[string][]string, len(md))
	for k, vals := range md {
		cp := make([]string, len(vals))
		copy(cp, vals)
		out[k] = cp
	}
	return out
}

func marshalProtoJSON(msg *dynamicpb.Message) (string, error) {
	b, err := (protojson.MarshalOptions{
		Multiline:       true,
		Indent:          "  ",
		EmitUnpopulated: false,
	}).Marshal(msg)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalPayload(raw string, msg *dynamicpb.Message) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		trimmed = "{}"
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal([]byte(trimmed), msg); err != nil {
		return i18n.Errorf("payload JSON inválido para a mensagem protobuf: %w", err)
	}
	return nil
}

// Invoke executa chamadas gRPC unary (e um fallback de server streaming em modo
// não-interativo). Streaming de cliente/bidirecional deve usar OpenStream.
func (c *Client) Invoke(ctx context.Context, spec httpclient.Spec) *execution.Response {
	started := time.Now()
	lang := i18n.FromContext(ctx)

	prep, err := c.tr.PrepareGRPC(ctx, spec)
	if err != nil {
		return &execution.Response{
			Error:      i18n.Localize(err, lang),
			Request:    prep.Sent,
			DurationMS: millis(time.Since(started)),
		}
	}
	if timeout := prep.Options.TimeoutSeconds; timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
		defer cancel()
	}

	conn, err := c.dial(prep.Target, prep.UseTLS, prep.Options)
	if err != nil {
		return &execution.Response{
			Error:      i18n.Localize(err, lang),
			Request:    prep.Sent,
			DurationMS: millis(time.Since(started)),
		}
	}
	defer conn.Close()

	outMD := metadataFromHeaders(prep.Metadata)
	outCtx := metadata.NewOutgoingContext(ctx, outMD)
	methodDesc, err := resolveMethod(ctx, conn, outCtx, prep)
	if err != nil {
		return &execution.Response{
			Error:      i18n.Localize(err, lang),
			Request:    prep.Sent,
			DurationMS: millis(time.Since(started)),
		}
	}

	streamType := domgrpc.StreamTypeFor(methodDesc.IsStreamingClient(), methodDesc.IsStreamingServer())
	if methodDesc.IsStreamingClient() {
		return &execution.Response{
			Error:      i18n.T(lang, "este método usa streaming de cliente/bidirecional; execute pela interface interativa"),
			Request:    prep.Sent,
			DurationMS: millis(time.Since(started)),
			GRPC: &execution.GRPCResponse{
				Service:    prep.Service,
				Method:     prep.Method,
				StreamType: streamType,
			},
		}
	}

	fullMethod := "/" + prep.Service + "/" + prep.Method
	reqMsg := dynamicpb.NewMessage(methodDesc.Input())
	if err := unmarshalPayload(prep.Payload, reqMsg); err != nil {
		return &execution.Response{
			Error:      i18n.Localize(err, lang),
			Request:    prep.Sent,
			DurationMS: millis(time.Since(started)),
		}
	}

	var respHeader, respTrailer metadata.MD
	network := &execution.Network{
		HTTPVersion:   "gRPC / HTTP/2",
		RemoteAddress: prep.Target,
	}

	if methodDesc.IsStreamingServer() {
		stream, err := conn.NewStream(outCtx, &grpc.StreamDesc{
			StreamName:    prep.Method,
			ServerStreams: true,
			ClientStreams: false,
		}, fullMethod)
		if err != nil {
			return transportErrorResponse(prep, streamType, err, started, network)
		}
		if err := stream.SendMsg(reqMsg); err != nil {
			return transportErrorResponse(prep, streamType, err, started, network)
		}
		_ = stream.CloseSend()
		respHeader, _ = stream.Header()

		var msgs []json.RawMessage
		var wsMsgs []execution.WSMessage
		var totalBytes int64
		for len(msgs) < maxServerStreamMessages {
			respMsg := dynamicpb.NewMessage(methodDesc.Output())
			recvErr := stream.RecvMsg(respMsg)
			if errors.Is(recvErr, io.EOF) {
				err = nil
				break
			}
			if recvErr != nil {
				err = recvErr
				break
			}
			txt, mErr := marshalProtoJSON(respMsg)
			if mErr != nil {
				err = mErr
				break
			}
			msgs = append(msgs, json.RawMessage(txt))
			totalBytes += int64(len(txt))
			wsMsgs = append(wsMsgs, execution.WSMessage{
				Index:     len(wsMsgs) + 1,
				Direction: execution.WSReceived,
				Data:      txt,
				Size:      len(txt),
				ElapsedMS: millis(time.Since(started)),
			})
		}
		respTrailer = stream.Trailer()
		body := "[]"
		if b, mErr := json.MarshalIndent(msgs, "", "  "); mErr == nil {
			body = string(b)
		}
		st := status.FromContextError(ctx.Err())
		if err != nil {
			st, _ = status.FromError(err)
		} else {
			st = status.New(codes.OK, "")
		}
		return buildGRPCResponse(prep, streamType, st, body, totalBytes, respHeader, respTrailer, wsMsgs, started, network)
	}

	respMsg := dynamicpb.NewMessage(methodDesc.Output())
	err = conn.Invoke(outCtx, fullMethod, reqMsg, respMsg, grpc.Header(&respHeader), grpc.Trailer(&respTrailer))
	st := status.New(codes.OK, "")
	if err != nil {
		var ok bool
		st, ok = status.FromError(err)
		if !ok {
			st = status.New(codes.Unknown, err.Error())
		}
	}
	body := ""
	if err == nil {
		if txt, mErr := marshalProtoJSON(respMsg); mErr == nil {
			body = txt
		}
	}
	return buildGRPCResponse(prep, streamType, st, body, int64(len(body)), respHeader, respTrailer, nil, started, network)
}

func buildGRPCResponse(
	prep httpclient.GRPCPrepared,
	streamType string,
	st *status.Status,
	body string,
	size int64,
	respHeader, respTrailer metadata.MD,
	msgs []execution.WSMessage,
	started time.Time,
	network *execution.Network,
) *execution.Response {
	code := int(st.Code())
	resp := &execution.Response{
		Status:      domgrpc.HTTPStatusForCode(code),
		StatusText:  st.Code().String(),
		Headers:     headersFromMetadata(respHeader),
		Body:        body,
		Size:        size,
		DurationMS:  millis(time.Since(started)),
		ContentType: "application/json",
		Messages:    msgs,
		Network:     network,
		Request:     prep.Sent,
		GRPC: &execution.GRPCResponse{
			Code:       code,
			CodeName:   st.Code().String(),
			Message:    st.Message(),
			Service:    prep.Service,
			Method:     prep.Method,
			StreamType: streamType,
			Trailers:   headersFromMetadata(respTrailer),
		},
	}
	if len(msgs) > 0 {
		resp.MessageCount = len(msgs)
	}
	return resp
}

func transportErrorResponse(prep httpclient.GRPCPrepared, streamType string, err error, started time.Time, network *execution.Network) *execution.Response {
	st, ok := status.FromError(err)
	if !ok {
		return &execution.Response{
			Error:      err.Error(),
			Network:    network,
			Request:    prep.Sent,
			DurationMS: millis(time.Since(started)),
			GRPC: &execution.GRPCResponse{
				Service:    prep.Service,
				Method:     prep.Method,
				StreamType: streamType,
			},
		}
	}
	return buildGRPCResponse(prep, streamType, st, "", 0, nil, nil, nil, started, network)
}

func millis(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}
