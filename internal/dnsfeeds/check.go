package dnsfeeds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/TED-H-com/Freedom-VPN/internal/db"
	"github.com/TED-H-com/Freedom-VPN/internal/dnspolicy"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ReasonStoredUnreadable is Check's reason for an active revision whose
// payload or stored lists could not be read, which stops a refresh too.
const ReasonStoredUnreadable = "stored_unreadable"

// Checked is what Check found for one active threat feed revision. Reason is
// the result a refresh now would record, or ReasonStoredUnreadable; it is ""
// when a refresh now would accept what the source sends.
type Checked struct {
	Revision uuid.UUID
	FeedCode string
	Reason   string
	words    string
}

// Words gives the reason in operator terms without retaining the feed's
// source, its payload or either comparison list.
func (c Checked) Words() string { return c.words }

type feedCheck struct {
	Checked
	payload  api.ThreatFeedPayload
	previous *Content
	removal  int
	now      time.Time
}

// rowQuerier reads stored feed content: a refresh's transaction or Check's.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// storedContent reads the last good content of revision rev, the one hash
// names, with the approved snapshot of the digest approved: the two lists a
// refresh compares a new download with.
func storedContent(ctx context.Context, q rowQuerier, rev uuid.UUID, hash, approved string) (*Content, error) {
	var entries []byte
	var previous Content
	if err := q.QueryRow(ctx, `SELECT content_sha256,entries FROM dns_feed_contents WHERE feed_revision_id=$1 AND content_sha256=$2`, rev, hash).Scan(&previous.SHA256, &entries); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(entries, &previous.Entries); err != nil {
		return nil, err
	}
	if err := q.QueryRow(ctx, `SELECT entries FROM dns_feed_contents WHERE feed_revision_id=$1 AND content_sha256=$2 AND kind='approved_snapshot'`, rev, approved).Scan(&entries); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(entries, &previous.ApprovedEntries); err != nil {
		return nil, err
	}
	return &previous, nil
}

// An activation changes both the code and revision, but never the
// definition ID. Only the latter is safe as a cursor across page reads.
const feedPageSize = 32
const activeFeedsSQL = `SELECT r.id,d.id,r.payload,s.last_good_content
	FROM policy_definitions d JOIN policy_revisions r ON r.id=d.active_revision_id
	LEFT JOIN dns_feed_refresh_state s ON s.feed_revision_id=r.id
	WHERE r.type='threat_feed'
	AND ($1::uuid IS NULL OR d.id>$1)
	ORDER BY d.id LIMIT $2`

type feedRow struct {
	ID         uuid.UUID
	Definition uuid.UUID
	Payload    []byte
	Hash       *string
}

// Check judges each active feed as a refresh would, without changing stored
// state. Only a bounded page and the current feed's snapshots are needed.
// All read-only transactions end before fetching from the network.
func Check(ctx context.Context, pool *pgxpool.Pool, client *http.Client, maxRemoval int, now time.Time) ([]Checked, error) {
	if pool == nil {
		return nil, errors.New("could not read the active threat feeds: no database connection")
	}
	var feeds []Checked
	var after *uuid.UUID
	readOnly := db.TxOptions{TxOptions: pgx.TxOptions{AccessMode: pgx.ReadOnly}}
	for {
		var page []feedRow
		err := db.InTx(ctx, pool, readOnly, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, activeFeedsSQL, after, feedPageSize)
			if err != nil {
				return err
			}
			page, err = pgx.CollectRows(rows, pgx.RowToStructByPos[feedRow])
			return err
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			var server *pgconn.PgError
			if errors.As(err, &server) {
				return nil, fmt.Errorf("could not read the active threat feeds: the database refused the read: %s (SQLSTATE %s)", server.Message, server.Code)
			}
			return nil, errors.New("could not read the active threat feeds from the database")
		}
		for _, r := range page {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			checked := r.check(ctx, pool, client, maxRemoval, now)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			feeds = append(feeds, checked)
		}
		if len(page) < feedPageSize {
			slices.SortFunc(feeds, func(a, b Checked) int {
				if order := strings.Compare(a.FeedCode, b.FeedCode); order != 0 {
					return order
				}
				return bytes.Compare(a.Revision[:], b.Revision[:])
			})
			return feeds, nil
		}
		last := page[len(page)-1].Definition
		after = &last
	}
}

