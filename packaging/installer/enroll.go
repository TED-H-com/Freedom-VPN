package installer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
)

// enrollOrigin normalizes an enrollment URL with the same rules as the
// control URL and names the right flag when it is refused.
func enrollOrigin(raw string, allowLoopback bool) (string, error) {
	return originFlag("--enroll-url", raw, allowLoopback)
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
			return errf(ExitFailed, "failed", "cannot read the agent configuration %s: %s", config, fileWords(err))
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return errf(ExitFailed, "failed", "the agent configuration %s is not a JSON object", config)
		}
		var current string
		if json.Unmarshal(fields["control_url"], &current) != nil {
			return errf(ExitFailed, "failed", "the agent configuration %s has no control_url", config)
		}
		if current != enrollURL {
			dir, err := os.MkdirTemp("", "fvpn-enroll-")
			if err != nil {
				return errf(ExitFailed, "failed", "cannot make a private temporary folder for the enrollment copy of %s: %s", config, fileWords(err))
			}
			defer os.RemoveAll(dir)
			fields["control_url"], _ = json.Marshal(enrollURL)
			out, err := marshalIndent(fields)
			if err != nil {
				return err
			}
			copyPath := filepath.Join(dir, "agent-enroll.json")
			if err := os.WriteFile(copyPath, out, 0o600); err != nil {
				return errf(ExitFailed, "failed", "cannot write the enrollment copy of %s: %s", config, fileWords(err))
			}
			config = copyPath
		}
	}
	if err := env.run(ctx, l.agentBin(), "enroll", "-config", config, "-token-file", tokenFile); err != nil {
		// The agent emits its own redacted diagnostics. Never echo arbitrary
		// command output or a response body through the installer refusal.
		var exit *exec.ExitError
		var start *os.PathError
		var missing *exec.Error
		if !errors.As(err, &exit) && !errors.As(err, &start) && !errors.As(err, &missing) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			return errf(ExitFailed, "failed", "the agent could not complete enrollment. Check its diagnostics and retry with the same request")
		}
		return err
	}
	committed, err := enrollmentCommitted(ctx, l)
	if err != nil {
		return err
	}
	if !committed {
		return errf(ExitFailed, "failed", "the agent did not commit enrollment. Keep the identity and database together and retry with the same enrollment request")
	}
	return nil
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
		return cfg, errf(ExitFailed, "failed", "cannot read the first-boot settings %s: %s", l.firstbootFile(), fileWords(err))
	}
	var got firstbootConfig
	if json.Unmarshal(raw, &got) != nil {
		return cfg, errf(ExitFailed, "failed", "the first-boot settings %s are not valid JSON", l.firstbootFile())
	}
	if got.TokenFile != "" {
		if !filepath.IsAbs(got.TokenFile) {
			return cfg, errf(ExitFailed, "failed", "set token_file in %s to an absolute path. Locate any previously staged token and move it outside the image before retrying image-prepare", l.firstbootFile())
		}
		cfg.TokenFile = got.TokenFile
	}
	if got.EnrollURL != "" {
		if problem := originProblem(got.EnrollURL, true); problem != "" {
			return cfg, errf(ExitFailed, "failed", "the first-boot settings %s have an enroll_url that %s", l.firstbootFile(), problem)
		}
		origin, err := controlOrigin(got.EnrollURL, true)
		if err != nil {
			return cfg, err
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
		return stepRefusal(err, "cannot create the directory %s", filepath.Dir(l.firstbootFile()))
	}
	if err := fsutil.WriteFileAtomic(l.firstbootFile(), raw, 0o644); err != nil {
		return stepRefusal(err, "cannot write the first-boot settings %s", l.firstbootFile())
	}
	return nil
}
