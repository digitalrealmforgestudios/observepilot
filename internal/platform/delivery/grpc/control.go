// Package grpc serves the agent control stream (AGENTS.md §11.1). Agents
// connect outbound; the platform pushes configuration changes, credential
// rotation requests and upgrade notifications down the stream.
package grpc

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application"
	agentapp "github.com/digitalrealmforgestudios/observepilot/internal/platform/application/agent"
	"github.com/digitalrealmforgestudios/observepilot/internal/platform/application/port"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/controlrpc"
)

// ControlServer implements controlrpc.AgentControlServer.
type ControlServer struct {
	log    *zap.Logger
	agents *agentapp.Service
	bus    port.Bus

	mu    sync.RWMutex
	conns map[string]*conn // agent ID -> connection
}

type conn struct {
	agentID   string
	projectID string
	out       chan *controlrpc.ControlMessage
}

// NewControlServer creates the server.
func NewControlServer(log *zap.Logger, agents *agentapp.Service, bus port.Bus) *ControlServer {
	return &ControlServer{log: log, agents: agents, bus: bus, conns: map[string]*conn{}}
}

// NewGRPCServer builds a gRPC server with keepalive limits and the control service.
func NewGRPCServer(cs *ControlServer, opts ...grpc.ServerOption) *grpc.Server {
	opts = append(opts,
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 30 * time.Second, PermitWithoutStream: true}),
		grpc.KeepaliveParams(keepalive.ServerParameters{Time: 2 * time.Minute, Timeout: 20 * time.Second}),
		grpc.MaxRecvMsgSize(4<<20),
	)
	s := grpc.NewServer(opts...)
	controlrpc.RegisterServer(s, cs)
	return s
}

// Connected returns the number of connected agents.
func (s *ControlServer) Connected() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.conns)
}

// Run consumes bus commands and dispatches them to connected agents.
func (s *ControlServer) Run(ctx context.Context) error {
	ch, err := s.bus.Subscribe(ctx)
	if err != nil {
		return err
	}
	for cmd := range ch {
		s.dispatch(ctx, cmd)
	}
	return nil
}

func (s *ControlServer) dispatch(ctx context.Context, cmd port.AgentCommand) {
	s.mu.RLock()
	targets := make([]*conn, 0)
	for _, c := range s.conns {
		if (cmd.AgentID != "" && c.agentID == cmd.AgentID) || (cmd.AgentID == "" && c.projectID == cmd.ProjectID) {
			targets = append(targets, c)
		}
	}
	s.mu.RUnlock()
	for _, c := range targets {
		msg := &controlrpc.ControlMessage{Type: cmd.Type, ID: application.NewID("cmd"), Version: cmd.Version, ServerTimeUnix: time.Now().Unix()}
		if cmd.Type == controlrpc.ControlConfigChanged {
			v, err := s.agents.EffectiveConfigFor(ctx, c.agentID)
			if err != nil {
				continue
			}
			msg.ConfigVersion = v
		}
		select {
		case c.out <- msg:
		default:
			s.log.Debug("control stream buffer full; agent will poll", zap.String("agent_id", c.agentID))
		}
	}
}

// Connect implements controlrpc.AgentControlServer.
func (s *ControlServer) Connect(stream controlrpc.ServerStream) error {
	ctx := stream.Context()
	md, _ := metadata.FromIncomingContext(ctx)
	agentID := first(md.Get(controlrpc.MDAgentID))
	token := strings.TrimSpace(strings.TrimPrefix(first(md.Get(controlrpc.MDAuthorization)), "Bearer "))
	a, err := s.agents.Authenticate(ctx, agentID, token)
	if err != nil {
		return status.Error(codes.Unauthenticated, "invalid agent credential")
	}
	c := &conn{agentID: a.ID, projectID: a.ProjectID, out: make(chan *controlrpc.ControlMessage, 16)}
	s.mu.Lock()
	if old, ok := s.conns[a.ID]; ok {
		close(old.out) // a newer connection replaces the old one
	}
	s.conns[a.ID] = c
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.conns[a.ID] == c {
			delete(s.conns, a.ID)
		}
		s.mu.Unlock()
	}()
	s.log.Info("agent control stream connected", zap.String("agent_id", a.ID))

	errCh := make(chan error, 1)
	go func() {
		for {
			msg, err := stream.Recv()
			if err != nil {
				errCh <- err
				return
			}
			switch msg.Type {
			case controlrpc.AgentHello:
				if v, err := s.agents.EffectiveConfigFor(ctx, a.ID); err == nil && v != msg.ConfigVersion {
					select {
					case c.out <- &controlrpc.ControlMessage{Type: controlrpc.ControlConfigChanged, ConfigVersion: v}:
					default:
					}
				}
			case controlrpc.AgentStatus:
				var hb contract.HeartbeatRequest
				if json.Unmarshal(msg.Status, &hb) == nil {
					if cur, err := s.agents.Authenticate(ctx, a.ID, token); err == nil {
						_, _ = s.agents.Heartbeat(ctx, cur, hb)
					}
				}
			}
		}
	}()

	ping := time.NewTicker(time.Minute)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-errCh:
			return err
		case msg, ok := <-c.out:
			if !ok {
				return status.Error(codes.Aborted, "replaced by a newer connection")
			}
			if err := stream.Send(msg); err != nil {
				return err
			}
		case <-ping.C:
			if err := stream.Send(&controlrpc.ControlMessage{Type: controlrpc.ControlPing, ServerTimeUnix: time.Now().Unix()}); err != nil {
				return err
			}
		}
	}
}

func first(v []string) string {
	if len(v) > 0 {
		return v[0]
	}
	return ""
}
