package installer

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// driftReasons says in words what each entry of rep.Drifts means, in the
// same order, and names the step that repairs it where one is known. The
// one repair it names is a rerun of the same install command, which
// restores missing units, directory modes, IPv4 forwarding and the
// ownership marker (docs/node/install.md, Re-run). It names that rerun
// only while the release check expects is the one install recorded: after
// the updater has switched releases, a rerun with the installed release's
// files would write that older release's units. It reads the report and
// the layout's paths and changes nothing.
func driftReasons(rep *CheckReport, l Layout) []string {
	status := "`" + l.updaterBin() + " status -journal " + filepath.Join(l.UpdateJournal, "journal.db") + "`"
	rerun := ""
	if rep.InstallRecord != nil {
		if rep.ReleaseID == rep.InstallRecord.ReleaseID {
			rerun = " Running the same install command again, with release " + rep.InstallRecord.ReleaseID + " and the same flags, repairs it."
		} else {
			rerun = " The updater has moved this node to release " + rep.ReleaseID + " since install, so read " + status + " before you run install again."
		}
	}
	out := make([]string, 0, len(rep.Drifts))
	for _, d := range rep.Drifts {
		out = append(out, d+": "+driftReason(d, rep, l, status, rerun))
	}
	return out
}

func driftReason(d string, rep *CheckReport, l Layout, status, rerun string) string {
	switch {
	case d == "platform":
		s := "The installer supports only Ubuntu " + SupportedOSVersion + " on amd64 or arm64 with a Linux kernel, and this machine is something else; the os and kernel lines say what it is."
		if rep.OSID == "" {
			s += " " + l.OSRelease + " could not be read or names no system."
		}
		return s
	case d == "installer_marker":
		if rep.Marker.LegacyOwner {
			return "The ownership marker an older installer left in nft table inet " + l.NFTTable + " is still there; install and upgrade move it to table inet " + rep.Marker.Table + "." + rerun
		}
		if rep.markerProblem != "" {
			return "The installer could not confirm its ownership marker: " + rep.markerProblem + "."
		}
		return "nft's rule set could not be read, or table inet " + rep.Marker.Table + " holds objects the installer did not create. The installer leaves objects it did not create alone; `nft list table inet " + rep.Marker.Table + "` shows what is there."
	case d == "not_installed":
		if rep.installedProblem != "" {
			return rep.installedProblem
		}
		return "No install has finished on this machine: " + l.installedFile() + " is missing or unreadable. Run install."
	case d == "updater_journal":
		if rep.updaterProblem != "" {
			return "Check could not read which release the updater serves: " + rep.updaterProblem + "."
		}
		return "The updater's journal could not be read, or it names no current release although install handed it one. " + status + " says why."
	case d == "updater_recovery_required":
		return "An update failed and no release the updater may use can serve, so member forwarding stays off. " + status + " names the failed stage; a new update to a release that has not been revoked can bring the node back."
	case strings.HasPrefix(d, "directory "):
		return "Directory " + strings.TrimPrefix(d, "directory ") + " is missing." + rerun
	case strings.HasPrefix(d, "mode "):
		path := strings.TrimPrefix(d, "mode ")
		for _, ds := range rep.Directories {
			if ds.Path == path {
				return "Directory " + path + " has mode " + ds.Mode + "; it should be " + ds.Expected + "." + rerun
			}
		}
		return "Directory " + path + " has the wrong mode." + rerun
	case d == "units":
		return "The unit files in " + l.SystemdDir + " differ from the ones release " + rep.ReleaseID + " ships." + rerun
	case d == "current":
		if rep.currentProblem != "" {
			return rep.currentProblem + " " + status + " says which release the updater switched to."
		}
		return l.CurrentLink + " does not lead to release " + rep.ReleaseID + ". A check while an update runs can see this for a moment, so check again once the update has finished; " + status + " says which release the updater switched to."
	case strings.HasPrefix(d, "unit "+UnitUpdater+" "):
		return "The updater's last run failed. " + status + " names the stage and the error."
	case strings.HasPrefix(d, "unit "):
		name, state, _ := strings.Cut(strings.TrimPrefix(d, "unit "), " ")
		reported := "systemd did not report its state"
		if state != "" {
			reported = "systemd reports " + state
		}
		return name + " is not running (" + reported + "). `journalctl -u " + name + "` says why."
	case d == "identity":
		return "This node has no identity: " + l.nodeFile() + " is missing, so the agent cannot sign in to control as this node."
	case d == "ip_forward":
		return "IPv4 forwarding is off, or " + l.sysctlFile() + " is missing or changed, so the exit cannot forward member traffic." + rerun
	case d == "baseline":
		if rep.Baseline != nil && rep.Baseline.Status == "unreadable" {
			return l.baselineFile() + " could not be read, so check cannot tell whether the last install or reenroll handed its release to the updater."
		}
		return "The last install or reenroll could not hand its release to the updater as the starting point for updates; " + l.baselineFile() + " holds the updater's exit code and message."
	case d == "pending_release":
		if rep.pendingProblem != "" {
			return "The upgrade hand-off " + l.pendingUpgrade() + " " + rep.pendingProblem + "."
		}
		return l.pendingUpgrade() + " holds an upgrade hand-off that could not be read."
	case d == "netbird":
		return "The netbird command is missing, or `netbird version` failed. The node needs NetBird " + NetBirdPin + "."
	case d == "netbird_version":
		return "NetBird reports " + quoteVersion(rep.Netbird.Version) + "; the node runs NetBird " + NetBirdPin + " only, and install refuses another version."
	case d == "netbird_daemon":
		if rep.Netbird.Daemon == "missing" {
			return "The netbird command is missing, so the NetBird service cannot run."
		}
		return "The NetBird service is not running. `journalctl -u " + UnitNetbird + "` says why."
	}
	return "Check found this without a description."
}

