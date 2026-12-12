# Policies & Fair-Use Control and Worker Wiring (`docs/policies/WIRING.md`)

This document describes how the versioned Policies store (`internal/policies`) and Fair-Use engine (`internal/fup`) are wired into the central HTTP API (`apps/control/wire_policies.go`) and background worker (`apps/worker/jobs_policies.go`) via the composition seam (`docs/control/COMPOSITION.md`, decision D-026), implementing Project Spec v1.0 §11, §12.4, §14.2, §14.5, §15.4, and acceptance cases `AT18`, `AT19`, and `AT27`.

---

## 1. Control Domain Composition (`apps/control/wire_policies.go`)

`policies()` (`NewPoliciesDomain(nil)`) is registered in `apps/control/handlers.go` (`Domains()`) and constructs `PoliciesHandler` from `control.Dependencies{Config, Pool}`:

| OpenAPI `operationId` | Method & Path | Auth Role | Headers & Concurrency | Status | Description |
|---|---|---|---|---|---|
| `listPolicies` | `GET /api/v1/admin/policies` | `admin` | Optional `?type=`, `?cursor=`, `?limit=` | `200 OK` | Lists policy definitions with active revision metadata, generation, resource version, and recent revisions. |
| `createPolicyRevision` | `POST /api/v1/admin/policies` | `admin` (MFA) | Required `Idempotency-Key` (UUID) | `201 Created` | Validates and persists an immutable policy revision (`plan`, `fair_use`, `dns_profile`, `domain_rule_set`, `threat_feed`, `release_support`) inside `httpapi.Transaction(ctx)` with `httpapi.SetResult` and `Replay` (`policies.commandResult`). |
| `activatePolicyRevision` | `POST /api/v1/admin/policies/{policy_id}/activate` | `admin` (MFA) | Required `Idempotency-Key` (UUID), required `If-Match` (`ETag` / `resource_version`, `428` when missing, `412` on mismatch) | `202 Accepted` | Atomically updates `policy_definitions.active_revision_id` and increments `generation`, runs type-specific activation hooks (`plans` update, `dnspolicy` bundle compilation, or `releases.ApplySupportTx` for `release_support`), writes an `audit_events` row (`policy.activate` on `policy_definition:<uuid>`), enqueues `policy.activated` in `outbox_events`, and returns a `pending` `api.Operation` (`kind = "policy.activate"`) with `ETag` header. |

### Transitional `501 Not Implemented` Responses Removed

Wave 3 removes the transitional `501 Not Implemented` fallback for all three policy endpoints:
- `GET /api/v1/admin/policies` (`listPolicies`)
- `POST /api/v1/admin/policies` (`createPolicyRevision`)
- `POST /api/v1/admin/policies/{policy_id}/activate` (`activatePolicyRevision`)

---

## 2. Worker Domain Composition (`apps/worker/jobs_policies.go`)

`policies()` (`NewPoliciesDomain(nil, nil)`) is registered in `apps/worker/jobs.go` (`Domains()`) and returns a `worker.Built` whose `Jobs` registry and `Context` decorator (`WithPolicies`, `WithFUPCompiler`, and `membersruntime.WithCompiler`) wire the following `outbox_events` handlers without reading environment variables or opening separate database pools:

