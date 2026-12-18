package installer

import (
	"os"
	"path/filepath"
	"strings"
)

// forwardingConf keeps IPv4 forwarding on across reboots. The exit node
// forwards member traffic from the member interface out of the uplink.
const forwardingConf = "# Written by fvpn-node-install: the exit forwards member traffic (§6.3).\n" +
	"# What is forwarded is decided by the agent's nftables rules.\n" +
	"# fvpn-node-install remove deletes this file.\n" +
	"net.ipv4.ip_forward = 1\n"

func (l Layout) sysctlFile() string {
	return filepath.Join(l.SysctlDir, "60-fvpn-node.conf")
}

// enableForwarding turns on IPv4 forwarding, which the installer enables
// last (§6.3). It writes the sysctl drop-in for later boots and sets the
// running value. Both changes are journaled before they are made, so a
// failed install restores the previous file and the previous value. The
// agent's forward chain still decides what crosses the node.
func enableForwarding(j *Journal, l Layout) error {
	if err := os.MkdirAll(l.SysctlDir, 0o755); err != nil {
		return stepRefusal(err, "cannot create the directory %s for the setting that keeps IPv4 forwarding on", l.SysctlDir)
	}
	if err := j.WriteFile(l.sysctlFile(), []byte(forwardingConf), 0o644); err != nil {
		return err
	}
	cur, err := os.ReadFile(l.ProcIPForward)
	if err != nil {
		return errf(ExitPlatform, "UNSUPPORTED_PLATFORM", "cannot read the IPv4 forwarding control %s: %s, and the exit needs IPv4 forwarding to carry member traffic", l.ProcIPForward, fileWords(err))
	}
	prev := strings.TrimSpace(string(cur))
	if prev == "1" {
		return nil
	}
	if prev != "0" {
		return errf(ExitFailed, "failed", "the IPv4 forwarding control %s holds %s, not 0 or 1, so the installer does not change it", l.ProcIPForward, forwardValue(prev))
	}
	if err := j.record(Record{Action: "sysctl", Path: l.ProcIPForward, Prev: prev}); err != nil {
		return err
	}
	if err := os.WriteFile(l.ProcIPForward, []byte("1\n"), 0o644); err != nil {
		return stepRefusal(err, "cannot turn on IPv4 forwarding by writing 1 to %s", l.ProcIPForward)
	}
	return nil
}

// forwardValue shows what the forwarding control held, kept short so a
// strange file cannot fill the line.
func forwardValue(v string) string {
	if v == "" {
		return "nothing"
	}
	if len(v) > 40 {
		v = v[:40] + "..."
	}
	return plainValue(v)
}

// forwardingOn reports whether the drop-in is the installer's and IPv4
// forwarding is on now.
func forwardingOn(l Layout) bool {
	conf, err := os.ReadFile(l.sysctlFile())
	if err != nil || string(conf) != forwardingConf {
		return false
	}
	cur, err := os.ReadFile(l.ProcIPForward)
	return err == nil && strings.TrimSpace(string(cur)) == "1"
}

// removeForwarding undoes what enableForwarding changed on this host: it
// deletes the drop-in only if the installer created it, and restores the
// running value only if the installer was the one that turned it on.
func removeForwarding(l Layout, st ownedState) {
	if st.CreatedSysctlFile {
		if conf, err := os.ReadFile(l.sysctlFile()); err == nil && string(conf) == forwardingConf {
			_ = os.Remove(l.sysctlFile())
		}
	}
	if st.EnabledIPForward {
		_ = os.WriteFile(l.ProcIPForward, []byte("0\n"), 0o644)
	}
}
