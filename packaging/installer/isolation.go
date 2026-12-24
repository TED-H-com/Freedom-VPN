package installer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
)

// initIsolation creates the installer marker and an empty netns when they are
// absent (§6.3, AT13). It never flushes the host ruleset, never deletes a
// table it did not create, and never moves a host interface. enforce
// programs inet fvpn in the host network namespace, so the data-plane
// interfaces stay there. The netns name is the namespace this installer owns.
func initIsolation(ctx context.Context, env *Env, j *Journal, member, uplink string) error {
	if _, err := ensureTable(ctx, env, j); err != nil {
		return err
	}
	if err := ensureNetns(ctx, env, j); err != nil {
		return err
	}
	if err := ensureLink(ctx, env, j, member); err != nil {
		return err
	}
	if err := ensureLink(ctx, env, j, uplink); err != nil {
		return err
	}
	// systemd refuses ReadWritePaths that do not exist (226/NAMESPACE).
	// Create the NetBird directories before any unit starts (§6.3).
	if err := j.MkdirAll(env.layout().NetbirdEtc, 0o755); err != nil {
		return err
	}
	if err := j.MkdirAll(env.layout().NetbirdLib, 0o700); err != nil {
		return err
	}
	return writeOwned(env, j)
}

// ownedState is the set of network objects this installer created.
// remove deletes only this set (§6.3).
type ownedState struct {
	CreatedMarkerTable bool     `json:"created_marker_table"`
	CreatedNetns       bool     `json:"created_netns"`
	CreatedLinks       []string `json:"created_links"`
	InstalledNetbird   bool     `json:"installed_netbird"`
	// Keep the exact receipt binding with its active claim. A later
	// removal and reinstall can reuse a name across journal rotations.
	PreviewCreations map[string]*previewCreation `json:"preview_creations,omitempty"`
	// CreatedSysctlFile is set when the installer wrote a new forwarding
	// drop-in; EnabledIPForward when it turned forwarding on from 0.
	CreatedSysctlFile        bool `json:"created_sysctl_file,omitempty"`
	EnabledIPForward         bool `json:"enabled_ip_forward,omitempty"`
	ForwardingCleanupPending bool `json:"forwarding_cleanup_pending,omitempty"`
}

func loadOwned(l Layout) (ownedState, error) {
	return readOwnership(l, false)
}

func readOwnership(l Layout, installing bool) (ownedState, error) {
	path := l.ownedFile()
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		journal, err := readInstallJournal(l)
		if err != nil {
			return ownedState{}, err
		}
		_, installedErr := os.Lstat(l.installedFile())
		_, currentErr := os.Lstat(l.CurrentLink)
		// On a fresh host, let makeDirs diagnose a blocked configuration
		// directory. Removal must still refuse an inaccessible installation.
		noRecord := errors.Is(installedErr, os.ErrNotExist) || installing && errors.Is(installedErr, syscall.ENOTDIR)
		// The first install publishes current while its journal is open,
		// before writing either the ownership or installation record.
		noRelease := errors.Is(currentErr, os.ErrNotExist) || installing && journal.Phase == "open"
		if noRecord && noRelease && journal.Phase != "committed" {
			return ownedState{}, nil
		}
		return ownedState{}, errf(ExitFailed, "failed", "the ownership record %s is missing. Restore this node's last intact record and verify network ownership before retrying", path)
	}
	if err != nil {
		return ownedState{}, readRefusal(err, "cannot check the ownership record %s, restore access and retry", path)
	}
	if !info.Mode().IsRegular() {
		return ownedState{}, errf(ExitFailed, "failed", "the ownership record %s is not a regular file. Restore the last intact record for this node before retrying", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ownedState{}, readRefusal(err, "cannot read the ownership record %s, restore access and retry", path)
	}
	var st *ownedState
	if json.Unmarshal(raw, &st) != nil || st == nil || !completeOwnership(raw) || st.ForwardingCleanupPending && !st.EnabledIPForward {
		return ownedState{}, errf(ExitFailed, "failed", "the ownership record %s is incomplete or damaged. Restore the last intact record for this node before retrying", path)
	}
	for _, name := range st.CreatedLinks {
		if !ifNameRE.MatchString(name) {
			return ownedState{}, errf(ExitFailed, "failed", "the ownership record %s names an invalid link. Verify link ownership and restore the record before retrying", path)
		}
	}
	for key, creation := range st.PreviewCreations {
		if creation == nil || key != creation.Object.Kind+"/"+creation.Object.Name || !validNodeID(creation.Boot) {
			return ownedState{}, previewRefusal("Damaged preview creation in the ownership record")
		}
	}
	return *st, nil
}

