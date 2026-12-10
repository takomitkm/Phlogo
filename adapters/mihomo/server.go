package mihomo

import "github.com/takomitkm/PhlogoGnosis/internal/agentapi"

// Server is the loopback-only local API for the Mihomo agent.
type Server = agentapi.Server

// NewServer creates a local API server. The address must be loopback and a token
// is required.
func NewServer(agent *Agent, addr, token string) (*Server, error) {
	return agentapi.NewServer(agent, addr, token)
}