// quoteVersion keeps a version line to one short line.
func quoteVersion(v string) string {
	v = oneLine(v)
	if r := []rune(v); len(r) > 80 {
		v = string(r[:80]) + "…"
	}
	return "\"" + v + "\""
}

// installedWords says why check found no install record: the file is
// missing, could not be read, or is not a record that names a release.
func installedWords(l Layout) string {
	raw, err := os.ReadFile(l.installedFile())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "No install has finished on this machine: " + l.installedFile() + " is missing. Run install."
	case err != nil:
		return "Check cannot read the install record " + l.installedFile() + ": " + fileWords(err) + ", so it cannot tell which release install recorded."
	}
	var st installedState
	if json.Unmarshal(raw, &st) != nil {
		return "The install record " + l.installedFile() + " is not JSON, so check cannot tell which release install recorded."
	}
	return "The install record " + l.installedFile() + " names no release, so check cannot tell which release install recorded."
}

// currentWords says why the current release link does not lead to
// release want: it is missing, leads to a directory that is missing,
// cannot be followed, or leads to another directory.
func currentWords(l Layout, want, target string, err error) string {
	should := "; it should lead to release " + want + "."
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if dest, lerr := os.Readlink(l.CurrentLink); lerr == nil {
			return l.CurrentLink + " leads to " + dest + ", which is missing" + should
		}
		return l.CurrentLink + " is missing" + should
	case errors.Is(err, fs.ErrPermission):
		return l.CurrentLink + " cannot be followed: permission denied" + should
	case errors.Is(err, syscall.ELOOP):
		return l.CurrentLink + " cannot be followed: its links lead round in a loop" + should
	case err != nil:
		return l.CurrentLink + " cannot be followed" + should
	}
	return l.CurrentLink + " leads to " + target + ", not to release " + want + ". A check while an update runs can see this for a moment, so check again once the update has finished;"
}
