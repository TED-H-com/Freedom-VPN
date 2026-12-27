package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/agent"
	"github.com/TED-H-com/Freedom-VPN/node/updater/fsutil"
	"github.com/TED-H-com/Freedom-VPN/pkg/canonjson"
	"github.com/google/uuid"
)

// Preview builds recorded creation before running ip. A committed install
// narrows the candidates but cannot establish ownership of a live name.
// Only the operator can attest that these exact objects still belong to it.
type previewBinding struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Index     int    `json:"ifindex"`
	Address   string `json:"address,omitempty"`
	Namespace string `json:"namespace,omitempty"`
}

type previewReview struct {
	Boot    string           `json:"boot"`
	Release string           `json:"release"`
	Objects []previewBinding `json:"objects"`
}

type previewReceipt struct {
	Review   previewReview `json:"review"`
	ID       string        `json:"review_id"`
	Verified bool          `json:"verified"`
	// Preserve the operator's review. Only an installer creation can
	// supersede one of its bindings, independently of the surviving ones.
	Recreated map[string]previewCreation `json:"recreated,omitempty"`
}

type previewCreation struct {
	Boot   string         `json:"boot"`
	Object previewBinding `json:"object"`
}

func (r previewReview) id() string {
	raw, err := json.Marshal(r)
	if err != nil {
		return ""
	}
	id, err := canonjson.HashHex(raw)
	if err != nil {
		return ""
	}
	return id
}

func (l Layout) previewFile() string { return filepath.Join(l.InstallDir, "preview-network.json") }

// Once marking starts a missing receipt must not turn a copied alias into
// deletion authority. Keep the review ID separately until cleanup finishes.
func (l Layout) previewIDFile() string { return filepath.Join(l.InstallDir, "preview-network.id") }

func previewRefusal(why string) error {
	return errf(ExitFailed, "PREVIEW_OWNERSHIP", "%s. Verify local install history and ownership of the unused preview objects before retrying fvpn-node-install adopt-preview-network", why)
}

func trustedPreviewFile(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.Mode().IsRegular() && trustedReleaseEntry(st)
}

func readPreviewReceipt(l Layout) (*previewReceipt, error) {
	path := l.previewFile()
	raw, err := readRegular(path)
	id, idErr := readRegular(l.previewIDFile())
	if errors.Is(err, os.ErrNotExist) && errors.Is(idErr, os.ErrNotExist) {
		return nil, nil
	}
	var p previewReceipt
	if err != nil || !trustedPreviewFile(path) || json.Unmarshal(raw, &p) != nil || p.ID == "" || p.ID != p.Review.id() || len(p.Review.Objects) == 0 ||
		!p.Verified && len(p.Recreated) != 0 {
		return nil, previewRefusal("Cannot verify the saved preview ownership confirmation. Restore the matching preview-network.json")
	}
	if !errors.Is(idErr, os.ErrNotExist) && (idErr != nil || !trustedPreviewFile(l.previewIDFile()) || string(id) != p.ID) {
		return nil, previewRefusal("Restore the matching preview-network.json and review ID from this installation")
	}
	return &p, nil
}

func requireFinishedPreview(l Layout) error {
	p, err := readPreviewReceipt(l)
	if err != nil {
		return err
	}
	if p != nil && !p.Verified {
		return previewRefusal("Preview marking is incomplete")
	}
	return nil
}

func (p previewReceipt) save(l Layout) error {
	raw, err := marshalIndent(p)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(l.previewFile(), raw, 0o600); err != nil {
		return stepRefusal(err, "cannot record preview ownership in %s", l.previewFile())
	}
	if err := fsutil.WriteFileAtomic(l.previewIDFile(), []byte(p.ID), 0o600); err != nil {
		return stepRefusal(err, "cannot record the preview review ID")
	}
	return nil
}

// Marker reconciliation and later upgrades rotate the original journal.
func checkPreviewJournals(l Layout, check func([]Record) bool) bool {
	entries, err := os.ReadDir(l.InstallDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		path := filepath.Join(l.InstallDir, e.Name())
		if path != l.journalFile() {
			if !strings.HasPrefix(e.Name(), "journal-") || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			if _, err := time.Parse("journal-20060102T150405.000000000Z.json", e.Name()); err != nil {
				return false
			}
		}
		raw, err := readRegular(path)
		var j journalFile
		if err != nil || !trustedPreviewFile(path) || json.Unmarshal(raw, &j) != nil || !j.validPhase() {
			return false
		}
		// The active journal can also prove a creation during rollback.
		// Operator review separately requires a committed current journal.
		if (j.Phase == "committed" || path == l.journalFile() && j.Phase == "open") && !check(j.Records) {
			return false
		}
	}
	return true
}

