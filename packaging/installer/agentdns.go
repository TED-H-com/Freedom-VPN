package installer

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
)

// carriedDNS returns the dns object of the installed agent.json, written by
// an earlier --dns-config or by hand (D-061). A rerun without --dns-config
// renders agent.json again, and without this the resolver wiring would be
// dropped. A missing or unreadable agent.json carries nothing, as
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

// maxDNSConfigBytes bounds the --dns-config file. The agent accepts at most
// eight resolvers, which need far less.
const maxDNSConfigBytes = 64 << 10

// readDNSConfig reads the --dns-config file: the value of agent.json's dns
// field, one JSON object decoded as strictly as the agent decodes it. It
// replaces any dns object already in agent.json. Nothing on the host has
// changed when it refuses the file.
func readDNSConfig(path string) (*agent.DNSConfig, error) {
	refused := errf(ExitUsage, "usage", "--dns-config must be a regular file of at most 64 KiB holding one JSON dns object")
	f, err := os.Open(path)
	if err != nil {
		return nil, refused
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, refused
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxDNSConfigBytes+1))
	if err != nil || len(raw) > maxDNSConfigBytes {
		return nil, refused
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var cfg *agent.DNSConfig
	if err := dec.Decode(&cfg); err != nil || cfg == nil {
		return nil, refused
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, refused
	}
	return cfg, nil
}

// checkDNS loads the rendered agent.json with the agent's own loader,
// so a dns object, carried or given with --dns-config, is held to the same
// rules as at agent start.
func checkDNS(rendered []byte, fromFlag bool) error {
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
		if fromFlag {
			return errf(ExitUsage, "usage", "--dns-config is not valid for the agent (%s)", oneLine(err.Error()))
		}
		return errf(ExitFailed, "failed", "agent.json dns object is not valid for the agent (%s); fix or remove it before running install again", oneLine(err.Error()))
	}
	return nil
}
