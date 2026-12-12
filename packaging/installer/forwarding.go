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
		return err
	}
	if err := j.WriteFile(l.sysctlFile(), []byte(forwardingConf), 0o644); err != nil {
		return err
	}
	cur, err := os.ReadFile(l.ProcIPForward)
	if err != nil {
		return errf(ExitPlatform, "UNSUPPORTED_PLATFORM", "IPv4 forwarding control %s is not readable", l.ProcIPForward)
	}
	prev := strings.TrimSpace(string(cur))
	if prev == "1" {
		return nil
	}
	if prev != "0" {
		return errf(ExitFailed, "failed", "IPv4 forwarding control has an unexpected value")
	}
	if err := j.record(Record{Action: "sysctl", Path: l.ProcIPForward, Prev: prev}); err != nil {
		return err
	}
	return os.WriteFile(l.ProcIPForward, []byte("1\n"), 0o644)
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