// Old receipts had no separate ID. With only a restored preview journal,
// a matching alias could be a copy. A subsequent ordinary installation
// can establish its own confirmed creation after a non-purging removal.
func checkMissingPreview(l Layout, kind, name string) error {
	var intent, created bool
	ok := checkPreviewJournals(l, func(records []Record) bool {
		for _, rec := range records {
			if rec.Action == kind && rec.Path == name && rec.Data == name && rec.Prev == "absent" && !rec.Undone {
				// A preview repair never grants ordinary alias-only
				// ownership, even if an older owned.json was restored.
				if rec.Confirmed && rec.PreviewCreation == nil {
					created = true
				} else {
					intent = true
				}
			}
		}
		return true
	})
	if !ok || intent && !created {
		return previewRefusal("Cannot confirm ownership of " + kind + " " + name + ". Restore the matching installation history and preview-network.json")
	}
	return nil
}

// Require one unambiguous committed installation covering every claim.
func previewHistory(l Layout, objects []previewBinding, member, uplink string) bool {
	current, err := readInstallJournal(l)
	if err != nil || current.Phase != "committed" {
		return false
	}
	found := false
	ok := checkPreviewJournals(l, func(records []Record) bool {
		var owned, installed, configured bool
		seen := make(map[string]bool)
		for _, rec := range records {
			if rec.Action == "write" && !rec.Undone {
				switch rec.Path {
				case l.ownedFile():
					owned = true
				case l.installedFile():
					installed = true
				case l.agentConfig():
					configured = true
				}
			}
			if rec.Action != "link" && rec.Action != "netns" {
				continue
			}
			note := "created dummy"
			if rec.Action == "netns" {
				note = "created netns"
				if rec.Path != l.NetnsName {
					return false
				}
			} else if rec.Path != member && rec.Path != uplink {
				return false
			}
			key := rec.Action + "/" + rec.Path
			if seen[key] || rec.Confirmed || rec.Undone || rec.Note != note || rec.Path != rec.Data || rec.Prev != "absent" {
				return false
			}
			seen[key] = true
		}
		if len(seen) == 0 {
			return true
		}
		if found || !owned || !installed || !configured {
			return false
		}
		for _, obj := range objects {
			if !seen[obj.Kind+"/"+obj.Name] {
				return false
			}
		}
		found = true
		return true
	})
	return ok && found
}

func previewCandidates(ctx context.Context, env *Env) (previewReview, error) {
	l := env.layout()
	var r previewReview
	for _, path := range []string{l.VarDir, l.InstallDir, l.EtcDir} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || !trustedReleaseEntry(info) {
			return r, previewRefusal("Missing or untrusted installation directory")
		}
	}
	for _, path := range []string{l.ownedFile(), l.installedFile(), l.agentConfig()} {
		if !trustedPreviewFile(path) {
			return r, previewRefusal("Missing or untrusted installation record")
		}
	}
	st, err := loadOwned(l)
	if err != nil {
		return r, err
	}
	cur, err := upgradeCurrent(ctx, env)
	if err != nil {
		return r, err
	}
	if err := verifyCurrentTree(ctx, l); err != nil {
		return r, installedStateRefusal(err.Error())
	}
	r.Release = cur.ReleaseID
	raw, err := readRegular(l.ProcBootID)
	r.Boot = strings.TrimSpace(string(raw))
	boot, parseErr := uuid.Parse(r.Boot)
	if err != nil || parseErr != nil || boot == uuid.Nil || boot.String() != r.Boot {
		return r, previewRefusal("Cannot verify the current boot")
	}
	var cfg agent.Config
	raw, err = readRegular(l.agentConfig())
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		return r, previewRefusal("Cannot read the installed agent configuration")
	}
	member, uplink := cfg.Datapath.MemberIngress, cfg.Datapath.Uplink
	if member == uplink || !ifNameRE.MatchString(member) || !ifNameRE.MatchString(uplink) || l.NetnsName != "fvpn" || len(st.CreatedLinks) > 2 {
		return r, previewRefusal("Invalid preview network configuration")
	}
	for i, name := range st.CreatedLinks {
		if name != member && name != uplink || slices.Contains(st.CreatedLinks[:i], name) {
			return r, previewRefusal("Conflicting link ownership records")
		}
		r.Objects = append(r.Objects, previewBinding{Kind: "link", Name: name})
	}
	if st.CreatedNetns {
		r.Objects = append(r.Objects, previewBinding{Kind: "netns", Name: l.NetnsName})
	}
	if len(r.Objects) == 0 || !previewHistory(l, r.Objects, member, uplink) {
		return r, previewRefusal("No matching committed preview installation")
	}
	marker, err := readMarker(ctx, env)
	if err != nil {
		return r, err
	}
	// A prior remove may already have deleted and retired the installer table.
	if marker.Present != st.CreatedMarkerTable {
		return r, previewRefusal("Installer marker and ownership record disagree")
	}
	return r, nil
}

