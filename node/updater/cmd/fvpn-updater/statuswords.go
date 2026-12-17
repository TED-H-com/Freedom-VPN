package main

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/node/internal/updatejournal"
)

// statusText says a journal snapshot in words for an operator at the node.
// It reads only the snapshot, so it claims nothing the JSON form does not
// hold. Each line starts with what it is about.
func statusText(s updatejournal.SnapshotState) string {
	var lines []string
	add := func(label, text string) { lines = append(lines, label+": "+text) }
	add("release", releaseWords(s))
	if b := s.SeededBaseline; b != nil {
		text := "Install handed release " + token(b.ReleaseID) + " to the updater as its starting point"
		if !b.SeededAt.IsZero() {
			text += " at " + b.SeededAt.UTC().Format(time.RFC3339)
		}
		add("baseline", text+".")
	}
	add("update", jobWords(s))
	if s.State == updatejournal.OutcomeRolledBack {
		if checks := checkWords(s.Health); checks != "" {
			add("checks", "After going back: "+checks+".")
		}
		if checks := checkWords(s.CandidateHealth); checks != "" {
			add("failed release checks", "Release "+token(s.RequestedRelease)+": "+checks+".")
		} else {
			add("failed release checks", "No health checks of release "+token(s.RequestedRelease)+" ran before the updater went back.")
		}
	} else if checks := checkWords(s.Health); checks != "" {
		add("checks", strings.ToUpper(checks[:1])+checks[1:]+".")
	}
	if s.RecoveryRequired {
		add("recovery", "Required. No release the updater may use can serve, so member forwarding stays off. A new update to a release that has not been revoked can bring the node back.")
	}
	if r := s.LastRejection; r != nil {
		text := "Control refused result " + token(r.ResultID)
		if !r.At.IsZero() {
			text += " at " + r.At.UTC().Format(time.RFC3339)
		}
		var why []string
		if r.HTTPStatus != 0 {
			why = append(why, "HTTP "+strconv.Itoa(r.HTTPStatus))
		}
		if r.APICode != "" {
			why = append(why, "error code "+token(r.APICode))
		}
		if r.Code != "" {
			why = append(why, "updater error "+token(r.Code))
		}
		if len(why) > 0 {
			text += " (" + strings.Join(why, ", ") + ")"
		}
		add("refused result", text+".")
	}
	return strings.Join(lines, "\n") + "\n"
}

func releaseWords(s updatejournal.SnapshotState) string {
	if s.CurrentRelease == "" {
		text := "The updater's journal names no current release yet."
		if s.LastGoodRelease != "" {
			text += " The last release that passed all of the updater's local checks is " + token(s.LastGoodRelease) + "."
		}
		return text
	}
	text := "The updater's journal says this node runs release " + token(s.CurrentRelease) + "."
	switch s.LastGoodRelease {
	case s.CurrentRelease:
		text += " It is also the last release that passed all of the updater's local checks."
	case "":
		text += " No update has passed all of the updater's local checks on this node yet; the first update that does sets the last good release."
	default:
		text += " The last release that passed all of the updater's local checks is " + token(s.LastGoodRelease) + "."
	}
	return text
}

func jobWords(s updatejournal.SnapshotState) string {
	if s.JobID == "" {
		return "The updater has no update job on record."
	}
	text := "The newest update job is " + token(s.JobID)
	var about []string
	if s.Generation != nil {
		about = append(about, "generation "+s.Generation.String())
	}
	switch s.Source {
	case "", "central":
		about = append(about, "from control")
	case "installer":
		about = append(about, "staged by the installer on this node")
	default:
		about = append(about, "from "+token(s.Source))
	}
	text += " (" + strings.Join(about, ", ") + ")"
	if s.RequestedRelease != "" {
		text += " for release " + token(s.RequestedRelease)
	}
	return text + ". " + stateWords(s.State, s.Stage)
}

// stageDoing names each updater stage (contract UpdateStage) as what the
// updater does in it.
var stageDoing = map[string]string{
	"claim":            "claiming the job",
	"download":         "downloading the release",
	"verify":           "verifying the release",
	"preflight":        "running the pre-flight checks",
	"prepare":          "preparing the switch",
	"block_forwarding": "turning member forwarding off",
	"final_sample":     "taking the final usage sample",
	"stop_services":    "stopping services",
	"migrate":          "migrating node state",
	"switch":           "switching releases",
	"start":            "starting services",
	"check":            "running the health checks",
	"commit":           "committing the update",
	"rollback":         "going back to an earlier release",
}

// doing names what the updater does in stage, or "" for no stage and for
// report, which only sends the result. known is false for a stage the
// contract does not name.
func doing(stage string) (d string, known bool) {
	if stage == "" || stage == "report" {
		return "", true
	}
	d, known = stageDoing[stage]
	return d, known
}

func stateWords(state, stage string) string {
	d, known := doing(stage)
	failedAt := ""
	switch {
	case !known:
		failedAt = " at stage " + token(stage)
	case d != "":
		failedAt = " while " + d
	}
	switch state {
	case "succeeded":
		return "It succeeded."
	case "already_current":
		return "The release it asked for was already running, so nothing changed."
	case "failed":
		return "It failed" + failedAt + "."
	case "rolled_back":
		text := "It did not succeed, so the updater went back to an earlier release."
		if failedAt != "" {
			text += " It failed" + failedAt + "."
		}
		return text
	case "superseded":
		return "A newer job replaced it before it finished."
	case "queued", "downloading", "verifying", "applying", "checking":
		switch {
		case !known:
			return "It is at stage " + token(stage) + "."
		case d != "":
			return "It is " + d + "."
		}
		return map[string]string{
			"queued":      "It is waiting to start.",
			"downloading": "It is downloading the release.",
			"verifying":   "It is verifying the release.",
			"applying":    "It is applying the release.",
			"checking":    "It is running the health checks.",
		}[state]
	case "":
		return "Its state is not recorded."
	default:
		return "Its state is " + token(state) + "."
	}
}

// checkNames are the contract UpdateHealth checks in the order and words the
// admin update page uses.
var checkNames = []struct{ key, name string }{
	{"processes", "services running"},
	{"identity_and_state", "identity and state"},
	{"internet_only", "internet-only routing"},
	{"dns_policy", "DNS policy"},
	{"tunnel_probe", "tunnel probe"},
}

// checkWords lists each stored check and its result, or "" when the journal
// holds no checks.
func checkWords(raw json.RawMessage) string {
	var m map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil || len(m) == 0 {
		return ""
	}
	result := func(v json.RawMessage) string {
		var s string
		if json.Unmarshal(v, &s) != nil {
			return "not readable"
		}
		switch s {
		case "passed", "failed":
			return s
		case "not_run":
			return "not run"
		default:
			return token(s)
		}
	}
	var parts []string
	for _, c := range checkNames {
		if v, ok := m[c.key]; ok {
			parts = append(parts, c.name+" "+result(v))
			delete(m, c.key)
		}
	}
	other := make([]string, 0, len(m))
	for k := range m {
		other = append(other, k)
	}
	sort.Strings(other)
	for _, k := range other {
		parts = append(parts, token(k)+" "+result(m[k]))
	}
	return strings.Join(parts, "; ")
}

var plainToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,79}$`)

// token prints a value the journal holds. Identifiers and codes print as
// they are; anything else is quoted on one line, at most 80 characters.
func token(v string) string {
	if plainToken.MatchString(v) {
		return v
	}
	if v == "" {
		return `""`
	}
	if r := []rune(v); len(r) > 80 {
		v = string(r[:80]) + "…"
	}
	return strconv.Quote(v)
}
