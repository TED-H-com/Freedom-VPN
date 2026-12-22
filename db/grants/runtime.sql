-- Least-privilege runtime grants for the six database roles (Project Spec §15.3,
-- §17.3; docs/db/README.md "Roles, grants and retention"). The roles are created
-- outside migrations (docs/handover/deploy.md §3.2). Apply this file as the schema
-- owner after every `fvpn-migrate up`:
--
--   FVPN_DATABASE_URL="$MIGRATOR_DSN" fvpn-migrate grants
--
-- which runs it in one transaction (psql --single-transaction -v ON_ERROR_STOP=1 -f
-- db/grants/runtime.sql does the same). It first revokes every table, sequence and
-- function privilege the roles hold in the public schema, including the broad staging
-- grants, and then grants only what each service's SQL and the trigger functions that
-- SQL fires need. TRUNCATE, ownership, DDL and role memberships are never granted, so
-- the schema owner, which is not a superuser, can apply every statement. db/grants/README.md
-- explains how the grants were derived and how to change them; the integration test
-- in db/grants plans every statement in statements.json under its service's role.

REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM fvpn_control, fvpn_worker, fvpn_recovery, fvpn_retention, fvpn_backup;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM fvpn_control, fvpn_worker, fvpn_recovery, fvpn_retention, fvpn_backup;
REVOKE ALL ON ALL FUNCTIONS IN SCHEMA public FROM fvpn_control, fvpn_worker, fvpn_recovery, fvpn_retention, fvpn_backup;
GRANT USAGE ON SCHEMA public TO fvpn_control, fvpn_worker, fvpn_recovery, fvpn_retention, fvpn_backup;

-- fvpn_control: `fvpn-control`, and `fvpn-netbird-inventory`, `fvpn-netbird-bootstrap`, `fvpn-billing-inventory`, `fvpn-fup-admin` and `fvpn-member-admin`, which read the same control configuration.
GRANT SELECT ON device_peer_observations TO fvpn_control;
GRANT SELECT ON
  admin_identities, admin_sessions, audit_events, billing_customers, billing_sessions,
  browser_sessions, desired_state_envelopes, desired_states, device_authorization_fences,
  device_authorization_observations, device_bindings, dns_compiled_bundles,
  dns_feed_contents, dns_feed_refresh_state, dns_publication_heads,
  dns_resolver_documents, entitlement_grants, entitlements, exit_groups, exits,
  external_bindings, fleet_config, fleet_node_state, fup_member_overrides,
  fup_member_states, idempotency_requests, identity_bindings, inbox_events,
  installer_update_results, member_devices, member_groups, members, netbird_user_bindings,
  node_bootstrap_secrets, node_certificate_renewals, node_certificates, node_enrollments,
  node_generation_hold_reports, node_generation_holds, node_identity_conflicts,
  node_identity_endpoints, node_incarnations, node_observations, node_operation_captures,
  node_operation_targets, node_subject_removals, nodes, oidc_login_flows, operations,
  outbox_events, plan_revisions, plans, policy_definitions, policy_revisions,
  projection_receipts, release_verifications, releases, serving_lease_members,
  serving_leases, subscriptions, update_batch_progress, update_batches, update_jobs,
  update_results, update_retry_jobs, update_targets, usage_adjustments,
  usage_batch_replays, usage_checkpoints, usage_event_conflicts, usage_event_payloads,
  usage_event_rejections, usage_events, usage_ledger_epochs, usage_ledger_gaps,
  usage_ledger_state, usage_projection_generations, usage_recovery_records,
  usage_rollup_details, usage_rollups, usage_samples
