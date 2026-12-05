package control

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"

	appcontrol "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/control"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/controlrpc"
)

// GRPCStream implements application/control.ControlStream. The agent dials
// out to the platform; the platform pushes commands down the stream.
type GRPCStream struct {
	log       *zap.Logger
	tlsConfig *tls.Config
	plaintext bool
	version   string
}

// NewGRPCStream creates the control stream client.
func NewGRPCStream(log *zap.Logger, tlsConfig *tls.Config, plaintext bool, version string) *GRPCStream {
	return &GRPCStream{log: log, tlsConfig: tlsConfig, plaintext: plaintext, version: version}
}

var _ appcontrol.ControlStream = (*GRPCStream)(nil)

// Run connects and processes commands until ctx is done or the stream breaks.
func (g *GRPCStream) Run(ctx context.Context, creds appcontrol.Credentials, status func() contract.HeartbeatRequest, h appcontrol.StreamHandler) error {
	if creds.ControlGRPCAddress == "" {
		return errors.New("control stream address not configured")
	}
	var tc credentials.TransportCredentials
	if g.plaintext {
		tc = insecure.NewCredentials()
	} else {
		tc = credentials.NewTLS(g.tlsConfig)
	}
	cc, err := grpc.NewClient(creds.ControlGRPCAddress,
		grpc.WithTransportCredentials(tc),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: 60 * time.Second, Timeout: 20 * time.Second}),
	)
	if err != nil {
		return err
	}
	defer cc.Close()

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sctx = metadata.AppendToOutgoingContext(sctx,
		controlrpc.MDAuthorization, "Bearer "+creds.Credential,
		controlrpc.MDAgentID, creds.AgentID)
	stream, err := controlrpc.Connect(sctx, cc)
	if err != nil {
		return err
	}
	// gRPC streams do not allow concurrent Send calls: status, acks and task
	// results are sent from different goroutines.
	var sendMu sync.Mutex
	send := func(m *controlrpc.AgentMessage) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		return stream.Send(m)
	}
	st := status()
	if err := send(&controlrpc.AgentMessage{Type: controlrpc.AgentHello, AgentID: creds.AgentID, AgentVersion: g.version, ConfigVersion: st.ConfigVersion}); err != nil {
		return err
	}
	g.log.Info("control stream connected", zap.String("address", creds.ControlGRPCAddress))

	// Periodic status over the stream keeps NAT/LB mappings alive.
	errCh := make(chan error, 1)
	go func() {
		t := time.NewTicker(2 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-sctx.Done():
				return
			case <-t.C:
				raw, _ := json.Marshal(status())
				if err := send(&controlrpc.AgentMessage{Type: controlrpc.AgentStatus, AgentID: creds.AgentID, Status: raw}); err != nil {
					errCh <- err
					return
				}
			}
		}
	}()

	for {
		msg, err := stream.Recv()
		if err != nil {
			select {
			case e := <-errCh:
				return e
			default:
			}
			return fmt.Errorf("control stream: %w", err)
		}
		switch msg.Type {
		case controlrpc.ControlConfigChanged:
			h.OnConfigChanged(msg.ConfigVersion)
		case controlrpc.ControlRotateCredential:
			h.OnRotateCredential()
		case controlrpc.ControlUpgradeAvailable:
			h.OnUpgradeAvailable(msg.Version)
		case controlrpc.ControlTask:
			if msg.Task != nil && msg.ID != "" {
				go func(id string, task contract.AgentTask) {
					res := h.OnTask(task)
					if err := send(&controlrpc.AgentMessage{Type: controlrpc.AgentTaskResult, AgentID: creds.AgentID, AckID: id, Result: &res}); err != nil {
						g.log.Warn("task result not delivered", zap.String("task", task.Kind), zap.Error(err))
					}
				}(msg.ID, *msg.Task)
			}
			continue // the result doubles as acknowledgement
		case controlrpc.ControlPing:
		default:
			g.log.Debug("unknown control message", zap.String("type", msg.Type))
		}
		if msg.ID != "" {
			_ = send(&controlrpc.AgentMessage{Type: controlrpc.AgentAck, AgentID: creds.AgentID, AckID: msg.ID})
		}
	}
}
