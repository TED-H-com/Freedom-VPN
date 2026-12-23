package installer

import (
	"context"
	"os"
	"strings"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
)

// requiredTools are the host programs §6.3 and the agent executor need.
// A missing tool is a refusal before any directory or journal is created.
var requiredTools = []string{"nft", "tc", "conntrack", "ip", "systemctl"}

// checkTools names every required program that is missing, with the
// packages that provide them, in one refusal.
func checkTools(env *Env) error {
	if missing := missingTools(env, requiredTools); len(missing) > 0 {
		return errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "%s", missingToolsWords(missing))
	}
	return nil
}

func missingTools(env *Env, names []string) []string {
	var missing []string
	for _, name := range names {
		if _, err := env.look(name); err != nil {
			missing = append(missing, name)
		}
	}
	return missing
}

// probeWireGuard creates and deletes an fv-prefixed interface (§4).
// It does not modprobe and does not change the default route. The kernel
// module has to already be available; the minimum kernel version is 待實測
// and this check does not invent one.
func probeWireGuard(ctx context.Context, env *Env) error {
	name := "fvw" + fsutil.RandHex(6) // 15 bytes, the Linux interface name limit.
	if err := env.run(ctx, "ip", "link", "add", name, "type", "wireguard"); err != nil {
		return errf(ExitDependency, "DEPENDENCY_UNAVAILABLE",
			"cannot create a WireGuard interface: %s; this needs WireGuard in the kernel and permission to add network interfaces, as root on the host and not in an unprivileged container",
			childWords("ip link add "+name+" type wireguard", "ip", err))
	}
	if err := env.run(ctx, "ip", "link", "delete", name); err != nil {
		return errf(ExitDependency, "DEPENDENCY_UNAVAILABLE",
			"cannot remove the WireGuard probe interface %s: %s; remove it with ip link delete %s and run this again",
			name, childWords("ip link delete "+name, "ip", err), name)
	}
	return nil
}

func hasSystemd(env *Env) bool {
	if env != nil && (env.AssumeSystemd || env.Services != nil) {
		return true
	}
	if os.Getenv("FVPN_INSTALL_SERVICE_MANAGER") == "file" {
		return true
	}
	if env == nil {
		return false
	}
	if _, err := env.look("systemctl"); err != nil {
		return false
	}
	if _, err := os.Stat("/run/systemd/system"); err == nil {
		return true
	}
	raw, err := os.ReadFile("/proc/1/comm")
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(raw)) == "systemd"
}

func requireSystemd(env *Env) error {
	if hasSystemd(env) {
		return nil
	}
	if env != nil {
		if missing := missingTools(env, []string{"systemctl"}); len(missing) > 0 {
			return errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "%s", missingToolsWords(missing))
		}
	}
	return errf(ExitDependency, "DEPENDENCY_UNAVAILABLE", "this host is not running systemd as process 1; the node's services need a host booted with systemd, not a container started without it")
}
