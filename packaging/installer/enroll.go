package installer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
)

// enrollOrigin normalizes an enrollment URL with the same rules as the
// control URL and names the right flag when it is refused.
func enrollOrigin(raw string, allowLoopback bool) (string, error) {
	origin, err := controlOrigin(raw, allowLoopback)
	if err != nil {
		return "", errf(ExitUsage, "usage", "enroll URL must be an HTTPS origin without credentials, path, query or fragment; loopback requires TEST ONLY --allow-loopback")
	}
	return origin, nil
}

// enrollAgent runs fvpn-agent enroll (§6.1). Control serves enrollment on
// its public listener and every later agent route on the agent mTLS
// listener, and each listener refuses the other's routes. When enrollURL is
// set and differs from agent.json's control_url, the agent enrolls with a
// copy of agent.json whose control_url is enrollURL. The copy holds no
// secret, lives in a new private temporary directory and is removed when
// enrollment returns. agent.json itself is never rewritten.
func enrollAgent(ctx context.Context, env *Env, l Layout, tokenFile, enrollURL string) error {
	config := l.agentConfig()
	if enrollURL != "" {
		raw, err := os.ReadFile(config)
		if err != nil {
			return err
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return errf(ExitFailed, "failed", "agent config cannot be read")
		}
		var current string
		if json.Unmarshal(fields["control_url"], &current) != nil {
			return errf(ExitFailed, "failed", "agent config has no control_url")
		}
		if current != enrollURL {
			dir, err := os.MkdirTemp("", "fvpn-enroll-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			fields["control_url"], _ = json.Marshal(enrollURL)
			out, err := marshalIndent(fields)
			if err != nil {
				return err
			}
			config = filepath.Join(dir, "agent-enroll.json")
			if err := os.WriteFile(config, out, 0o600); err != nil {
				return err
			}
		}
	}
	return env.run(ctx, l.agentBin(), "enroll", "-config", config, "-token-file", tokenFile)
}

// readFirstboot returns the recorded first-boot settings. A missing file
// yields the defaults; an unreadable one is an error, so a damaged record
// never silently sends enrollment to the agent listener.
func readFirstboot(l Layout) (firstbootConfig, error) {
	cfg := firstbootConfig{TokenFile: l.firstbootToken()}
	raw, err := os.ReadFile(l.firstbootFile())
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	var got firstbootConfig
	if json.Unmarshal(raw, &got) != nil {
		return cfg, errf(ExitFailed, "failed", "first-boot config cannot be read")
	}
	if got.TokenFile != "" {
		cfg.TokenFile = got.TokenFile
	}
	if got.EnrollURL != "" {
		origin, err := controlOrigin(got.EnrollURL, true)
		if err != nil {
			return cfg, errf(ExitFailed, "failed", "first-boot config has an invalid enroll_url")
		}
		cfg.EnrollURL = origin
	}
	return cfg, nil
}

// recordEnrollURL stores the enrollment origin for reenroll and first boot.
// It rewrites the file only when the value changes.
func recordEnrollURL(l Layout, enrollURL string) error {
	cfg, err := readFirstboot(l)
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(l.firstbootFile()); statErr == nil && cfg.EnrollURL == enrollURL {
		return nil
	}
	cfg.EnrollURL = enrollURL
	raw, err := marshalIndent(cfg)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.firstbootFile()), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(l.firstbootFile(), raw, 0o644)
}