// The legacy marker-only record and its later namespace/links pair
// predate created_marker_table. Neither grants ownership of inet fvpn.
// A nil slice is encoded as null, but a missing created_links is different.
func completeOwnership(raw []byte) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	for name, value := range fields {
		if name == "preview_creations" && len(value) > 0 && value[0] == '{' {
			continue
		}
		if name != "created_links" && string(value) != "true" && string(value) != "false" {
			return false
		}
	}
	has := func(name string) bool { return fields[name] != nil }
	if has("created_table") {
		return !has("created_marker_table") && has("created_netns") == has("created_links")
	}
	return has("created_marker_table") && has("created_netns") && has("created_links") && has("installed_netbird")
}

func writeOwned(env *Env, j *Journal) error {
	st, err := readOwnership(env.layout(), true)
	if err != nil {
		return err
	}
	for _, rec := range j.file.Records {
		if rec.Undone || ((rec.Action == "netns" || rec.Action == "link") && !rec.Confirmed) {
			continue
		}
		if rec.Action == "netns" || rec.Action == "link" {
			key := rec.Action + "/" + rec.Data
			if rec.PreviewCreation == nil {
				delete(st.PreviewCreations, key)
			} else {
				if st.PreviewCreations == nil {
					st.PreviewCreations = make(map[string]*previewCreation)
				}
				st.PreviewCreations[key] = rec.PreviewCreation
			}
		}
		switch rec.Action {
		case "nft-marker-table":
			st.CreatedMarkerTable = true
		case "netns":
			st.CreatedNetns = true
		case "link":
			if !contains(st.CreatedLinks, rec.Data) {
				st.CreatedLinks = append(st.CreatedLinks, rec.Data)
			}
		case "package":
			if rec.Data == "netbird" {
				st.InstalledNetbird = true
			}
		case "write":
			if rec.Path == env.layout().sysctlFile() && rec.Prev == "absent" {
				st.CreatedSysctlFile = true
			}
		case "sysctl":
			if rec.Path == env.layout().ProcIPForward && rec.Prev == "0" {
				st.EnabledIPForward = true
			}
		}
	}
	raw, err := marshalIndent(st)
	if err != nil {
		return err
	}
	return j.WriteFile(env.layout().ownedFile(), raw, 0o600)
}

func contains(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}

func ensureTable(ctx context.Context, env *Env, j *Journal) (bool, error) {
	st, err := readMarker(ctx, env)
	if err != nil {
		return false, err
	}
	table := env.layout().markerTable()
	if !st.Present {
		if err := j.Note("nft-marker-table", "inet "+table, table, "created hookless installer marker"); err != nil {
			return false, err
		}
		// One atomic transaction, with exclusive creation. No partial empty
		// table and no objects added to the agent's inet fvpn (D-116).
		// nft 1.0.9's create-table form does not instantiate nested chains.
		// Send two commands in the same nft transaction instead.
		if err := env.run(ctx, "nft", "create", "table", "inet", table, ";",
			"add", "chain", "inet", table, "owner", `{ comment "managed-by=fvpn-node-install"; }`); err != nil {
			return false, errf(ExitFailed, "failed", "cannot create the installer's marker table inet %s: %s", table, childWords("nft create table inet "+table, "nft", err))
		}
	}
	if st.LegacyOwner {
		// Forward-only migration: rollback must never resurrect the fifth
		// chain that prevents serving. Delete only the exact empty marker.
		if err := j.Note("nft-owner-migration", "inet "+env.layout().NFTTable, "owner", "removed legacy empty installer marker"); err != nil {
			return false, err
		}
		if err := env.run(ctx, "nft", "delete", "chain", "inet", env.layout().NFTTable, "owner"); err != nil {
			return false, errf(ExitFailed, "failed", "cannot remove the empty chain owner an older installer left in table inet %s: %s", env.layout().NFTTable, childWords("nft delete chain inet "+env.layout().NFTTable+" owner", "nft", err))
		}
	}
	if !st.Present || st.LegacyOwner {
		after, err := readMarker(ctx, env)
		if err != nil {
			return false, err
		}
		if !after.Present {
			return false, errf(ExitFailed, "NFT_MARKER", "nft create table inet %s finished, but nft -j list ruleset does not list the table", table)
		}
		if after.LegacyOwner {
			return false, errf(ExitFailed, "NFT_MARKER", "nft delete chain inet %s owner finished, but nft -j list ruleset still lists the chain", env.layout().NFTTable)
		}
	}
	return !st.Present || st.LegacyOwner, nil
}

