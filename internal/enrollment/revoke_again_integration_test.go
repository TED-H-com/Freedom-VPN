//go:build integration

package enrollment_test

import (
	"testing"

	"github.com/TED-H-com/Freedom-VPN/internal/audit"
	"github.com/TED-H-com/Freedom-VPN/internal/pki/pkitest"
	"github.com/TED-H-com/Freedom-VPN/pkg/api"
	"github.com/TED-H-com/Freedom-VPN/pkg/apierr"
)

// The contract: "Revoking an already revoked enrollment returns it unchanged."
// A second operator who revokes the same unused code, or one whose first
// answer was lost, gets the enrollment back instead of a conflict. Nothing
// changes, so no second audit row is written; a consumed enrollment still
// answers 409 STATE_CONFLICT (TestAT06_IdempotentCreationLostResponseAndRace).
func TestENR02_RevokingARevokedEnrollmentReturnsItUnchanged(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	unused := create(t, f)
	id := unused.Enrollment.EnrollmentId

	first, err := f.s.RevokeEnrollment(ctx, command(), id, "TEST ONLY first revoke")
	if err != nil {
		t.Fatal(err)
	}
	if first.State != api.EnrollmentStateRevoked || !first.RevokedAt.IsSpecified() || first.RevokedAt.IsNull() {
		t.Fatalf("first revoke state=%s revoked_at=%v", first.State, first.RevokedAt)
	}
	revokedAt := nullableValue(first.RevokedAt)

	again := command()
	second, err := f.s.RevokeEnrollment(ctx, again, id, "TEST ONLY second revoke")
	if err != nil {
		t.Fatalf("revoking a revoked enrollment: %v", err)
	}
	if second.State != api.EnrollmentStateRevoked || !nullableValue(second.RevokedAt).Equal(revokedAt) {
		t.Fatalf("second revoke state=%s revoked_at=%v, want revoked at %v", second.State, second.RevokedAt, revokedAt)
	}
	if second.TokenSha256 == nil || first.TokenSha256 == nil || *second.TokenSha256 != *first.TokenSha256 {
		t.Fatalf("second revoke token_sha256=%v, want %v", second.TokenSha256, first.TokenSha256)
	}

	// The same key and reason replay the same answer; the same key with
	// another reason is a different command.
	replay, err := f.s.RevokeEnrollment(ctx, again, id, "TEST ONLY second revoke")
	if err != nil || replay.State != api.EnrollmentStateRevoked || !nullableValue(replay.RevokedAt).Equal(revokedAt) {
		t.Fatalf("replay state=%s revoked_at=%v err=%v", replay.State, replay.RevokedAt, err)
	}
	_, err = f.s.RevokeEnrollment(ctx, again, id, "TEST ONLY another reason")
	expectCode(t, err, apierr.IdempotencyConflict)

	store := audit.Store{Pool: f.pool}
	enrollmentType := api.ResourceTypeEnrollment
	page, err := store.List(ctx, api.ListAuditEventsParams{ResourceType: &enrollmentType, ResourceId: &id})
	if err != nil || store.AnomalyCount() != 0 {
		t.Fatalf("enrollment audit list: anomalies=%d err=%v", store.AnomalyCount(), err)
	}
	revocations := 0
	for _, ev := range page.Items {
		if ev.Action == "enrollment.revoked" {
			revocations++
			if reason := nullableValue(ev.Changes.After)["reason"]; reason != "TEST ONLY first revoke" {
				t.Fatalf("enrollment.revoked reason=%v, want the first operator's", reason)
			}
		}
	}
	if revocations != 1 {
		t.Fatalf("enrollment.revoked rows=%d, want 1", revocations)
	}

	// The token still cannot enroll.
	r, _ := pkitest.Request(t)
	_, err = f.s.Enroll(ctx, nullableValue(unused.Token), r)
	expectCode(t, err, apierr.EnrollmentTokenRevoked)
}
