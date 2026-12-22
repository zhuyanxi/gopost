package engine

import (
	"context"
	"crypto/tls"
	"fmt"
	"strings"
	"time"

	"github.com/fullstorydev/grpcurl"
	"github.com/golang/protobuf/jsonpb"
	legacyproto "github.com/golang/protobuf/proto"
	"github.com/gopost/gopost/internal/model"
	"github.com/jhump/protoreflect/desc"
	"github.com/jhump/protoreflect/grpcreflect"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const defaultGRPCTimeout = 20 * time.Second

// grpcHandler collects response messages into JSON lines.
type grpcHandler struct {
	messages []string
	stat     *status.Status
	headers  []model.KeyValue
	trailers []model.KeyValue
}

func (h *grpcHandler) OnResolveMethod(*desc.MethodDescriptor) {}
func (h *grpcHandler) OnSendHeaders(metadata.MD)              {}
func (h *grpcHandler) OnReceiveHeaders(md metadata.MD) {
	h.headers = append(h.headers, mdToPairs(md)...)
}
func (h *grpcHandler) OnReceiveResponse(msg legacyproto.Message) {
	marshaler := &jsonpb.Marshaler{EmitDefaults: true, OrigName: false}
	var sb strings.Builder
	if err := marshaler.Marshal(&sb, msg); err != nil {
		h.messages = append(h.messages, fmt.Sprintf("{\"error\":%q}", err.Error()))
		return
	}
	h.messages = append(h.messages, sb.String())
}
func (h *grpcHandler) OnReceiveTrailers(st *status.Status, md metadata.MD) {
	h.stat = st
	h.trailers = append(h.trailers, mdToPairs(md)...)
}

func mdToPairs(md metadata.MD) []model.KeyValue {
	out := []model.KeyValue{}
	for k, vals := range md {
		for _, v := range vals {
			out = append(out, model.KeyValue{Key: k, Value: v, Enabled: true})
		}
	}
	return out
}

func executeGRPC(req *model.Request, vars []model.KeyValue) (*model.Response, error) {
	cfg := req.GRPC
	if cfg == nil {
		return nil, fmt.Errorf("grpc request body is nil")
	}
	if cfg.Target == "" {
		return nil, fmt.Errorf("grpc target is empty")
	}
	method := strings.TrimSpace(cfg.Service + "/" + cfg.Method)
	if cfg.Service == "" || cfg.Method == "" {
		return nil, fmt.Errorf("grpc service and method are required")
	}

	timeout := defaultGRPCTimeout
	if cfg.TimeoutSeconds > 0 {
		timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	var transportCreds credentials.TransportCredentials
	if cfg.Plaintext {
		transportCreds = insecure.NewCredentials()
	} else {
		transportCreds = credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})
	}
	conn, err := grpc.NewClient(cfg.Target, grpc.WithTransportCredentials(transportCreds))
	if err != nil {
		return nil, fmt.Errorf("dial grpc: %w", err)
	}
	defer conn.Close()

	// Build a descriptor source: from local proto files when supplied, else reflection.
	var source grpcurl.DescriptorSource
	if len(cfg.ProtoFiles) > 0 {
		importPaths := cfg.ProtoPaths
		if len(importPaths) == 0 {
			importPaths = []string{"."}
		}
		source, err = grpcurl.DescriptorSourceFromProtoFiles(importPaths, cfg.ProtoFiles...)
		if err != nil {
			return nil, fmt.Errorf("load proto files: %w", err)
		}
	} else {
		refClient := grpcreflect.NewClientAuto(ctx, conn)
		defer refClient.Reset()
		source = grpcurl.DescriptorSourceFromServer(ctx, refClient)
		if _, err := source.ListServices(); err != nil {
			return nil, fmt.Errorf("server reflection unavailable (add proto files?): %w", err)
		}
	}

	headers := []string{}
	for _, p := range enabledPairs(cfg.Metadata, vars) {
		if p.Key != "" {
			headers = append(headers, p.Key+": "+p.Value)
		}
	}

	handler := &grpcHandler{}
	jsonBody := interpolate(cfg.JSONBody, vars)
	if strings.TrimSpace(jsonBody) == "" {
		jsonBody = "{}"
	}
	supplier := func(m legacyproto.Message) error {
		return jsonpb.Unmarshal(strings.NewReader(jsonBody), m)
	}

	err = grpcurl.InvokeRPC(ctx, source, conn, method, headers, handler, supplier)
	body := strings.Join(handler.messages, "\n")
	resp := &model.Response{
		Status:   0,
		Body:     body,
		Protocol: model.ProtocolGRPC,
		Headers:  append(handler.headers, handler.trailers...),
		Meta:     map[string]string{"target": cfg.Target, "method": method},
	}
	if handler.stat != nil {
		code := handler.stat.Code()
		resp.Meta["grpc_code"] = code.String()
		resp.StatusText = code.String()
		if code == 0 {
			resp.Status = 0
		} else {
			resp.Status = int(code) + 1000
		}
	}
	if err != nil {
		if resp.Error == "" {
			resp.Error = err.Error()
		}
		return resp, err
	}
	return resp, nil
}
