package installer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// Query only the recorded device. For the namespace require that the
// loopback be its only device, with no processes or firewall objects.
func (o previewBinding) inspect(ctx context.Context, env *Env, ns *os.File) (previewBinding, bool, error) {
	refuse := func() (previewBinding, bool, error) {
		return o, false, previewRefusal("Cannot confirm that " + o.Kind + " " + o.Name + " has the original unused preview shape")
	}
	dev := o.Name
	var prefix []string
	list := []string{"-j", "-d", "link", "show"}
	if o.Kind == "netns" {
		if ns == nil || !uniquePreviewNamespace(ns, env.layout()) {
			return refuse()
		}
		info, err := ns.Stat()
		if err != nil {
			return refuse()
		}
		stat := info.Sys().(*syscall.Stat_t)
		o.Namespace = fmt.Sprintf("%d/%d", stat.Dev, stat.Ino)
		pids, err := env.output(ctx, "ip", "netns", "pids", o.Name)
		if err != nil || len(bytes.TrimSpace(pids)) != 0 {
			return refuse()
		}
		raw, err := env.output(ctx, "ip", "netns", "exec", o.Name, "nft", "-j", "list", "ruleset")
		var tables struct {
			Items []map[string]json.RawMessage `json:"nftables"`
		}
		if err != nil || json.Unmarshal(raw, &tables) != nil || tables.Items == nil {
			return refuse()
		}
		for _, item := range tables.Items {
			if len(item) != 1 || item["metainfo"] == nil {
				return refuse()
			}
		}
		dev = "lo"
		prefix = []string{"-n", o.Name}
	} else {
		list = append(list, "dev", dev)
	}
	ip := func(args ...string) ([]byte, error) { return env.output(ctx, "ip", append(prefix, args...)...) }
	raw, err := ip(list...)
	var links []struct {
		Index    int             `json:"ifindex"`
		Name     string          `json:"ifname"`
		Alias    string          `json:"ifalias"`
		Address  string          `json:"address"`
		Type     string          `json:"link_type"`
		State    string          `json:"operstate"`
		Flags    []string        `json:"flags"`
		AltNames []string        `json:"altnames"`
		Master   json.RawMessage `json:"master"`
		Qdisc    string          `json:"qdisc"`
		Info     struct {
			Kind string `json:"info_kind"`
		} `json:"linkinfo"`
	}
	if err != nil || json.Unmarshal(raw, &links) != nil || len(links) != 1 {
		return refuse()
	}
	link := links[0]
	if link.Name != dev || len(link.AltNames) != 0 || link.Master != nil || link.State != "DOWN" || link.Alias != "" && link.Alias != ownerComment ||
		link.Qdisc != "noop" && link.Qdisc != "noqueue" || slices.Contains(link.Flags, "UP") || slices.Contains(link.Flags, "LOWER_UP") || slices.Contains(link.Flags, "PROMISC") {
		return refuse()
	}
	if o.Kind == "netns" {
		if link.Type != "loopback" || link.Index != 1 || !slices.Contains(link.Flags, "LOOPBACK") || link.Info.Kind != "" {
			return refuse()
		}
	} else {
		mac, err := net.ParseMAC(link.Address)
		if err != nil || len(mac) != 6 || mac[0]&3 != 2 || link.Type != "ether" || link.Info.Kind != "dummy" || link.Index <= 1 || !slices.Contains(link.Flags, "NOARP") || !slices.Contains(link.Flags, "BROADCAST") {
			return refuse()
		}
		o.Address = mac.String()
	}
	o.Index = link.Index
	raw, err = ip("-j", "address", "show", "dev", dev)
	var addrs []struct {
		Name      string            `json:"ifname"`
		Index     int               `json:"ifindex"`
		Addresses []json.RawMessage `json:"addr_info"`
	}
	if err != nil || json.Unmarshal(raw, &addrs) != nil || len(addrs) != 1 || addrs[0].Name != dev || addrs[0].Index != o.Index || addrs[0].Addresses == nil || len(addrs[0].Addresses) != 0 {
		return refuse()
	}
	for _, family := range []string{"-4", "-6"} {
		args := []string{"-j", family, "route", "show", "table", "all"}
		if o.Kind == "link" {
			args = append(args, "dev", dev)
		}
		raw, err := ip(args...)
		var routes []json.RawMessage
		if err != nil || json.Unmarshal(raw, &routes) != nil || routes == nil || len(routes) != 0 {
			return refuse()
		}
	}
	if o.Kind == "netns" && !sameNamespace(ns) {
		return refuse()
	}
	return o, link.Alias == ownerComment, nil
}

func (o previewBinding) verify(ctx context.Context, env *Env, ns *os.File) error {
	live, marked, err := o.inspect(ctx, env, ns)
	if err != nil {
		return err
	}
	if live != o || !marked {
		return bindingChanged(o.Kind, o.Name)
	}
	return nil
}

