package usagetest

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/TED-H-com/Freedom-VPN/internal/usage"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// AcceptWaitingNodesReason is the audited reason CompleteRecoveryAcceptingNodes
// gives for the nodes it accepts.
const AcceptWaitingNodesReason = "TEST ONLY: this test does not model node reports after the restore"

// CompleteRecoveryAcceptingNodes runs complete-recovery for a test that does
// not model node reports after the restore. It reads the recovery readiness
// report, accepts every serving node that still waits, as an operator would
// with --accept-waiting-node, and completes; the replay and catch-up checks
// still apply. When the report cannot be read, for example because the ledger
// is not reconciling, it completes with no accepted node, so the test sees
// complete-recovery's own refusal.
func CompleteRecoveryAcceptingNodes(t testing.TB, svc *usage.Service, actor string) (usage.RecoveryCompletion, error) {
	t.Helper()
	req := usage.CompleteRecoveryRequest{Actor: actor}
	report, err := svc.RecoveryReadiness(t.Context())
	var ae *apierr.Error
	switch {
	case err == nil:
		for _, n := range report.Nodes {
			if len(n.WaitingFor) > 0 {
				req.AcceptWaitingNodes = append(req.AcceptWaitingNodes, n.NodeID)
			}
		}
	case errors.As(err, &ae) && ae.Code == apierr.StateConflict:
	default:
		t.Fatalf("TEST ONLY complete-recovery: read recovery readiness: %v", err)
	}
	if len(req.AcceptWaitingNodes) > 0 {
		req.AcceptWaitingReason = AcceptWaitingNodesReason
	}
	return svc.CompleteRecoveryWithReport(t.Context(), req)
}

// AcceptedNodeIDs returns the IDs of the nodes a completion accepted.
func AcceptedNodeIDs(c usage.RecoveryCompletion) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(c.AcceptedWaitingNodes))
	for _, n := range c.AcceptedWaitingNodes {
		ids = append(ids, n.NodeID)
	}
	return ids
}
