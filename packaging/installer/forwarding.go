package installer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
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

// Inspect the drop-in without following a symlink or opening a device.
func forwardingDropIn(l Layout) (present, matches bool, err error) {
	path := l.sysctlFile()
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if !info.Mode().IsRegular() {
		return false, false, errf(ExitFailed, "failed", "the forwarding file %s is not a regular file", path)
	}
	conf, err := os.ReadFile(path)
	return true, string(conf) == forwardingConf, err
}

// Check before enrollment and again before writing. An existing matching
// file needs no write, even to its mode. Only repair drift on our own file.
func needForwardingWrite(l Layout) (bool, error) {
	present, matches, err := forwardingDropIn(l)
	if errors.Is(err, syscall.ENOTDIR) {
		return false, stepRefusal(err, "cannot create the directory %s for the setting that keeps IPv4 forwarding on", l.SysctlDir)
	}
	if err != nil {
		return false, readRefusal(err, "cannot check the forwarding file %s", l.sysctlFile())
	}
	if !present || matches {
		return !present, nil
	}
	st, err := loadOwned(l)
	if err != nil {
		return false, err
	}
	if !st.CreatedSysctlFile {
		return false, errf(ExitFailed, "failed", "the installer did not create the forwarding file %s; move it aside before installing so its settings are kept", l.sysctlFile())
	}
	return true, nil
}

// enableForwarding turns on IPv4 forwarding, which the installer enables
// last (§6.3). It writes the sysctl drop-in for later boots and sets the
// running value. Both changes are journaled before they are made, so a
// failed install restores the previous file and the previous value. The
// agent's forward chain still decides what crosses the node.
func enableForwarding(j *Journal, l Layout) error {
	write, err := needForwardingWrite(l)
	if err != nil {
		return err
	}
	if write {
		if err := os.MkdirAll(l.SysctlDir, 0o755); err != nil {
			return stepRefusal(err, "cannot create the directory %s for the setting that keeps IPv4 forwarding on", l.SysctlDir)
		}
		if err := j.WriteFile(l.sysctlFile(), []byte(forwardingConf), 0o644); err != nil {
			return err
		}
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
	_, matches, err := forwardingDropIn(l)
	if err != nil || !matches {
		return false
	}
	cur, err := os.ReadFile(l.ProcIPForward)
	return err == nil && strings.TrimSpace(string(cur)) == "1"
}

// removeForwarding undoes what enableForwarding changed on this host: it
// deletes the drop-in only if the installer created it, and restores the
// running value only if the installer was the one that turned it on.
func removeForwarding(l Layout, st ownedState) error {
	if st.CreatedSysctlFile {
		path := l.sysctlFile()
		_, matches, err := forwardingDropIn(l)
		if err != nil {
			return readRefusal(err, "cannot check the forwarding file %s", path)
		}
		// A replacement with different contents belongs to the operator.
		if matches {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return errf(ExitFailed, "failed", "cannot remove the forwarding file %s: %s", path, removeWords(err))
			}
			if err := fsutil.SyncDir(l.SysctlDir); err != nil {
				return stepRefusal(err, "cannot save the removal of %s", path)
			}
		}
		st.CreatedSysctlFile = false
		if err := st.saveRemaining(l); err != nil {
			return err
		}
	}
	if st.EnabledIPForward {
		cur, err := os.ReadFile(l.ProcIPForward)
		if err != nil {
			return readRefusal(err, "cannot read the IPv4 forwarding control %s", l.ProcIPForward)
		}
		switch strings.TrimSpace(string(cur)) {
		case "0":
		case "1":
			if err := os.WriteFile(l.ProcIPForward, []byte("0\n"), 0o644); err != nil {
				return stepRefusal(err, "cannot turn IPv4 forwarding back off in %s", l.ProcIPForward)
			}
			cur, err := os.ReadFile(l.ProcIPForward)
			if err != nil || strings.TrimSpace(string(cur)) != "0" {
				return errf(ExitFailed, "failed", "cannot confirm that IPv4 forwarding is off in %s", l.ProcIPForward)
			}
		default:
			return errf(ExitFailed, "failed", "the IPv4 forwarding control %s holds neither 0 nor 1", l.ProcIPForward)
		}
		st.EnabledIPForward = false
		return st.saveRemaining(l)
	}
	return nil
}