// Keep decoded comparison lists local to one call, even on a failed fetch.
func (r feedRow) check(ctx context.Context, pool *pgxpool.Pool, client *http.Client, maxRemoval int, now time.Time) Checked {
	c := feedCheck{Checked: Checked{Revision: r.ID}, removal: maxRemoval, now: now}
	raw, err := dnspolicy.MaterializeFeedDefaults(r.Payload)
	if err == nil {
		err = json.Unmarshal(raw, &c.payload)
	}
	c.FeedCode = c.payload.FeedCode
	if err != nil || c.FeedCode == "" {
		c.Reason = ReasonStoredUnreadable
	} else if r.Hash != nil {
		err = db.InTx(ctx, pool, db.TxOptions{TxOptions: pgx.TxOptions{AccessMode: pgx.ReadOnly}}, func(tx pgx.Tx) error {
			var e error
			c.previous, e = storedContent(ctx, tx, r.ID, *r.Hash, c.payload.ContentSha256)
			return e
		})
		if err != nil {
			c.Reason = ReasonStoredUnreadable
		}
	}
	if c.Reason == "" {
		_, c.Reason = Fetch(ctx, client, c.payload, c.previous, now, maxRemoval)
	}
	c.words = c.describe()
	return c.Checked
}

// formatWords names a feed's list format as an operator would.
var formatWords = map[api.ThreatFeedPayloadFormat]string{
	api.ThreatFeedPayloadFormatDomainList: "a domain list",
	api.ThreatFeedPayloadFormatHosts:      "a hosts file",
	api.ThreatFeedPayloadFormatAdblock:    "an adblock list",
}

// describe explains why a refresh now would refuse what the feed's source
// sends, what that leaves and what to do, ending with the refresh result in
// brackets as the worker's feed refresh metric labels it. It is "" when a
// refresh would accept it. It never repeats the source address, which can
// carry the provider's account details, or anything the source sent.
func (c feedCheck) describe() string {
	p := c.payload
	var words string
	switch c.Reason {
	case "":
		return ""
	case "outside_validity":
		if c.now.Before(p.ValidFrom) {
			words = fmt.Sprintf("its approval period starts at %s, and a refresh fetches it only from then", p.ValidFrom.UTC().Format(time.RFC3339))
		} else {
			words = fmt.Sprintf("its approval period ended at %s, so it is no longer refreshed and DNS profiles that use this revision are not served; approve a new revision of the feed with a new period", p.ValidUntil.UTC().Format(time.RFC3339))
		}
	case "ssrf_refused":
		words = "a refresh does not fetch from its source address: it must be an https address on port 443 with a host name, not an IP address, and no user name, password, query or fragment, and the host must resolve only to public addresses and answer without a redirect"
	case "invalid_config":
		switch {
		case c.removal < 0 || c.removal > DefaultMaxRemovalPercent:
			words = fmt.Sprintf("the removal bound of %d%% is outside 0 to %d%%, so a refresh refuses every feed; set feed_max_removal_percent in dns_config_file to a value in that range", c.removal, DefaultMaxRemovalPercent)
		case dnspolicy.ValidateAttributionNote(attributionNote(p)) != nil:
			words = "its attribution note is blank; approve a revision of the feed with a note, or with none"
		case c.previous != nil:
			words = "the approved list stored for it is empty, so a refresh has nothing to compare the source's list with"
		default:
			words = "a refresh cannot use its settings"
		}
	case "fetch_failed":
		words = fmt.Sprintf("its source did not answer: the connection failed or did not finish within %s", dnspolicy.DefaultFetchTimeout)
	case "http_status":
		words = "its source answered with an HTTP status other than 200 OK"
	case "read_failed":
		words = "its source stopped sending before the end of its content"
	case "parse_error":
		format := formatWords[p.Format]
		if format == "" {
			format = "a list in the feed's format"
		}
		words = fmt.Sprintf("its source sent compressed content, lines that are not valid in %s, or more than %d domains", format, MaxEmbeddedFeedRules)
	case "invalid_size":
		words = "its maximum download size is 0, so a refresh accepts nothing from it; approve a revision of the feed with a size"
	case "oversize":
		words = fmt.Sprintf("its source sent more than the %d bytes a refresh downloads for it", min(uint64(p.MaxSizeBytes), uint64(dnspolicy.DefaultMaxSourceBytes)))
	case "content_mismatch":
		words = "its source sends content other than the content approved for this revision (the SHA-256 digest differs), and no good list is stored for it yet; review what the source sends and approve a revision with that content's digest"
	case "zero_rules":
		words = "its source sent a list with no domains in it"
	case "delta_breach":
		words = fmt.Sprintf("its source's list removes more than %d%% of the last good or the approved list, or adds more domains than the approved list has, so a refresh keeps the last good list; review the change and approve a new revision of the feed if it is right", c.removal)
	case "content_too_large":
		words = fmt.Sprintf("its source's list is over %d KiB once normalized, more than a resolver document can carry", MaxEmbeddedFeedBytes/1024)
	case ReasonStoredUnreadable:
		words = "its revision or the lists stored for it could not be read from the database, which stops a refresh too"
	default:
		words = "a refresh would refuse what its source sends"
	}
	return words + " (" + c.Reason + ")"
}
