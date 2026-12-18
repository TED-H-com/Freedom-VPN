package installer

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

const ownerComment = "managed-by=fvpn-node-install"

// MarkerStatus describes ownership only, never forwarding or dataplane health.
type MarkerStatus struct {
	Table       string `json:"table"`
	Present     bool   `json:"present"`
	LegacyOwner bool   `json:"legacy_owner"`
}

func readMarker(ctx context.Context, env *Env) (MarkerStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	table := env.layout().markerTable()
	raw, err := env.output(ctx, "nft", "-j", "list", "ruleset")
	if err != nil {
		return MarkerStatus{Table: table}, errf(ExitFailed, "NFT_MARKER", "cannot read the nftables ruleset: %s, so the installer cannot tell whether its marker table inet %s is there", childWords("nft -j list ruleset", "", err), table)
	}
	return parseMarker(raw, env.layout())
}

// markerRefusal says why the ruleset is not one the installer may change.
// table is the nft table that holds the object in question.
func markerRefusal(table, why string) error {
	return errf(ExitFailed, "NFT_MARKER", "%s; the installer changes no nft objects it did not create, and nft list table inet %s shows what is there", why, table)
}

// nftObject names an nft object kind with its article: a rule, a set.
func nftObject(kind string) string {
	if kind == "" {
		return "an object with no kind"
	}
	kind = plainValue(kind)
	if strings.ContainsAny(kind[:1], "aeiou") {
		return "an " + kind
	}
	return "a " + kind
}

func parseMarker(raw []byte, l Layout) (MarkerStatus, error) {
	st := MarkerStatus{Table: l.markerTable()}
	bad := func(table, format string, args ...any) (MarkerStatus, error) {
		return st, markerRefusal(table, fmt.Sprintf(format, args...))
	}
	notJSON := func() (MarkerStatus, error) {
		return bad(st.Table, "nft -j list ruleset printed something that is not an nftables ruleset in JSON")
	}
	var doc struct {
		Nftables []map[string]json.RawMessage `json:"nftables"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Nftables == nil {
		return notJSON()
	}
	var tables, owners, legacy int
	for _, obj := range doc.Nftables {
		for kind, raw := range obj {
			var v struct {
				Family  string `json:"family"`
				Table   string `json:"table"`
				Name    string `json:"name"`
				Chain   string `json:"chain"`
				Comment string `json:"comment"`
			}
			if json.Unmarshal(raw, &v) != nil {
				return notJSON()
			}
			if v.Family != "inet" {
				continue
			}
			if kind == "table" && v.Name == st.Table {
				tables++
				continue
			}
			marker := v.Table == st.Table
			old := v.Table == l.NFTTable && (kind == "chain" && v.Name == "owner" || v.Chain == "owner")
			if !marker && !old {
				continue
			}
			// Only the exact regular empty chain is ours. Reject hooks, rules,
			// extra chains/sets/objects, or an operator's same-name chain.
			switch {
			case kind != "chain" && v.Chain == "owner":
				return bad(v.Table, "chain owner in table inet %s holds %s, and the installer's marker chain is empty", v.Table, nftObject(kind))
			case kind == "chain" && v.Name != "owner":
				return bad(v.Table, "table inet %s, the installer's marker, holds a chain named %s that the installer did not create", v.Table, plainValue(v.Name))
			case kind != "chain":
				return bad(v.Table, "table inet %s, the installer's marker, holds %s that the installer did not create", v.Table, nftObject(kind))
			case v.Comment != ownerComment:
				return bad(v.Table, "chain owner in table inet %s does not carry the installer's comment %s, so the installer did not create it", v.Table, ownerComment)
			}
			var fields map[string]json.RawMessage
			if json.Unmarshal(raw, &fields) != nil {
				return notJSON()
			}
			var extra []string
			for key := range fields {
				switch key {
				case "family", "table", "name", "handle", "comment":
				default:
					extra = append(extra, plainValue(key))
				}
			}
			if len(extra) > 0 {
				sort.Strings(extra)
				return bad(v.Table, "chain owner in table inet %s has %s set, and the installer's marker chain sets none of these", v.Table, andList(extra))
			}
			if marker {
				owners++
			} else {
				legacy++
			}
		}
	}
	switch {
	case tables > 1:
		return bad(st.Table, "nft -j list ruleset lists table inet %s more than once", st.Table)
	case owners > 1:
		return bad(st.Table, "nft -j list ruleset lists chain owner in table inet %s more than once", st.Table)
	case legacy > 1:
		return bad(l.NFTTable, "nft -j list ruleset lists chain owner in table inet %s more than once", l.NFTTable)
	case tables > owners:
		return bad(st.Table, "table inet %s has no chain owner, so the installer did not create it", st.Table)
	case tables < owners:
		return bad(st.Table, "nft -j list ruleset lists chain owner in table inet %s but not the table itself", st.Table)
	}
	st.Present, st.LegacyOwner = owners == 1, legacy == 1
	return st, nil
}

// reconcileMarker also runs on the already_current and upgrade paths, under
// the shared update lock, so old installations cannot bypass migration.
func reconcileMarker(ctx context.Context, env *Env) error {
	if err := prepareJournal(env); err != nil {
		return err
	}
	j, err := openJournal(env)
	if err != nil {
		return stepRefusal(err, "cannot start the install journal in %s", env.layout().InstallDir)
	}
	if _, err := ensureTable(ctx, env, j); err != nil {
		_ = j.Rollback(ctx)
		return err
	}
	if err := writeOwned(env, j); err != nil {
		_ = j.Rollback(ctx)
		return err
	}
	return j.Finish()
}

func removeMarker(ctx context.Context, env *Env) error {
	st, err := readMarker(ctx, env)
	if err != nil {
		return err
	}
	if st.Present {
		if err := env.run(ctx, "nft", "delete", "table", "inet", st.Table); err != nil {
			return errf(ExitFailed, "failed", "cannot delete the installer's marker table inet %s: %s", st.Table, childWords("nft delete table inet "+st.Table, "nft", err))
		}
		after, err := readMarker(ctx, env)
		if err != nil {
			return err
		}
		if after.Present {
			return errf(ExitFailed, "NFT_MARKER", "nft delete table inet %s finished, but nft -j list ruleset still lists the table", st.Table)
		}
	}
	return nil
}
