package db

// RetentionPurgeTargets returns the targets that purge_retained accepts
// (§15.4, §16.4), in the order fvpn-retention-purge runs them. Each call
// returns a new slice.
func RetentionPurgeTargets() []string {
	return []string{"usage_event_payloads", "usage_rollups", "audit_events", "closed_members"}
}