func ensureNetns(ctx context.Context, env *Env, j *Journal) error {
	name := env.layout().NetnsName
	if present, err := ipObjectPresent(ctx, env, "netns", name); err != nil || present {
		return err
	}
	if err := j.Note("netns", name, name, "created netns"); err != nil {
		return err
	}
	if err := env.run(ctx, "ip", "netns", "add", name); err != nil {
		return errf(ExitFailed, "failed", "cannot create namespace %s. Check its owner and the ip command before retrying install", name)
	}
	// Keep the namespace open while inspecting its loopback. Refuse an
	// existing mark or a visible change of binding around the name-based set.
	binding, err := openNamespace(env.layout(), name)
	if err != nil {
		return err
	}
	defer binding.Close()
	if _, err := inspectIPObject(ctx, env, "netns", name, ""); err != nil {
		return err
	}
	if !sameNamespace(binding) {
		return bindingChanged("netns", name)
	}
	if err := env.run(ctx, "ip", "-n", name, "link", "set", "dev", "lo", "alias", ownerComment); err != nil {
		return errf(ExitFailed, "failed", "cannot mark namespace %s. Check its owner and move it aside before retrying install", name)
	}
	index, err := inspectIPObject(ctx, env, "netns", name, ownerComment)
	if err != nil {
		return err
	}
	if !sameNamespace(binding) {
		return bindingChanged("netns", name)
	}
	return j.confirmNetworkCreation(ctx, index, binding)
}

func netnsPresent(list, name string) bool {
	for _, line := range strings.Split(list, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == name {
			return true
		}
	}
	return false
}

func ensureLink(ctx context.Context, env *Env, j *Journal, name string) error {
	if present, err := linkPresent(ctx, env, name, false); err != nil || present {
		return err
	}
	if err := j.Note("link", name, name, "created dummy"); err != nil {
		return err
	}
	// Ubuntu 24.04 accepts an alias on add but leaves the dummy unmarked.
	if err := env.run(ctx, "ip", "link", "add", name, "type", "dummy"); err != nil {
		return errf(ExitFailed, "failed", "cannot create dummy link %s. Check its owner and the ip command before retrying install", name)
	}
	index, err := inspectIPObject(ctx, env, "link", name, "")
	if err != nil {
		return err
	}
	// ip sets the alias by name. Recheck the unmarked dummy's index as
	// late as possible so a visible replacement is never marked.
	current, err := inspectIPObject(ctx, env, "link", name, "")
	if err != nil {
		return err
	}
	if current != index {
		return bindingChanged("link", name)
	}
	if err := env.run(ctx, "ip", "link", "set", "dev", name, "alias", ownerComment); err != nil {
		return errf(ExitFailed, "failed", "cannot mark dummy link %s. Check its owner and move it aside before retrying install", name)
	}
	marked, err := inspectIPObject(ctx, env, "link", name, ownerComment)
	if err != nil {
		return err
	}
	if marked != index {
		return bindingChanged("link", name)
	}
	return j.confirmNetworkCreation(ctx, marked, nil)
}

// Save each completed step before touching the next object. A retry must
// not act on a name or a forwarding setting another workload has reused.
func (st ownedState) saveRemaining(l Layout) error {
	raw, err := marshalIndent(st)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(l.ownedFile(), raw, 0o600); err != nil {
		return stepRefusal(err, "cannot update the ownership record %s", l.ownedFile())
	}
	return nil
}

func removeOwnedNetwork(ctx context.Context, env *Env) error {
	l := env.layout()
	st, err := loadOwned(l)
	if err != nil {
		return err
	}
	if st.CreatedMarkerTable {
		if err := removeMarker(ctx, env); err != nil {
			return err
		}
		st.CreatedMarkerTable = false
		if err := st.saveRemaining(l); err != nil {
			return err
		}
	}
	for i := len(st.CreatedLinks) - 1; i >= 0; i-- {
		key := "link/" + st.CreatedLinks[i]
		if err := removeIPObject(ctx, env, "link", st.CreatedLinks[i], st.PreviewCreations[key]); err != nil {
			return err
		}
		delete(st.PreviewCreations, key)
		st.CreatedLinks = st.CreatedLinks[:i]
		if err := st.saveRemaining(l); err != nil {
			return err
		}
	}
	if st.CreatedNetns {
		key := "netns/" + l.NetnsName
		if err := removeIPObject(ctx, env, "netns", l.NetnsName, st.PreviewCreations[key]); err != nil {
			return err
		}
		delete(st.PreviewCreations, key)
		st.CreatedNetns = false
		if err := st.saveRemaining(l); err != nil {
			return err
		}
	}
	if err := os.Remove(l.previewIDFile()); err != nil && !os.IsNotExist(err) {
		return stepRefusal(err, "cannot retire the preview review ID")
	}
	if err := os.Remove(l.previewFile()); err == nil {
		if err := fsutil.SyncDir(l.InstallDir); err != nil {
			return stepRefusal(err, "cannot save preview confirmation removal")
		}
	} else if !os.IsNotExist(err) {
		return stepRefusal(err, "cannot retire preview confirmation")
	}
	return removeForwarding(l, st)
}

