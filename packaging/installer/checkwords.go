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
		path := strings.TrimPrefix(d, "directory ")
		if problem := rep.dirProblems[path]; problem != "" {
			return "Directory " + path + " " + problem + "." + rerun
		}
		return "Directory " + path + " is missing." + rerun
	case strings.HasPrefix(d, "mode "):
		path := strings.TrimPrefix(d, "mode ")
		for _, ds := range rep.Directories {
			if ds.Path == path {
				return "Directory " + path + " has mode " + ds.Mode + "; it should be " + ds.Expected + "." + rerun
			}
		}
		return "Directory " + path + " has the wrong mode." + rerun
	case d == "units":
		if rep.unitsProblem != "" {
			return "The unit files in " + l.SystemdDir + " differ from the ones release " + rep.ReleaseID + " ships: " + rep.unitsProblem + "." + rerun
		}
		return "The unit files in " + l.SystemdDir + " differ from the ones release " + rep.ReleaseID + " ships." + rerun
	case d == "current":
		if rep.currentProblem != "" {
			return rep.currentProblem + " " + status + " says which release the updater switched to."
		}
		return l.CurrentLink + " does not lead to release " + rep.ReleaseID + ". A check while an update runs can see this for a moment, so check again once the update has finished; " + status + " says which release the updater switched to."
	case d == "baseline_enablement":
		return "Check could not confirm that " + UnitBaseline + " is enabled at boot." + rerun
	case d == "unit "+UnitUpdater+" unknown":
		return "Check could not confirm the updater service state. Check systemd with `systemctl status " + UnitUpdater + "` and rerun check."
	case d == "unit "+UnitUpdater+" failed":
		return "The updater's last run failed. " + status + " names the stage and the error."
	case strings.HasPrefix(d, "unit "):
		name, state, _ := strings.Cut(strings.TrimPrefix(d, "unit "), " ")
		reported := "systemd did not report its state"
		if state != "" {
			reported = "systemd reports " + state
		}
		return name + " is not running (" + reported + "). `journalctl -u " + name + "` says why."
	case d == "identity":
		if rep.identityProblem != "" {
			return rep.identityProblem
		}
		return "This node has no identity: " + l.nodeFile() + " is missing, so the agent cannot sign in to control as this node."
	case d == "ip_forward":
		if rep.forwardingProblem != "" {
			return rep.forwardingProblem + rerun
		}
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
		if rep.Netbird.Daemon == "missing" {
			return "No netbird command was found on this machine. The node needs NetBird " + NetBirdPin + "."
		}
		if rep.Netbird.versionProblem != "" {
			return "Check could not read the NetBird version: " + rep.Netbird.versionProblem + ". The node needs NetBird " + NetBirdPin + "."
		}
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

// statWords says why a path could not be checked, naming a file that
// stands where a directory above the path should be.
func statWords(err error) string {
	if errors.Is(err, syscall.ENOTDIR) {
		return "a file stands where a directory above it should be"
	}
	return fileWords(err)
}

// dirWords says what check found where a directory should be: nothing,
// something else (err is nil), or a path it could not check.
func dirWords(err error) string {
	switch {
	case err == nil:
		return "is not a directory: something else is at that path, and install needs a directory there, so move that away first"
	case errors.Is(err, fs.ErrNotExist):
		return "is missing"
	case errors.Is(err, syscall.ENOTDIR):
		return "could not be checked: a file stands where a directory above it should be, so move that file away first"
	}
	return "could not be checked: " + statWords(err)
}

// identityWords says why check found no node identity. It is empty when
// the node file is simply missing, which the identity reason already says.
func identityWords(l Layout) string {
	_, err := os.Stat(l.nodeFile())
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	return "Check could not tell whether this node has an identity: " + l.nodeFile() + " could not be checked: " + statWords(err) + "."
}

// forwardingWords says which part of IPv4 forwarding is off: the running
// value, or the drop-in that keeps it on after a reboot. It is empty when
// it finds both as install left them.
func forwardingWords(l Layout) string {
	var said []string
	cur, err := os.ReadFile(l.ProcIPForward)
	switch {
	case err != nil:
		said = append(said, "Check could not read "+l.ProcIPForward+": "+fileWords(err)+", so it cannot tell whether IPv4 forwarding is on.")
	case strings.TrimSpace(string(cur)) != "1":
		value := oneLine(string(cur))
		if r := []rune(value); len(r) > 20 {
			value = string(r[:20]) + "…"
		}
		if value == "" {
			value = "nothing"
		}
		said = append(said, "IPv4 forwarding is off now ("+l.ProcIPForward+" reads "+plainValue(value)+"), so the exit cannot forward member traffic.")
	}
	conf, err := os.ReadFile(l.sysctlFile())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		said = append(said, l.sysctlFile()+" is missing, so IPv4 forwarding would be off after a reboot.")
	case err != nil:
		said = append(said, "Check could not read "+l.sysctlFile()+": "+fileWords(err)+", so it cannot tell whether IPv4 forwarding stays on after a reboot.")
	case string(conf) != forwardingConf:
		said = append(said, l.sysctlFile()+" differs from the file install wrote, so IPv4 forwarding may be off after a reboot. Review the changed file and move it aside before retrying install.")
	}
	return strings.Join(said, " ")
}

// unitsWords names the unit files in the systemd directory that differ from
// the ones release id ships: missing, changed, or unreadable there, and a
// release copy check could not read. It is empty when it finds none.
func unitsWords(l Layout, id string) string {
	srcDir := l.unitSourceDir(id)
	if _, err := os.Stat(srcDir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "the release's unit folder " + srcDir + " is missing"
		}
		return "the release's unit folder " + srcDir + " could not be checked: " + statWords(err)
	}
	var missing, changed, said []string
	for _, name := range requiredUnits {
		raw, err := readRegular(filepath.Join(srcDir, name))
		if err != nil {
			said = append(said, "the release's copy of "+name+" could not be read: "+fileWords(err))
			continue
		}
		got, err := readRegular(filepath.Join(l.SystemdDir, name))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			missing = append(missing, name)
		case err != nil:
			said = append(said, name+" could not be read: "+fileWords(err))
		case string(got) != rewriteUnit(string(raw), l):
			changed = append(changed, name)
		}
	}
	var out []string
	if len(missing) > 0 {
		out = append(out, andList(missing)+pick(len(missing), " is missing", " are missing"))
	}
	if len(changed) > 0 {
		out = append(out, andList(changed)+pick(len(changed), " was changed", " were changed"))
	}
	return strings.Join(append(out, said...), "; ")
}

// pick returns one when n is 1 and many otherwise.
func pick(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
