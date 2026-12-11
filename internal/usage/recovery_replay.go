package usage

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// maxReportedOpenStreams bounds how many unfinished streams one refusal names.
const (
	maxReportedOpenStreams = 50
	maxStreamsInMessage    = 5
)

// openReplayStream is a stream whose contiguous watermark is still below the
// highest sequence the ledger has seen in the current epoch.
type openReplayStream struct {
	NodeID               uuid.UUID `json:"node_id"`
	NodeIncarnationID    uuid.UUID `json:"node_incarnation_id"`
	HighestContiguousSeq string    `json:"highest_contiguous_seq"`
	MaxSeenSeq           string    `json:"max_seen_seq"`
}

// openReplayStreamsInTx lists current-epoch streams with an unresolved gap.
// Streams of revoked incarnations are left out: a revoked incarnation can no
// longer authenticate to replay or to report a range replay_unavailable, so
// its gap is permanent and cannot be waited for.
func openReplayStreamsInTx(ctx context.Context, tx pgx.Tx, epoch uuid.UUID) ([]openReplayStream, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.node_id, c.incarnation_id, c.highest_contiguous_seq::text, c.max_seen_seq::text
		FROM usage_checkpoints c
		JOIN node_incarnations i ON i.node_id = c.node_id AND i.id = c.incarnation_id
		WHERE c.ledger_epoch = $1
		  AND i.revoked_at IS NULL
		  AND c.highest_contiguous_seq < c.max_seen_seq
		ORDER BY c.node_id, c.incarnation_id
	`, epoch)
	if err != nil {
		return nil, fmt.Errorf("usage: list unfinished replay streams: %w", err)
	}
	defer rows.Close()
	var open []openReplayStream
	for rows.Next() {
		var st openReplayStream
		if err := rows.Scan(&st.NodeID, &st.NodeIncarnationID, &st.HighestContiguousSeq, &st.MaxSeenSeq); err != nil {
			return nil, fmt.Errorf("usage: scan unfinished replay stream: %w", err)
		}
		open = append(open, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("usage: list unfinished replay streams: %w", err)
	}
	return open, nil
}

// replayNotFinishedError names the unfinished streams in the message, so the
// operator CLI (which prints only the message) shows what to wait for.
func replayNotFinishedError(open []openReplayStream) error {
	noun := "streams have"
	if len(open) == 1 {
		noun = "stream has"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "usage replay has not finished: %d %s a sequence gap in the current ledger epoch (", len(open), noun)
	for i, st := range open {
		if i == maxStreamsInMessage {
			fmt.Fprintf(&b, "; and %d more", len(open)-maxStreamsInMessage)
			break
		}
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "node %s incarnation %s: contiguous %s, seen %s",
			st.NodeID, st.NodeIncarnationID, st.HighestContiguousSeq, st.MaxSeenSeq)
	}
	b.WriteString("). Wait for the node to replay, or for it to report the range replay_unavailable")
	reported := open
	if len(reported) > maxReportedOpenStreams {
		reported = reported[:maxReportedOpenStreams]
	}
	return apierr.New(apierr.StateConflict, b.String()).
		WithDetail("waiting_for", "replay").
		WithDetail("open_stream_count", len(open)).
		WithDetail("open_streams", reported)
}
