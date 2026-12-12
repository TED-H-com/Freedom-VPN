package installer

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
)

// carriedDNS returns the dns object of the installed agent.json, which the
// operator writes by hand because install takes no DNS input (D-061). A
// rerun renders agent.json again, and without this the resolver wiring
// would be dropped. A missing or unreadable agent.json carries nothing, as
// before. A dns object that the agent would refuse stops the rerun before
// any host command, so a rerun never starts an agent that cannot load its
// config and never silently discards the operator's resolvers.
func carriedDNS(l Layout) (*agent.DNSConfig, error) {
	raw, err := os.ReadFile(l.agentConfig())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, nil
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return nil, nil
	}
	field, ok := top["dns"]
	if !ok || bytes.Equal(bytes.TrimSpace(field), []byte("null")) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(field))
	dec.DisallowUnknownFields()
	var cfg agent.DNSConfig
	if err := dec.Decode(&cfg); err != nil {
		return nil, errf(ExitFailed, "failed", "agent.json dns object cannot be read; fix or remove it before running install again")
	}
	return &cfg, nil
}

// checkCarriedDNS loads the rendered agent.json with the agent's own loader,
// so a carried dns object is held to the same rules as at agent start.
func checkCarriedDNS(rendered []byte) error {
	dir, err := os.MkdirTemp("", "fvpn-agent-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "agent.json")
	if err := os.WriteFile(path, rendered, 0o600); err != nil {
		return err
	}
	if _, err := agent.LoadConfig(path); err != nil {
		return errf(ExitFailed, "failed", "agent.json dns object is not valid for the agent (%s); fix or remove it before running install again", oneLine(err.Error()))
	}
	return nil
}