TO fvpn_control;
GRANT INSERT ON
  admin_identities, admin_sessions, artifacts, audit_events, billing_sessions,
  browser_sessions, desired_state_envelopes, desired_states, device_bindings,
  dns_compiled_bundles, entitlement_grants, entitlement_history, entitlements,
  exit_groups, exits, external_bindings, fleet_config, fleet_node_state, fup_evaluations,
  fup_member_overrides, fup_member_states, idempotency_requests, identity_bindings,
  inbox_events, installer_update_results, member_devices, member_groups, members,
  node_certificate_renewals, node_certificates, node_enrollments,
  node_generation_hold_reports, node_generation_holds, node_identity_conflicts,
  node_identity_endpoints, node_incarnations, node_observations, node_operation_targets,
  node_subject_removals, nodes, oidc_login_flows, operations, outbox_events,
  plan_revisions, plans, policy_definitions, policy_revisions, projection_receipts,
  release_registration_rejections, release_verifications, releases, serving_lease_members,
  serving_leases, update_batch_progress, update_batches, update_jobs,
  update_result_conflicts, update_results, update_retry_jobs, update_targets,
  usage_batch_replays, usage_checkpoints, usage_event_conflicts, usage_event_payloads,
  usage_event_rejections, usage_events, usage_ledger_gaps, usage_rollup_details,
  usage_rollups, usage_samples
TO fvpn_control;
GRANT UPDATE ON
  admin_identities, admin_sessions, billing_sessions, browser_sessions,
  desired_state_envelopes, device_authorization_observations, device_bindings,
  entitlement_grants, entitlements, exits, external_bindings, fleet_config,
  fleet_node_state, fup_member_states, idempotency_requests, identity_bindings,
  member_devices, members, node_bootstrap_secrets, node_certificates, node_enrollments,
  node_generation_holds, node_identity_endpoints, node_incarnations,
  node_operation_captures, node_operation_targets, node_subject_removals, nodes,
  operations, outbox_events, plans, policy_definitions, serving_leases,
  update_batch_progress, update_jobs, update_targets, usage_event_conflicts,
  usage_event_rejections, usage_rollup_details, usage_rollups
TO fvpn_control;
GRANT DELETE ON
  admin_sessions, browser_sessions, device_authorization_fences, exit_groups,
  external_bindings, idempotency_requests, node_subject_removals, oidc_login_flows,
  usage_batch_replays
TO fvpn_control;
GRANT UPDATE (highest_contiguous_seq, max_seen_seq, prefix_proof, updated_at) ON usage_checkpoints TO fvpn_control;
-- Row lock only; touch_updated_at rewrites it on every UPDATE.
GRANT UPDATE (updated_at) ON usage_ledger_state TO fvpn_control;
-- Revocation only: an override's rates and window never change once written.
GRANT UPDATE (revoked_at, revoked_by, revocation_reason) ON fup_member_overrides TO fvpn_control;

-- fvpn_worker: `fvpn-worker`.
GRANT SELECT ON device_peer_observations TO fvpn_worker;
GRANT INSERT ON device_peer_observations TO fvpn_worker;
GRANT UPDATE (last_connected_at) ON device_peer_observations TO fvpn_worker;
GRANT SELECT ON
  audit_events, billing_customers, billing_records, billing_sessions,
  desired_state_envelopes, desired_states, device_authorization_fences,
  device_authorization_observations, device_bindings, dns_feed_contents,
  dns_feed_refresh_state, dns_publication_heads, dns_resolver_documents,
  entitlement_grants, entitlements, exit_groups, exits, external_bindings, fleet_config,
  fleet_node_state, fup_member_overrides, fup_member_states, idempotency_requests,
  identity_bindings, inbox_events, installer_update_results, member_devices, members,
  netbird_user_bindings, node_bootstrap_secrets, node_certificates, node_enrollments,
  node_generation_hold_reports, node_generation_holds, node_identity_conflicts,
  node_identity_endpoints, node_incarnations, node_observations, node_operation_captures,
  node_operation_targets, node_subject_removals, nodes, operations, outbox_events,
  plan_revisions, policy_definitions, policy_revisions, projection_receipts,
  release_verifications, releases, serving_lease_members, serving_leases, subscriptions,
  update_batch_progress, update_batches, update_jobs, update_results, update_retry_jobs,
  update_targets, usage_adjustments, usage_batch_replays, usage_checkpoints, usage_events,
  usage_ledger_epochs, usage_ledger_gaps, usage_ledger_state,
  usage_projection_generations, usage_recovery_records, usage_rollup_details,
  usage_rollups, usage_samples, worker_hold
