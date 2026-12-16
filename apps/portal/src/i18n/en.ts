/**
 * English (en) locale dictionary — secondary UI language.
 * Keys are strictly checked against `zhTW` at compile time and in unit tests.
 */

import type { TranslationKey } from './zh-TW';

export const en: Record<TranslationKey, string> = {
  // App Shell & Navigation
  'app.title': 'Freedom VPN Admin & Member Portal',
  'app.skipToMain': 'Skip to main content',
  'app.language.label': 'Language',
  'app.language.zhTW': '繁體中文 (zh-TW)',
  'app.language.en': 'English (en)',
  'app.role.admin': 'Admin',
  'app.role.member': 'Member',
  'app.mockSwitcher.label': 'Mock Persona Switcher (TEST ONLY):',
  'app.mockSwitcher.anonymous': 'Anonymous (Unauthenticated)',
  'app.mockSwitcher.adminNoMfa': 'Admin: Without MFA (mfa_verified=false)',
  'app.mockSwitcher.admin': 'Admin',
  'app.mockSwitcher.memberActive': 'Member: Active (Normal Speed)',
  'app.mockSwitcher.memberThrottled': 'Member: Active (FUP Throttled / With Gap)',
  'app.mockSwitcher.memberPending': 'Member: Pending Payment (pending_payment)',
  'app.mockSwitcher.memberCancelEnd':
    'Member: Cancel at Period End (cancel_at_period_end)',
  'app.mockSwitcher.memberGrace': 'Member: Grace Period (past_due / grace)',
  'app.mockSwitcher.memberExpired': 'Member: Expired (expired)',
  'app.mockSwitcher.memberSuspended': 'Member: Admin Suspended (suspended)',
  'app.mockSwitcher.trigger401': 'Simulate Session Expired (401)',
  'app.logout': 'Sign Out',
  'app.footer.securityNote':
    'This portal never stores payment card numbers or the keys that run the VPN service.',

  // Navigation items
  'nav.admin.heading': 'Admin Area',
  'nav.admin.overview': 'Overview',
  'nav.admin.nodes': 'Nodes',
  'nav.admin.groups': 'Member & Exit Groups',
  'nav.admin.addNode': 'Add Node Enrollment',
  'nav.admin.updates': 'Releases & Fleet Update',
  'nav.admin.members': 'Members',
  'nav.admin.fup': 'Plans & Fair Use (FUP)',
  'nav.admin.dns': 'Web & DNS Policy',
  'nav.admin.audit': 'Operations & Audit',
  'nav.member.heading': 'Member Area',
  'nav.member.service': 'My Service',
  'nav.member.gettingStarted': 'Getting Started',
  'nav.member.exits': 'Available Exits',
  'nav.member.devices': 'My Devices',
  'nav.member.usage': 'Usage & Speed',
  'nav.member.billing': 'Billing & Subscription',
  'nav.member.dnsProtection': 'Web Protection Info',

  // Auth & Guards
  'auth.anonymous.title': 'Sign In Required',
  'auth.anonymous.description':
    'Sign in to your account to open the Member Area or the admin console.',
  'auth.anonymous.loginBtn': 'Sign In',
  'auth.mfaRequired.title': 'Administrator MFA Required',
  'auth.mfaRequired.description':
    'Your account has the Admin role, but multi-factor authentication has not been verified for this session (mfa_verified: false). All admin access requires MFA.',
  'auth.mfaRequired.verifyBtn': 'Complete MFA Verification',
  'auth.sessionExpired.title': 'Session Expired',
  'auth.sessionExpired.description':
    'Your sign-in has expired. Sign in again to continue.',
  'auth.sessionExpired.reloginBtn': 'Sign In Again',
  'auth.forbidden.title': 'Access Denied',
  'auth.forbidden.description':
    'This page is for administrators. Your account is a member account, so it cannot open it.',
  'auth.forbidden.backToMember': 'Return to Member Area',
  'auth.loadingSession': 'Checking your sign-in…',
  'common.retry': 'Retry',
  'errorBoundary.title': 'Something went wrong on this screen',
  'errorBoundary.reset': 'Try again',

  // Common Operation & Conflict UI (§14.8, §18.3)
  'op.savedPendingApply': 'Saved, waiting to apply',
  'op.acceptedPending':
    'Accepted, waiting for worker and node confirmation (HTTP 202 is not done)',
  'op.completedApplied': 'Applied (confirmed via observed read-back)',
  'op.partiallySucceeded':
    'Partially Succeeded (see step details and lease constraints below)',
  'op.failed': 'Apply Failed',
  'op.superseded': 'Superseded by a newer operation',
  'op.routeWithdrawnDeviceUnconfirmed':
    'Central routes withdrawn; device revocation unconfirmed / bounded by lease',
  'api.error.title': 'Something Went Wrong',
  'api.error.codeLabel': 'Error code: {code}',
  'api.error.requestIdLabel': 'Reference: {requestId}',
  'api.error.retryAfterNotice':
    'The service is busy right now. Please try again in {seconds} seconds.',
  'common.nextPage': 'Load Next Page (Next Cursor)',
  'common.resetPage': 'First Page',
  'op.idLabel': 'Operation ID (operation_id)',
  'op.requestIdLabel': 'Request ID (request_id)',
  'op.generationsLabel':
    'Desired Generation: {desired} / Observed Generation: {observed}',
  'op.step.agent_policy': 'Node policy dispatch & ACK (agent_policy)',
  'op.step.netbird_route_readback':
    'NetBird route config & read-back (netbird_route_readback)',
  'op.step.data_path_probe': 'Synthetic data-path & isolation probe (data_path_probe)',
  'op.step.node_allowset_withdraw':
    'Node member allowset withdrawal (node_allowset_withdraw)',
  'op.step.cert_and_peer_revoke':
    'Machine cert & NetBird peer revocation (cert_and_peer_revoke)',
  'op.step.policy_outbox_sync':
    'Member entitlement & node policy sync (policy_outbox_sync)',
  'op.step.resolver_1_smoke_apply':
    'Resolver #1 syntax check & atomic switch (resolver_1_smoke_apply)',
  'op.step.resolver_2_smoke_apply':
    'Resolver #2 syntax check & atomic switch (resolver_2_smoke_apply)',
  'op.dismiss': 'Dismiss progress panel',
  'op.stepsLabel': 'Operation steps',
  'op.stepStatus.pending': 'Waiting',
  'op.stepStatus.running': 'In progress',
  'op.stepStatus.succeeded': 'Done',
  'op.stepStatus.failed': 'Failed',
  'op.stepStatus.not_required': 'Not needed',
  'op.stepStatus.cancelled': 'Cancelled',
  'op.member.pending': 'We received your request and are working on it.',
  'op.member.succeeded': 'Done. The change is in effect.',
  'op.member.partiallySucceeded': 'Partly done: some steps have not finished.',
  'op.member.superseded': 'A newer request replaced this one.',
  'op.member.failed':
    'This change could not be completed. Try again, and if it still fails, contact support with the reference below.',
  'op.member.receipt':
    'This is a record of your earlier request. It does not mean the change is in effect.',
  'op.member.routeWithdrawnDeviceUnconfirmed':
    'The device was removed from the network, but an exit server has not confirmed it yet. That server stops serving the device by the time its current authorization expires.',
  'op.member.referenceLabel': 'Reference',
  'op.member.stepsLabel': 'Progress',
  'op.member.step.netbird': 'Network access',
  'op.member.step.nodes': 'Exit servers',
  'op.member.step.service': 'Service settings',
  'op.member.step.other': 'Other step',

  'conflict.dialog.title':
    'Resource Version Conflict Detected (HTTP 412 Precondition Failed)',
  'conflict.dialog.description':
    'This resource was modified by another admin or background process while you were editing. To prevent silently overwriting their changes, your save was rejected. Reload the latest resource state before re-applying changes.',
  'conflict.dialog.currentVersion': 'Server current_resource_version: {version}',
  'conflict.dialog.reloadBtn': 'Reload Latest Resource (Do Not Overwrite)',

  // Admin Overview (§18.1)
  'admin.overview.title': 'Fleet Operations Overview',
  'admin.overview.subtitle':
    'Displays exit availability, control connectivity, isolation safety, update progress, and member entitlements separately; never uses a single green dot for overall health.',
  'admin.overview.asOf': 'Latest node report (UTC): {asOf}',
  'admin.overview.asOfNone': 'No node report yet',
  'admin.overview.card.availableExits': 'Serviceable Exit Nodes',
  'admin.overview.card.availableExitsDesc':
    'Passing identity, publication intent, provisioning, isolation safety, and supported release checks',
  'admin.overview.card.controlStatus': 'Node Control Connectivity',
  'admin.overview.card.controlBreakdown':
    'Online {online} / Stale {stale} / Offline {offline}',
  'admin.overview.card.safetyFailed': 'Isolation or Safety Check Failed',
  'admin.overview.card.safetyFailedDesc': 'Nodes whose isolation check failed or expired',
  'admin.overview.card.enrollmentsPending': 'Pending Enrollments or Failed Provisioning',
  'admin.overview.card.enrollmentsPendingDesc':
    'Nodes still enrolling or failing local setup',
  'admin.overview.card.updateAttention': 'Nodes Needing Update Attention',
  'admin.overview.card.updateAttentionDesc':
    'Failed, rolled back, or waiting online to catch up',
  'admin.overview.card.members': 'Active Members',
  'admin.overview.card.membersBreakdown':
    'Active {active} (Throttled {throttled}) / Suspended or Expired {inactive}',
  'admin.overview.link.goNodes': 'View Nodes List',
  'admin.overview.link.goUpdates': 'View Fleet Updates',
  'admin.overview.link.goMembers': 'View Members',

  // Admin Nodes List (§5, §18.1)
  'admin.nodes.title': 'Nodes List',
  'admin.nodes.subtitle':
    'All node sources (pre-installed box, cloud VM, Ubuntu host) share the exact same data model and operations.',
  'admin.nodes.addBtn': 'Add Node Enrollment',
  'admin.nodes.fleetUpdateBtn': 'Fleet Update All Nodes',
  'admin.nodes.filter.search': 'Search by name or region',
  'admin.nodes.filter.publication': 'Publication Intent (Desired)',
  'admin.nodes.filter.control': 'Control Status',
  'admin.nodes.filter.all': 'All',
  'admin.nodes.col.node': 'Name / Region / Arch',
  'admin.nodes.col.publication': 'Publication Intent vs Observed',
  'admin.nodes.col.controlOnline': '1. Control Online',
  'admin.nodes.col.dataAvailable': '2. Data Path Available',
  'admin.nodes.col.policyValid': '3. Policy & Isolation Valid',
  'admin.nodes.col.updateComplete': '4. Update Complete & Release',
  'admin.nodes.col.summary': 'Service Summary',
  'admin.nodes.col.actions': 'Actions',
  'admin.nodes.viewDetail': 'Manage Detail',

  'node.summary.online_serving': 'Online, actively serving exit traffic',
  'node.summary.online_safety_failed_not_serving':
    'Online, isolation check failed, not serving traffic',
  'node.summary.online_safety_expired_not_serviceable':
    'Online, isolation check expired, serving conditions not met',
  'node.summary.online_disabled_not_serving':
    'Online, disabled by admin, not serving traffic',
  'node.summary.ready_unpublished_not_serving':
    'Provisioned ready, unpublished, not serving traffic',
  'node.summary.online_unpublished_not_ready_not_serving':
    'Online, provisioning not ready, unpublished, not serving traffic',
  'node.summary.online_published_not_serviceable':
    'Online, published, not all serving conditions met',
  'node.summary.offline_route_withdrawn_unconfirmed':
    'Central routes withdrawn; device revocation unconfirmed / bounded by lease',
  'node.summary.offline_unconfirmed': 'Offline, current serving state unconfirmed',
  'node.summary.stale_unconfirmed': 'Reports late, current serving state unconfirmed',
  'node.summary.rolled_back_serving':
    'Online, update rolled back to verified last_good release',
  'node.summary.revoked_not_serving': 'Machine identity permanently revoked, not serving',
  'node.summary.enrolling_not_serving': 'Enrolling, not serving traffic',

  // Admin Node Detail (§18.1, §18.3)
  'admin.nodeDetail.back': '← Back to Nodes List',
  'admin.nodeDetail.title': 'Node Detail: {name}',
  'admin.nodeDetail.meta':
    'Node ID: {nodeId} | Incarnation: {incarnationId} | ETag: {etag}',
  'admin.nodeDetail.desiredVsObserved.title':
    'Desired State vs Observed State Comparison',
  'admin.nodeDetail.field.setting': 'Setting',
  'admin.nodeDetail.field.desired': 'Central Desired State',
  'admin.nodeDetail.field.observed': 'Node & Route Observed State',
  'admin.nodeDetail.field.publication': 'Exit Publication State',
  'admin.nodeDetail.field.configGen': 'Config Generation (config_generation)',
  'admin.nodeDetail.field.release': 'Software Release',
  'admin.nodeDetail.field.memberGroups': 'Allowed Member Groups',
  'admin.nodeDetail.field.capacity': 'Node Total Capacity (Up / Down)',
  'admin.nodeDetail.field.safetyAndIp': 'Internet-only Isolation / Observed Exit IP',
  'admin.nodeDetail.lastAckAt': 'Last successful ACK at: {time}',
  'admin.nodeDetail.pubActions.title': 'Publish, Unpublish / Disable & Revoke Identity',
  'admin.nodeDetail.pubActions.publishBtn': 'Publish Exit',
  'admin.nodeDetail.pubActions.disableBtn': 'Disable / Unpublish Exit',
  'admin.nodeDetail.pubActions.revokeSectionTitle':
    'Permanently Revoke Node Machine Identity',
  'admin.nodeDetail.pubActions.revokeDistinctNote':
    'Important: Revoking machine identity is distinct from disabling publication. Revocation permanently invalidates the Agent mTLS certificate, NetBird peer, and routes; rejoining requires a brand-new enrollment token. Historical usage ledger and audit logs are preserved.',
  'admin.nodeDetail.pubActions.revokeBtn': 'Permanently Revoke Node Identity',
  'admin.nodeDetail.editForm.title':
    'Edit Node Classification & Capacity (Requires If-Match ETag)',
  'admin.nodeDetail.editForm.name': 'Display Name',
  'admin.nodeDetail.editForm.region': 'Region',
  'admin.nodeDetail.editForm.groups': 'Allowed Member Groups (comma-separated)',
  'admin.nodeDetail.editForm.upBps': 'Upstream Capacity Cap (bps decimal string)',
  'admin.nodeDetail.editForm.downBps': 'Downstream Capacity Cap (bps decimal string)',
  'admin.nodeDetail.editForm.notes':
    'Source & Operator Notes (never affects permissions)',
  'admin.nodeDetail.editForm.saveBtn': 'Save Node Settings',
  'admin.nodeDetail.editForm.simulateConflictBtn':
    'Simulate Concurrent Edit Conflict (Trigger 412)',
  'admin.nodeDetail.errors.title': 'Recent Errors & Operation Diagnostics (Expandable)',
  'admin.nodeDetail.errors.empty': 'No recent errors recorded',
  'admin.nodeDetail.history.title': 'Node Update History',

  // Admin Add Node / Enrollment (§18.2)
  'admin.enrollment.title': 'Add Node & One-Time Enrollment Token',
  'admin.enrollment.subtitle':
    'A valid enrollment token authorizes joining; once automatic provisioning and isolation checks pass, an admin classifies and publishes the node without a second manual network-join approval.',
  'admin.enrollment.form.name': 'Pre-filled Node Name (optional)',
  'admin.enrollment.form.region': 'Pre-filled Region (optional)',
  'admin.enrollment.form.groups': 'Pre-filled Member Groups (comma-separated)',
  'admin.enrollment.form.expiresHours':
    'Token Validity (hours, recommended default: 168h / 7d for pre-installed box)',
  'admin.enrollment.form.notes':
    'Notes (e.g. pre-installed box / OCI VM; informational only)',
  'admin.enrollment.form.submitBtn': 'Create One-Time Enrollment Token',
  'admin.enrollment.oneTime.bannerTitle':
    'One-Time Enrollment Token Created (Shown once only; leaving this view hides plaintext forever)',
  'admin.enrollment.oneTime.securityNote':
    'Only the token hash is stored centrally and this response carries Cache-Control: no-store. The token is never persisted in browser storage, URL parameters, or logs. Copy it securely into your single-node config file; avoid pasting secrets directly into persistent shell history.',
  'admin.enrollment.oneTime.copyBtn': 'Copy Enrollment Token Securely',
  'admin.enrollment.oneTime.copied': 'Copied to clipboard',
  'admin.enrollment.oneTime.viewStatusBtn':
    'Simulate Leaving & Re-entering Enrollment View (Verify Token Hidden)',
  'admin.enrollment.detail.title': 'Enrollment Status Record',
  'admin.enrollment.detail.secretGone':
    'The plaintext enrollment token is shown only once upon creation and cannot be retrieved again (secret_available: false). If lost, revoke this enrollment and create a new one.',
  'admin.enrollment.detail.stateLabel': 'Current State: {state}',
  'admin.enrollment.detail.revokeBtn': 'Revoke Unused Enrollment Token',

  // Admin Fleet Update (§13.12)
  'admin.updates.title': 'Releases & Fleet Update All Nodes',
  'admin.updates.subtitle':
    'Pick an approved, signed release and run "Update All Nodes" once to snapshot all non-revoked/non-retired nodes. Desired target release and minimum_serving_version are managed separately.',
  'admin.updates.currentFleetDefault':
    'Current Fleet Default Release (fleet_default_release_id): {releaseId}',
  'admin.updates.minServingVersion':
    'Minimum Allowed Serving Version (minimum_serving_version): {version}',
  'admin.updates.selectReleaseLabel': 'Select Target Release',
  'admin.updates.restartRequiredYes':
    'Requires Data-Plane Service Restart (requires_service_restart: true) — brief forwarding pause during switch',
  'admin.updates.restartRequiredNo':
    'No Data-Plane Service Restart Required (requires_service_restart: false)',
  'admin.updates.runAllBtn': 'Update All Nodes (scope=all_nodes)',
  'admin.updates.acceptedBanner':
    'Accepted: Update batch created; tracking per-node progress (HTTP 202 does not mean completed)',
  'admin.updates.batchTitle': 'Update Batch Progress: {batchId}',
  'admin.updates.batchStateLabel': 'Batch State: {state}',
  'admin.updates.targetCountLabel':
    'Immutable Snapshot Target Count (target_count): {count}',
  'admin.updates.bucketSumCheck': 'Mutually Exclusive Bucket Sum: {sum} / {targetCount}',
  'admin.updates.verifiedSuccessLabel':
    'Verified Success (succeeded + already_current): {count} (Note: rolled_back, superseded, and cancelled are NEVER counted as success)',
  'admin.updates.retryFailedBtn': 'Retry Failed Targets',
  'admin.updates.col.node': 'Node / Region / Arch',
  'admin.updates.col.pubIntent': 'Publication Intent (Preserved)',
  'admin.updates.col.versions': 'Current → Target Release (Last Good)',
  'admin.updates.col.bucket': 'Mutually Exclusive Bucket',
  'admin.updates.col.policyEvidence':
    'Applied Policy Evidence (policy_generation / policy_refs)',
  'admin.updates.col.error': 'Error Code / Last Reported',
  'admin.updates.col.actions': 'Details',
  'admin.updates.evidenceNotReported': 'Not yet reported',
  'admin.updates.inspectTargetBtn': 'Inspect Target',
  'admin.updates.targetDetailTitle':
    'Update Batch Target Detail & Policy Evidence: {hostname}',
  'admin.updates.targetDetailPolicyGenLabel':
    'Candidate Confirmed Policy Generation (policy_generation)',
  'admin.updates.targetDetailPolicyRefsLabel':
    'Candidate Confirmed Policy Refs (policy_refs)',
  'admin.nodeDetail.updateEvidenceTitle': 'Node Update Target & Policy Evidence',

  // Admin Members (§9.2, §18.1)
  'admin.members.title': 'Members & Entitlement Management',
  'admin.members.subtitle':
    'View effective entitlements, paid periods, finite grants, device quotas, and cross-node decimal usage totals.',
  'admin.members.filter.state': 'Filter by Entitlement State',
  'admin.members.col.member': 'Member / Email',
  'admin.members.col.entitlement': 'Entitlement State',
  'admin.members.col.planAndEnd': 'Plan / Effective Service End',
  'admin.members.col.devices': 'Authorized Devices',
  'admin.members.col.usage': 'Monthly Usage (Decimal GB / GiB)',
  'admin.members.col.fupTier': 'Fair Use Tier (FUP)',
  'admin.members.col.payment': 'Payment & Reconciliation',
  'admin.members.col.actions': 'Actions',
  'admin.members.manageBtn': 'Manage Member',

  'admin.memberDetail.back': '← Back to Members List',
  'admin.memberDetail.title': 'Member Detail: {name}',
  'admin.memberDetail.entitlementBox': 'Entitlement & Deadline Breakdown',
  'admin.memberDetail.paidThrough': 'Billing Paid Through (paid_through): {time}',
  'admin.memberDetail.effectiveEnd':
    'Effective Service End (effective_service_end): {time}',
  'admin.memberDetail.reconciledAt': 'Last Provider Reconciliation: {time}',
  'admin.memberDetail.suspendSection':
    'Admin Suspension & Resume (Overrides payment success)',
  'admin.memberDetail.suspendReasonLabel': 'Suspension Reason',
  'admin.memberDetail.suspendBtn': 'Suspend Member Immediately',
  'admin.memberDetail.resumeBtn': 'Resume Member Access',
  'admin.memberDetail.grantSection': 'Create Finite Entitlement Grant',
  'admin.memberDetail.grantValidUntil':
    'Grant Valid Until (UTC RFC 3339, required & must be finite)',
  'admin.memberDetail.grantReason':
    'Grant Reason (required, e.g. migration overlap or credit)',
  'admin.memberDetail.grantSubmitBtn': 'Grant Finite Access',
  'admin.memberDetail.devicesSection': 'Member Registered Devices & Revocation',
  'admin.memberDetail.revokeDeviceBtn': 'Revoke Device',

  // Admin FUP & Plans (§11.1, §18.1)
  'admin.fup.title': 'Plans & Fair Use Policy Draft Editor',
  'admin.fup.testOnlyBanner':
    'TEST ONLY (Pending Business Decision): All thresholds, speed caps, and plan parameters below are test placeholders and not production commitments.',
  'admin.fup.modeLabel': 'Policy Execution Mode (mode)',
  'admin.fup.mode.shadow':
    'Shadow Mode (Computes would_apply_tier and impact only; data plane keeps normal rate)',
  'admin.fup.mode.enforce':
    'Enforce Mode (Applies per-member HTB + fq_codel upload/download shaping on nodes)',
  'admin.fup.effectiveAtLabel': 'Effective At (effective_at, UTC RFC 3339)',
  'admin.fup.minRateLabel':
    'Minimum Usable Rate Floor (minimum_rate_bps, decimal string)',
  'admin.fup.reasonLabel': 'Revision Reason',
  'admin.fup.tiersTitle':
    'Tier Definitions (Must start at 0, strictly increasing thresholds, both directions present and non-negative)',
  'admin.fup.addTierBtn': '+ Add Tier',
  'admin.fup.removeTierBtn': 'Remove',
  'admin.fup.validateAndPublishBtn': 'Validate & Publish Policy Revision',
  'admin.fup.validationPassed':
    'Draft validation passed: strictly increasing thresholds, valid bidirectional rates, complete coverage.',
  'fup.validation.emptyTiers': 'At least one tier (Tier 0) must be defined.',
  'fup.validation.missingZeroStart':
    'Tier 0 threshold_bytes must be "0" so there are no undefined coverage gaps.',
  'fup.validation.invalidThreshold':
    'Threshold must be a valid non-negative integer decimal string.',
  'fup.validation.nonIncreasingThreshold':
    'Tier threshold_bytes must be strictly increasing (T_i > T_{i-1}).',
  'fup.validation.missingDirectionRate':
    'Every tier must specify both download (down_bps) and upload (up_bps) rates.',
  'fup.validation.invalidRateDecimal':
    'Upload and download rates must be valid non-negative integer decimal strings.',
  'fup.validation.rateBelowMinimum':
    'Upload and download rates cannot be below minimum_rate_bps.',
  'fup.validation.invalidMinimumRate':
    'Minimum usable rate must be a decimal integer string greater than 0.',
  'fup.validation.invalidPriority': 'Priority must be an integer between 1 and 10.',
  'fup.validation.emptyTierName': 'Every tier must have both zh-TW and en display names.',
  'fup.validation.invalidEffectiveAt':
    'effective_at must be a valid UTC RFC 3339 timestamp ending in Z.',

  // Admin DNS Policy (§12.4, §12.5)
  'admin.dns.title': 'Web & DNS Protection Policy',
  'admin.dns.subtitle':
    'Manage domain-level force block, explicit allow rules, and threat feeds. No DNS allow rule can ever relax fixed Internet-only IP isolation.',
  'admin.dns.resolversTitle': 'Controlled DNS Resolver Applied Status',
  'admin.dns.publishBtn': 'Compile & Publish Policy Bundle (202)',
  'admin.dns.rollbackBtn': 'Rollback to Last Good Revision (last_good)',
  'admin.dns.addRuleTitle':
    'Add Domain Rule (Automatic IDNA normalization, lowercase, trailing dot stripped)',
  'admin.dns.domainInput': 'Domain Name (no http://, /path, :port, or * wildcards)',
  'admin.dns.actionInput': 'Action',
  'admin.dns.action.block': 'Force Block (Priority 1: Admin Block)',
  'admin.dns.action.allow':
    'Explicit Allow (Priority 2: Admin Allow, overrides threat feed)',
  'admin.dns.includeSubdomains':
    'Include Subdomains (include_subdomains, full label-boundary match)',
  'admin.dns.reasonInput': 'Rule Reason',
  'admin.dns.addRuleSubmit': 'Add Rule to Draft',
  'admin.dns.previewTitle': 'Rule Match & Priority Preview Tool',
  'admin.dns.previewInput':
    'Enter test query domain (e.g. sub.tracker.example.com or nottracker.example.com)',
  'admin.dns.previewOutcome.blocked_admin':
    'Outcome: Blocked (NXDOMAIN) — Matched Priority 1: Admin Force Block',
  'admin.dns.previewOutcome.allowed_admin':
    'Outcome: Allowed — Matched Priority 2: Admin Explicit Allow',
  'admin.dns.previewOutcome.blocked_threat_feed':
    'Outcome: Blocked (NXDOMAIN) — Matched Priority 3: Enabled Threat Feed',
  'admin.dns.previewOutcome.resolved_normal':
    'Outcome: Normal Resolution — Priority 4: Forwarded to upstream resolver',
  'admin.dns.previewIsolationWarning':
    'Highest Priority Reminder: Even if DNS resolves or is allowlisted, any traffic targeting RFC1918, host LAN, or cloud metadata IPs is unconditionally blocked by the IP-layer Internet-only firewall.',
  'dns.error.EMPTY_DOMAIN': 'Please enter a domain name.',
  'dns.error.URL_OR_PATH_NOT_ALLOWED':
    'Domain name only: URL schemes (https://), ports (:443), paths (/path), and queries are rejected.',
  'dns.error.WILDCARD_NOT_ALLOWED':
    'Wildcards (*) are not accepted; use the include_subdomains toggle instead.',
  'dns.error.INVALID_LABEL':
    'Invalid DNS label format; must contain at least two valid DNS labels.',

  // Admin Audit (§14.2, §18.1)
  'admin.audit.title': 'Operations & Security Audit Log',
  'admin.audit.subtitle':
    'Read-only, sanitized history of configuration and authorization changes (append-only). No delete button is provided.',
  'admin.audit.filter.resource': 'Filter by Resource Type',
  'admin.audit.filter.search': 'Search Request ID / Actor / Action',
  'admin.audit.col.time': 'Occurred At (UTC)',
  'admin.audit.col.actor': 'Actor / Role',
  'admin.audit.col.action': 'Action / Resource',
  'admin.audit.col.trace': 'Request ID / Operation ID',
  'admin.audit.col.result': 'Result & Sanitized Diff',

  // Member Portal (§18.4)
  'common.none': 'None',
  'member.service.loading': 'Loading service status...',
  'member.service.normalSpeed': 'Normal speed',
  'member.devices.authorizedCount': 'Authorized devices: {used}',
  'member.service.state.pending_payment': 'Awaiting payment',
  'member.service.state.confirming': 'Confirmation in progress',
  'member.service.state.active': 'Active',
  'member.service.state.cancel_at_period_end': 'Active (ends at period end)',
  'member.service.state.grace': 'Grace period',
  'member.service.state.past_due': 'Payment overdue',
  'member.service.state.expired': 'Expired',
  'member.service.state.suspended': 'Suspended',
  'member.service.state.closed': 'Account closed',
  'member.service.state.unknown': 'Status unconfirmed',
  'member.service.usable': 'Your service currently includes exit access.',
  'member.service.unusable': 'Your service does not include exit access right now.',
  'member.service.reason.pending_payment':
    'Payment has not been confirmed; service is not yet available.',
  'member.service.reason.active': 'Your service is active.',
  'member.service.reason.cancel_at_period_end':
    'Cancellation is scheduled for period end; service continues until {end}.',
  'member.service.reason.grace':
    'Renewal is pending; the grace deadline is {graceUntil}. Your service runs until {end}.',
  'member.service.reason.past_due': 'Payment is overdue and service is unavailable.',
  'member.service.reason.expiredWithoutDates':
    'Your service is not active, so exit access is unavailable.',
  'member.service.reason.cancel_at_period_endWithoutDates':
    'Cancellation is scheduled for the end of the period; your service stays active until then.',
  'member.service.reason.graceWithoutDates':
    'Renewal is pending; service remains available during the grace period.',
  'member.service.reason.expired':
    'Your service period ended at {end}; exit access is no longer available.',
  'member.service.reason.suspended':
    'An administrator has suspended your service; payment or renewal does not lift the suspension.',
  'member.service.reason.closed': 'Your account is closed and service is unavailable.',
  'member.service.reason.unknown':
    'We could not confirm your service status. Reload or contact support.',
  'member.service.nextUnavailable':
    'The next step cannot be shown. Reload the page or contact support.',
  'member.service.nextLabel': 'Next step',
  'member.service.next.complete_payment':
    'Go to Billing & Subscription to complete payment.',
  'member.service.next.wait_for_payment_confirmation':
    'Wait for payment confirmation; exit access is unavailable until confirmed.',
  'member.service.next.install_app': 'Go to Getting Started to install the app.',
  'member.service.next.register_device':
    'Go to My Devices to check device authorization.',
  'member.service.next.free_device_slot': 'Go to My Devices to free a device slot.',
  'member.service.next.renew_subscription':
    'Go to Billing & Subscription to renew service.',
  'member.service.next.contact_support': 'Contact support.',
  'member.service.title': 'My Service',
  'member.service.stateLabel': 'Current Service Status',
  'member.service.reasonLabel': 'Status Reason & Details',
  'member.service.planLabel': 'Current Plan',
  'member.service.effectiveEndLabel': 'Service Ends',
  'member.service.paidThroughLabel': 'Paid Through',
  'member.service.nextResetLabel': 'Next Fair-Use Reset',
  'member.service.fupThrottledWithoutDate':
    'High usage this period: speed has been adjusted under the Fair Use Policy.',
  'member.service.fupThrottledBanner':
    'High usage this period: speed has been adjusted under the Fair Use Policy; next reset is {resetAt}',
  'member.service.fupOverrideBanner':
    'An administrator has temporarily adjusted your speed; it will be recalculated at {resetAt}.',
  'member.service.fupOverrideWithoutDate':
    'An administrator has temporarily adjusted your speed.',
  'member.service.fupAdjustedBanner':
    'Your speed is currently adjusted; it will be recalculated at {resetAt}.',
  'member.service.fupAdjustedWithoutDate': 'Your speed is currently adjusted.',
  'member.service.fupApplying':
    'Your speed setting is still being applied; some exit nodes may not have it yet.',
  'member.service.fupOverrideLabel': 'Temporarily adjusted by an administrator',
  'member.service.fupAdjustedLabel': 'Speed adjusted',

  'member.gettingStarted.title': 'Getting Started & Setup Guide',
  'member.gettingStarted.subtitle':
    'Freedom VPN uses the official NetBird app with our server address and your account sign-in. There are no keys to copy by hand.',
  'member.gettingStarted.mgmtUrlLabel': 'Server Address (Management URL)',
  'member.gettingStarted.copyUrlBtn': 'Copy Server Address',
  'member.gettingStarted.osSelectLabel': 'Select Your Operating System',
  'member.gettingStarted.step1':
    '1. Download and install the official NetBird app for your OS.',
  'member.gettingStarted.step2':
    '2. Open the app settings and set "Management URL" to the server address above.',
  'member.gettingStarted.step3':
    '3. Sign in with SSO using the same account as this portal to register and authorize your device.',
  'member.gettingStarted.step4':
    '4. Open the Exit Node selector in the app and manually select your desired exit region.',
  'member.gettingStarted.killSwitchWarningTitle':
    'Important Limitation: No Complete Always-On / Kill-Switch Mode',
  'member.gettingStarted.killSwitchWarningBody':
    'The official NetBird client does not provide a complete OS-level always-on / kill-switch mode. Server-side isolation protects traffic inside the VPN tunnel, but if the VPN tunnel disconnects or switches networks, your device may send traffic directly over your local ISP or Wi-Fi.',
  'member.gettingStarted.androidPrivateDnsWarning':
    'Android note: the Android "Private DNS" setting bypasses the VPN DNS settings. Go to "Settings → Network & internet → Private DNS" and set it to "Off" so web protection works.',
  'member.gettingStarted.loading': 'Loading setup instructions…',

  'member.exits.title': 'Available Exit Nodes',
  'member.exits.manualSelectionNotice':
    'Important: you choose an exit by hand in the NetBird app on your device. This page shows the exits your plan includes and whether they are available, but it cannot switch your app for you, and the list order does not rank exits by speed.',
  'member.exits.col.name': 'Exit Name',
  'member.exits.col.region': 'Region',
  'member.exits.col.status': 'Availability Status',
  'member.exits.col.notes': 'Notes',
  'member.exits.availability.available': 'Available',
  'member.exits.availability.temporarily_unavailable': 'Temporarily unavailable',

  'member.devices.title': 'My Devices',
  'member.devices.quotaSummary': 'Authorized Device Quota: {used} / {limit} devices',
  'member.devices.quotaHelp':
    'If you reach your device limit, you can revoke an old or lost device here and connect your new device once the revocation is done. You can only view and revoke your own devices.',
  'member.devices.col.name': 'Device Name / Platform',
  'member.devices.col.overlayIp': 'Device ID',
  'member.devices.col.status': 'Authorization Status',
  'member.devices.col.lastSeen': 'Last Activity / Authorized At',
  'member.devices.col.action': 'Action',
  'member.devices.revokeBtn': 'Revoke This Device',
  'member.devices.state.pending': 'Pending',
  'member.devices.state.authorized': 'Authorized',
  'member.devices.state.rejected_over_limit': 'Over device limit',
  'member.devices.state.revoked': 'Revoked',
  'member.devices.lastSeenAt': 'Last seen: {time}',
  'member.devices.authorizedAt': 'Authorized: {time}',
  'member.devices.loading': 'Loading devices…',

  'member.usage.title': 'Usage & Speed',
  'member.usage.honestyBanner':
    'About these numbers: this page shows your recorded VPN usage, not a live speed meter. It updates after the exit servers report usage, so it can lag a little behind.',
  'member.usage.asOfLabel': 'Updated: {asOf}',
  'member.usage.periodLabel': 'Accounting Period (UTC Calendar Month): {period}',
  'member.usage.totalLabel': 'Monthly Recorded Total (Upload + Download)',
  'member.usage.uploadLabel': 'Monthly Recorded Upload',
  'member.usage.downloadLabel': 'Monthly Recorded Download',
  'member.usage.speedStatusLabel': 'Current Speed Status & Fair-Use Tier',
  'member.usage.rateCapsLabel':
    'Current Per-Exit Combined Rate Cap: Down {down} / Up {up}',
  'member.usage.nextResetLabel': 'Next Reset Time: {resetAt}',
  'member.usage.gapWarningTitle': 'Usage Data Notice ({quality})',
  'member.usage.gapWarningBody':
    "This period's record is incomplete or partly estimated: {note} We only count usage we could confirm and never fill gaps with made-up numbers.",
  'member.usage.quality.gap': 'Incomplete',
  'member.usage.quality.estimated': 'Estimated',
  'member.usage.quality.reconciling': 'Being checked',
  'member.usage.quality.ok': 'Complete',
  'member.usage.loading': 'Loading usage…',
  'member.usage.daily.title': 'Daily Breakdown (UTC, {count} days)',
  'member.usage.daily.date': 'Date (UTC)',
  'member.usage.daily.upload': 'Upload',
  'member.usage.daily.download': 'Download',
  'member.usage.daily.total': 'Total',
  'member.usage.daily.quality': 'Data',

  'member.billing.title': 'Billing & Subscription',
  'member.billing.noCardNotice':
    "Security promise: Freedom VPN never asks for card numbers on its own pages. Payment and subscription changes both happen on the payment provider's secure pages.",
  'member.billing.checkoutBtn': 'Continue to Secure Checkout',
  'member.billing.portalBtn': 'Manage Billing with the Payment Provider',
  'member.billing.redirectReady': 'Your payment provider page is ready:',
  'member.billing.returnPendingBadge': 'Verifying',
  'member.billing.returnPendingBody':
    'You are back from the payment page, and your payment is being verified. Your service starts once the payment provider confirms the payment to us, not when your browser returns here, so this can take a moment.',
  'member.billing.loading': 'Loading billing status…',

  'member.dns.title': 'Web Protection Information',
  'member.dns.scopeTitle': 'What Web Protection Covers: Known Bad Domains Only',
  'member.dns.scopeBody':
    'Freedom VPN blocks known malware, phishing, and admin-blocked domains at the DNS resolution layer using controlled resolvers. We never perform TLS man-in-the-middle (MITM) decryption, and we do not inspect HTTPS page contents, downloaded files, or URL paths (/path).',
  'member.dns.limitationsTitle':
    'When Protection Does Not Apply: Private DNS & Encrypted DNS',
  'member.dns.limitationsBody':
    'If Android "Private DNS" is on, or your browser or an app uses its own encrypted DNS (DoH / DoT) or connects straight to an IP address, its lookups skip our DNS servers and web protection does not apply. After a rule change, existing system or browser caches and open connections may keep the old result until the cache expires or the app restarts.',
  'member.dns.falsePositiveTitle': 'Reporting False Positives',
  'member.dns.falsePositiveBody':
    'If a legitimate domain is mistakenly blocked, please send the domain name (never send full URLs with private paths) to our operator team at support@example.com for allowlist review.',

  // Wave 3 Live Control Plane Additions
  'member.service.closedBanner':
    'Your account is closed. All your device authorizations have been revoked, and billing records are kept as our records policy requires.',
  'admin.nodeDetail.pubActions.unpublishBtn': 'Set Unpublished (Unpublish)',
  'admin.nodeDetail.retireSectionTitle': 'Retire Node from Service (DELETE)',
  'admin.nodeDetail.retireNote':
    'Retiring revokes certificates, withdraws routes, and marks the node retired; any in-flight update batch target transitions to cancelled.',
  'admin.nodeDetail.retireReasonLabel': 'Retirement Reason',
  'admin.nodeDetail.retireBtn': 'Retire Node',
  'admin.nodeDetail.editForm.clearCapacity': 'Clear Node Capacity Cap (clear_capacity)',
  'admin.enrollment.form.delivery': 'Delivery Mode (delivery)',
  'admin.enrollment.form.deliveryInstaller':
    'Installer Script (installer — default 15m TTL)',
  'admin.enrollment.form.deliveryPreinstalled':
    'Pre-installed Appliance (preinstalled — default 7d TTL)',
  'admin.enrollment.form.reinstallNodeId':
    'Reinstall Existing Node ID (optional node_id, issues new incarnation)',
  'admin.updates.registerReleaseTitle': 'Register Signed Release',
  'admin.updates.registerReleaseBtn': 'Register Release',
  'admin.updates.needsAttentionBadge': 'Needs Attention (needs_attention)',
  'admin.updates.unconfirmedBadge': 'Unconfirmed (unconfirmed)',
  'admin.updates.noBatchSelected':
    'No update batch is currently active or selected. Select a target release above and click "Update All Nodes" to start a batch.',
  'admin.memberDetail.patchSection':
    'Edit Member Device Limit Override & Notes (PATCH /admin/members/{id}, If-Match)',
  'admin.memberDetail.deviceLimitOverrideLabel':
    'Member Device Limit Override (device_limit_override, 1–20)',
  'admin.memberDetail.clearDeviceLimitOverride':
    'Clear Device Limit Override (Revert to Plan Default)',
  'admin.memberDetail.notesLabel': 'Operator Internal Notes (notes)',
  'admin.memberDetail.savePatchBtn': 'Save Member Settings (If-Match)',
  'admin.fup.overridesTitle': 'Per-Member Temporary Fair-Use Overrides',
  'admin.fup.addOverrideBtn': '+ Add Temporary Override',
  'admin.fup.planSectionTitle': 'Create a plan revision (test only)',
  'admin.fup.createPlanBtn': 'Create plan revision',
  'admin.policies.listTitle': 'Registered Policy Revisions & Activation',
  'admin.policies.activateBtn': 'Preview Diff & Activate',
  'admin.policies.confirmDialogTitle': 'Confirm Policy Revision Activation & Diff',
  'admin.policies.confirmActivateBtn': 'Confirm & Activate (Send If-Match)',
  'admin.policies.cancelActivateBtn': 'Cancel',
  'admin.dns.otherSchemasTitle':
    'Create a DNS profile, threat feed or release support revision',
  'common.pagination.prev': '← Previous Page',
  'common.pagination.next': 'Next Page →',
  'member.devices.addGuide':
    'How to add a device: install the official NetBird app on the new device and sign in with this account. The device appears here once it is authorized, which can take a moment.',
  'admin.nodeDetail.pubActions.retireBtn': 'Retire Node',
  'admin.memberDetail.deviceLimitLabel': 'Display Name (display_name)',
  'admin.memberDetail.clearDeviceLimit': 'Member Group IDs (comma-separated)',
  'admin.fup.overrideMemberId': 'Member ID (member_id)',
  'admin.fup.overrideValidUntil': 'Valid Until (valid_until, UTC)',
  'admin.policies.schemaSelectLabel': 'Select Policy Schema Type',
  'admin.policies.createRevisionTitle': 'Create Policy Revision',
  'admin.updates.manifestUrlLabel': 'Manifest URL (Trusted Release Store)',
  'admin.updates.manifestJsonLabel': 'Signed Manifest Envelope JSON',

  // Follow-up 7: Member Groups Admin (D-057), Node Checks & Threat Feed Status (D-058)
  'admin.groups.title': 'Member & Exit Groups Management',
  'admin.groups.subtitle':
    'Manage logical member and exit groups (MemberGroup) and attached exit counts. Member-facing views never expose internal group IDs.',
  'admin.groups.col.code': 'Group Code (code)',
  'admin.groups.col.name': 'Display Name (name)',
  'admin.groups.col.groupId': 'Group ID (group_id)',
  'admin.groups.col.exitCount': 'Attached Exits (exit_count)',
  'admin.groups.empty': 'No member groups found',
  'admin.groups.createTitle': 'Create Member Group (POST /api/v1/admin/groups)',
  'admin.groups.codeLabel':
    'Group Code (code, lowercase alphanumeric + hyphens, 2–64 chars)',
  'admin.groups.nameLabel': 'Group Name (name, 1–120 chars)',
  'admin.groups.createBtn': 'Create Group',
  'admin.groups.conflictError':
    'Duplicate group code or name (409 STATE_CONFLICT): please choose a unique code and name.',
  'admin.groups.validationCodeError':
    'Invalid group code (422 /code): must be 2–64 lowercase alphanumeric characters or hyphens.',
  'admin.groups.validationNameError':
    'Invalid group name (422 /name): must be 1–120 non-empty characters.',

  'admin.nodeDetail.attachedGroups.title': 'Exit Attached Groups',
  'admin.nodeDetail.attachedGroups.none': 'No groups attached',
  'admin.nodeDetail.attachedGroups.selectLabel':
    'Select attached groups to replace with publication intent (PUT /publication group_ids, requires If-Match ETag)',
  'admin.nodeDetail.attachedGroups.simulateConflictBtn':
    'Simulate Concurrent Publication / Group Conflict (Trigger PUT /publication 412)',

  'admin.nodeDetail.checks.title': 'Node Local Safety & Health Checks',
  'admin.nodeDetail.checks.col.name': 'Check Name (name)',
  'admin.nodeDetail.checks.col.status': 'Status (status)',
  'admin.nodeDetail.checks.col.errorCode': 'Error Code (error_code)',
  'admin.nodeDetail.checks.col.detail': 'Diagnostic Detail (detail, ≤500 chars)',
  'admin.nodeDetail.checks.col.observedAt': 'Observed At (observed_at)',
  'admin.nodeDetail.checks.empty': 'No node checks reported yet',
  'admin.nodeDetail.servingRead.title': 'Retained verification result',
  'admin.nodeDetail.servingRead.note':
    'This result describes a check at the recorded time. It does not indicate whether the node can forward traffic now.',
  'admin.nodeDetail.servingRead.absent':
    'This server does not provide retained verification results.',
  'admin.nodeDetail.servingRead.null':
    'No verification result is available in this node report.',
  'admin.nodeDetail.servingRead.readAt': 'Read time',
  'admin.nodeDetail.servingRead.source': 'Check stage',
  'admin.nodeDetail.servingRead.apply': 'Configuration apply',
  'admin.nodeDetail.servingRead.live': 'Runtime check',
  'admin.nodeDetail.servingRead.generation': 'Generation checked',
  'admin.nodeDetail.servingRead.result': 'Result at read time',
  'admin.nodeDetail.servingRead.verified': 'Verified',
  'admin.nodeDetail.servingRead.rejected': 'Rejected',
  'admin.nodeDetail.servingRead.diagnostic': 'Diagnostic detail',

  'admin.dns.threatFeedStatus.title': 'Threat Feed Refresh & Last-Good Status',
  'admin.dns.threatFeedStatus.bootstrapEmpty':
    'Bootstrap empty (initial fetch not yet completed, last_result=never)',
  'admin.dns.threatFeedStatus.lastGood':
    'Healthy: serving verified last-good content (last_good / last_result=success)',
  'admin.dns.threatFeedStatus.failingRetainingLastGood':
    'Refresh failing: retaining and serving verified last-good content (failing — retaining last_good)',
  'admin.dns.threatFeedStatus.failingNoLastGood':
    'Refresh failing and no verified last-good content is available (failing — no last_good available)',
  'admin.dns.threatFeedStatus.col.feedCode': 'Feed Definition (code / name)',
  'admin.dns.threatFeedStatus.col.state': 'Refresh Status',
  'admin.dns.threatFeedStatus.col.approvedSha256':
    'Approved SHA-256 (approved_content_sha256)',
  'admin.dns.threatFeedStatus.col.lastGoodSha256':
    'Last-Good SHA-256 / Rules / Age (last_good)',
  'admin.dns.threatFeedStatus.col.failures':
    'Consecutive Failures / Last Error (consecutive_failures / last_error)',
  'admin.dns.threatFeedStatus.col.schedule':
    'Last Attempt / Next Due (last_attempt_at / next_due_at)',

  'admin.dns.threatFeedForm.updateIntervalLabel':
    'Feed Refresh Interval Seconds (update_interval_seconds, default 21600, bounds 300–604800)',
  'admin.dns.threatFeedForm.intervalOutOfRange':
    'Refresh interval (update_interval_seconds) out of contract bounds: must be between 300 and 604800 seconds.',
  'admin.dns.threatFeedForm.bypassClientCheckLabel':
    'Bypass client-side bounds check to test server 422 field validation (Send raw value to server)',

  // Follow-up 8: Typed DNS Policy Evidence (D-056) & Rolled-Back Candidate Health (D-062)
  'admin.nodeDetail.dnsEvidence.title': 'Node-Reported DNS Policy Evidence',
  'admin.nodeDetail.dnsEvidence.disclaimer':
    'Note: These values are reported by the node and are never central proof of apply.',
  'admin.nodeDetail.dnsEvidence.notReported': 'Not yet reported',
  'admin.nodeDetail.dnsEvidence.documentId': 'Resolver Document ID (document_id)',
  'admin.nodeDetail.dnsEvidence.contentSha256':
    'Document Content SHA-256 (content_sha256)',
  'admin.nodeDetail.dnsEvidence.generation': 'DNS Policy Generation (generation)',
  'admin.nodeDetail.dnsEvidence.outcome': 'Apply Outcome (outcome)',
  'admin.nodeDetail.dnsEvidence.appliedAt': 'Applied At (applied_at)',
  'admin.nodeDetail.dnsEvidence.errorCode': 'Error Code (error_code)',
  'admin.nodeDetail.dnsEvidence.feedsTitle': 'Node-Reported Feed Summary (feeds)',
  'admin.nodeDetail.dnsEvidence.feedsEmpty': 'No attached threat feeds (0 feeds)',

  'admin.updates.rollbackHealth.sectionTitle':
    'Rolled-Back Target Release Health Comparison',
  'admin.updates.rollbackHealth.restoredTitle': 'Restored Release Health Checks (health)',
  'admin.updates.rollbackHealth.restoredReleaseLabel':
    'Restored Release (current_release_id):',
  'admin.updates.rollbackHealth.candidateTitle':
    'Failed Candidate Release Health Checks (candidate_health)',
  'admin.updates.rollbackHealth.candidateReleaseLabel':
    'Failed Candidate Release (previous_release_id):',
  'admin.updates.rollbackHealth.candidateNullNotice':
    'Candidate health checks not reported (candidate_health: null — rolled back before candidate health check ran)',
  'admin.updates.rollbackHealth.restoredNullNotice':
    'Restored release health checks not reported (health: null)',
  'admin.updates.rollbackHealth.noReceiptEvidenceTitle':
    'Target Update Receipt & Health Evidence',
  'admin.updates.rollbackHealth.noReceiptEvidenceNotice':
    'No current update receipt evidence reported (previous_release_id / health / candidate_health = null)',

  // Follow-up 11: Operator Fleet Configuration Settings (D-065, §16.3)
  'nav.admin.settings': 'Fleet Settings',
  'admin.settings.title': 'Fleet Configuration & Offline Lease Ceiling',
  'admin.settings.subtitle':
    'Configure the maximum offline serving-lease duration (max_offline_lease_seconds) used by central when issuing or renewing node leases.',
  'admin.settings.currentCardTitle':
    'Current Fleet Configuration (GET /api/v1/admin/fleet-config)',
  'admin.settings.currentSecondsLabel':
    'Current Offline Lease Maximum (max_offline_lease_seconds)',
  'admin.settings.defaultSecondsLabel':
    'Recommended Default & Ceiling (default_max_offline_lease_seconds)',
  'admin.settings.updatedAtLabel': 'Last Updated (updated_at)',
  'admin.settings.resourceVersionLabel': 'Resource Version / ETag (resource_version)',
  'admin.settings.semanticsTitle': 'Lease Issuance Semantics & Ceiling',
  'admin.settings.semanticsNewLeasesOnly':
    'This value applies only to serving leases issued or renewed after the change.',
  'admin.settings.semanticsExistingLeases':
    'Already issued leases keep their existing value until renewal (no retroactive shortening or extension; the monotonic replay rule is unchanged).',
  'admin.settings.semanticsCeilingNote':
    '86400 seconds (24 hours) is the ceiling, not a recommendation.',
  'admin.settings.sub900Warning':
    'Warning: Values below 900 seconds (15 minutes) significantly shorten offline survival grace during control-plane outages; the 60 s floor exists for lab and fault-injection tests. Nothing allowed by the API is blocked.',
  'admin.settings.formTitle':
    'Update Offline Lease Maximum (PUT /api/v1/admin/fleet-config)',
  'admin.settings.leaseSecondsInputLabel':
    'New Offline Lease Maximum Seconds (max_offline_lease_seconds, API range 60–86400 s)',
  'admin.settings.reasonInputLabel':
    'Change Reason (reason, mandatory 1–500 chars, recorded in audit log)',
  'admin.settings.reasonPlaceholder': 'e.g. Shorten new leases for a lab test.',
  'admin.settings.submitBtn':
    'Save Fleet Configuration (Send If-Match & Idempotency-Key)',
  'admin.settings.savedBanner':
    'Fleet configuration updated (HTTP 200 OK): max_offline_lease_seconds = {seconds} s (resource_version {version}).',
  'admin.settings.auditLinkText':
    'View fleet_config.update event with before/after values in Audit Events →',
  'admin.settings.conflictBanner':
    'Someone else changed this; reload (current_resource_version: {version}).',
  'admin.settings.conflictReloadBtn': 'Reload Latest Configuration',
  'admin.settings.fieldErrorSeconds':
    'Field validation failed (422 VALIDATION_FAILED — max_offline_lease_seconds): value must be an integer between 60 and 86400 seconds.',
  'admin.settings.fieldErrorReason':
    'Field validation failed (422 VALIDATION_FAILED — reason): reason is mandatory and must be 1 to 500 characters.',
  'admin.settings.fieldErrorGeneric':
    'Field validation failed (422 VALIDATION_FAILED): check max_offline_lease_seconds (60–86400) and mandatory reason (1–500 chars).',

  // Follow-up 14: Provisional Lease Waiting Copy (D-067, D-071) & Identity Conflict (D-072)
  'admin.nodeDetail.provisionalLease.waitingCopy':
    'Waiting for member grants; the node renews automatically (within 60 s)',
  'admin.nodeDetail.provisionalLease.waitingStatus': 'waiting',
  'admin.nodeDetail.leaseExpired.failureCopy':
    'Node serving lease has expired; member forwarding has stopped.',
  'admin.nodeDetail.identityConflict.none': 'No identity conflict',
  'admin.nodeDetail.identityConflict.frozenBadge': 'Identity mapping frozen',
  'admin.nodeDetail.identityConflict.countLabel':
    'Conflict count (conflict_count): {count}',
  'admin.nodeDetail.identityConflict.lastAtLabel':
    'Last conflict at (last_conflict_at): {time}',
  'admin.nodeDetail.identityConflict.resolutionText':
    'Revoke this node and enrol it again; there is no automatic unfreeze',

  // Revision 12: D-076, D-077, D-081, SECOPS-19
  'member.devices.status.pendingWaiting': 'Waiting for authorization',
  'member.devices.status.authorizationUnconfirmedBadge':
    'Needs operator re-authorization',
  'member.devices.status.authorizationUnconfirmedNote':
    'An operator must re-authorize this device after a service restore. You cannot clear this state yourself; contact support.',
  'nav.admin.devices': 'Member devices',
  'admin.devices.title': 'Member devices',
  'admin.devices.subtitle':
    'Review device status and re-authorize devices awaiting confirmation after a service restore.',
  'admin.devices.filter.authorizationUnconfirmed': 'Restore authorization',
  'admin.devices.filter.unconfirmedAll': 'All',
  'admin.devices.filter.unconfirmedTrue': 'Needs re-authorization',
  'admin.devices.filter.unconfirmedFalse': 'No confirmation pending',
  'admin.devices.filter.status': 'Device status',
  'admin.devices.filter.memberId': 'Member ID',
  'admin.devices.filter.apply': 'Apply member filter',
  'admin.devices.filter.clearFilters': 'Clear filters',
  'admin.devices.col.member': 'Member',
  'admin.devices.col.device': 'Device name / ID / platform',
  'admin.devices.col.status': 'Authorization status',
  'admin.devices.col.unconfirmedSince': 'Unconfirmed since',
  'admin.devices.col.actions': 'Actions',
  'admin.devices.reauthorizeBtn': 'Re-authorize',
  'admin.devices.confirmDialog.title': 'Confirm re-authorization',
  'admin.devices.confirmDialog.description':
    'Re-authorize {deviceName} ({deviceId}) for member {memberId}? The device remains pending until its authorization has been confirmed.',
  'admin.devices.confirmDialog.confirmBtn': 'Confirm re-authorization',
  'admin.devices.confirmDialog.cancelBtn': 'Cancel',
  'admin.devices.operationReceiptLabel':
    'Re-authorization accepted; this receipt does not confirm device authorization.',
  'admin.devices.readbackPending': 'Waiting for device authorization to be confirmed.',
  'admin.devices.readbackConfirmed':
    'Device authorization confirmed; no confirmation is pending.',
  'admin.devices.empty': 'No devices match the current filters.',
  'admin.devices.loading': 'Loading devices…',
  'admin.devices.loadFailed': 'Devices could not be loaded. See the error above.',
  'admin.memberDetail.viewMemberDevicesLink': 'Manage this member’s devices',
  'admin.memberDetail.viewUnconfirmedDevicesLink':
    'View all devices needing re-authorization',
  'admin.nodeDetail.usageOutbox.title': 'Usage outbox',
  'admin.nodeDetail.usageOutbox.informationalNote':
    'Local usage queue from the node’s latest report. These values do not determine node safety or serviceability.',
  'admin.nodeDetail.usageOutbox.absent': 'Not projected by this server',
  'admin.nodeDetail.usageOutbox.null': 'No report yet',
  'admin.nodeDetail.usageOutbox.unackedLabel': 'Unacked events / bytes',
  'admin.nodeDetail.usageOutbox.ackedThroughLabel':
    'Acked-through / last durable sequence',
  'admin.nodeDetail.usageOutbox.oldestUnackedAgeLabel':
    'Oldest unacked age at observation',
  'admin.nodeDetail.usageOutbox.archiveBytesLabel': 'Archive bytes',
  'admin.nodeDetail.usageOutbox.observedAtLabel': 'Observed at',
  'errorBoundary.body':
    'Try again. If it keeps happening, reload the page or contact support.',
  'errorBoundary.details': 'Technical details',
  'app.nav.primary': 'Primary navigation',
  'admin.overview.loading': 'Loading the overview…',
  'admin.nodeDetail.loading': 'Loading this node…',
  'admin.memberDetail.loading': 'Loading this member…',
  'admin.enrollment.detail.loading': 'Loading this enrollment…',
  'admin.updates.loading': 'Loading releases and the update batch…',
  'admin.fup.loading': 'Loading the fair-use policy…',
  'admin.dns.loading': 'Loading the DNS policy…',
  'admin.policies.activationReasonLabel': 'Activation reason',
  'admin.policies.col.definition': 'Definition / schema',
  'admin.policies.col.active': 'Active revision / generation',
  'admin.policies.col.revisions': 'Revisions',
  'admin.policies.col.action': 'Action',
  'admin.policies.reasonLabel': 'Reason',
  'admin.enrollment.form.reinstallNodeIdPlaceholder':
    'Optional: node ID of an existing node you are reinstalling',
  'admin.enrollment.detail.plannedName': 'Planned name',
  'admin.enrollment.detail.plannedRegion': 'Planned region',
  'admin.enrollment.detail.expiresAt': 'Expires (UTC)',
  'admin.enrollment.detail.secretAvailable': 'Secret still viewable',
  'admin.dns.rules.col.domain': 'Domain',
  'admin.dns.rules.col.action': 'Action',
  'admin.dns.rules.col.includeSubdomains': 'Includes subdomains',
  'admin.dns.rules.col.reason': 'Reason',
  'admin.updates.expectedGenerationLabel': 'Expected fleet generation',
  'admin.updates.batchLookupLabel': 'Look up an update batch by ID',
  'admin.updates.batchLookupPlaceholder': 'Update batch ID',
  'admin.updates.loadBatchBtn': 'Load batch',
  'admin.updates.registeredRelease': 'Registered release:',
  'admin.fup.col.tier': 'Tier',
  'admin.fup.col.name': 'Name (zh-TW / en)',
  'admin.fup.col.threshold': 'Threshold (bytes)',
  'admin.fup.col.down': 'Download (bps)',
  'admin.fup.col.up': 'Upload (bps)',
  'admin.fup.col.priority': 'Priority',
  'admin.fup.col.action': 'Action',
  'admin.fup.overrideMemberIdPlaceholder': 'Member ID',
  'admin.fup.overrideCol.member': 'Member ID',
  'admin.fup.overrideCol.rates': 'Download / upload (bps)',
  'admin.fup.overrideCol.validUntil': 'Valid until (UTC)',
  'admin.fup.planCodeLabel': 'Plan code',
  'admin.fup.planDeviceLimitLabel': 'Device limit',
  'admin.fup.planPriceLabel': 'Price in minor units, such as cents (test only)',
  'admin.fup.planCurrencyLabel': 'Currency',
  'admin.memberDetail.grants.col.id': 'Grant ID',
  'admin.memberDetail.grants.col.source': 'Source',
  'admin.memberDetail.grants.col.reason': 'Reason',
  'admin.memberDetail.grants.col.window': 'Valid period',
  'admin.nodes.filter.searchPlaceholder': 'Name, region or node ID',
  'common.pagination.position': 'Page cursor: {cursor}',
  'common.pagination.firstPage': 'first page',
  'common.unknown': 'Unknown',
  'common.yes': 'Yes',
  'common.no': 'No',
  'admin.audit.requestRef': 'Request {id}',
  'admin.audit.operationRef': 'Operation {id}',
  'admin.dns.resolverRevisions': 'Applied revision {applied} · last good {lastGood}',
  'admin.dns.feed.ruleCount': 'Rules: {count}',
  'admin.dns.feed.age': 'Age: {age}',
  'admin.dns.feed.failures': 'Consecutive failures: {count}',
  'admin.dns.feed.lastAttempt': 'Last attempt: {at}',
  'admin.dns.feed.nextDue': 'Next attempt: {at}',
  'admin.dns.previewDetail': 'Normalized query: {query} · matched: {source}',
  'admin.dns.rulesTitle': 'Active and draft rules ({count})',
  'admin.updates.releaseOption': '{version} (sequence {sequence} · {arch})',
  'admin.updates.resultPending': 'pending',
  'admin.updates.targetSummary': 'Node {node} · generation {generation} · state',
  'admin.updates.healthLabel': 'Health:',
  'admin.updates.policyRefsNone': 'None (0)',
  'admin.fup.activeRevision': 'Active revision {revision} (generation {generation})',
  'admin.groups.namePlaceholder': 'Asia Premium Exits',
  'admin.memberDetail.authorizedDevices': 'Authorized devices: {count} / {limit}',
  'admin.members.fupAdjusted': 'Adjusted',
  'admin.members.fupNormal': 'Normal',
  'admin.members.paidThrough': 'Paid through: {date}',
  'admin.members.suspendedFlag': 'Suspended: {value}',
  'admin.nodeDetail.savedPendingGenerations':
    'desired generation {desired} / applied generation {applied}',
  'admin.nodeDetail.peerRef': 'peer {peer}',
  'admin.nodeDetail.releaseObserved': 'Current {current} / last good {lastGood}',
  'admin.nodeDetail.forwardingObserved': 'Forwarding: {value}',
  'admin.nodeDetail.capacityValue': 'Up {up} / down {down}',
  'admin.nodeDetail.safetyAndExit': 'Safety {safety} · exit IP {ip}',
  'admin.nodeDetail.updateSummary':
    'Batch {batch} · generation {generation} · state {state}',
  'admin.nodeDetail.feedEvidence': '{feed} ({rules} rules, sha256 {sha}…)',
  'admin.nodeDetail.checksLabel': 'Checks:',
  'admin.nodes.publicationDesired': 'Desired:',
  'admin.nodes.publicationObserved': 'Observed:',
  'admin.policies.confirmSummary':
    'Definition {code} ({type}) · ETag "{etag}" · active revision {active} → target revision #{target} ({targetId})',
  'admin.policies.currentRevisionTitle': 'Current active revision ({revision})',
  'admin.policies.targetRevisionTitle': 'Target revision (#{revision})',
  'admin.policies.resourceVersion': 'version {version}',
  'admin.policies.activeSummary': 'Active #{revision} (generation {generation})',
  'member.usage.exactBytes': '{bytes} bytes exactly',
};