| Outbox `event_type` | Producer | Worker Handler Behavior & Evidence Reference |
|---|---|---|
| `policy.activated` | `policies.Store.ActivateRevision` | Reads back committed `policy_definitions` state (`active_revision_id`, `generation`). When `type` is `fair_use` or `plan`, schedules a coalesced Fair-Use sweep of the first `fup_batch_size` active members by ID (`fup.Worker.ScheduleMemberSweep` + `Flush`); the `policies.schedule` runner reaches the rest of a `fair_use` activation (see [Scheduled sweep](#scheduled-fair-use-sweep)). A `fair_use` activation then recompiles the published exits that carry members (`recompilePolicyEvent`). A `plan` activation compiles nothing, and needs no compile: each entitlement keeps the plan revision it was computed from (`entitlements.plan_revision_id`), so no exit's signed plan rate or exit groups change. A member reaches the newer revision only when its entitlement is recomputed, and that `member.entitlement_changed` recompiles the exits that carry it (`TestPlanActivationLeavesExitStateUnchanged`). Transitions the `policy.activate` operation's `desired_state_compile` step to `succeeded` with read-back evidence `policy_definition:<definition_id>`. |
| `fup.evaluate` | `usage.Service.IngestBatch` / `usage.Service.CreateAdjustment` (`wire_usage.go`, `adjustments.go`), and the `policies.schedule` runner (`worker.ScheduleFUPSweep`) | Runs `fup.Worker` (`NotifyLedgerChange` or `NotifyLedgerCorrection` when `allow_relaxation = true`) and `Flush` against `usage.Service.GetMemberPeriodTotal`, recording the evaluation's `LedgerWatermark` (`ledger_epoch`, `projection_generation`, `aggregate_as_of`, per-stream watermarks). A state that moves from `enforce` to `shadow` recompiles the exits carrying the member ([below](#scheduled-fair-use-sweep)). Returns evidence `fup_evaluation:<evaluation_id>` (or `member:<member_id>`). |
| `fup.member_generation_changed` | `fup.Engine.Compute` (in `enforce` mode when enforced tier/rate/override changes) | Reads back `fup_member_states` for the aggregate ID and returns evidence `fup_member_state:<state_id>` so downstream desired-state compilation can observe the member's new rate policy generation. |
| `fleet.release_support_changed` | `releases.Service.ApplySupportTx` (invoked inside `ActivateRevision` for `release_support`) | Enqueued by `release_support` policy activation; dispatched by the `nodes` worker domain (`apps/worker/jobs_nodes.go`) to refresh node desired state against `fleet_config`. |

### Scheduled Fair-Use Sweep

`NewPoliciesDomain` registers the `policies.schedule` runner (peak 1, #589). At worker start and every `fup_sweep_seconds`, `ScheduleFUPSweep` reads the active `fair_use` revision as `Engine.Compute` chooses it (`policy_definitions.active_revision_id`, newest `updated_at`) and the mode `Engine.Compute` would store now: `shadow` before the revision's `effective_at`, otherwise the worker's `fup_mode` override or the revision's `mode`. It selects active members whose current-period `fup_member_states` row has a different `policy_revision_id` or `mode`, an `override_valid_until` that has passed, an `override_id` whose override was revoked, or an unrevoked `fup_member_overrides` row whose window opened after `last_computed_at`. A member with no current-period state is selected only while an unrevoked override is in its window; any other member without one is left to usage ingest. Members with an undelivered, not dead-lettered current-period `fup.evaluate` are skipped. It queues at most `fup_batch_size` `fup.evaluate` events (`{member_id, period_id}`, aggregate `member`) per run, keyset-paged by member ID, with an event ID derived from the member, period, revision and `last_computed_at`, so a rerun with unchanged state inserts nothing. When that event dead-lettered, the next run queues it again under a new ID, at most three times for one unchanged state. With no active `fair_use` revision, or while the usage ledger is not `normal`, it queues nothing.

`Engine.Compute` keeps a member's generation when the new state is `shadow`, so it emits no `fup.member_generation_changed` when a state leaves `enforce`. The `fup.evaluate` handler reads the stored mode before it evaluates; when the member's current-period state moves from `enforce` to `shadow` without a generation change, it recompiles the exits that carry the member as `fup.member_generation_changed` would, and the compiler's replay check sees the new mode.

### Exported Desired-State Rate Policy Helpers

`fup.BuildNodeMemberRatePolicy` remains exported with its contract signature unchanged for desired-state compilation, and `worker.FUPCompilerFromContext(ctx)` exposes `EvaluateAndBuildMemberRatePolicy` on the worker dispatch context:

```go
func BuildNodeMemberRatePolicy(eval *EvaluationResult, planRate, nodeCap *api.RatePair) api.MemberRatePolicy
```

---

## 3. Configuration (`internal/config/policies.go`, Decision D-045)

Production composition in both `fvpn-control` and `fvpn-worker` loads the policies configuration file referenced by `Dependencies.Config.PoliciesConfigFile` (`"policies_config_file"` in central `config.json`) via `config.LoadPolicies(path)` and validates central bounds via `config.ValidatePoliciesCentralBounds(d.Config)`. There are no compiled-in business defaults (`PoliciesDefaults` and `PoliciesFromConfig` have been removed); a missing or invalid file fails startup with `&config.SettingError{Name: "policies_config_file"}` or the invalid field's `SettingError`. Composition tests use `internal/policies/policiestest.New(t)` under `t.TempDir()`.

| JSON Field / Setting Name | Type | Requirement | Description |
|---|---|---|---|
| `fup_mode` | `"" \| "shadow" \| "enforce"` | Optional (`""` uses active `fair_use` policy revision's `mode`) | Optional operator override for Fair-Use evaluation mode (`shadow` vs. `enforce`, §11.2). |
| `fup_sweep_seconds` | `int` (`1..86400`) | Required | Interval of the worker's scheduled Fair-Use sweep (`policies.schedule`), which also runs once at worker start. |
| `fup_batch_size` | `int` (`1..10000`) | Required | Most members evaluated inline by one `policy.activated` sweep, and most `fup.evaluate` events one scheduled sweep queues. |
| `dns_upstream_profile` | `string` (non-empty) | Required | Upstream DNS resolver profile name used by policy compilation. |
