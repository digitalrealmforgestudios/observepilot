// Package controlrpc defines the agent control stream gRPC service
// (api/proto/observepilot/agent/v1/control.proto) using a JSON codec, so no
// generated code is required. Both the platform server and the agent client
// use these definitions.
package controlrpc

import (
	"context"
	"encoding/json"

	"google.golang.org/grpc"
	"google.golang.org/grpc/encoding"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// CodecName is the gRPC content-subtype used by the control stream.
const CodecName = "json"

// ServiceName is the fully-qualified gRPC service name.
const ServiceName = "observepilot.agent.v1.AgentControl"

// Message types.
const (
	AgentHello  = "hello"
	AgentStatus = "status"
	AgentAck    = "ack"
	// AgentTaskResult answers a ControlTask (AckID = task ID).
	AgentTaskResult = "task_result"

	ControlConfigChanged    = "config_changed"
	ControlRotateCredential = "rotate_credential"
	ControlUpgradeAvailable = "upgrade_available"
	ControlPing             = "ping"
	// ControlTask asks the agent to run an on-demand task (contract.AgentTask).
	ControlTask = "task"
)

// Metadata keys used to authenticate the stream.
const (
	MDAuthorization = "authorization"
	MDAgentID       = "x-observepilot-agent-id"
)

// AgentMessage is sent from the agent to the platform.
type AgentMessage struct {
	Type          string          `json:"type"`
	AgentID       string          `json:"agent_id,omitempty"`
	AgentVersion  string          `json:"agent_version,omitempty"`
	ConfigVersion int64           `json:"config_version,omitempty"`
	Status        json.RawMessage `json:"status,omitempty"`
	AckID         string          `json:"ack_id,omitempty"`
	// Result of a ControlTask (Type = task_result).
	Result *contract.AgentTaskResult `json:"result,omitempty"`
}

// ControlMessage is sent from the platform to the agent.
type ControlMessage struct {
	Type           string `json:"type"`
	ID             string `json:"id,omitempty"`
	ConfigVersion  int64  `json:"config_version,omitempty"`
	Version        string `json:"version,omitempty"`
	ServerTimeUnix int64  `json:"server_time_unix,omitempty"`
	// Task to run (Type = task).
	Task *contract.AgentTask `json:"task,omitempty"`
}

type jsonCodec struct{}

func (jsonCodec) Marshal(v any) ([]byte, error)      { return json.Marshal(v) }
func (jsonCodec) Unmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }
func (jsonCodec) Name() string                       { return CodecName }

func init() { encoding.RegisterCodec(jsonCodec{}) }

// AgentControlServer is implemented by the platform.
type AgentControlServer interface {
	Connect(stream ServerStream) error
}

// ServerStream is the server side of the Connect stream.
type ServerStream interface {
	Send(*ControlMessage) error
	Recv() (*AgentMessage, error)
	grpc.ServerStream
}

type serverStream struct{ grpc.ServerStream }

func (s *serverStream) Send(m *ControlMessage) error { return s.SendMsg(m) }
func (s *serverStream) Recv() (*AgentMessage, error) {
	m := new(AgentMessage)
	if err := s.RecvMsg(m); err != nil {
		return nil, err
	}
	return m, nil
}

func connectHandler(srv any, stream grpc.ServerStream) error {
	return srv.(AgentControlServer).Connect(&serverStream{stream})
}

// ServiceDesc describes the AgentControl service.
var ServiceDesc = grpc.ServiceDesc{
	ServiceName: ServiceName,
	HandlerType: (*AgentControlServer)(nil),
	Streams: []grpc.StreamDesc{{
		StreamName:    "Connect",
		Handler:       connectHandler,
		ServerStreams: true,
		ClientStreams: true,
	}},
	Metadata: "observepilot/agent/v1/control.proto",
}

// RegisterServer registers the implementation on a gRPC server.
func RegisterServer(s grpc.ServiceRegistrar, impl AgentControlServer) {
	s.RegisterService(&ServiceDesc, impl)
}

// ClientStream is the client side of the Connect stream.
type ClientStream interface {
	Send(*AgentMessage) error
	Recv() (*ControlMessage, error)
	grpc.ClientStream
}

type clientStream struct{ grpc.ClientStream }

func (c *clientStream) Send(m *AgentMessage) error { return c.SendMsg(m) }
func (c *clientStream) Recv() (*ControlMessage, error) {
	m := new(ControlMessage)
	if err := c.RecvMsg(m); err != nil {
		return nil, err
	}
	return m, nil
}

// Connect opens the control stream.
func Connect(ctx context.Context, cc grpc.ClientConnInterface, opts ...grpc.CallOption) (ClientStream, error) {
	opts = append([]grpc.CallOption{grpc.CallContentSubtype(CodecName)}, opts...)
	s, err := cc.NewStream(ctx, &ServiceDesc.Streams[0], "/"+ServiceName+"/Connect", opts...)
	if err != nil {
		return nil, err
	}
	return &clientStream{s}, nil
}
