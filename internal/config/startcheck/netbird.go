package startcheck

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/netbird"
)

// MemberNetBirdTimeout matches the default in netbird.New.
const MemberNetBirdTimeout = 10 * time.Second

// NetBirdFile is one configuration file's NetBird settings: Setting names the
// file's own setting, such as members_config_file, and the other fields are
// its netbird_url, netbird_deployment and netbird_token_file. Loaded is false
// when the file did not pass its own check, which skips its NetBird check.
type NetBirdFile struct {
	Setting                    string
	Loaded                     bool
	URL, Deployment, TokenFile string
	Timeout                    time.Duration // Zero uses the member adapter default.
}

// NetBird reads NetBird's group list once for each different set of NetBird
// settings in files, with the token file each names, as a service's first
// NetBird call does: it shows that netbird_url answers, that this host trusts
// its certificate and that NetBird accepts the token. It changes nothing in
// NetBird. Files that name the same settings share one check, whose line names
// them all. A file that did not pass its own check, or whose token file the
// adapter would refuse, is skipped, because its own check already says why. A
// failure says in words what NetBird answered and never prints the token or
// anything NetBird sent. A start does not call NetBird, so each result carries
// later, what does not work while it fails. client reaches NetBird; nil uses
// the client a start uses.
func NetBird(ctx context.Context, files []NetBirdFile, client *http.Client, later string) []Result {
	type group struct {
		file  NetBirdFile
		names []string
	}
	var out []Result
	var groups []*group
	type target struct {
		url, deployment, tokenFile string
		timeout                    time.Duration
	}
	at := map[target]*group{}
	for _, f := range files {
		label := "NetBird (" + f.Setting + ")"
		switch {
		case !f.Loaded:
			out = append(out, Skipped(label, f.Setting+" did not pass its check"))
			continue
		case netbird.TokenFile(f.TokenFile).Problem() != nil:
			out = append(out, Skipped(label, "netbird_token_file in "+f.Setting+" did not pass its check"))
			continue
		}
		if f.Timeout == 0 {
			f.Timeout = MemberNetBirdTimeout
		}
		key := target{f.URL, f.Deployment, f.TokenFile, f.Timeout}
		if g := at[key]; g != nil {
			g.names = append(g.names, f.Setting)
			continue
		}
		g := &group{file: f, names: []string{f.Setting}}
		at[key] = g
		groups = append(groups, g)
	}
	for _, g := range groups {
		f := g.file
		out = append(out, Run("NetBird ("+strings.Join(g.names, " and ")+")", func() error {
			c, err := netbird.New(netbird.Config{BaseURL: f.URL, DeploymentID: f.Deployment, Token: netbird.TokenFile(f.TokenFile), Bindings: netbird.NewMemoryBindingStore(), HTTPClient: client, Timeout: f.Timeout})
			if err == nil {
				err = c.CheckAccess(ctx)
			}
			return netBirdWords(err)
		}))
		out[len(out)-1].Later = later
	}
	return out
}

// netBirdWords says err in words. A group list that is not there means
// netbird_url names a server that is not the NetBird management API, which
// the adapter's own words for a missing object do not say.
func netBirdWords(err error) error {
	var e *netbird.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return errors.New("the check was stopped before NetBird answered")
	case errors.As(err, &e) && e.Kind == netbird.NotFound:
		return fmt.Errorf("the server at netbird_url has no NetBird group list, so it is not the NetBird management API; netbird_url is the management server's HTTPS address ending in /api (%s, HTTP %d)", e.Kind, e.Status)
	}
	return errors.New(netbird.Words(err))
}
