package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/a2aproject/a2a-go/a2aclient/agentcard"
	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2acompat/a2av0"
	"google.golang.org/adk/v2/agent"
	remoteagent "google.golang.org/adk/v2/agent/remoteagent/v2"

	"go.orx.me/apps/butter/internal/netguard"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// newA2AAgent does what remoteagent.NewA2A does for a card at a URL, with a
// guarded client: the card, too, names an address to connect to.
func newA2AAgent(ra *agentsv1.RemoteAgent) (agent.Agent, error) {
	const cardTimeout, requestTimeout = 30 * time.Second, 3 * time.Minute // the libraries' own
	client := netguard.Client(requestTimeout)
	factory := a2aclient.NewFactory(
		a2aclient.WithJSONRPCTransport(client),
		a2aclient.WithRESTTransport(client),
		a2aclient.WithCompatTransport(a2av0.Version, a2a.TransportProtocolJSONRPC, a2av0.NewJSONRPCTransportFactory(a2av0.JSONRPCTransportConfig{Client: client})),
		a2aclient.WithCompatTransport(a2av0.Version, a2a.TransportProtocolHTTPJSON, a2av0.NewRESTTransportFactory(a2av0.RESTTransportConfig{Client: client})),
	)
	return remoteagent.NewA2A(remoteagent.A2AConfig{
		Name:        ra.GetName(),
		Description: fmt.Sprintf("Remote A2A agent: %s", ra.GetName()),
		AgentCardProvider: func(ctx context.Context) (*a2a.AgentCard, error) {
			card, err := agentcard.NewResolver(netguard.Client(cardTimeout)).Resolve(ctx, ra.GetUrl())
			if err != nil {
				return nil, err
			}
			return a2av0.ToV1AgentCard(card), nil
		},
		ClientProvider: func(ctx context.Context, card *a2a.AgentCard) (remoteagent.A2AClient, error) {
			return factory.CreateFromCard(ctx, card)
		},
		AllowTransferToAgent: true,
	})
}