func (o previewBinding) mark(ctx context.Context, env *Env, ns *os.File) error {
	live, marked, err := o.inspect(ctx, env, ns)
	if err != nil {
		return err
	}
	if live != o || marked {
		return bindingChanged(o.Kind, o.Name)
	}
	args := []string{"link", "set", "dev", o.Name, "alias", ownerComment}
	if o.Kind == "netns" {
		args = []string{"-n", o.Name, "link", "set", "dev", "lo", "alias", ownerComment}
	}
	// Recheck immediately before ip resolves the name. A final name reuse
	// race remains, so also require a matching binding on read-back.
	index, err := inspectIPObject(ctx, env, o.Kind, o.Name, "")
	if err != nil || index != o.Index || o.Kind == "netns" && !sameNamespace(ns) {
		return bindingChanged(o.Kind, o.Name)
	}
	if err := env.run(ctx, "ip", args...); err != nil {
		return previewRefusal("Cannot mark " + o.Kind + " " + o.Name)
	}
	return o.verify(ctx, env, ns)
}

// A second name for the namespace or per-namespace configuration makes
// exclusive ownership ambiguous. ip netns exec would mount that configuration.
func uniquePreviewNamespace(ns *os.File, l Layout) bool {
	if _, err := os.Lstat(filepath.Join(filepath.Dir(l.EtcDir), "netns", l.NetnsName)); !os.IsNotExist(err) {
		return false
	}
	dir := filepath.Dir(ns.Name())
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !trustedReleaseEntry(info) {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	pinned, err := ns.Stat()
	if err != nil {
		return false
	}
	for _, e := range entries {
		current, err := os.Stat(filepath.Join(dir, e.Name()))
		if err != nil || os.SameFile(pinned, current) != (e.Name() == l.NetnsName) {
			return false
		}
	}
	current, err := os.Lstat(ns.Name())
	return err == nil && current.Mode().IsRegular() && os.SameFile(pinned, current)
}

// Called only after a successful absence check, exclusive creation, mark
// and read-back. Save the new binding before the journal can authorize
// rollback, so replay and normal removal use exactly the same evidence.
func (j *Journal) confirmNetworkCreation(ctx context.Context, index int, ns *os.File) error {
	l := j.env.layout()
	p, err := readPreviewReceipt(l)
	if err != nil {
		return err
	}
	if p == nil {
		return j.confirmCreation()
	}
	rec := &j.file.Records[len(j.file.Records)-1]
	if !p.Verified || rec.Prev != "absent" || rec.Path != rec.Data || rec.Undone {
		return previewRefusal("Cannot confirm network creation during preview recovery")
	}
	for _, obj := range p.Review.Objects {
		if obj.Kind != rec.Action || obj.Name != rec.Path {
			continue
		}
		raw, err := readRegular(l.ProcBootID)
		boot := strings.TrimSpace(string(raw))
		if err != nil || !validNodeID(boot) {
			return previewRefusal("Cannot verify the current boot")
		}
		live, marked, err := obj.inspect(ctx, j.env, ns)
		if err != nil || !marked || live.Index != index {
			return bindingChanged(obj.Kind, obj.Name)
		}
		if p.Recreated == nil {
			p.Recreated = make(map[string]previewCreation)
		}
		creation := previewCreation{Boot: boot, Object: live}
		p.Recreated[obj.Kind+"/"+obj.Name] = creation
		if err := p.save(l); err != nil {
			return err
		}
		// Persist the binding in the same write as confirmation. During
		// rollback owned.json may already have been restored.
		rec.PreviewCreation = &creation
		break
	}
	return j.confirmCreation()
}

// An adopted object must still match its reviewed binding when removal
// starts, even if a replacement has copied the installer's alias.
func verifyPreviewRemoval(ctx context.Context, env *Env, kind, name string, index int, ns *os.File, creation *previewCreation) error {
	l := env.layout()
	p, err := readPreviewReceipt(l)
	if err != nil {
		return err
	}
	if p == nil {
		// A confirmed repair carries independent, exact creation evidence.
		// In particular, an open journal can still undo its own creation.
		if creation != nil {
			return creation.verify(ctx, env, kind, name, index, ns)
		}
		return checkMissingPreview(l, kind, name)
	}
	for _, obj := range p.Review.Objects {
		if obj.Kind != kind || obj.Name != name {
			continue
		}
		expected := previewCreation{Boot: p.Review.Boot, Object: obj}
		if replacement, ok := p.Recreated[kind+"/"+name]; ok {
			expected = replacement
		}
		if !p.Verified || creation != nil && *creation != expected {
			return bindingChanged(kind, name)
		}
		return expected.verify(ctx, env, kind, name, index, ns)
	}
	if creation != nil {
		return bindingChanged(kind, name)
	}
	return nil
}

func (c previewCreation) verify(ctx context.Context, env *Env, kind, name string, index int, ns *os.File) error {
	boot, err := readRegular(env.layout().ProcBootID)
	if err != nil || c.Object.Kind != kind || c.Object.Name != name || index != c.Object.Index ||
		!validNodeID(c.Boot) || string(bytes.TrimSpace(boot)) != c.Boot {
		return bindingChanged(kind, name)
	}
	return c.Object.verify(ctx, env, ns)
}