// AdoptPreviewNetwork reviews by default. Confirmation authorizes only
// the exact boot, release and bindings shown in the review. The receipt
// never grants a new ownership claim or changes package ownership.
func AdoptPreviewNetwork(ctx context.Context, env *Env, confirm string) (*Result, error) {
	if env == nil {
		env = &Env{}
	}
	l := env.layout()
	if !trustedPreviewFile(l.ownedFile()) {
		return nil, previewRefusal("Missing or untrusted ownership record")
	}
	if err := requireSystemd(env); err != nil {
		return nil, err
	}
	operation, lk, err := lockInstaller(ctx, l)
	if err != nil {
		return nil, err
	}
	defer operation.Release()
	defer lk.Release()
	prior, err := readPreviewReceipt(l)
	if err != nil {
		return nil, err
	}
	review, err := previewCandidates(ctx, env)
	if err != nil {
		return nil, err
	}
	var ns *os.File
	if review.Objects[len(review.Objects)-1].Kind == "netns" {
		ns, err = openRegular(filepath.Join(filepath.Dir(l.RunDir), "netns", l.NetnsName))
		if err != nil {
			return nil, bindingChanged("netns", l.NetnsName)
		}
		defer ns.Close()
	}
	var description []string
	var unmarked []previewBinding
	for i, obj := range review.Objects {
		live, marked, err := obj.inspect(ctx, env, ns)
		if err != nil {
			return nil, err
		}
		if marked && prior == nil || !marked && prior != nil && prior.Verified {
			return nil, bindingChanged(obj.Kind, obj.Name)
		}
		if !marked {
			unmarked = append(unmarked, live)
		}
		if i > 0 && live.Index == review.Objects[0].Index {
			return nil, previewRefusal("Duplicate interface index")
		}
		review.Objects[i] = live
		description = append(description, fmt.Sprintf("%s %s (index %d, %s)", live.Kind, live.Name, live.Index, live.Address+live.Namespace))
	}
	id := review.id()
	if id == "" || prior != nil && prior.ID != id || confirm != "" && confirm != id {
		return nil, previewRefusal("The live objects do not match the confirmation")
	}
	result := &Result{ReleaseID: review.Release, ReviewID: id, Status: "review_required"}
	if confirm == "" && (prior == nil || !prior.Verified) {
		result.Message = "Check that these objects belong only to this installation and are unused. Inspect " + strings.Join(description, ", ") + ". Only if these are the original preview objects, run fvpn-node-install adopt-preview-network --confirm-ownership " + id
		return result, nil
	}
	if prior == nil || !prior.Verified {
		// Individual ip changes cannot be one kernel transaction. Persist intent
		// first, then publish completion only after reading back the whole set.
		pending := previewReceipt{ID: id, Review: review}
		if err := pending.save(l); err != nil {
			return nil, err
		}
		for _, obj := range unmarked {
			if err := obj.mark(ctx, env, ns); err != nil {
				return nil, err
			}
		}
		for _, obj := range review.Objects {
			if err := obj.verify(ctx, env, ns); err != nil {
				return nil, err
			}
		}
		pending.Verified = true
		if err := pending.save(l); err != nil {
			return nil, err
		}
	}
	result.Status = "adopted"
	result.Message = "Verified preview ownership of " + strings.Join(description, ", ") + ". Retry upgrade or remove."
	return result, nil
}