// A failed lookup of one name does not prove absence. Use a successful
// listing before deletion and again afterwards, even on command failure.
func ipObjectPresent(ctx context.Context, env *Env, kind, name string) (bool, error) {
	if kind == "netns" {
		out, err := env.output(ctx, "ip", "netns", "list")
		if err != nil {
			return false, errf(ExitFailed, "failed", "cannot list network namespaces, check ip and retry: %s", childWords("ip netns list", "", err))
		}
		return netnsPresent(string(out), name), nil
	}
	return linkPresent(ctx, env, name, true)
}

func linkPresent(ctx context.Context, env *Env, name string, dummyOnly bool) (bool, error) {
	args := []string{"-o", "link", "show"}
	if dummyOnly {
		args = append(args, "type", "dummy")
	}
	out, err := env.output(ctx, "ip", args...)
	if err != nil {
		return false, errf(ExitFailed, "failed", "cannot list links, check ip and retry: %s", childWords("ip "+strings.Join(args, " "), "", err))
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) < 2 || !strings.HasSuffix(fields[1], ":") {
			return false, errf(ExitFailed, "failed", "cannot read the list of links from ip, check the listing and retry")
		}
		link, _, _ := strings.Cut(strings.TrimSuffix(fields[1], ":"), "@")
		if link == name {
			return true, nil
		}
	}
	return false, nil
}

func bindingChanged(kind, name string) error {
	return errf(ExitFailed, "failed", "the binding of %s %s changed. Check its owner and move the replacement aside before retrying", kind, name)
}

func openNamespace(l Layout, name string) (*os.File, error) {
	f, err := os.Open(filepath.Join(filepath.Dir(l.RunDir), "netns", name))
	if err != nil {
		return nil, bindingChanged("netns", name)
	}
	return f, nil
}

func sameNamespace(f *os.File) bool {
	pinned, err := f.Stat()
	current, statErr := os.Stat(f.Name())
	return err == nil && statErr == nil && os.SameFile(pinned, current)
}

func inspectIPObject(ctx context.Context, env *Env, kind, name, alias string) (int, error) {
	dev := name
	var args []string
	if kind == "netns" {
		args = []string{"-n", name}
		dev = "lo"
	}
	args = append(args, "-j", "-d", "link", "show", "dev", dev)
	out, err := env.output(ctx, "ip", args...)
	if err != nil {
		return 0, errf(ExitFailed, "failed", "cannot check who owns %s %s, check ip and retry: %s", kind, name, childWords("ip "+strings.Join(args, " "), "", err))
	}
	var links []struct {
		Index int    `json:"ifindex"`
		Name  string `json:"ifname"`
		Alias string `json:"ifalias"`
		Info  struct {
			Kind string `json:"info_kind"`
		} `json:"linkinfo"`
	}
	if json.Unmarshal(out, &links) != nil || len(links) != 1 || links[0].Name != dev ||
		links[0].Index <= 0 || links[0].Alias != alias || kind == "link" && links[0].Info.Kind != "dummy" {
		return 0, errf(ExitFailed, "failed", "cannot confirm that the installer owns %s %s; check its owner and move it out of the way before retrying", kind, name)
	}
	return links[0].Index, nil
}

func removeIPObject(ctx context.Context, env *Env, kind, name string, creation *previewCreation) error {
	if present, err := ipObjectPresent(ctx, env, kind, name); err != nil || !present {
		return err
	}
	var binding *os.File
	if kind == "netns" {
		f, err := openNamespace(env.layout(), name)
		if err != nil {
			return err
		}
		defer f.Close()
		binding = f
	}
	index, err := inspectIPObject(ctx, env, kind, name, ownerComment)
	if err != nil {
		return errf(ExitFailed, "failed", "%s. For unmarked preview objects only, review ownership with fvpn-node-install adopt-preview-network", AsError(err).Msg)
	}
	if err := verifyPreviewRemoval(ctx, env, kind, name, index, binding, creation); err != nil {
		return err
	}
	// ip deletes by name. Check the binding again as late as possible.
	current, err := inspectIPObject(ctx, env, kind, name, ownerComment)
	if err != nil {
		return err
	}
	if current != index || binding != nil && !sameNamespace(binding) {
		return bindingChanged(kind, name)
	}
	deleteErr := env.run(ctx, "ip", kind, "delete", name)
	if present, err := ipObjectPresent(ctx, env, kind, name); err != nil || !present {
		return err
	}
	if deleteErr != nil {
		return errf(ExitFailed, "failed", "cannot delete %s %s, check the network object and retry: %s", kind, name, childWords("ip "+kind+" delete "+name, "ip", deleteErr))
	}
	return errf(ExitFailed, "failed", "ip still lists %s %s after deletion, check the network object and retry", kind, name)
}