TO fvpn_worker;
GRANT INSERT ON
  audit_events, billing_customers, billing_records, desired_state_envelopes,
  desired_states, device_authorization_fences, device_authorization_observations,
  device_bindings, dns_feed_contents, dns_feed_refresh_state, dns_publication_heads,
  dns_resolver_documents, entitlement_history, entitlements, external_bindings,
  fleet_node_state, fup_evaluations, fup_member_states, idempotency_requests,
  inbox_events, member_devices, netbird_user_bindings, node_bootstrap_secrets,
  node_identity_endpoints, node_operation_captures, node_operation_targets,
  node_subject_removals, operations, outbox_events, projection_receipts, subscriptions,
  update_batch_progress, update_batches, update_jobs, update_targets,
  usage_projection_generations, usage_rollup_details, usage_rollups
TO fvpn_worker;
GRANT UPDATE ON
  desired_state_envelopes, device_authorization_observations, device_bindings,
  dns_feed_refresh_state, dns_publication_heads, entitlements, exits, external_bindings,
  fleet_node_state, fup_member_states, idempotency_requests, inbox_events, member_devices,
  members, netbird_user_bindings, node_bootstrap_secrets, node_generation_holds,
  node_identity_endpoints, node_incarnations, node_operation_captures,
  node_operation_targets, node_subject_removals, nodes, operations, outbox_events,
  release_verifications, subscriptions, update_batch_progress, update_jobs,
  update_targets, usage_projection_generations, usage_rollup_details, usage_rollups
TO fvpn_worker;
GRANT DELETE ON
  device_authorization_fences, external_bindings, node_subject_removals,
  usage_batch_replays
TO fvpn_worker;
-- Ending a checkout session the member can no longer use: only its expiry moves.
GRANT UPDATE (expires_at) ON billing_sessions TO fvpn_worker;
-- Row lock only; touch_updated_at rewrites it, and monotonic_fields rejects an UPDATE that does not advance resource_version.
GRANT UPDATE (updated_at) ON fleet_config TO fvpn_worker;
-- Row lock only; immutable_fields freezes it.
GRANT UPDATE (id) ON identity_bindings TO fvpn_worker;
-- Row lock only; immutable_fields freezes it.
GRANT UPDATE (name) ON node_enrollments TO fvpn_worker;
-- Row lock only; touch_updated_at rewrites it, and monotonic_fields rejects an UPDATE that does not advance resource_version.
GRANT UPDATE (updated_at) ON policy_definitions TO fvpn_worker;

-- fvpn_recovery: `fvpn-usage-admin`.
GRANT SELECT ON
  desired_states, members, node_certificates, node_enrollments, node_generation_holds,
  node_incarnations, node_observations, nodes, operations, outbox_events,
  policy_definitions, policy_revisions, update_batches, update_jobs, update_targets,
  usage_adjustments, usage_checkpoints, usage_events, usage_ledger_epochs,
  usage_ledger_gaps, usage_ledger_state, usage_projection_generations,
  usage_recovery_records, usage_rollup_details, usage_rollups, worker_hold
TO fvpn_recovery;
GRANT INSERT ON
  audit_events, operations, outbox_events, usage_adjustments, usage_checkpoints,
  usage_ledger_epochs, usage_recovery_records
TO fvpn_recovery;
GRANT UPDATE ON
  nodes, update_jobs, update_targets, usage_checkpoints, usage_ledger_state,
  usage_recovery_records, usage_rollups, worker_hold
TO fvpn_recovery;
-- Row lock only; immutable_fields freezes it.
GRANT UPDATE (id) ON node_incarnations TO fvpn_recovery;

-- fvpn_retention: `fvpn-retention-purge`. purge_retained is SECURITY DEFINER and is the
-- only path to retention deletes, raw usage payloads included.
GRANT EXECUTE ON FUNCTION purge_retained(text, timestamptz, text) TO fvpn_retention;

-- fvpn_backup: logical read-only verification (docs/ops/backups.md §2.3). It holds
-- only USAGE on the schema here. Its pg_read_all_data membership is cluster role DDL:
-- the cluster administrator grants it once with the roles (docs/handover/deploy.md
-- §3.2), because only a role with ADMIN on pg_read_all_data may grant it and the
-- schema owner has none. `fvpn-migrate grants` reports whether it is in place.
