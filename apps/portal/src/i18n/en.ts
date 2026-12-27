/**
 * English (en) locale dictionary — secondary UI language.
 * Keys are strictly checked against `zhTW` at compile time and in unit tests.
 */

import type { TranslationKey } from './zh-TW';

export const en: Record<TranslationKey, string> = {
  // App Shell & Navigation
  'app.skipToMain': 'Skip to main content',
  'app.language.label': 'Language',
  'app.language.zhTW': '繁體中文（zh-TW）',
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
  'app.logout': 'Sign out',
  'app.logoutFailed': 'You are still signed in, because signing out did not finish.',
  'app.footer.securityNote':
    'This portal never stores payment card numbers or the keys that run the VPN service.',

  // Navigation items
  'nav.admin.heading': 'Admin Area',
  'nav.admin.overview': 'Overview',
  'nav.admin.nodes': 'Nodes',
  'nav.admin.groups': 'Member & Exit Groups',
  'nav.admin.addNode': 'Add a Node',
  'nav.admin.updates': 'Releases & Updates',
  'nav.admin.members': 'Members',
  'nav.admin.fup': 'Plans & Fair Use',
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
  'auth.anonymous.title': 'Sign in required',
  'auth.anonymous.description':
    'Sign in to your account to open the Member Area or the admin console. This release has only been tested with a simulated identity provider.',
  'auth.anonymous.loginBtn': 'Sign in',
  'auth.mfaRequired.title': 'Administrators need a second sign-in step',
  'auth.mfaRequired.description':
    'Your account is an administrator, but this sign-in did not use a second step, such as an authenticator app or a security key. Every administrator page needs one.',
  'auth.mfaRequired.verifyBtn': 'Sign in again with a second step',
  'auth.sessionExpired.title': 'Session expired',
  'auth.sessionExpired.description':
    'Your sign-in has expired. Sign in again to continue.',
  'auth.sessionExpired.reloginBtn': 'Sign in again',
  'auth.forbidden.title': 'Access denied',
  'auth.forbidden.description':
    'This page is for administrators, and you are signed in as a member. If your account is also an administrator, sign in again as an administrator.',
  'auth.forbidden.signInAsAdmin': 'Sign in as an administrator',
  'auth.forbidden.backToMember': 'Return to Member Area',
  'admin.loading': 'Loading administration…',
  'auth.loadingSession': 'Checking your sign-in…',
  'auth.sessionCheckFailed.title': "We couldn't check your sign-in",
  'auth.sessionCheckFailed.description':
    'You may still be signed in. Try again once the connection is back.',
  'common.retry': 'Retry',
  'errorBoundary.title': 'Something went wrong on this screen',
  'errorBoundary.reset': 'Try again',

  // Common Operation & Conflict UI (§14.8, §18.3)
  'op.savedPendingApply': 'Saved, waiting to apply',
  'op.acceptedPending':
    'Accepted. Waiting for the worker and the nodes to confirm; not done yet.',
  'op.completedApplied': 'Applied (confirmed via observed read-back)',
  'op.confirmedAt': 'Confirmed at {time}',
  'op.partiallySucceeded':
    'Partially succeeded (see step details and lease constraints below)',
  'op.failed': 'Apply failed',
  'op.superseded': 'Superseded by a newer operation',
  'op.routeWithdrawnDeviceUnconfirmed':
    'Central routes withdrawn; device revocation unconfirmed / bounded by lease',
  'api.error.title': 'Something went wrong',
  'api.error.codeLabel': 'Error code: {code}',
  'api.error.requestIdLabel': 'Reference: {requestId}',
  'api.error.retryAfterNotice':
    'The service is busy right now. Please try again in {seconds} seconds.',
  'api.error.detailsLabel': 'Technical details (for support)',
  'api.error.serverMessageLabel': 'Server message: {message}',
  'api.error.fieldPathLabel': 'Field: {field} ({reason})',
  'api.error.unreachable':
    "We couldn't reach the server. Check your internet connection and try again.",
  'api.error.unexpected':
    'This could not be completed. Try again, and if it keeps happening, ask for help and give the technical details below.',
  'api.error.browserMessageLabel': 'Browser message: {message}',
  'fieldError.line': '{field}: {reason}',
  'fieldError.tier': 'Tier {index}',
  'fieldError.tierField': '{field} (tier {index})',
  'fieldError.field.code': 'Code',
  'fieldError.field.name': 'Name',
  'fieldError.field.reason': 'Reason',
  'fieldError.field.actor': 'Operator',
  'fieldError.field.memberId': 'Member ID',
  'fieldError.field.memberGroups': 'Member groups',
  'fieldError.field.offlineLimit': 'Offline serving limit',
  'fieldError.field.updateInterval': 'Refresh interval',
  'fieldError.field.region': 'Region',
  'fieldError.field.publication': 'Publication setting',
  'fieldError.field.capacity': 'Capacity cap',
  'fieldError.field.effectiveAt': 'Effective time',
  'fieldError.field.minimumRate': 'Minimum guaranteed rate',
  'fieldError.field.tiers': 'Tiers',
  'fieldError.field.threshold': 'Threshold',
  'fieldError.field.rates': 'Speeds',
  'fieldError.field.downRate': 'Download speed',
  'fieldError.field.upRate': 'Upload speed',
  'fieldError.field.priority': 'Priority',
  'fieldError.field.validUntil': 'Valid until',
  'fieldError.field.period': 'Billing period',
  'fieldError.field.granularity': 'Time unit',
  'fieldError.field.startTime': 'Start time',
  'fieldError.field.endTime': 'End time',
  'fieldError.field.revision': 'Revision',
  'fieldError.field.mode': 'Mode',
  'fieldError.field.deviceLimit': 'Device limit',
  'fieldError.field.exitGroups': 'Exit groups',
  'fieldError.field.sourceUrl': 'Source address',
  'fieldError.field.price': 'Price',
  'fieldError.field.currency': 'Currency',
  'fieldError.field.provider': 'Provider',
  'fieldError.field.licenseName': 'License name',
  'fieldError.field.licenseUrl': 'License address',
  'fieldError.field.commercialUseBasis': 'Commercial use basis',
  'fieldError.field.attribution': 'Attribution',
  'fieldError.field.fileFormat': 'File format',
  'fieldError.field.categories': 'Categories',
  'fieldError.field.contentSha256': 'File SHA-256',
  'fieldError.field.maxSize': 'Largest download',
  'fieldError.field.validFrom': 'Valid from',
  'fieldError.field.servingReleases': 'Releases nodes may run',
  'fieldError.field.notes': 'Notes',
  'fieldError.field.approvedReleases': 'Releases approved for updates',
  'fieldError.field.revokedReleases': 'Revoked releases',
  'fieldError.field.nameZh': 'Chinese name',
  'fieldError.field.nameEn': 'English name',
  'fieldError.field.billingInterval': 'How often members pay',
  'fieldError.field.stripePrice': 'Stripe price ID',
  'fieldError.field.fairUsePolicy': 'Fair-use policy',
  'fieldError.field.dnsProfile': 'DNS profile',
  'fieldError.field.profileCode': 'Profile code',
  'fieldError.field.blockResponse': 'Answer for a blocked domain',
  'fieldError.field.blockedTtl': 'How long devices keep a blocked answer',
  'fieldError.field.other': 'One of the fields',
  'fieldError.reason.required': 'Required',
  'fieldError.reason.invalid': 'Not valid',
  'fieldError.reason.format': 'Not in the expected format',
  'fieldError.reason.enum': 'Not one of the allowed choices',
  'fieldError.reason.outOfRange': 'Outside the allowed range',
  'fieldError.reason.tooLong': 'Too long',
  'fieldError.reason.duplicate': 'Already in use',
  'fieldError.reason.notFound': 'Not found',
  'fieldError.reason.conflict': 'Conflicts with another setting',
  'fieldError.reason.order': 'In the wrong order',
  'fieldError.reason.httpsAddress': 'Must be a plain https address',
  'fieldError.reason.commercialBasis': 'Must say what allows commercial use',
  'fieldError.reason.servingEmpty': 'At least one release is needed',
  'fieldError.reason.publishFirst': 'Publish one first',
  'fieldError.reason.future': 'Must be later than now',
  'admin.fup.tierFieldAria': 'Tier {index}: {field}',
  'admin.fup.tierField.nameZh': 'Chinese name',
  'admin.fup.tierField.nameEn': 'English name',
  'admin.fup.tierField.down': 'Download speed',
  'admin.fup.tierField.up': 'Upload speed',
  'op.idLabel': 'Operation ID',
  'op.requestIdLabel': 'Request ID',
  'op.findInAuditLog': 'Find this change in the audit log',
  'op.generationsLabel': 'Target generation: {desired} / Observed generation: {observed}',
  'op.step.agent_policy': 'Node policy delivered and acknowledged',
  'op.step.netbird_route_readback': 'NetBird routes set and read back',
  'op.step.data_path_probe': 'Data path and isolation probe',
  'op.step.node_allowset_withdraw': 'Member access removed from nodes',
  'op.step.cert_and_peer_revoke': 'Machine certificate and NetBird peer revoked',
  'op.step.policy_outbox_sync': 'Member entitlement and node policy synced',
  'op.step.resolver_1_smoke_apply': 'Resolver #1 checked and switched',
  'op.step.resolver_2_smoke_apply': 'Resolver #2 checked and switched',
  'op.step.netbird_identity_cleanup': "Node's NetBird setup keys and peer removed",
  'op.step.netbird_setup': 'NetBird setup prepared for the node',
  'op.step.peer_readback': "Node's NetBird peer found and read back",
  'op.step.node_policy': 'Node applied its settings and reported ready',
  'op.step.netbird': 'NetBird access updated',
  'op.step.nodes': 'Exit nodes updated',
  'op.step.desired_state_compile': "Policy compiled into each node's settings",
  'op.step.dns_document': 'Resolver document built',
  'op.step.dns_feed_refresh': 'Threat feed downloaded and checked',
  'op.step.snapshot': 'Nodes to update chosen',
  'op.step.targets': 'Every chosen node finished its update',
  'op.step.attempts': 'Failed nodes tried again',
  'op.step.verify': 'Release signature and files checked',
  'op.step.fresh_observation': 'Node reported in after the restore',
  'op.step.provider': 'Payment provider created the checkout page',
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
    'This change could not be completed. Try again, and if it still fails, ask for help and give the reference below.',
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

  'conflict.dialog.title': 'Version conflict: Someone else changed this',
  'conflict.dialog.description':
    'This resource was modified by another admin or background process while you were editing. To prevent silently overwriting their changes, your save was rejected. Reload the latest resource state before re-applying changes.',
  'conflict.dialog.currentVersion': 'Current version on the server: {version}',
  'conflict.dialog.reloadBtn': 'Reload latest resource (do not overwrite)',

  // Admin Overview (§18.1)
  'admin.overview.subtitle':
    'Displays exit availability, control connectivity, isolation safety, update progress, and member entitlements separately; never uses a single green dot for overall health.',
  'admin.overview.asOf': 'Latest node report: {asOf}',
  'admin.overview.asOfNone': 'No node report yet',
  'admin.overview.card.availableExits': 'Serviceable exit nodes',
  'admin.overview.card.availableExitsDesc':
    'Passing identity, publication intent, provisioning, isolation safety, and supported release checks',
  'admin.overview.card.controlStatus': 'Node control connectivity',
  'admin.overview.card.controlBreakdown':
    'Online {online} / Stale {stale} / Offline {offline}',
  'admin.overview.card.safetyFailed': 'Isolation or safety check failed',
  'admin.overview.card.safetyFailedDesc': 'Nodes whose isolation check failed or expired',
  'admin.overview.card.enrollmentsPending': 'Pending enrollments or failed provisioning',
  'admin.overview.card.enrollmentsPendingDesc':
    'Nodes still enrolling or failing local setup',
  'admin.overview.card.updateAttention': 'Nodes needing update attention',
  'admin.overview.batchUnreadable':
    'The current update batch could not be loaded, so the number of nodes needing update attention is unknown.',
  'admin.overview.card.updateAttentionDesc':
    'Failed, rolled back, or waiting for an offline node to catch up',
  'admin.overview.card.members': 'Active members',
  'admin.overview.card.membersBreakdown':
    'Active {active} (slowed {throttled}) / Suspended or expired {inactive}',
  'admin.overview.link.goNodes': 'View nodes list',
  'admin.overview.link.goUpdates': 'View fleet updates',
  'admin.overview.link.goFailedUpdates': 'View nodes whose update failed',
  'admin.overview.link.goRolledBackUpdates': 'View nodes whose update was rolled back',
  'admin.overview.link.goWaitingUpdates': 'View nodes waiting to come online',
  'admin.overview.link.goMembers': 'View members',
  'admin.overview.link.goSuspended': 'View suspended members',
  'admin.overview.link.goExpired': 'View expired members',
  'admin.overview.link.goOffline': 'View offline nodes',
  'admin.overview.link.goLate': 'View nodes that report late',
  'admin.overview.link.goSafetyNodes': 'View nodes with a failed or expired check',
  'admin.overview.link.goSetupNodes': 'View nodes not yet set up',
  'admin.overview.nodesCutShort':
    'Node counts cover the first {count} nodes only. The nodes list shows every node.',
  'admin.overview.membersCutShort':
    'Member counts cover the first {count} members only. The members list shows every member.',
  'admin.overview.firstExit.title': 'Members have no exit yet',
  'admin.overview.firstExit.intro':
    'No node is published, so members have no exit to choose in the app. These steps add the first one.',
  'admin.overview.firstExit.stepsLabel': 'Steps to the first exit',
  'admin.overview.firstExit.step.enroll':
    'Add a node enrollment. Its page shows a one-time code once, with the steps to install the node with it.',
  'admin.overview.firstExit.step.join':
    'Start the node with the code. It joins control by itself, and the nodes list shows it while it sets up.',
  'admin.overview.firstExit.step.publish':
    'When its checks pass, give it the name and region members see, pick its member groups and publish it.',
  'admin.overview.firstExit.done': 'Done',
  'admin.overview.firstExit.notYet': 'Not yet',

  // Admin Nodes List (§5, §18.1)
  'admin.nodes.subtitle':
    'Pre-installed boxes, cloud VMs and existing Ubuntu hosts are all managed the same way.',
  'admin.nodes.addBtn': 'Add node enrollment',
  'admin.nodes.fleetUpdateBtn': 'Fleet update all nodes',
  'admin.nodes.filter.search': 'Search by name or region',
  'admin.nodes.filter.publication': 'Publication setting',
  'admin.nodes.filter.control': 'Control status',
  'admin.nodes.filter.all': 'All',
  'admin.nodes.col.node': 'Name / ID / Region / State',
  'admin.nodes.col.groups': 'Allowed member groups',
  'admin.nodes.col.publication': 'Exit publishing',
  'admin.nodes.col.controlOnline': '1. Control online',
  'admin.nodes.col.dataAvailable': '2. Data path available',
  'admin.nodes.col.policyValid': '3. Policy and isolation valid',
  'admin.nodes.col.updateComplete': '4. Update and release',
  'admin.nodes.col.summary': 'Service summary',
  'admin.nodes.col.actions': 'Actions',
  'admin.nodes.viewDetail': 'Manage detail',
  'admin.nodes.rowAction.forNode': '{action}: {node}',
  'admin.nodes.rowAction.publishTitle': 'Publish {node}?',
  'admin.nodes.rowAction.unpublishTitle': 'Unpublish {node}?',
  'admin.nodes.rowAction.disableTitle': 'Stop forwarding on {node}?',
  'admin.nodes.rowAction.publishExplain':
    "Members in this node's groups can choose its exit once the node confirms its routes and data path. A node that is not ready yet is refused, and the reason shows here. Its member groups stay as they are; you can change them on its node page.",
  'admin.nodes.rowAction.unpublishExplain':
    'Members are no longer offered this exit. The node stays enrolled and keeps its settings and history, so you can publish it again later. To stop trusting the machine itself, revoke it instead.',
  'admin.nodes.rowAction.disableExplain':
    'Member traffic through this exit starts stopping at once: the node is told to stop forwarding, then its routes are withdrawn. An offline node confirms this only when it next connects, and until then its serving lease limits how long it can keep forwarding. Health checks and updates never publish it again by themselves.',
  'admin.nodes.rowAction.cancel': 'Cancel',
  'admin.nodes.rowAction.revokeBtn': 'Revoke',
  'admin.nodes.rowAction.revokeTitle': 'Revoke {node}?',
  'admin.nodes.rowAction.started':
    'Change accepted for {node}. The steps below show when it takes effect.',
  'admin.nodes.rowName.button': 'Name, region and groups',
  'admin.nodes.rowName.title': 'Name, region and groups of {node}',
  'admin.nodes.rowName.explain':
    "Members see this name and region in their exit list once the node is published, and only members of the ticked groups can choose it. A new name or region is saved at once; a change of groups goes to the node, and the list shows its progress. The node's capacity stays as it is.",
  'admin.nodes.rowName.save': 'Save changes',
  'admin.nodes.rowName.saved': 'Saved the name and region of {node}.',
  'admin.nodes.rowName.first': 'Set name, region and groups first',
  'admin.nodes.noName': 'No name given',
  'admin.nodes.noRegion': 'No region given',
  'admin.exitPreview.title': 'What members will see',
  'admin.exitPreview.name': 'Name in the exit list',
  'admin.exitPreview.region': 'Region',
  'admin.exitPreview.groups': 'Member groups that can choose it',
  'admin.exitPreview.noGroupOnNode':
    'This node has no member group, so no member could choose its exit once it is published.',
  'admin.exitPreview.noGroupTicked':
    'No group is ticked, so no member could choose this exit once it is published.',
  'admin.exitPreview.unnamedOnNodePage':
    'Members choose an exit by its name and region, and this node is missing at least one of them. You can set both on its node page.',
  'admin.exitPreview.unnamedHere':
    'Members choose an exit by its name and region, and this node is missing at least one of them. You can set both in the node settings further down this page.',
  'node.publicationIntent.published': 'Published',
  'node.publicationIntent.unpublished': 'Not published',
  'node.publicationIntent.disabled': 'Disabled',
  'node.publicationObserved.absent': 'Not set up yet',
  'node.publicationObserved.applying': 'Being applied',
  'node.publicationObserved.active': 'Offered to members',
  'node.publicationObserved.withdrawn': 'Withdrawn',
  'node.publicationObserved.error': 'Could not be applied',
  'node.controlStatus.online': 'Online',
  'node.controlStatus.stale': 'Reports late',
  'node.controlStatus.offline': 'Offline',
  'node.safetyStatus.unknown': 'Not checked yet',
  'node.safetyStatus.passed': 'Passed',
  'node.safetyStatus.failed': 'Failed',
  'node.safetyStatus.expired': 'Check result expired',
  'node.dataHealth.unknown': 'Not checked yet',
  'node.dataHealth.healthy': 'Working',
  'node.dataHealth.degraded': 'Partly working',
  'node.dataHealth.failed': 'Not working',
  'node.provisioningState.pending': 'Not started',
  'node.provisioningState.applying': 'Applying settings',
  'node.provisioningState.ready': 'Ready',
  'node.provisioningState.failed': 'Failed',
  'node.platformOs.ubuntu': 'Ubuntu',
  'node.architecture.amd64': 'x86 64-bit',
  'node.architecture.arm64': 'ARM 64-bit (hardware testing pending)',
  'node.driftField.netbirdRoute': 'Exit route in NetBird',
  'node.driftField.netbirdRouteConfig': 'Exit route settings in NetBird',
  'node.driftField.netbirdRouteEvidence': 'Reading the exit route back from NetBird',
  'node.driftField.restoreObservation': 'A new report from the node after a restore',
  'node.lifecycle.enrolling': 'Enrolling',
  'node.lifecycle.registered': 'Registered',
  'node.lifecycle.revoked': 'Revoked',
  'node.lifecycle.retired': 'Retired',
  'node.incarnationState.active': 'In service',
  'node.incarnationState.retired': 'Retired',
  'node.incarnationRetireReason.reinstall': 'Replaced by a reinstall',
  'node.incarnationRetireReason.revocation': 'Node revoked or retired',
  'node.incarnationRetireReason.supersession': 'Replaced by a newer install',
  'admin.nodes.filter.lifecycle': 'Node state',
  'admin.nodes.filter.attention': 'Needs attention',
  'admin.nodes.filter.region': 'Region',
  'admin.nodes.filter.group': 'Allowed member group',
  'admin.nodes.filter.attention.safety': 'Isolation check failed or expired',
  'admin.nodes.filter.attention.setup':
    'Still joining, or local setup not finished or failed',
  'admin.nodes.dataPath.forwarding': 'Forwarding',
  'admin.nodes.dataPath.stopped': 'Not forwarding',
  'admin.nodes.policy.valid': 'Valid',
  'admin.nodes.policy.notApplied': 'Latest settings not applied yet',
  'admin.nodes.update.current': 'Up to date',
  'admin.nodes.update.attention': 'Needs attention',
  'admin.nodes.updateJob': 'Latest update: {state}',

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
    'Online; the last update was rolled back to the last good release',
  'node.summary.revoked_not_serving': 'Machine identity permanently revoked, not serving',
  'node.summary.enrolling_not_serving': 'Enrolling, not serving traffic',

  // Admin Node Detail (§18.1, §18.3)
  'admin.nodeDetail.back': '← Back to nodes list',
  'admin.nodeDetail.history': 'Audit history of this node',
  'admin.nodeDetail.title': 'Node detail: {name}',
  'admin.nodeDetail.meta':
    'Node ID: {nodeId} | Installation ID: {incarnationId} | Version: {etag}',
  'admin.nodeDetail.desiredVsObserved.title': 'Target state and reported state',
  'admin.nodeDetail.field.setting': 'Setting',
  'admin.nodeDetail.field.desired': 'Target state',
  'admin.nodeDetail.field.observed': 'Node and route reported state',
  'admin.nodeDetail.field.publication': 'Exit publication state',
  'admin.nodeDetail.field.configGen': 'Config generation',
  'admin.nodeDetail.field.release': 'Software release',
  'admin.nodeDetail.field.memberGroups': 'Allowed member groups',
  'admin.nodeDetail.field.capacity': 'Node total capacity (up / down)',
  'admin.nodeDetail.lastAckAt': 'Last report from the node: {time}',
  'admin.nodeDetail.pubActions.title': 'Publish, unpublish or stop forwarding',
  'admin.beforePublish.title': 'Before you publish',
  'admin.beforePublish.setup':
    'Finish enrollment and local setup. Check the installation log if setup stopped.',
  'admin.beforePublish.connection':
    'Restore the agent connection and wait for a fresh heartbeat.',
  'admin.beforePublish.isolation':
    'Isolation has no current pass. Check the safety results before publishing.',
  'admin.beforePublish.probe':
    'The data path is unconfirmed or degraded. Check the tunnel probe and its last error.',
  'admin.beforePublish.config':
    'Wait for the node to acknowledge the requested configuration.',
  'admin.beforePublish.dns':
    'DNS protection is unconfirmed. Check the resolver address, relay and policy result.',
  'admin.beforePublish.identity':
    'Resolve the device identity conflict before publishing.',
  'admin.beforePublish.verify':
    'Review the selected groups below. After you publish, check the operation result, observed route and forwarding status before inviting members.',
  'admin.beforePublish.refresh': 'Refresh node report',
  'admin.beforePublish.loading': 'Reading node report…',
  'admin.nodeDetail.pubActions.publishBtn': 'Publish exit',
  'admin.nodeDetail.pubActions.disableBtn': 'Stop exit forwarding',
  'admin.nodeDetail.pubActions.reason':
    'Reason for publishing, unpublishing or stopping forwarding (saved in the audit log)',
  'admin.nodeDetail.pubActions.revokeSectionTitle': 'Permanently revoke node identity',
  'admin.nodeDetail.pubActions.revokeDistinctNote':
    "Revoking a node identity is not the same as unpublishing. Unpublishing only stops offering the exit to members. Revoking stops trusting the node's certificate and removes its NetBird peer and routes, and the machine needs a new one-time enrollment code to join again. Usage history and audit records are kept.",
  'admin.nodeDetail.pubActions.revokeBtn': 'Permanently revoke node identity',
  'admin.nodeDetail.reinstall.note':
    'This node is revoked. To bring the same node back, make a reinstall code and reinstall it; it keeps its settings and history.',
  'admin.nodeDetail.reinstall.link': 'Make a reinstall code',
  'admin.nodeDetail.revoke.title': 'Revoke this node identity?',
  'admin.nodeDetail.revoke.explain':
    "Revoking cannot be undone. Control stops trusting the node's certificate and stops offering its exit to members at once, then removes its NetBird peer and routes. The node confirms that it stopped forwarding when it next reports, so an offline node stays unconfirmed until it is back. The progress shown after you confirm names each step.",
  'admin.nodeDetail.revoke.afterward':
    'To use this machine as a node again, create a new one-time enrollment code. Its usage history and audit records are kept.',
  'admin.nodeDetail.revoke.reason': 'Reason for revoking (saved in the audit log)',
  'admin.nodeDetail.revoke.confirm': 'Revoke node identity',
  'admin.nodeDetail.revoke.cancel': 'Keep the node',
  'admin.nodeDetail.retire.title': 'Retire this node?',
  'admin.nodeDetail.retire.explain':
    'Retiring cannot be undone. The node stops serving members, its identity is revoked and it cannot be enrolled again. Usage history and audit records are kept.',
  'admin.nodeDetail.retire.confirm': 'Retire node',
  'admin.nodeDetail.retire.cancel': 'Keep the node',
  'admin.nodeDetail.editForm.title': 'Change node settings',
  'admin.nodeDetail.editForm.name': 'Display name',
  'admin.nodeDetail.editForm.region': 'Region',
  'admin.nodeDetail.editForm.groups': 'Allowed member groups',
  'admin.nodeDetail.editForm.upBps': 'Upload capacity cap (bps)',
  'admin.nodeDetail.editForm.downBps': 'Download capacity cap (bps)',
  'admin.nodeDetail.editForm.notes':
    'Notes, such as where the node came from (never changes access)',
  'admin.nodeDetail.editForm.saveBtn': 'Save node settings',
  'admin.nodeDetail.editForm.simulateConflictBtn':
    'Simulate Concurrent Edit Conflict (Trigger 412)',
  'admin.nodeDetail.errors.title': 'Recent errors from the node',
  'admin.nodeDetail.errors.empty': 'No recent errors recorded',
  'admin.nodeDetail.errors.count': '{count} errors recorded, newest first.',
  'admin.nodeDetail.errors.badge': 'Error',
  'admin.nodeDetail.errors.reference': 'Error code {code}, reported {time}',
  'admin.nodeDetail.errors.referenceAtStep':
    'Error code {code} at step {stage}, reported {time}',

  // Admin Add Node / Enrollment (§18.2)
  'admin.enrollment.subtitle':
    'A valid enrollment token authorizes joining; once automatic provisioning and isolation checks pass, an admin classifies and publishes the node without a second manual network-join approval.',
  'admin.enrollment.form.name': 'Node name (optional)',
  'admin.enrollment.form.region': 'Region (optional)',
  'admin.enrollment.form.groups': 'Groups this node serves (optional)',
  'admin.enrollment.form.groupsHint':
    'You can leave these empty and add the node to groups later on its page.',
  'admin.enrollment.form.groupsLoading': 'Loading groups…',
  'admin.enrollment.form.groupsIncomplete': 'Only part of the group list is shown.',
  'admin.enrollment.form.moreGroups': 'Load more groups',
  'admin.enrollment.form.noGroups':
    'There are no groups yet. You can add this node to one later:',
  'admin.enrollment.form.expiresHours': 'Code valid for (hours)',
  'admin.enrollment.form.expiresHint':
    'From 1 minute to 720 hours (30 days). Leave it empty to use the default for the delivery: 15 minutes for the install script, 7 days for a pre-installed box.',
  'admin.enrollment.form.expiresInvalid':
    'The code can be valid from 1 minute to 720 hours. Enter hours in that range, or leave the field empty.',
  'admin.enrollment.form.target': 'Node to enroll',
  'admin.enrollment.form.targetNew': 'A new node',
  'admin.enrollment.form.targetRevoked': 'Reinstall a revoked node',
  'admin.enrollment.form.targetFromLink': 'The node from the link',
  'admin.enrollment.form.targetNode': '{name}, {region}',
  'admin.enrollment.form.targetHint':
    'A reinstall gives a revoked node a new installation and keeps the node and its history. Only a revoked node can be reinstalled.',
  'admin.enrollment.form.targetLoading': 'Loading revoked nodes…',
  'admin.enrollment.form.targetUnavailable':
    "The node in this link can't be reinstalled. Only a revoked node can be, and this one is not revoked or no longer exists. The form is set for a new node instead.",
  'admin.enrollment.form.reinstallKeeps':
    'The node keeps its name, region, member groups and history, so this form does not ask for them. Once it enrolls again it stays disabled until you publish it on its node page.',
  'admin.enrollment.form.reinstallOpenNode': 'Open the node page',
  'admin.enrollment.form.notes': 'Notes (optional, for your own reference)',
  'admin.enrollment.form.submitBtn': 'Create one-time enrollment token',
  'admin.enrollment.oneTime.bannerTitle':
    'Your enrollment code is ready. It is shown only this once.',
  'admin.enrollment.oneTime.replayTitle': 'This enrollment already exists.',
  'admin.enrollment.oneTime.replayHelp':
    'The code cannot be shown again. If you lost it, open the enrollment status, revoke the unused code, then return here to create a new one.',
  'admin.enrollment.oneTime.replayStatus': 'View enrollment status',
  'admin.enrollment.oneTime.securityNote':
    'Only a hash of the enrollment code is stored, and this page is never cached. The code is not written to browser storage, the address bar or logs. Copy it now, because it is not shown again, and never put it on a command line, where it would stay in your shell history.',
  'admin.enrollment.oneTime.useTitle': 'How to use the code',
  'admin.enrollment.oneTime.useOnce':
    'The code enrolls one node, once. It works until {time}.',
  'admin.enrollment.oneTime.useInstaller':
    "On the node, run the installer's install command and type the code when it asks for it; what you type is not shown. You can instead save the code in a file that only root can read (mode 0600) and pass that file with --token-file. The installer removes the file once the node has enrolled.",
  'admin.enrollment.oneTime.useReenroll':
    "If the node still has its earlier installation, save the code in a file with mode 0600 and run the installer's reenroll command with --token-file instead.",
  'admin.enrollment.oneTime.usePreinstalled':
    'Before the box first starts, save the code on it as /var/lib/vpn-node/firstboot.token, readable only by root (mode 0600). The box enrolls when it first starts, and the code is not kept in the image. Give every box its own code.',
  'admin.enrollment.oneTime.copyBtn': 'Copy the code',
  'admin.enrollment.oneTime.copyFailed':
    'Copying did not work in this browser. Select the code above and copy it yourself.',
  'admin.enrollment.oneTime.viewStatusBtn': 'Hide the code and show its status',
  'admin.enrollment.detail.title': 'Enrollment status record',
  'admin.enrollment.detail.secretGone':
    'The enrollment code is shown only once, when it is created, and cannot be read again.',
  'admin.enrollment.detail.stateLabel': 'Current state: {state}',
  'admin.enrollment.detail.revokeBtn': 'Revoke unused enrollment token',
  'admin.enrollment.state.pending': 'Not used yet',
  'admin.enrollment.state.consumed': 'Used by a node',
  'admin.enrollment.state.expired': 'Expired',
  'admin.enrollment.state.revoked': 'Revoked',

  // Admin Fleet Update (§13.12)
  'admin.updates.subtitle':
    'Pick an approved, signed release and press "Update all nodes" once to include every node that is not revoked or retired. The target release and the minimum serving version are managed separately.',
  'admin.updates.currentFleetDefault': 'Fleet default release: {release}',
  'admin.updates.servingReleases': 'Releases nodes may serve: {versions}',
  'admin.updates.selectReleaseLabel': 'Select target release',
  'admin.updates.restartRequiredYes':
    'Restarts the data-plane service; forwarding pauses briefly during the switch',
  'admin.updates.restartRequiredNo': 'No data-plane service restart',
  'admin.updates.runAllBtn': 'Update all nodes',
  'admin.updates.reachCount': 'Nodes this update reaches now: {count}',
  'admin.updates.reachCounting': 'Counting the nodes this update reaches…',
  'admin.updates.reachUnknown':
    'The node list could not be read, so the nodes this update reaches cannot be counted.',
  'admin.updates.reachIncomplete':
    'The node list is incomplete. Load the remaining nodes to check the total and find the current batch.',
  'admin.updates.moreNodes': 'Load more nodes',
  'admin.updates.reachScope':
    'Nodes that are offline, not published or still enrolling are included; an offline node updates when it next connects, and a node still enrolling updates once it has enrolled. A node added after the update starts gets this release on its first sync but is not counted in this update.',
  'admin.updates.keeps':
    "An update changes only the node's software: it keeps each node's identity and publication setting, and it does not reset members' usage.",
  'admin.updates.runReasonLabel': 'Reason for this update',
  'admin.updates.retryReasonLabel': 'Reason for retrying',
  'admin.updates.releasesIncomplete':
    'Only part of the release list is shown. Other approved releases may be available.',
  'admin.updates.moreReleases': 'Load more releases',
  'admin.updates.noApprovedRelease':
    'No release is approved yet, so there is nothing to update the nodes to.',
  'admin.updates.acceptedBanner':
    "Accepted: the update batch is created and each node's progress is tracked here; it is not done yet.",
  'admin.updates.batchTitle': 'Update batch progress',
  'admin.updates.batchStartedBy': 'Started {time} by administrator {admin}',
  'admin.updates.batchStartedByYou': 'Started {time} by you',
  'admin.updates.batchReason': 'Reason: {reason}',
  'admin.updates.batchNoReason': 'No reason recorded',
  'admin.updates.batchUpdatedAt': 'Last changed {time}',
  'admin.updates.batchId': 'Batch ID {id}',
  'admin.updates.batchRelease': 'Target release: {release}',
  'admin.updates.batchStateLabel': 'Batch state: {state}',
  'admin.updates.targetCountLabel': 'Nodes in this batch: {count}',
  'admin.updates.filter.targetState': 'Show nodes',
  'admin.updates.filter.allTargets': 'Every node in this batch',
  'admin.updates.filter.note':
    'Showing only the nodes in this state: {state}. The counts above still cover the whole batch.',
  'admin.updates.filter.tableLabel': 'Nodes in this batch in this state: {state}',
  'admin.updates.filter.noneInState': 'No node in this batch is in this state: {state}.',
  'admin.updates.bucketSumCheck': 'Progress states add up to: {sum} / {targetCount}',
  'admin.updates.verifiedSuccessLabel':
    'Confirmed successful: {count} (nodes already on the target count; rolled back, superseded or cancelled ones never do)',
  'admin.updates.retryFailedBtn': 'Retry failed nodes',
  'admin.updates.retryNoneFailed':
    'No node in this batch has failed, so there is nothing to retry.',
  'admin.updates.retryNotAllowed':
    'Control does not allow another try for the failed nodes: a retry cannot fix their errors, or they have been tried too many times.',
  'admin.updates.retryChecking': 'Checking whether the failed nodes can be retried…',
  'admin.updates.col.node': 'Node',
  'admin.updates.col.onlineAtStart': 'Online when the batch started',
  'admin.updates.col.versions': 'Current → target release (last good)',
  'admin.updates.col.bucket': 'Progress',
  'admin.updates.col.policyEvidence': 'Policy the node applied',
  'admin.updates.col.error': 'Error code / Last reported',
  'admin.updates.col.actions': 'Details',
  'admin.updates.evidenceNotReported': 'Not yet reported',
  'admin.updates.evidenceUnavailable': 'Could not load',
  'admin.updates.discoveryFailed':
    'Could not check whether an update is already running. Look up a batch by its ID below, or try again.',
  'admin.updates.inspectTargetBtn': 'Show details',
  'admin.updates.targetDetailTitle': 'Update details for {hostname}',
  'admin.updates.openNodePage': 'Open node page',
  'admin.updates.targetDetailPolicyGenLabel':
    'Policy generation the node applied in this update',
  'admin.updates.targetDetailPolicyRefsLabel':
    'Policy revisions the node applied in this update',
  'admin.nodeDetail.updateEvidenceTitle': "This node's update",
  'admin.nodeDetail.openBatch': 'Open update batch',
  'admin.nodeDetail.updateBatchUnreadable':
    "The update batch could not be loaded, so this node's update state and the policy it applied are unknown.",
  'admin.nodeDetail.updateRetry.title': "This node's update failed",
  'admin.nodeDetail.updateRetry.explain':
    'Control allows another try. A retry starts the update again on this node only, and the other nodes in the batch are not touched.',
  'admin.nodeDetail.updateRetry.button': "Retry this node's update",
  'admin.nodeDetail.updateRetry.notAllowed':
    "This node's update failed, and control does not allow another try: a retry cannot fix this error, or the update has been tried too many times.",

  // Admin Members (§9.2, §18.1)
  'admin.members.subtitle':
    "Service status, paid periods, manual grants, device quotas and this month's usage across all nodes.",
  'admin.members.filter.state': 'Filter by entitlement state',
  'admin.members.col.member': 'Member / Email',
  'admin.members.col.entitlement': 'Service status',
  'admin.members.col.planAndEnd': 'Plan / Service ends',
  'admin.members.col.devices': 'Authorized devices',
  'admin.members.col.usage': 'Usage this month (GB / GiB)',
  'admin.members.col.fupTier': 'Fair use tier',
  'admin.members.col.payment': 'Payment and suspension',
  'admin.members.col.actions': 'Actions',
  'admin.members.manageBtn': 'Manage member',
  'admin.members.loading': 'Loading members…',
  'admin.members.loadFailed': 'Members could not be loaded. See the error above.',
  'admin.members.noneYet':
    'No members yet. A member appears here after their first sign-in.',
  'admin.members.noneInState': 'No members are in this state.',
  'admin.members.filter.search': 'Search by name, email or member ID',
  'admin.members.filter.searchPlaceholder': 'Name, email or member ID',
  'admin.members.noMatch':
    'No member name, email address or ID contains the search text.',
  'admin.members.searchScope':
    'Searched every member that fits the filter. Matches: {matched} of {read}.',
  'admin.members.searchCutShort':
    'Searched only the first {read} members that fit the filter, so a match may be missing. Matches: {matched}. Choose an entitlement state to narrow the list.',
  'admin.members.rowAction.forMember': '{action}: {member}',
  'admin.members.rowAction.suspendBtn': 'Suspend',
  'admin.members.rowAction.resumeBtn': 'Resume',
  'admin.members.rowAction.suspendTitle': 'Suspend {member}?',
  'admin.members.rowAction.resumeTitle': 'Resume {member}?',
  'admin.members.rowAction.suspendExplain':
    "All of this member's devices stop using the exits once the nodes apply the change, whatever the member has paid. A later payment does not lift the suspension; only resuming does. The member's pages say that an administrator suspended the service. Devices, usage and history are kept.",
  'admin.members.rowAction.resumeExplain':
    'Resuming lifts the suspension. The member gets exit access back only if their plan, payments or grants still cover today; a member whose service period has ended stays without access.',
  'admin.members.rowAction.grantBtn': 'Give access',
  'admin.members.rowAction.grantTitle': 'Give {member} access for a limited time?',
  'admin.members.rowAction.grantWhileSuspended':
    'This member is suspended, so the grant gives exit access only after an administrator resumes them, and only until its end time.',
  'admin.members.rowAction.grantUntilInvalid':
    'Enter when access ends as a UTC time, such as 2027-01-31T00:00:00Z.',
  'admin.members.rowAction.cancel': 'Cancel',
  'admin.members.rowAction.started':
    'Change accepted for {member}. The steps below show when it takes effect.',
  'admin.members.rowAction.saved':
    'The change for {member} is saved. Their exit access stays as it was, so there is nothing more to apply.',

  'admin.memberDetail.back': '← Back to members list',
  'admin.memberDetail.history': 'Audit history of this member',
  'admin.memberDetail.title': 'Member detail: {name}',
  'admin.memberDetail.entitlementBox': 'Access and service dates',
  'admin.memberDetail.paidThrough': 'Paid through: {time}',
  'admin.memberDetail.effectiveEnd': 'Service ends: {time}',
  'admin.memberDetail.reconciledAt': 'Last checked with the payment provider: {time}',
  'admin.memberDetail.usageSection': 'Usage this month',
  'admin.memberDetail.usageTotal': 'Used: {amount}',
  'admin.memberDetail.plan': 'Plan: {plan}',
  'admin.memberDetail.graceUntil': 'Grace period ends: {time}',
  'admin.memberDetail.cancelsAtPeriodEnd': 'Cancels when the paid period ends',
  'admin.memberDetail.entitlementComputedAt': 'Last recalculated: {time}',
  'admin.memberDetail.usageCountedTo': 'Counted up to: {time}',
  'admin.memberDetail.usageNotCountedYet': 'Nothing counted yet this month',
  'admin.memberDetail.usageQualityLabel': 'Record status:',
  'admin.memberDetail.authorizedDevicesCount': 'Authorized devices: {count}',
  'admin.memberDetail.subscriptionSection': 'Payment provider subscription',
  'admin.memberDetail.noSubscription':
    'This member has no subscription with the payment provider.',
  'admin.memberDetail.subscriptionProvider': 'Provider: {provider}',
  'admin.memberDetail.subscriptionStatus': 'Status at the provider: {status}',
  'admin.memberDetail.reconciliationLabel': 'Last check result:',
  'admin.memberDetail.reconciliation.ok': 'Matches the provider',
  'admin.memberDetail.reconciliation.pending': 'Not checked yet',
  'admin.memberDetail.reconciliation.anomaly': 'Mismatch found',
  'admin.memberDetail.provider.stripe': 'Stripe',
  'admin.memberDetail.providerStatus.incomplete': 'Waiting for the first payment',
  'admin.memberDetail.providerStatus.incompleteExpired': 'First payment never made',
  'admin.memberDetail.providerStatus.trialing': 'Trial',
  'admin.memberDetail.providerStatus.active': 'Active',
  'admin.memberDetail.providerStatus.pastDue': 'Payment overdue',
  'admin.memberDetail.providerStatus.canceled': 'Canceled',
  'admin.memberDetail.providerStatus.unpaid': 'Unpaid',
  'admin.memberDetail.providerStatus.paused': 'Paused',
  'admin.members.noName': 'No name given',
  'admin.members.noEmail': 'No email address',
  'admin.members.noPlan': 'No plan',
  'admin.members.devicesOfLimit': '{count} of {limit}',
  'admin.memberDetail.suspendSection': 'Suspend or resume service',
  'admin.memberDetail.suspendReasonLabel': 'Reason for suspending or resuming',
  'admin.memberDetail.suspendBtn': 'Suspend member now',
  'admin.memberDetail.resumeBtn': 'Resume member',
  'admin.memberDetail.suspension.on': 'Suspended since {time}',
  'admin.memberDetail.suspension.onNoTime': 'Suspended; no start time recorded',
  'admin.memberDetail.suspension.byYou': 'Suspended by you',
  'admin.memberDetail.suspension.byAdmin': 'Suspended by administrator {admin}',
  'admin.memberDetail.suspension.reason': 'Reason: {reason}',
  'admin.memberDetail.suspension.noReason': 'No reason recorded',
  'admin.memberDetail.suspension.off': 'Not suspended',
  'admin.memberDetail.suspension.closed':
    'A closed account cannot be suspended or resumed.',
  'admin.memberDetail.closed':
    'This account was closed {time}. Its settings and suspension can no longer be changed, and it cannot be given a new grant.',
  'admin.memberDetail.closedNoTime':
    'This account is closed. Its settings and suspension can no longer be changed, and it cannot be given a new grant.',
  'admin.memberDetail.grantClosed': 'A closed account cannot be given a new grant.',
  'admin.memberDetail.grantSection': 'Give access for a limited time',
  'admin.memberDetail.grantExplain':
    'A grant gives the member exit access until its end time, even without a payment. It does not lift a suspension, and a paid period that runs longer still counts.',
  'admin.memberDetail.grantPlan': 'Plan revision for this grant',
  'admin.memberDetail.chooseGrantPlan': 'Choose a plan revision',
  'admin.memberDetail.grantPlanActive': '{code} · revision {revision} (active)',
  'admin.memberDetail.grantPlanInactive': '{code} · revision {revision} (inactive)',
  'admin.memberDetail.morePlans': 'Load more plans',
  'admin.memberDetail.noGrantPlans': 'Create a plan revision before granting access.',
  'admin.memberDetail.grantValidUntil': 'Access ends at (UTC; every grant has an end)',
  'admin.memberDetail.grantReason':
    'Reason for the grant (for example, an overlap while the member moves over, or a credit)',
  'admin.memberDetail.grantSubmitBtn': 'Give access until then',
  'admin.memberDetail.devicesSection': 'Registered devices',

  // Admin FUP & Plans (§11.1, §18.1)
  'admin.fup.noPolicyNote':
    'No fair-use policy is published yet. The usage thresholds and speeds are your business decision, so the form starts empty for you to fill in.',
  'admin.fup.policyCodeLabel': 'Fair-use policy code',
  'admin.fup.modeLabel': 'Enforcement mode',
  'admin.fup.mode.shadow':
    'Shadow mode (computes the tier each member would get and the impact; speeds stay as they are)',
  'admin.fup.mode.enforce':
    "Enforce mode (nodes adjust each member's upload and download speed)",
  'admin.fup.effectiveAtLabel': 'Starts at (UTC, for example 2027-01-01T00:00:00Z)',
  'admin.fup.minRateLabel': 'Minimum guaranteed rate (bps)',
  'admin.fup.reasonLabel': 'Revision reason',
  'admin.fup.tiersTitle':
    'Tier definitions (must start at 0, strictly increasing thresholds, both directions present and non-negative)',
  'admin.fup.addTierBtn': '+ Add tier',
  'admin.fup.noTiers': 'No tiers yet. Add the first tier, which starts at 0 bytes.',
  'admin.fup.removeTierBtn': 'Remove',
  'admin.fup.validateAndPublishBtn': 'Check and publish a new revision',
  'admin.fup.validationPassed':
    'Draft validation passed: strictly increasing thresholds, valid bidirectional rates, complete coverage.',
  'fup.validation.emptyTiers': 'Define at least one tier (tier 0).',
  'fup.validation.missingZeroStart':
    'Tier 0 must start at 0 bytes so every amount of usage has a tier.',
  'fup.validation.invalidThreshold':
    'Threshold must be a valid non-negative integer decimal string.',
  'fup.validation.nonIncreasingThreshold':
    'Each tier must start above the tier before it.',
  'fup.validation.missingDirectionRate':
    'Every tier needs both a download and an upload rate.',
  'fup.validation.invalidRateDecimal':
    'Upload and download rates must be valid non-negative integer decimal strings.',
  'fup.validation.rateBelowMinimum':
    'Upload and download rates cannot be below the minimum guaranteed rate.',
  'fup.validation.invalidMinimumRate':
    'Minimum usable rate must be a decimal integer string greater than 0.',
  'fup.validation.invalidPriority':
    'Priority must be a whole number from 0 to 7, where 0 comes first.',
  'fup.validation.emptyTierName': 'Every tier must have both zh-TW and en display names.',
  'fup.validation.invalidEffectiveAt':
    'The start time must be a UTC time such as 2027-01-01T00:00:00Z.',

  // Admin DNS Policy (§12.4, §12.5)
  'admin.dns.subtitle':
    "Manage forced blocks, allow rules and threat feeds per domain. No DNS allow rule ever relaxes the nodes' internet-only isolation.",
  'admin.dns.resolversTitle': 'Where nodes stand on this policy',
  'admin.dns.resolversNote':
    "Each node assigned this policy reports which resolver document it applied and whether the apply succeeded. That report is on the node's own page.",
  'admin.dns.resolversLink': 'Open the node list',
  'admin.dns.publishBtn': 'Publish revision {revision}',
  'admin.dns.nothingToPublish': 'No new revision to publish',
  'admin.dns.rollbackBtn': 'Roll back to revision {revision}',
  'admin.dns.nothingToRollBack': 'No earlier revision to roll back to',
  'admin.dns.activationReasonLabel': 'Reason for publishing or rolling back',
  'admin.dns.addRuleTitle':
    'Add domain rule (converted to standard form and lowercase, trailing dot removed)',
  'admin.dns.domainInput': 'Domain name (no http://, path, port or * wildcard)',
  'admin.dns.actionInput': 'Action',
  'admin.dns.action.block': 'Force block (priority 1: admin block)',
  'admin.dns.action.allow':
    'Explicit allow (priority 2: admin allow, overrides a threat feed)',
  'admin.dns.includeSubdomains': 'Include all subdomains (matches whole name parts only)',
  'admin.dns.reasonInput': 'Rule reason',
  'admin.dns.addRuleSubmit': 'Add rule to draft',
  'admin.dns.noRuleSetNote':
    'There is no domain rule set yet. The first rule you add creates it under the code you choose.',
  'admin.dns.ruleSetCodeLabel': 'Rule set code (lowercase letters, digits, - and _)',
  'admin.dns.previewTitle': 'Check a domain against the active DNS profile',
  'admin.dns.previewScope':
    'This previews the profile settings. Publishing a rule set alone leaves the profile unchanged. Activate a profile revision that uses the new rules and check whether each node applied it.',
  'admin.dns.previewUnknown':
    'Unknown result. The active profile or a revision it references is unavailable.',
  'admin.dns.previewMissingFeed':
    'No rule in use matches and no threat feed is enabled in the returned list. A feed referenced by the profile is missing.',
  'admin.dns.previewUnavailable':
    'Resolver result unknown. A feed lacks current approval or a usable copy. The configured rules are shown below.',
  'admin.dns.previewInput': 'Domain to check',
  'admin.dns.previewOutcome.blocked_admin':
    'Blocked by a rule in use by the active DNS profile.',
  'admin.dns.previewOutcome.allowed_admin':
    'Allowed by a rule in use, even if an enabled threat feed lists the domain.',
  'admin.dns.previewOutcome.feeds_on_resolver':
    'No rule in use matches. Each resolver checks the enabled threat feeds, which this page cannot see, so the domain may still be blocked there.',
  'admin.dns.previewOutcome.resolved_normal':
    'No rule in use matches and no threat feed is enabled, so the lookup goes to the upstream resolver.',
  'admin.dns.previewIsolationWarning':
    "Reminder: even when a domain resolves or is allowed, traffic to private network ranges, the host's local network or cloud metadata addresses is always blocked by the node's internet-only firewall.",
  'dns.error.EMPTY_DOMAIN': 'Please enter a domain name.',
  'dns.error.URL_OR_PATH_NOT_ALLOWED':
    'Enter a domain name only, without https://, a port, a path or a query.',
  'dns.error.WILDCARD_NOT_ALLOWED':
    'Wildcards (*) are not accepted; to cover subdomains, tick "Include all subdomains".',
  'dns.error.INVALID_LABEL':
    'Invalid domain name; it needs at least two parts, such as example.com.',

  // Admin Audit (§14.2, §18.1)
  'admin.audit.subtitle':
    'Read-only history of configuration and permission changes, with sensitive data removed. Entries are only ever added; there is no delete button.',
  'admin.audit.filter.resource': 'Filter by resource type',
  'admin.audit.filter.search': 'Search this page by request ID, actor or action',
  'admin.audit.filter.requestId': 'Request ID',
  'admin.audit.filter.actorId': 'Actor ID',
  'admin.audit.filter.from': 'From date',
  'admin.audit.filter.until': 'Until date',
  'admin.audit.filter.idInvalid':
    'Enter the whole ID, as an error message or this log shows it.',
  'admin.audit.filter.datesReversed': 'The until date is before the from date.',
  'admin.audit.filter.scopeHint':
    'The request ID, actor ID and dates search the whole log. The search box looks only at the events on this page.',
  'admin.audit.col.time': 'Occurred at',
  'admin.audit.col.actor': 'Actor / Role',
  'admin.audit.col.action': 'Action / Resource',
  'admin.audit.col.trace': 'Request ID / Operation ID',
  'admin.audit.col.result': 'Result',
  'admin.audit.col.changes': 'Changes',
  'admin.audit.scope.one': 'Events for one record only: {resource} {id}',
  'admin.audit.scope.showAll': 'Show events for all records',
  'admin.audit.empty': 'No events found',

  // Member Portal (§18.4)
  'common.none': 'None',
  'common.never': 'Never',
  'common.notReported': 'Not yet reported',
  'common.noneYet': 'None yet',
  'common.copied': 'Copied to clipboard',
  'pageTitle.adminNode': 'Node details',
  'pageTitle.adminMember': 'Member details',
  'notFound.title': 'Page not found',
  'notFound.body':
    'There is no page at this address. It may have moved, or the address may be mistyped.',
  'notFound.home': 'Go to the start page',
  'signInProblem.pageTitle': 'Sign-in problem',
  'signInProblem.notFinished.title': 'Sign-in did not finish',
  'signInProblem.notFinished.body':
    'The sign-in was cancelled, took too long, or was opened more than once. Nothing in your account changed.',
  'signInProblem.notAdmin.title': 'This account is not an administrator',
  'signInProblem.notAdmin.body':
    'The administrator pages need an account with the administrator role. You can still use the member pages.',
  'signInProblem.adminMfa.title': 'Administrators need a second sign-in step',
  'signInProblem.adminMfa.body':
    'Administrator sign-in needs a second step, such as an authenticator app or a security key. Turn one on with your sign-in provider, then sign in again.',
  'signInProblem.tooMany.title': 'Too many sign-ins',
  'signInProblem.tooMany.body':
    'This account signed in too many times in a short time. Wait a minute, then sign in again.',
  'signInProblem.closed.title': 'This account is closed',
  'signInProblem.closed.body': 'This account was closed, so it can no longer sign in.',
  'signInProblem.unavailable.title': 'Sign-in could not be completed',
  'signInProblem.unavailable.body':
    'Something went wrong on the server while signing you in. Try again in a few minutes.',
  'signInProblem.unknown.body': 'Sign-in did not finish. You can try again.',
  'signInProblem.signInAgain': 'Sign in again',
  'signInProblem.signInAsAdmin': 'Sign in again as an administrator',
  'signInProblem.memberPages': 'Go to the member pages',
  'common.localTimeHint': 'On your clock: {time}',
  'common.duration.day.one': '{n} day',
  'common.duration.day.other': '{n} days',
  'common.duration.hour.one': '{n} hour',
  'common.duration.hour.other': '{n} hours',
  'common.duration.minute.one': '{n} minute',
  'common.duration.minute.other': '{n} minutes',
  'common.duration.second.one': '{n} second',
  'common.duration.second.other': '{n} seconds',
  'member.service.loading': 'Loading service status...',
  'member.service.normalSpeed': 'Normal speed',
  'member.service.speedLoading': 'Loading speed status…',
  'member.service.speedUnavailable': 'Speed status unavailable right now',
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
    'We could not confirm your service status. Reload the page.',
  'member.service.nextUnavailable': 'The next step cannot be shown. Reload the page.',
  'member.service.nextLabel': 'Next step',
  'member.service.next.complete_payment':
    'Go to Billing & Subscription to complete payment.',
  'member.service.next.wait_for_payment_confirmation':
    'Wait for payment confirmation; exit access is unavailable until confirmed.',
  'member.service.next.install_app': 'Go to Getting Started to install the app.',
  'member.service.next.register_device':
    'Go to My Devices to check device authorization.',
  'member.service.next.free_device_slot':
    'All your device places are in use. To add another device, go to My Devices and revoke one you no longer use.',
  'member.service.next.renew_subscription':
    'Go to Billing & Subscription to renew service.',
  'member.support.email': 'For help, write to {email}.',
  'member.support.noEmail': 'For help, ask the team that runs this service.',
  'member.service.stateLabel': 'Current service status',
  'member.service.reasonLabel': 'About this status',
  'member.service.planLabel': 'Current plan',
  'member.service.effectiveEndLabel': 'Service ends',
  'member.service.paidThroughLabel': 'Paid through',
  'member.service.nextResetLabel': 'Next fair-use reset',
  'member.service.fupThrottledWithoutDate':
    'High usage this period: speed has been adjusted under the fair use policy.',
  'member.service.fupThrottledBanner':
    'High usage this period: speed has been adjusted under the fair use policy; next reset is {resetAt}',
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

  'member.setup.title': 'Check your setup',
  'member.setup.refresh': 'Refresh status',
  'member.setup.checking': 'Checking…',
  'member.setup.lookup': 'Look up a name, then choose it in NetBird',
  'member.setup.choose': 'Find an available exit',
  'member.setup.changed':
    'The previous exit is missing from this list. Check availability again.',
  'member.setup.usage': 'This month across all devices · {total} bytes',
  'member.setup.observed': 'Last usage report for this account — {time}',
  'member.setup.scope':
    'After choosing an exit in NetBird, open a website and refresh here. Reports can arrive late and include other devices. The total cannot confirm which exit this device is using.',
  'member.gettingStarted.subtitle':
    'Freedom VPN uses the official NetBird app with our server address and your account sign-in. There are no keys to copy by hand.',
  'member.gettingStarted.mgmtUrlLabel': 'Server address (management URL)',
  'member.gettingStarted.copyUrlBtn': 'Copy server address',
  'member.gettingStarted.copyUrlFailed':
    'Copying did not work in this browser. Select the address above and copy it yourself.',
  'member.gettingStarted.mgmtUrlMissing':
    'The server address is not available yet. Please ask the team that runs this service for it.',
  'member.gettingStarted.osSelectLabel': 'Select your operating system',
  'member.gettingStarted.stepsTitle': 'Set up NetBird on your device',
  'member.gettingStarted.os.windows': 'Windows',
  'member.gettingStarted.os.macos': 'macOS',
  'member.gettingStarted.os.linux': 'Linux',
  'member.gettingStarted.os.ios': 'iPhone or iPad (iOS)',
  'member.gettingStarted.os.android': 'Android',
  'member.gettingStarted.osChoose': 'Choose a system',
  'member.gettingStarted.osPickedFromBrowser':
    'Picked from this browser. Choose another system if you are setting up a different device.',
  'member.gettingStarted.osUnknown':
    'Choose the system of the device you are setting up to see its steps.',
  'member.gettingStarted.installPage': "NetBird's install page (opens in a new tab)",
  'member.gettingStarted.appLabelsNote':
    'These steps still need testing on physical computers and phones. NetBird menu names can vary by version.',
  'member.gettingStarted.exitNames':
    "The app lists each exit by a name that starts with fvpn-exit-, not by the exit name shown on this portal. Available Exits shows each exit's name in the app.",
  'member.gettingStarted.linuxCommandLabel': 'Command for Linux without the desktop app',
  'member.gettingStarted.linuxCommandMissing':
    'The command appears here once the server address is available.',
  'member.gettingStarted.copyCommandBtn': 'Copy command',
  'member.gettingStarted.copyCommandFailed':
    'Copying did not work in this browser. Select the command above and copy it yourself.',
  'member.gettingStarted.windows.install':
    'Install the official NetBird app for Windows.',
  'member.gettingStarted.windows.server':
    'When the app first opens, choose "Self-hosted" and enter the server address above. If you have used NetBird before, first add a new profile under Settings → Profiles and choose it.',
  'member.gettingStarted.windows.connect':
    'Choose "Connect" in the app window or from the NetBird icon in the taskbar tray, then sign in in your browser with the same account you use for this portal.',
  'member.gettingStarted.windows.exit':
    'Open "Exit Nodes" in the app window or the tray menu and choose the exit you want. Your traffic does not use an exit until you choose one. To stop using it, open "Exit Nodes" again and deselect it.',
  'member.gettingStarted.macos.install':
    'Install the official NetBird app for Mac, and allow the background service and network permissions macOS asks for.',
  'member.gettingStarted.macos.server':
    'When the app first opens, choose "Self-hosted" and enter the server address above. If you have used NetBird before, first add a new profile under Settings → Profiles and choose it.',
  'member.gettingStarted.macos.connect':
    'Choose "Connect" in the app window or from the NetBird icon in the menu bar, then sign in in your browser with the same account you use for this portal.',
  'member.gettingStarted.macos.exit':
    'Open "Exit Nodes" in the app window or from the menu bar icon and choose the exit you want. Your traffic does not use an exit until you choose one. To stop using it, open "Exit Nodes" again and deselect it.',
  'member.gettingStarted.linux.install':
    'Install the official NetBird app for Linux, with the desktop app if your system offers it.',
  'member.gettingStarted.linux.server':
    'With the desktop app, choose "Self-hosted" when it first opens and enter the server address above. Without it, run the command below in a terminal instead.',
  'member.gettingStarted.linux.connect':
    'Choose "Connect" in the desktop app, or run the command below, then sign in in the browser page that opens with the same account you use for this portal.',
  'member.gettingStarted.linux.exit':
    'Choose the exit you want under "Exit Nodes" in the desktop app. Without it, "netbird networks list" shows the exits and "netbird networks select" followed by an exit\'s name in the app chooses one. To stop using it, deselect it under "Exit Nodes", or run "netbird networks deselect" followed by the same name.',
  'member.gettingStarted.ios.install': 'Install the NetBird app from the App Store.',
  'member.gettingStarted.ios.server':
    "In the app, open Settings → Change Server and confirm; this clears the app's earlier NetBird settings. Enter the server address above in the Server field, leave the setup key empty and tap Change.",
  'member.gettingStarted.ios.connect':
    'On the Connection screen, tap Connect, allow the VPN configuration iOS asks for, then sign in on the page that opens with the same account you use for this portal.',
  'member.gettingStarted.ios.exit':
    'Use the Exit node card on the Connection screen to choose the exit you want. Choose None to stop using an exit.',
  'member.gettingStarted.android.install': 'Install the NetBird app from Google Play.',
  'member.gettingStarted.android.server':
    'In the app, open Settings → Profiles and add a profile. Under Management Server choose Self-hosted, enter the server address above, save and switch to that profile. Leave "Add this device with a setup key" unticked.',
  'member.gettingStarted.android.connect':
    'On the Home screen, tap Connect, allow the connection request, then sign in in your browser with the same account you use for this portal.',
  'member.gettingStarted.android.exit':
    'Use Exit node on the Home screen to choose the exit you want. Choose None to stop using an exit.',
  'member.gettingStarted.killSwitchWarningTitle':
    'Important limitation: No complete always-on / kill-switch mode',
  'member.gettingStarted.killSwitchWarningBody':
    'The official NetBird client does not provide a complete OS-level always-on / kill-switch mode. Server-side isolation protects traffic inside the VPN tunnel, but if the VPN tunnel disconnects or switches networks, your device may send traffic directly over your local ISP or Wi-Fi. The exit blocks member IPv6 traffic inside the tunnel. IPv6 leak protection on your device remains unverified.',
  'member.gettingStarted.androidPrivateDnsWarning':
    'Android note: the Android "Private DNS" setting bypasses the VPN DNS settings. Go to "Settings → Network & internet → Private DNS" and set it to "Off" so web protection works.',
  'member.gettingStarted.loading': 'Loading setup instructions…',
  'member.gettingStarted.replaceTitle': 'A lost or replaced device',
  'member.gettingStarted.replaceBody':
    'If you lose a device or stop using it, revoke it on My Devices. It loses its VPN connection and frees its place in your device allowance. To connect a new device instead, follow the steps above on that device.',

  'member.exits.manualSelectionNotice':
    'Important: you choose an exit by hand in the NetBird app on your device, where each exit is listed by its name in the app. This page shows the exits your plan includes, their names in the app and whether they are available, but it cannot switch your app for you, and the list order does not rank exits by speed.',
  'member.exits.col.name': 'Exit name',
  'member.exits.col.appName': 'Name in the app',
  'member.exits.copyAppNameBtn': 'Copy',
  'member.exits.copyAppNameFor': 'Copy the app name of {name}',
  'member.exits.copyAppNameFailed':
    'Copying did not work in this browser. Select the name in the app and copy it yourself.',
  'member.exits.col.region': 'Region',
  'member.exits.noName': 'No name given',
  'member.exits.noRegion': 'No region given',
  'member.exits.col.status': 'Availability status',
  'member.exits.col.notes': 'Notes',
  'member.exits.availability.available': 'Available',
  'member.exits.availability.temporarily_unavailable': 'Temporarily unavailable',
  'member.exits.loading': 'Loading exits…',
  'member.exits.incomplete': 'Only part of the exit list is shown.',
  'member.exits.empty':
    'No exit is available to you right now. Exits appear here while your service is active and the operator has published exits for your plan.',

  'member.devices.quotaSummary': 'Authorized device quota: {used} / {limit} devices',
  'member.devices.limitReached':
    'All {limit} of your device places are in use. A new device can still sign in to the app, but it gets no exit until you revoke one of the devices below. The service then authorizes the new device the next time it checks for new devices.',
  'member.devices.quotaHelp':
    'If you reach your device limit, you can revoke an old or lost device here and connect your new device once the revocation is done. You can only view and revoke your own devices.',
  'member.devices.col.name': 'Device name / Platform',
  'member.devices.col.overlayIp': 'Device ID',
  'member.devices.col.status': 'Authorization status',
  'member.devices.col.lastSeen': 'Last activity / Authorized at',
  'member.devices.col.action': 'Action',
  'member.devices.revokeBtn': 'Revoke this device',
  'member.devices.state.pending': 'Pending',
  'member.devices.state.authorized': 'Authorized',
  'member.devices.state.rejected_over_limit': 'Over device limit',
  'member.devices.state.revoked': 'Revoked',
  'member.devices.platform.windows': 'Windows',
  'member.devices.platform.macos': 'macOS',
  'member.devices.platform.ios': 'iOS',
  'member.devices.platform.android': 'Android',
  'member.devices.platform.linux': 'Linux',
  'member.devices.platform.unknown': 'Unknown system',
  'member.devices.lastSeenAt': 'Last seen: {time}',
  'member.devices.authorizedAt': 'Authorized: {time}',
  'member.devices.revokedAt': 'Revoked: {time}',
  'member.devices.revoke.title': 'Revoke {name}?',
  'member.devices.revoke.explain':
    'This device loses its VPN connection and frees its place in your device allowance. A revoked device cannot be authorized again.',
  'member.devices.revoke.confirm': 'Revoke device',
  'member.devices.revoke.cancel': 'Keep the device',
  'member.devices.empty':
    'No device has signed in with this account yet. Follow the steps above to add one.',
  'member.devices.loading': 'Loading devices…',

  'member.usage.honestyBanner':
    'About these numbers: this page shows your recorded VPN usage, not a live speed meter. It updates after the exit servers report usage, so it can lag a little behind.',
  'member.usage.asOfLabel': 'Updated: {asOf}',
  'member.usage.periodLabel': 'Accounting period (UTC calendar month): {period}',
  'member.usage.periodRangeLabel':
    'Accounting period: from {start} until just before {end}',
  'member.usage.notUpdatedYet': 'not yet',
  'member.usage.totalLabel': 'Monthly recorded total (upload + download)',
  'member.usage.uploadLabel': 'Monthly recorded upload',
  'member.usage.downloadLabel': 'Monthly recorded download',
  'member.usage.speedStatusLabel': 'Current speed and fair-use level',
  'member.usage.rateCapsLabel':
    'Current per-exit combined rate cap: Down {down} / Up {up}',
  'member.usage.noRateCap': 'No fair-use speed cap applies right now',
  'member.usage.nextResetLabel': 'Next reset time: {resetAt}',
  'member.usage.gapWarningTitle': 'Usage data notice ({quality})',
  'member.usage.gapWarningBody':
    "This period's record is incomplete or partly estimated: {note} We only count usage we could confirm and never fill gaps with made-up numbers.",
  'member.usage.quality.gap': 'Incomplete',
  'member.usage.quality.estimated': 'Estimated',
  'member.usage.quality.reconciling': 'Being checked',
  'member.usage.quality.ok': 'Complete',
  'member.usage.loading': 'Loading usage…',
  'member.usage.chart.about':
    "Each bar is one day's recorded total, upload and download together.",
  'member.usage.chart.busiest': 'Busiest day: {date}, {amount}.',
  'member.usage.chart.nothingYet': 'Nothing has been recorded on these days yet.',
  'member.usage.chart.notFinal':
    'A bar with a dashed outline is a day whose data is not final yet, so it shows only what was recorded so far.',
  'member.usage.daily.title': 'Daily breakdown (UTC, {count} days)',
  'member.usage.daily.date': 'Date (UTC)',
  'member.usage.daily.upload': 'Upload',
  'member.usage.daily.download': 'Download',
  'member.usage.daily.total': 'Total',
  'member.usage.daily.quality': 'Data',

  'member.billing.noCardNotice':
    "Security promise: Freedom VPN never asks for card numbers on its own pages. Payment and subscription changes both happen on the payment provider's secure pages. This release has only been tested with simulated payments. Confirm the payment mode with your operator before paying.",
  'member.billing.checkoutBtn': 'Continue to secure checkout',
  'member.billing.portalBtn': 'Manage billing with the payment provider',
  'member.billing.redirectReady': 'Your payment provider page is ready:',
  'member.billing.returnPendingBadge': 'Verifying',
  'member.billing.returnPendingBody':
    'You are back from the payment page, and your payment is being verified. Your service starts once the payment provider confirms the payment to us, not when your browser returns here, so this can take a moment.',
  'member.billing.returnPendingStopped':
    'The payment provider has not confirmed a payment yet, so this page has stopped checking by itself. If you paid, your service starts once the provider confirms the payment. Choose "Check again" to look now.',
  'member.billing.returnPendingPayAgain':
    'If you left the payment page without paying, you can start the payment again below.',
  'member.billing.checkAgainBtn': 'Check again',
  'member.billing.paymentStatusLabel': 'Payment status',
  'member.billing.paymentStatus.none': 'No subscription yet',
  'member.billing.paymentStatus.incomplete': 'Waiting for the first payment',
  'member.billing.paymentStatus.incompleteExpired': 'The first payment was not completed',
  'member.billing.paymentStatus.trialing': 'Trial period',
  'member.billing.paymentStatus.active': 'Payments are up to date',
  'member.billing.paymentStatus.pastDue': 'The latest payment did not go through',
  'member.billing.paymentStatus.canceled': 'Subscription ended',
  'member.billing.paymentStatus.unpaid': 'Payment overdue and not yet paid',
  'member.billing.paymentStatus.paused': 'Subscription paused',
  'member.billing.paymentStatus.unknown':
    'The payment provider reports a status this page cannot show',
  'member.billing.renewalLabel': 'Renewal',
  'member.billing.renewal.ends': 'Ends when the paid period ends; it will not renew',
  'member.billing.renewal.renews': 'Renews automatically at the end of each paid period',
  'member.billing.loading': 'Loading billing status…',
  'member.billing.settleWithProvider':
    'Your subscription is still open with the payment provider, but this period\'s payment hasn\'t gone through. Choose "Manage billing with the payment provider" to pay it or update your payment method. Service comes back once the payment is confirmed, with no need to subscribe again.',
  'member.billing.checkoutRefused':
    'No new payment was started because your subscription is still open with the payment provider. The page now shows the latest status; choose "Manage billing with the payment provider" to manage the subscription or pay what is due.',
  'member.billing.planTitle': 'Choose a plan',
  'member.billing.planPriceMonth': '{price} per month',
  'member.billing.planPriceYear': '{price} per year',
  'member.billing.planDevices': 'Devices you can add: {count}',
  'member.billing.noPlans': 'There is no plan to buy right now.',

  'member.dns.scopeTitle': 'What web protection blocks',
  'member.dns.scopeBody':
    'Freedom VPN checks the name of each site your device looks up and blocks sites known for malware or phishing, along with sites the service has chosen to block. It does not decrypt your HTTPS traffic, so it never sees the pages you open, the files you download or the part of a web address after the site name.',
  'member.dns.limitationsTitle': 'When web protection does not apply',
  'member.dns.limitationsBody':
    'If Android "Private DNS" is on, or your browser or an app uses its own encrypted DNS (DoH / DoT) or connects straight to an IP address, its lookups skip our DNS servers and web protection does not apply. After a rule change, existing system or browser caches and open connections may keep the old result until the cache expires or the app restarts.',
  'member.dns.keepTitle': 'How to keep web protection working',
  'member.dns.keepAndroid':
    'Android: in the settings app, search for "Private DNS" and set it to "Off". Automatic mode also works, but a provider hostname sends every lookup to that provider instead of ours.',
  'member.dns.keepChrome':
    'Chrome: in the browser settings, find the secure DNS setting and turn it off.',
  'member.dns.keepEdge':
    'Edge: in the browser settings, find the secure DNS setting and turn it off, or choose to use your current service provider.',
  'member.dns.keepFirefox':
    'Firefox: in the browser settings, open the privacy and security section, find DNS over HTTPS and turn it off.',
  'member.dns.keepApps':
    'Other apps: some apps use their own encrypted DNS. Web protection cannot cover them unless the app lets you turn that off.',
  'member.dns.keepRestart':
    'After you change a setting, restart the browser or app so it stops using answers it already has.',
  'member.dns.keepLimit':
    'A device or app that is set to use other DNS is not protected, and we cannot stop that. Web protection helps against known bad domains; it is not a filter that cannot be bypassed.',
  'member.dns.falsePositiveTitle': 'If a safe site is blocked',
  'member.dns.falsePositiveBody':
    'If a safe site is blocked by mistake, send only its site name to {email} so the team that runs this service can review it. Leave out the rest of the web address, which can hold private details.',
  'member.dns.falsePositiveBodyNoEmail':
    'If a safe site is blocked by mistake, send only its site name to the team that runs this service so they can review it. Leave out the rest of the web address, which can hold private details.',

  // Wave 3 Live Control Plane Additions
  'member.service.closedBanner':
    'Your account is closed. All your device authorizations have been revoked, and billing records are kept as our records policy requires.',
  'admin.nodeDetail.pubActions.unpublishBtn': 'Unpublish',
  'admin.nodeDetail.editForm.clearCapacity': 'Clear node capacity cap',
  'admin.nodeDetail.editForm.capacityHint':
    'Whole bits per second, for example 1000000000 for 1 Gbps. To remove the capacity, tick the box below.',
  'admin.nodeDetail.editForm.noCapacityHint':
    'This node has no capacity set. Leave both empty to keep it that way, or enter both speeds in whole bits per second, for example 1000000000 for 1 Gbps.',
  'admin.enrollment.form.delivery': 'Delivery',
  'admin.enrollment.form.deliveryInstaller':
    'Install script (valid 15 minutes by default)',
  'admin.enrollment.form.deliveryPreinstalled':
    'Pre-installed box (valid 7 days by default)',
  'admin.updates.registerReleaseTitle': 'Register signed release',
  'admin.updates.registerReleaseBtn': 'Register release',
  'admin.updates.needsAttentionBadge': 'Needs attention',
  'admin.updates.unconfirmedBadge': 'Unconfirmed',
  'admin.updates.noBatchSelected':
    'No update batch is running or selected. Select a target release above and press "Update all nodes" to start one.',
  'admin.memberDetail.patchSection': 'Member name, groups and notes',
  'admin.memberDetail.notesLabel': 'Internal admin notes',
  'admin.memberDetail.savePatchBtn': 'Save member settings',
  'admin.memberDetail.displayNameLabel': 'Display name',
  'admin.memberDetail.groupsLabel': 'Member groups',
  'admin.memberDetail.groupsLoading': 'Loading member groups…',
  'admin.memberDetail.groupsIncomplete':
    'Only part of the group list loaded. Find another group by its exact code.',
  'admin.memberDetail.groupCode': 'Group code',
  'admin.memberDetail.findGroup': 'Find group',
  'admin.memberDetail.groupNotFound': 'No group matches this code.',
  'admin.memberDetail.noGroups': 'There are no member groups yet. Create one first:',
  'admin.memberDetail.notesHint': 'Leave empty to clear the notes.',
  'admin.memberDetail.settingsUnchanged': 'Nothing changed, so nothing was saved.',
  'admin.memberDetail.settingsSaved': 'Member settings saved.',
  'admin.fup.overridesTitle': 'Per-member temporary fair-use overrides',
  'admin.fup.addOverrideBtn': '+ Add temporary override',
  'admin.fup.planSectionTitle': 'New plan revision',
  'admin.fup.createPlanBtn': 'Create plan revision',
  'admin.policies.listTitle': 'Policy revisions and activation',
  'admin.policies.activateBtn': 'Review changes and activate',
  'admin.policies.confirmDialogTitle': 'Activate this policy revision?',
  'admin.policies.confirmActivateBtn': 'Activate revision',
  'admin.policies.cancelActivateBtn': 'Cancel',
  'admin.dns.otherSchemasTitle':
    'Create a DNS profile, threat feed or release support revision',
  'common.pagination.prev': '← Previous page',
  'common.pagination.next': 'Next page →',
  'member.devices.addGuide':
    'How to add a device: install the official NetBird app on the new device and sign in with this account. The device appears here once it is authorized, which can take a moment.',
  'admin.nodeDetail.pubActions.retireBtn': 'Retire node',
  'admin.fup.overrideMemberId': 'Member ID',
  'admin.fup.overrideValidUntil': 'Valid until (UTC)',
  'admin.policies.schemaSelectLabel': 'Select policy type',
  'admin.policies.type.plan': 'Plan',
  'admin.policies.type.fairUse': 'Fair use',
  'admin.policies.type.dnsProfile': 'DNS profile',
  'admin.policies.type.domainRuleSet': 'Domain rule set',
  'admin.policies.type.threatFeed': 'Threat feed',
  'admin.policies.type.releaseSupport': 'Release support',
  'admin.policies.createRevisionTitle': 'Create policy revision',
  'admin.updates.manifestUrlLabel': 'Release manifest URL (trusted release store)',
  'admin.updates.manifestJsonLabel': 'Signed release manifest (JSON)',

  // Follow-up 7: Member Groups Admin (D-057), Node Checks & Threat Feed Status (D-058)
  'admin.updates.manifestJsonInvalid':
    'The signed manifest is not valid JSON. Paste the whole file as you received it.',
  'admin.groups.subtitle':
    'Manage member and exit groups and how many exits each one has. Member screens never show internal group IDs.',
  'admin.groups.col.code': 'Group code',
  'admin.groups.col.name': 'Display name',
  'admin.groups.col.groupId': 'Group ID',
  'admin.groups.col.exitCount': 'Attached exits',
  'admin.groups.showNodes': 'Show nodes',
  'admin.groups.showNodesFor': 'Show nodes that {name} can use',
  'admin.groups.empty': 'No member groups found',
  'admin.groups.createTitle': 'Create member group',
  'admin.groups.codeLabel': 'Group code (2–64 lowercase letters, digits or hyphens)',
  'admin.groups.nameLabel': 'Group name (1–120 characters)',
  'admin.groups.createBtn': 'Create group',
  'admin.groups.conflictError':
    'That group code or name already exists; choose a code and name that are not in use.',
  'admin.groups.validationCodeError':
    'Invalid group code: use 2–64 lowercase letters, digits or hyphens.',
  'admin.groups.validationNameError':
    'Invalid group name: use 1–120 characters, not only spaces.',

  'admin.nodeDetail.attachedGroups.title': 'Exit attached groups',
  'admin.nodeDetail.attachedGroups.none': 'No groups attached',
  'admin.nodeDetail.attachedGroups.selectLabel':
    'Select the groups to attach when publishing (replaces the current groups)',
  'admin.nodeDetail.attachedGroups.simulateConflictBtn':
    'Simulate Someone Else Changing Publication or Groups',

  'admin.nodeDetail.checks.title': 'Safety and health checks on the node',
  'admin.nodeDetail.checks.col.name': 'Check',
  'admin.nodeDetail.checks.col.status': 'Status',
  'admin.nodeDetail.checks.col.errorCode': 'Error code',
  'admin.nodeDetail.checks.col.detail': 'Details',
  'admin.nodeDetail.checks.col.observedAt': 'Observed at',
  'admin.nodeDetail.checks.empty': 'No node checks reported yet',
  'admin.nodeDetail.servingRead.title': 'Last recorded serving check',
  'admin.nodeDetail.servingRead.note':
    'This result describes a check at the recorded time. It does not indicate whether the node can forward traffic now.',
  'admin.nodeDetail.servingRead.absent':
    'This server does not report the last serving check.',
  'admin.nodeDetail.servingRead.null':
    'No serving check is available in this node report.',
  'admin.nodeDetail.servingRead.readAt': 'Read time',
  'admin.nodeDetail.servingRead.source': 'Check stage',
  'admin.nodeDetail.servingRead.apply': 'Configuration apply',
  'admin.nodeDetail.servingRead.live': 'Runtime check',
  'admin.nodeDetail.servingRead.generation': 'Generation checked',
  'admin.nodeDetail.servingRead.result': 'Result at read time',
  'admin.nodeDetail.servingRead.verified': 'Verified',
  'admin.nodeDetail.servingRead.rejected': 'Rejected',
  'admin.nodeDetail.servingRead.diagnostic': 'Diagnostic detail',

  'admin.dns.threatFeedStatus.title': 'Threat feed updates',
  'admin.dns.threatFeedStatus.bootstrapEmpty':
    'First download not done yet; the feed is still empty',
  'admin.dns.threatFeedStatus.lastGood': 'Healthy: serving the latest verified copy',
  'admin.dns.threatFeedStatus.failingRetainingLastGood':
    'Refresh failing: still serving the last verified copy',
  'admin.dns.threatFeedStatus.failingNoLastGood':
    'Refresh failing, and no verified copy is available yet',
  'admin.dns.threatFeedStatus.col.feedCode': 'Feed code / Name',
  'admin.dns.threatFeedStatus.col.state': 'Refresh status',
  'admin.dns.threatFeedStatus.col.approvedSha256': 'Approved content SHA-256',
  'admin.dns.threatFeedStatus.col.lastGoodSha256':
    'Last good SHA-256 / Last updated / Rules / Age',
  'admin.dns.threatFeedStatus.col.failures': 'Consecutive failures / Last error',
  'admin.dns.threatFeedStatus.col.schedule': 'Last attempt / Next update',
  'admin.dns.threatFeedStatus.noStatus': 'No refresh status reported yet',

  'admin.dns.threatFeedForm.feedLabel': 'Feed',
  'admin.dns.threatFeedForm.newFeedOption': 'New feed',
  'admin.dns.threatFeedForm.codeLabel': 'Feed code (lowercase letters, digits, - and _)',
  'admin.dns.threatFeedForm.providerLabel': 'Provider',
  'admin.dns.threatFeedForm.sourceUrlLabel': 'Source address (https)',
  'admin.dns.threatFeedForm.formatLabel': 'File format',
  'admin.dns.threatFeedForm.format.domainList': 'One domain per line',
  'admin.dns.threatFeedForm.format.hosts': 'Hosts file',
  'admin.dns.threatFeedForm.format.adblock': 'Adblock list',
  'admin.dns.threatFeedForm.categoriesLabel': 'What the feed blocks',
  'admin.dns.threatFeedForm.category.malware': 'Malware',
  'admin.dns.threatFeedForm.category.phishing': 'Phishing',
  'admin.dns.threatFeedForm.category.ads': 'Ads',
  'admin.dns.threatFeedForm.category.family': 'Family filter',
  'admin.dns.threatFeedForm.contentSha256Label': 'SHA-256 of the feed file you reviewed',
  'admin.dns.threatFeedForm.maxSizeLabel': 'Largest download accepted (bytes)',
  'admin.dns.threatFeedForm.validFromLabel': 'Approved from (UTC date)',
  'admin.dns.threatFeedForm.validUntilLabel': 'Approved until (UTC date)',
  'admin.dns.threatFeedForm.licenseNameLabel': 'License name',
  'admin.dns.threatFeedForm.licenseUrlLabel': 'License address (https)',
  'admin.dns.threatFeedForm.commercialBasisLabel':
    'Why commercial use and redistribution are allowed',
  'admin.dns.threatFeedForm.attributionLabel': 'Attribution to show (optional)',
  'admin.dns.threatFeedForm.problemsTitle': 'Check these fields:',
  'admin.dns.profileForm.newTitle': 'There is no DNS profile yet. Set up the first one.',
  'admin.dns.profileForm.keepsSettings':
    "The new revision keeps the {code} profile's code, names and blocked answer settings, and uses the rule set and threat feeds in use now.",
  'admin.dns.profileForm.codeLabel': 'Profile code (lowercase letters, digits, - and _)',
  'admin.dns.profileForm.nameZhLabel': 'Name in Traditional Chinese',
  'admin.dns.profileForm.nameEnLabel': 'Name in English (optional)',
  'admin.dns.profileForm.blockResponseLabel': 'Answer for a blocked domain',
  'admin.dns.profileForm.blockResponse.nxdomain':
    'Say the domain does not exist (recommended)',
  'admin.dns.profileForm.blockResponse.refused': 'Refuse the query',
  'admin.dns.profileForm.blockResponse.nullAddress': 'Answer with an empty address',
  'admin.dns.profileForm.blockedTtlLabel':
    'How long devices keep a blocked answer, in seconds (0 to {max})',
  'admin.dns.releaseSupportForm.releasesLabel': 'Registered releases',
  'admin.dns.releaseSupportForm.release': '{version} (sequence {sequence})',
  'admin.dns.releaseSupportForm.notRegistered': 'Not in the release list',
  'admin.dns.releaseSupportForm.choice.approved': 'Approved for updates',
  'admin.dns.releaseSupportForm.choice.serving': 'May keep running',
  'admin.dns.releaseSupportForm.choice.revoked': 'Revoked',
  'admin.dns.releaseSupportForm.choice.unlisted': 'Not listed',
  'admin.dns.releaseSupportForm.verification.verifying': 'Signature check running',
  'admin.dns.releaseSupportForm.verification.verified': 'Signature checked',
  'admin.dns.releaseSupportForm.verification.rejected': 'Signature check failed',
  'admin.dns.releaseSupportForm.loading': 'Loading the registered releases…',
  'admin.dns.releaseSupportForm.noReleases':
    'No release is registered yet, so there is nothing to approve. Register a signed release first:',
  'admin.dns.threatFeedForm.updateIntervalLabel':
    'Feed refresh interval (seconds; default 21600, range 300–604800)',
  'admin.dns.threatFeedForm.intervalOutOfRange':
    'Refresh interval out of range: it must be between 300 and 604800 seconds.',
  'admin.dns.threatFeedForm.bypassClientCheckLabel':
    'Skip the range check on this screen and let the server validate the value',

  // Follow-up 8: Typed DNS Policy Evidence (D-056) & Rolled-Back Candidate Health (D-062)
  'admin.nodeDetail.dnsEvidence.title': 'DNS policy the node reports applying',
  'admin.nodeDetail.dnsEvidence.disclaimer':
    'The node reports these values. Control does not treat them as proof that the policy is applied.',
  'admin.nodeDetail.dnsEvidence.notReported': 'Not yet reported',
  'admin.nodeDetail.dnsEvidence.documentId': 'Resolver document ID',
  'admin.nodeDetail.dnsEvidence.contentSha256': 'Document content SHA-256',
  'admin.nodeDetail.dnsEvidence.generation': 'DNS policy generation',
  'admin.nodeDetail.dnsEvidence.outcome': 'Apply result',
  'admin.nodeDetail.dnsEvidence.result.applied': 'Applied',
  'admin.nodeDetail.dnsEvidence.result.partial': 'Partly applied',
  'admin.nodeDetail.dnsEvidence.result.failed': 'Failed',
  'admin.nodeDetail.dnsEvidence.result.notRun': 'Not run',
  'admin.nodeDetail.dnsEvidence.appliedAt': 'Applied at',
  'admin.nodeDetail.dnsEvidence.errorCode': 'Error code',
  'admin.nodeDetail.dnsEvidence.feedsTitle': 'Threat feeds the node reports',
  'admin.nodeDetail.dnsEvidence.feedsEmpty': 'No threat feeds attached',

  'admin.updates.rollbackHealth.sectionTitle':
    'Rolled-back target release health comparison',
  'admin.updates.rollbackHealth.restoredTitle': 'Restored release health checks',
  'admin.updates.rollbackHealth.restoredReleaseLabel': 'Restored running release:',
  'admin.updates.rollbackHealth.candidateTitle':
    'Health checks of the release that failed',
  'admin.updates.rollbackHealth.candidateReleaseLabel': 'Release that failed:',
  'admin.updates.rollbackHealth.candidateNullNotice':
    'The node did not report health checks for the new release (for example, it rolled back before checking it)',
  'admin.updates.rollbackHealth.restoredNullNotice':
    'Restored release health checks not reported',
  'admin.updates.rollbackHealth.noReceiptEvidenceTitle':
    'Update result and health checks',
  'admin.updates.rollbackHealth.noReceiptEvidenceNotice':
    'This node has not reported an update result or health check in this batch yet',

  // Follow-up 11: Operator Fleet Configuration Settings (D-065, §16.3)
  'nav.admin.settings': 'Fleet Settings',
  'admin.settings.subtitle':
    'Set how long a node may keep serving while offline when the control service issues or renews its serving lease.',
  'admin.settings.loading': 'Loading fleet configuration…',
  'admin.settings.currentCardTitle': 'Current Fleet Settings',
  'admin.settings.currentSecondsLabel': 'Current offline serving limit',
  'admin.settings.defaultSecondsLabel': 'Default and maximum',
  'admin.settings.secondsInWords': '{seconds} seconds ({words})',
  'admin.settings.updatedAtLabel': 'Last updated',
  'admin.settings.resourceVersionLabel': 'Settings version',
  'admin.settings.semanticsTitle': 'When a new limit takes effect',
  'admin.settings.semanticsNewLeasesOnly':
    'The new value applies only to serving leases issued or renewed after you save it.',
  'admin.settings.semanticsExistingLeases':
    'Leases already issued keep their value until they are renewed. Saving never shortens or extends a lease that is already running.',
  'admin.settings.semanticsCeilingNote':
    '86400 seconds (24 hours) is the ceiling, not a recommendation.',
  'admin.settings.sub900Warning':
    'Warning: values below 900 seconds (15 minutes) sharply shorten how long nodes keep serving during a control outage; the 60-second floor is meant for lab and fault tests. This screen does not block any value the server accepts.',
  'admin.settings.formTitle': 'Change the offline serving limit',
  'admin.settings.leaseSecondsInputLabel':
    'New offline serving limit (seconds, range 60–86400)',
  'admin.settings.reasonInputLabel':
    'Reason for the change (required, 1–500 characters, saved in the audit log)',
  'admin.settings.reasonPlaceholder': 'e.g. Shorten new leases for a lab test.',
  'admin.settings.submitBtn': 'Save Fleet Settings',
  'admin.settings.savedBanner':
    'Fleet settings updated: the offline serving limit is now {seconds} seconds (settings version {version}).',
  'admin.settings.auditLinkText':
    'See the values before and after this change in audit events →',
  'admin.settings.conflictBanner':
    'Another admin changed this setting; reload to see the latest (current version {version}).',
  'admin.settings.conflictReloadBtn': 'Reload latest configuration',
  'admin.settings.serverVersionLabel': 'Version on the server:',
  'admin.settings.fieldErrorSeconds':
    'The offline serving limit must be a whole number of seconds from 60 to 86400.',
  'admin.settings.fieldErrorReason':
    'A reason is required and must be 1 to 500 characters.',
  'admin.settings.fieldErrorGeneric':
    'Some fields are invalid: check the offline serving limit (60–86400 seconds) and the reason (1–500 characters).',

  // Follow-up 14: Provisional Lease Waiting Copy (D-067, D-071) & Identity Conflict (D-072)
  'admin.nodeDetail.provisionalLease.waitingCopy':
    'Waiting for member grants; the node renews automatically (within 60 s)',
  'admin.nodeDetail.provisionalLease.waitingStatus': 'Waiting',
  'admin.nodeDetail.leaseExpired.status': 'Lease expired',
  'admin.nodeDetail.leaseExpired.failureCopy':
    'Node serving lease has expired; member forwarding has stopped.',
  'admin.nodeDetail.identityConflict.none': 'No identity conflict',
  'admin.nodeDetail.identityConflict.frozenBadge': 'Identity mapping frozen',
  'admin.nodeDetail.identityConflict.countLabel': 'Conflict count: {count}',
  'admin.nodeDetail.identityConflict.lastAtLabel': 'Last conflict at: {time}',
  'admin.nodeDetail.identityConflict.resolutionText':
    'Revoke this node and enrol it again; there is no automatic unfreeze',

  // Revision 12: D-076, D-077, D-081, SECOPS-19
  'member.devices.status.pendingWaiting': 'Waiting for authorization',
  'member.devices.status.authorizationUnconfirmedBadge':
    'Needs operator re-authorization',
  'member.devices.status.authorizationUnconfirmedNote':
    'An operator must re-authorize this device after a service restore. You cannot clear this state yourself.',
  'nav.admin.devices': 'Member Devices',
  'admin.devices.subtitle':
    'Review device status and re-authorize devices awaiting confirmation after a service restore.',
  'admin.devices.filter.authorizationUnconfirmed': 'Restore authorization',
  'admin.devices.filter.unconfirmedAll': 'All',
  'admin.devices.filter.unconfirmedTrue': 'Needs re-authorization',
  'admin.devices.filter.unconfirmedFalse': 'No confirmation pending',
  'admin.devices.filter.status': 'Device status',
  'admin.devices.filter.member': 'Member name, email or ID',
  'admin.devices.filter.finding': 'Looking for the member…',
  'admin.devices.filter.noMemberMatch':
    'No member name, email address or ID contains this text, so the list is unchanged.',
  'admin.devices.filter.pickMember':
    'Members that match: {count}. Choose whose devices to show.',
  'admin.devices.filter.findCutShort':
    'Searched only the first {read} members, so a match may be missing.',
  'admin.devices.filter.moreMatches':
    'More members match: {count}. Type more of the name, email or ID to narrow the choice.',
  'admin.devices.filter.showDevices': 'Show devices',
  'admin.devices.filter.showDevicesOf': 'Show devices of {name}',
  'admin.devices.filter.apply': 'Apply member filter',
  'admin.devices.filter.clearFilters': 'Clear filters',
  'admin.devices.filter.connections': 'NetBird connection',
  'admin.devices.filter.connectionsOnly': 'Only devices observed connected',
  'admin.devices.lastConnection': 'Last observed connected',
  'admin.devices.noConnection': 'No connection observed',
  'admin.devices.connectionHint':
    'The worker records when it last saw a verified device connected to NetBird. A connection alone does not show that the device used an exit.',
  'admin.devices.filter.traffic': 'Exit traffic',
  'admin.devices.filter.trafficOnly': 'Only devices with recorded traffic',
  'admin.devices.col.traffic': 'Latest traffic interval end / exit',
  'admin.devices.noTraffic': 'No retained traffic record',
  'admin.memberDetail.checkExitTraffic': 'Check exit traffic',
  'admin.devices.verifyTraffic':
    'After a test transfer, refresh and check the interval end for this device. Open the reporting node to compare its NetBird exit name. An older record cannot confirm this test.',
  'admin.devices.refreshTraffic': 'Refresh traffic records',
  'admin.devices.trafficHint':
    'The time shown is the end of the latest retained interval with an upload or download. A past transfer does not prove the device is online now.',
  'admin.devices.memberScope': 'Showing the devices of {name}.',
  'admin.devices.memberScopeUnknown':
    'No member has this ID, so the list shows no devices.',
  'admin.devices.openMemberPage': 'Open member page',
  'admin.devices.openMemberPageFor': 'Open member page for {name}',
  'admin.devices.col.member': 'Member',
  'admin.devices.col.device': 'Device name / ID / platform',
  'admin.devices.col.status': 'Authorization status',
  'admin.devices.col.unconfirmedSince': 'Unconfirmed since',
  'admin.devices.col.actions': 'Actions',
  'admin.devices.history': 'Audit history',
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
  'admin.nodeDetail.usageOutbox.title': 'Usage records on the node',
  'admin.nodeDetail.installs.title': 'Installs of this node',
  'admin.nodeDetail.installs.explain':
    'Each time the node agent enrolls with a one-time token, control records a new install. Usage stays with the install that reported it.',
  'admin.nodeDetail.installs.loading': 'Loading installs…',
  'admin.nodeDetail.installs.none': 'This node has not been installed yet.',
  'admin.nodeDetail.installs.col.install': 'Install',
  'admin.nodeDetail.installs.col.state': 'Status',
  'admin.nodeDetail.installs.col.installedAt': 'Installed',
  'admin.nodeDetail.installs.col.retiredAt': 'Retired',
  'admin.nodeDetail.installs.col.key': 'Node key fingerprint (SHA-256)',
  'admin.nodeDetail.installs.col.usage': 'Usage reported',
  'admin.nodeDetail.installs.current': 'Current',
  'admin.nodeDetail.installs.enrollment': 'Enrollment {id}',
  'admin.nodeDetail.installs.notRetired': 'Not retired',
  'admin.nodeDetail.installs.usage': 'Upload {up}, download {down}',
  'admin.nodeDetail.installs.lastReport': 'Last report: {time}',
  'admin.nodeDetail.installs.noReport': 'Last report: none yet',
  'admin.nodeDetail.usageOutbox.informationalNote':
    'From the node’s latest report. These figures do not affect whether the node is safe or can serve members.',
  'admin.nodeDetail.usageOutbox.absent': 'This server does not report this yet',
  'admin.nodeDetail.usageOutbox.null': 'No report yet',
  'admin.nodeDetail.usageOutbox.unackedLabel':
    'Records and bytes control has not confirmed',
  'admin.nodeDetail.usageOutbox.ackedThroughLabel':
    'Record numbers confirmed by control / saved on the node',
  'admin.nodeDetail.usageOutbox.oldestUnackedAgeLabel':
    'Age of the oldest unconfirmed record when reported',
  'admin.nodeDetail.usageOutbox.archiveBytesLabel':
    'Size of confirmed records kept on the node',
  'admin.nodeDetail.usageOutbox.observedAtLabel': 'Reported at',
  'errorBoundary.body':
    'Try again. If it keeps happening, reload the page, and ask for help if that does not fix it.',
  'errorBoundary.details': 'Technical details',
  'app.nav.primary': 'Primary navigation',
  'app.nav.menu': 'Menu',
  'admin.overview.loading': 'Loading the overview…',
  'admin.nodeDetail.loading': 'Loading this node…',
  'admin.memberDetail.loading': 'Loading this member…',
  'admin.enrollment.detail.loading': 'Loading this enrollment…',
  'admin.updates.loading': 'Loading releases and the update batch…',
  'admin.fup.loading': 'Loading the fair-use policy…',
  'admin.dns.loading': 'Loading the DNS policy…',
  'admin.policies.activationReasonLabel': 'Activation reason',
  'admin.policies.col.definition': 'Definition / type',
  'admin.policies.col.active': 'Active revision / generation',
  'admin.policies.col.revisions': 'Revisions',
  'admin.policies.col.action': 'Action',
  'admin.policies.reasonLabel': 'Reason',
  'admin.enrollment.detail.plannedName': 'Planned name',
  'admin.enrollment.detail.plannedRegion': 'Planned region',
  'admin.enrollment.detail.expiresAt': 'Expires',
  'admin.enrollment.detail.secretAvailable': 'Secret still viewable',
  'admin.enrollment.detail.consumedAt': 'Used at',
  'admin.enrollment.detail.revokedAt': 'Revoked at',
  'admin.enrollment.detail.secretLost':
    'If the code is lost before a node uses it, revoke this enrollment and create a new one.',
  'admin.enrollment.detail.preinstalledNetwork':
    'The box enrolls by itself the first time it starts with the code in place. Its network must give it an address and DNS, its clock must show the correct time, and it must be able to reach control. It cannot get past a captive portal, a sign-in page or a network that blocks outgoing connections.',
  'admin.enrollment.detail.deliveryInstaller': 'Install script',
  'admin.enrollment.detail.deliveryPreinstalled': 'Pre-installed box',
  'admin.enrollment.detail.plannedGroups': 'Planned groups',
  'admin.enrollment.detail.notes': 'Notes',
  'admin.enrollment.detail.createdAt': 'Created',
  'admin.enrollment.revoke.title': 'Revoke this enrollment?',
  'admin.enrollment.revoke.explain':
    'The install command that carries this enrollment code stops working, and no node can enroll with it. This cannot be undone; create a new enrollment to install the node later.',
  'admin.enrollment.revoke.reason': 'Reason for revoking (saved in the audit log)',
  'admin.enrollment.revoke.confirm': 'Revoke enrollment',
  'admin.enrollment.revoke.cancel': 'Keep the enrollment',
  'admin.dns.rules.col.domain': 'Domain',
  'admin.dns.rules.col.action': 'Action',
  'admin.dns.rules.col.includeSubdomains': 'Includes subdomains',
  'admin.dns.rules.col.reason': 'Reason',
  'admin.dns.rules.action.block': 'Block',
  'admin.dns.rules.action.allow': 'Allow',
  'admin.dns.rules.reason.adminRule': 'Added by an admin',
  'admin.dns.rules.reason.falsePositive': 'A threat feed blocked it by mistake',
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
  'admin.fup.overrideCol.rates': 'Download / upload',
  'admin.fup.overrideCol.validUntil': 'Valid until',
  'admin.fup.overrideEnded': 'Ended {time}',
  'admin.fup.overridesEndedNote':
    'An override that has ended no longer changes any speed. The next revision leaves it out; earlier revisions keep it.',
  'admin.fup.removeOverrideFor': 'Remove the override for member {member}',
  'admin.fup.planCodeLabel': 'Plan code',
  'admin.fup.planDeviceLimitLabel': 'Device limit',
  'admin.fup.planPriceLabel': 'Price in minor units, such as cents',
  'admin.fup.planCurrencyLabel': 'Currency',
  'admin.fup.planStartsFrom':
    'Starts from revision {revision} of plan {code}. Members see a change only after you activate the new revision below.',
  'admin.fup.planFirst':
    'No plan yet. Fill in every field to create the first one, then activate it below.',
  'admin.fup.planPins':
    'Uses fair-use policy revision {fairUse} and DNS profile revision {dns}.',
  'admin.fup.planNameZhLabel': 'Plan name in Chinese',
  'admin.fup.planNameEnLabel': 'Plan name in English (optional)',
  'admin.fup.planIntervalLabel': 'How often members pay',
  'admin.fup.planInterval.choose': 'Choose',
  'admin.fup.planInterval.month': 'Every month',
  'admin.fup.planInterval.year': 'Every year',
  'admin.fup.planPriceRefLabel': 'Stripe price ID',
  'admin.fup.planPriceRefHint':
    'The ID of the price you created in Stripe for this plan. It starts with price_. Live payments have not been tested. Match the price to live_mode in your members configuration.',
  'admin.fup.planExitGroupsLabel': 'Exit groups members on this plan may use',
  'admin.fup.planGroupNotListed': 'Not in the group list',
  'admin.fup.planGroupsLoading': 'Loading exit groups…',
  'admin.fup.planNoGroups': 'There are no exit groups yet. Create one first:',
  'admin.fup.planRateKept': 'Keeps the plan speed limit of {down} down and {up} up.',
  'admin.fup.planCreated':
    'Plan revision {revision} is created. Activate it below so members see it.',
  'admin.fup.planProblemsTitle': 'Check these fields:',
  'admin.fup.overrideNoAdmin':
    'This sign-in does not say which admin you are, so the override cannot record who added it. Sign out and sign in again.',
  'admin.memberDetail.grants.col.id': 'Grant ID',
  'admin.memberDetail.grants.col.source': 'Source',
  'admin.memberDetail.grants.source.adminGrant': 'Admin grant',
  'admin.memberDetail.grants.source.trial': 'Trial',
  'admin.memberDetail.grants.source.compensation': 'Compensation',
  'admin.memberDetail.grants.source.migration': 'Migration',
  'admin.memberDetail.grants.col.reason': 'Reason',
  'admin.memberDetail.grants.col.window': 'Valid period',
  'admin.memberDetail.grants.title': 'Manual access grants',
  'admin.memberDetail.grants.none': 'This member has no manual access grants.',
  'admin.memberDetail.grants.col.standing': 'Status',
  'admin.memberDetail.grants.col.action': 'Action',
  'admin.memberDetail.grants.history': 'Audit history',
  'admin.memberDetail.grants.standing.active': 'In effect',
  'admin.memberDetail.grants.standing.upcoming': 'Starts later',
  'admin.memberDetail.grants.standing.ended': 'Ended',
  'admin.memberDetail.grants.standing.withdrawn': 'Withdrawn',
  'admin.memberDetail.grants.withdrawnAt': 'Withdrawn {time}',
  'admin.memberDetail.grants.withdrawBtn': 'Withdraw',
  'admin.memberDetail.grants.withdrawTitle': 'Withdraw this access grant?',
  'admin.memberDetail.grants.withdrawExplain':
    'This grant ({source}) ends now instead of {end}. The member keeps only the access their subscription and other grants give.',
  'admin.memberDetail.grants.withdrawReason':
    'Reason for withdrawing (saved in the audit log)',
  'admin.memberDetail.grants.withdrawConfirm': 'Withdraw access grant',
  'admin.memberDetail.grants.withdrawCancel': 'Keep the grant',
  'admin.nodes.filter.searchPlaceholder': 'Name, region or node ID',
  'admin.nodes.loading': 'Loading nodes…',
  'admin.nodes.loadFailed': 'Nodes could not be loaded. See the error above.',
  'admin.nodes.noneYet':
    'No nodes yet. Add a node enrollment to get the one-time code a new node uses to join.',
  'admin.nodes.noneInFilters': 'No nodes match these filters.',
  'admin.nodes.noMatch': 'No node name, region or ID contains the search text.',
  'admin.nodes.searchScope':
    'Searched every node that fits the filters. Matches: {matched} of {read}.',
  'admin.nodes.searchCutShort':
    'Searched only the first {read} nodes that fit the filters, so a match may be missing. Matches: {matched}. Choose filters to narrow the list.',
  'common.pagination.page': 'Page {page}',
  'common.unknown': 'Unknown',
  'common.yes': 'Yes',
  'common.no': 'No',
  'common.version': 'Version: {version}',
  'admin.audit.requestRef': 'Request {id}',
  'admin.audit.operationRef': 'Operation {id}',
  'admin.audit.showProgress': 'Show progress',
  'admin.audit.openEnrollmentPage': 'Open enrollment page',
  'admin.audit.openMemberPage': 'Open member page',
  'admin.audit.openActingNodePage': 'Open page of the node that did this',
  'admin.audit.progressTitle': 'Progress of this change: {action}',
  'admin.audit.progressLoading': 'Reading the progress…',
  'admin.audit.progressClose': 'Close progress',
  'admin.audit.changes.none': 'No changes recorded',
  'admin.audit.changes.notSet': 'not set',
  'admin.audit.changes.hidden': 'hidden',
  'admin.audit.actor.admin': 'Admin',
  'admin.audit.actor.member': 'Member',
  'admin.audit.actor.node': 'Node',
  'admin.audit.actor.system': 'System',
  'admin.audit.result.succeeded': 'Succeeded',
  'admin.audit.result.failed': 'Failed',
  'admin.audit.result.denied': 'Denied',
  'admin.audit.resource.node': 'Node',
  'admin.audit.resource.enrollment': 'Node enrollment',
  'admin.audit.resource.exit': 'Exit',
  'admin.audit.resource.member': 'Member',
  'admin.audit.resource.memberDevice': 'Member device',
  'admin.audit.resource.entitlementGrant': 'Access grant',
  'admin.audit.resource.policyDefinition': 'Policy',
  'admin.audit.resource.policyRevision': 'Policy revision',
  'admin.audit.resource.release': 'Release',
  'admin.audit.resource.updateBatch': 'Update batch',
  'admin.audit.resource.updateTarget': 'Update target node',
  'admin.audit.resource.checkoutSession': 'Checkout',
  'admin.audit.resource.fleetConfig': 'Fleet settings',
  'admin.audit.resource.adminIdentity': 'Admin account',
  'admin.audit.resource.memberGroup': 'Group',
  'admin.audit.action.billing.checkout': 'Start checkout',
  'admin.audit.action.billing.checkout_closed': 'Close unpaid checkout link',
  'admin.audit.action.billing.checkout_completed':
    'Payment provider created the checkout page',
  'admin.audit.action.billing.portal': 'Ask for the billing management page',
  'admin.audit.action.billing.portal_completed':
    'Payment provider created the billing management page',
  'admin.audit.action.billing.reconciled':
    'Update subscription from the payment provider',
  'admin.audit.action.bootstrap.claimed': 'Node collected its NetBird setup key',
  'admin.audit.action.device.authorization.external_withdrawal':
    "Device's NetBird access found removed",
  'admin.audit.action.device.authorize': 'Authorize device',
  'admin.audit.action.device.revoke': 'Revoke device',
  'admin.audit.action.dns.feed.refresh_failed': 'Threat feed refresh failed',
  'admin.audit.action.dns.feed.refreshed': 'Refresh threat feed',
  'admin.audit.action.dns.publish': 'Build resolver document from the DNS profile',
  'admin.audit.action.dns.publish_failed': 'Resolver document could not be built',
  'admin.audit.action.dns.withdraw': 'Withdraw resolver document',
  'admin.audit.action.enrollment.consumed': 'Node used its enrollment code',
  'admin.audit.action.enrollment.created': 'Create node enrollment code',
  'admin.audit.action.enrollment.revoked': 'Revoke enrollment code',
  'admin.audit.action.fleet_config.update': 'Change fleet settings',
  'admin.audit.action.fup.generation.issued': 'Send fair-use limits to nodes',
  'admin.audit.action.fup.override.revoked': 'Remove fair-use override',
  'admin.audit.action.fup.override.set': 'Add fair-use override',
  'admin.audit.action.fup.tier.relaxed': 'Relax fair-use tier',
  'admin.audit.action.group.create': 'Create group',
  'admin.audit.action.identity_binding.created': 'Link sign-in identity to member',
  'admin.audit.action.identity_binding.proof_updated': 'Refresh sign-in identity check',
  'admin.audit.action.identity_binding.rejected': 'Refuse sign-in identity',
  'admin.audit.action.member.close': 'Close member account',
  'admin.audit.action.member.entitlement_changed': "Recalculate member's service status",
  'admin.audit.action.member.grant': 'Grant access',
  'admin.audit.action.member.grant_revoke': 'Withdraw access grant',
  'admin.audit.action.member.nodes_completed': "Every node applied the member's change",
  'admin.audit.action.member.patch': 'Change member settings',
  'admin.audit.action.member.policy_compiled': "Compile member's access policy",
  'admin.audit.action.member.register': 'Register member',
  'admin.audit.action.netbird.observed': 'Read back NetBird access',
  'admin.audit.action.netbird_peer.withdraw_paid_groups':
    'Remove paid groups from a NetBird peer',
  'admin.audit.action.netbird_route.disable': 'Turn off a NetBird route',
  'admin.audit.action.node.desired_state_compiled': 'Compile node settings',
  'admin.audit.action.node.disable': 'Stop exit forwarding',
  'admin.audit.action.node.generation_hold.escalated': 'Node kept old settings too long',
  'admin.audit.action.node.identity.conflict':
    'Node identity seen from two places at once',
  'admin.audit.action.node.identity_withdrawal_failed':
    "Removing node's NetBird identity failed",
  'admin.audit.action.node.identity_withdrawn': "Remove node's NetBird identity",
  'admin.audit.action.node.lease_renewed': 'Renew node serving lease',
  'admin.audit.action.node.observation_applied': 'Record node report',
  'admin.audit.action.node.operation_target_acknowledged': 'Node confirmed the change',
  'admin.audit.action.node.operation_target_unconfirmed':
    'Node did not confirm the change',
  'admin.audit.action.node.peer_discovered': "Find node's NetBird peer",
  'admin.audit.action.node.peer_discovery_failed': "Finding node's NetBird peer failed",
  'admin.audit.action.node.publish': 'Publish exit',
  'admin.audit.action.node.resolver_document_issued': 'Send resolver document to node',
  'admin.audit.action.node.retired': 'Retire node',
  'admin.audit.action.node.revoke_isolation_pending':
    'Revoked node not yet confirmed isolated',
  'admin.audit.action.node.revoke_isolation_resolved': 'Revoked node confirmed isolated',
  'admin.audit.action.node.revoked': 'Revoke node identity',
  'admin.audit.action.node.unpublish': 'Unpublish exit',
  'admin.audit.action.node.update': 'Change node settings',
  'admin.audit.action.outbox.dead_letter':
    'Background job stopped after repeated failures',
  'admin.audit.action.policy.activate': 'Activate policy revision',
  'admin.audit.action.policy.revision.create': 'Create policy revision',
  'admin.audit.action.release.register': 'Register release',
  'admin.audit.action.release.verify': 'Check release signature and files',
  'admin.audit.action.release_support.activate': 'Activate release support list',
  'admin.audit.action.retention.purge': 'Delete records past their keep period',
  'admin.audit.action.session.login': 'Sign in',
  'admin.audit.action.session.logout': 'Sign out',
  'admin.audit.action.update_batch.create': 'Start updating all nodes',
  'admin.audit.action.update_batch.first_sync': 'Bring a new node to the current release',
  'admin.audit.action.update_batch.retry': 'Retry failed nodes in an update',
  'admin.audit.action.update_observation.unexpected_release':
    'Node reported an unexpected release',
  'admin.audit.action.update_result.accept': "Accept node's update result",
  'admin.audit.action.update_result.conflict': 'Node sent a conflicting update result',
  'admin.audit.action.update_result.rollback_refused':
    "Refuse node's rollback to a release that may not run",
  'admin.audit.action.usage.adjustment.create': 'Adjust member usage',
  'admin.audit.action.usage.ingest_rejected': 'Refuse node usage report',
  'admin.audit.action.usage_ledger.begin_recovery':
    'Begin usage recovery after a restore',
  'admin.audit.action.usage_ledger.complete_recovery': 'Complete usage recovery',
  'admin.audit.action.usage_ledger.freeze': 'Freeze usage ledger',
  'admin.audit.action.usage_ledger.queue_projection_rebuild':
    'Queue a rebuild of usage totals',
  'admin.audit.action.worker.hold': 'Hold background work',
  'admin.audit.action.worker.release': 'Resume background work',
  'admin.dns.feed.ruleCount': 'Rules: {count}',
  'admin.dns.feed.age': 'Age: {age}',
  'admin.dns.feed.failures': 'Consecutive failures: {count}',
  'admin.dns.feed.lastAttempt': 'Last attempt: {at}',
  'admin.dns.feed.nextDue': 'Next attempt: {at}',
  'admin.dns.feed.noLastGood': 'No verified copy yet',
  'admin.dns.feed.notScheduled': 'Not scheduled yet',
  'admin.dns.feed.updated': 'Last updated: {at}',
  'admin.dns.feed.errorCode': 'Error code {code}',
  'admin.dns.feed.error.dependencyUnavailable':
    'Control could not download the list: the feed address did not answer, answered with an error, or stopped part way.',
  'admin.dns.feed.error.hashMismatch':
    'The first download does not match the approved copy, so control did not use it.',
  'admin.dns.feed.error.payloadTooLarge':
    'The downloaded list is larger than this feed or control allows, so control did not use it.',
  'admin.dns.feed.error.validationFailed':
    "The download or this feed's settings did not pass control's checks, so control did not use it. The address may be one control will not fetch, today may be outside the approved dates, or the list may be unreadable, empty or too different from the approved copy.",
  'admin.dns.feed.error.internalError':
    'The refresh failed for a reason control does not show.',
  'admin.dns.feedSource.title': 'Feed sources and approval',
  'admin.dns.feedSource.note':
    'Control downloads a feed, and serves a DNS profile that uses it, only while the feed is approved. Tests used sample lists. Check your provider’s feed before enabling it.',
  'admin.dns.feedSource.col.feed': 'Feed',
  'admin.dns.feedSource.col.blocks': 'What it blocks',
  'admin.dns.feedSource.col.source': 'Source address',
  'admin.dns.feedSource.col.license': 'License',
  'admin.dns.feedSource.col.approval': 'Approval',
  'admin.dns.feedSource.none': 'No threat feeds yet.',
  'admin.dns.feedSource.notActive': 'Not in use: no revision is active',
  'admin.dns.feedSource.waiting': 'Revision {revision} is waiting to be activated',
  'admin.dns.feedSource.listSeparator': ', ',
  'admin.dns.feedSource.commercialBasis': 'Why it may be used: {basis}',
  'admin.dns.feedSource.attribution': 'Attribution: {text}',
  'admin.dns.feedSource.approval.notStarted': 'Not approved yet',
  'admin.dns.feedSource.approval.approved': 'Approved',
  'admin.dns.feedSource.approval.ended': 'Approval ended',
  'admin.dns.feedSource.period': 'From {from} until {until}',
  'admin.dns.feedSource.timeLeft': 'Time left: {duration}',
  'admin.dns.feedSource.notStartedNote':
    'Control does not download this feed, or serve a DNS profile that uses it, until the approval starts.',
  'admin.dns.feedSource.endedNote':
    'Control no longer downloads this feed or serves a DNS profile that uses it. To use it again, save and activate a revision with a later end date.',
  'admin.dns.previewDetail': 'Checked as {query}, matched by the rule for {source}',
  'admin.dns.previewQueryOnly': 'Checked as {query}',
  'admin.dns.previewFixFalseBlock':
    'If an enabled threat feed blocks this domain by mistake, add an allow rule for it. Activate a profile revision that references the updated rule set, then check that the nodes applied it.',
  'admin.dns.previewAllowBtn': 'Allow this domain',
  'admin.dns.previewBlockWins':
    'An allow rule cannot override a block rule. To let this domain through, the block rule for {source} has to come out of the rule set.',
  'admin.dns.previewWaitingAllows':
    'Revision {revision}, waiting to be published, allows this domain by the rule for {source}.',
  'admin.dns.previewWaitingBlocks':
    'Revision {revision}, waiting to be published, blocks this domain by the rule for {source}.',
  'admin.dns.previewWaitingNoRule':
    'Revision {revision}, waiting to be published, has no rule for this domain.',
  'admin.dns.previewRemoveBlockBtn': 'Remove this block rule',
  'admin.dns.rules.col.change': 'Change',
  'admin.dns.removeRule': 'Remove',
  'admin.dns.removeRuleFor': 'Remove the rule for {domain}',
  'admin.dns.removeRuleTitle': 'Remove the rule for {domain}?',
  'admin.dns.removeRuleExplain':
    'If the profile uses this rule, publish the rule set and a profile revision that references it. The resolvers keep using it until you publish that revision. Check whether each node applied it.',
  'admin.dns.removeRuleReason': 'Reason for removing the rule',
  'admin.dns.removeRuleKeep': 'Keep the rule',
  'admin.dns.removeRuleConfirm': 'Remove rule',
  'admin.dns.rulesTitle': 'Active rule set ({count})',
  'admin.dns.pendingRulesTitle':
    'Revision {revision} is waiting to be published ({count} rules)',
  'admin.dns.pendingRulesNote':
    'Rules you add or remove change this revision. The active DNS profile keeps its own revision references.',
  'admin.updates.releaseOption': '{version} (sequence {sequence} · {arch})',
  'admin.updates.releases.title': 'Registered releases',
  'admin.updates.releases.none': 'No release is registered yet.',
  'admin.updates.releases.col.release': 'Release',
  'admin.updates.releases.col.architectures': 'Architectures',
  'admin.updates.releases.col.signature': 'Signature check',
  'admin.updates.releases.col.support': 'Approval for updates',
  'admin.updates.releases.col.serving': 'Nodes may keep running it',
  'admin.updates.releases.col.compatibility': 'Compatibility',
  'admin.updates.releases.col.registered': 'Registered',
  'admin.updates.releases.sequence': 'Sequence {sequence}',
  'admin.updates.releases.fleetDefault': 'Fleet default',
  'admin.updates.releases.controlApi': 'Control API version {major}',
  'admin.updates.releases.minimumUpdater': 'Needs updater {version} or later',
  'admin.updates.releases.stateSchema': 'Node state schema {from} → {to}',
  'admin.updates.support.approved': 'Approved',
  'admin.updates.support.notApproved': 'Not approved',
  'admin.updates.support.revoked': 'Revoked',
  'admin.updates.resultPending': 'Pending',
  'admin.updates.targetSummary': 'Node {node} · generation {generation} · state',
  'admin.updates.healthLabel': 'Health:',
  'admin.updates.policyRefsNone': 'None (0)',
  'admin.updates.state.queued': 'Queued',
  'admin.updates.state.waitingOnline': 'Waiting for the node to come online',
  'admin.updates.state.downloading': 'Downloading',
  'admin.updates.state.verifying': 'Verifying',
  'admin.updates.state.applying': 'Applying',
  'admin.updates.state.checking': 'Checking health',
  'admin.updates.state.succeeded': 'Updated',
  'admin.updates.state.alreadyCurrent': 'Already on this release',
  'admin.updates.state.failed': 'Failed',
  'admin.updates.state.rolledBack': 'Rolled back',
  'admin.updates.state.superseded': 'Replaced by a newer batch',
  'admin.updates.state.supersededIncarnation': 'Replaced after a reinstall',
  'admin.updates.state.cancelled': 'Cancelled',
  'admin.updates.state.cancelledRevoked': 'Cancelled because the node was revoked',
  'admin.updates.state.cancelledRetired': 'Cancelled because the node was retired',
  'admin.updates.batchState.accepted': 'Accepted',
  'admin.updates.batchState.waiting': 'Waiting for nodes to come online',
  'admin.updates.batchState.running': 'Running',
  'admin.updates.batchState.completed': 'Completed',
  'admin.updates.batchState.completedWithExceptions': 'Completed with exceptions',
  'admin.updates.healthCheck.processes': 'Services running',
  'admin.updates.healthCheck.identityAndState': 'Identity and state',
  'admin.updates.healthCheck.internetOnly': 'Internet-only routing',
  'admin.updates.healthCheck.dnsPolicy': 'DNS policy',
  'admin.updates.healthCheck.tunnelProbe': 'Tunnel probe',
  'admin.updates.healthResult.passed': 'Passed',
  'admin.updates.healthResult.failed': 'Failed',
  'admin.updates.healthResult.notRun': 'Not run',
  'admin.updates.onlineAtStart': 'Online',
  'admin.updates.offlineAtStart': 'Offline',
  'admin.updates.rowPolicyGen': 'Policy generation:',
  'admin.updates.rowPolicyRefs': 'Policy references:',
  'admin.updates.previousReleaseLabel': 'Previous release:',
  'admin.updates.candidateHealthLabel': 'New release health checks:',
  'admin.fup.activeRevision': 'Active revision {revision} (generation {generation})',
  'admin.groups.namePlaceholder': 'Asia Premium Exits',
  'admin.memberDetail.authorizedDevices': 'Authorized devices: {count} / {limit}',
  'admin.members.fupAdjusted': 'Adjusted, tier {index}',
  'admin.members.fupNormal': 'Normal',
  'admin.members.fupNoTier': 'No tier applied',
  'admin.members.paidThrough': 'Paid through: {date}',
  'admin.members.suspendedFlag': 'Suspended: {value}',
  'admin.nodeDetail.savedDataOnly':
    'Saved. The name, region and notes stay on the control server, so the node has nothing to apply.',
  'admin.nodeDetail.peerRef': 'peer {peer}',
  'admin.nodeDetail.releaseObserved': 'Current {current} / last good {lastGood}',
  'admin.nodeDetail.releaseNotReported': 'not reported',
  'admin.nodeDetail.noReleaseTargeted': 'No release targeted',
  'admin.nodeDetail.capacityNotSet': 'Not set',
  'admin.nodeDetail.updateSummaryNoBatch':
    'Not part of a batch · generation {generation} · state {state}',
  'admin.nodeDetail.forwardingObserved': 'Forwarding: {value}',
  'admin.nodeDetail.capacityValue': 'Up {up} / down {down}',
  'admin.nodeDetail.safetyCheck': 'Safety check: {safety}',
  'admin.nodeDetail.status.title': 'Node status',
  'admin.nodeDetail.status.control': 'Connection to control',
  'admin.nodeDetail.status.dataHealth': 'Member traffic path check',
  'admin.nodeDetail.status.provisioning': 'Settings on the node',
  'admin.nodeDetail.status.platform': 'System',
  'admin.nodeDetail.status.platformValue': '{os} {version}, {arch}',
  'admin.nodeDetail.status.exitIpv4': 'Exit address seen (IPv4)',
  'admin.nodeDetail.status.exitIpv6':
    'Exit address seen (IPv6, member forwarding blocked)',
  'admin.nodeDetail.status.appExitName': 'Exit name in the NetBird app',
  'admin.nodeDetail.status.addedAt': 'Added',
  'admin.nodeDetail.status.retiredAt': 'Retired',
  'admin.nodeDetail.drift.title': 'Differences from the target state',
  'admin.nodeDetail.drift.none': 'No differences recorded.',
  'admin.nodeDetail.updateSummary':
    'Batch {batch} · generation {generation} · state {state}',
  'admin.nodeDetail.updateSummaryRelease':
    'Update to {release} · generation {generation} · state {state}',
  'admin.nodeDetail.feedEvidence': '{feed} ({rules} rules, sha256 {sha}…)',
  'admin.nodeDetail.checksLabel': 'Checks:',
  'admin.nodeDetail.checkResult': '{check}: {result}',
  'admin.nodeDetail.checkResultSeparator': ', ',
  'admin.nodeDetail.checkName.sourceBinding': 'Member address binding',
  'admin.nodeDetail.checkName.meterPath': 'Usage metering',
  'admin.nodeDetail.checkName.qos': 'Speed limits',
  'admin.nodeDetail.checkName.lease': 'Serving lease',
  'admin.nodeDetail.checkName.policySignature': 'Signed policy',
  'admin.nodeDetail.checkName.releaseSupported': 'Supported release',
  'admin.nodeDetail.checkName.storage': 'Storage',
  'admin.nodes.publicationDesired': 'Target:',
  'admin.nodes.publicationObserved': 'Reported:',
  'admin.policies.confirmSummary':
    'Definition {code} ({type}) · version "{etag}" · active revision {active} → target revision #{target} ({targetId})',
  'admin.policies.currentRevisionTitle': 'Current active revision ({revision})',
  'admin.policies.targetRevisionTitle': 'Target revision (#{revision})',
  'admin.policies.resourceVersion': 'version {version}',
  'admin.policies.activeSummary': 'Active #{revision} (generation {generation})',
  'admin.policies.noActiveSummary': 'No active revision (generation {generation})',
  'admin.policies.noActiveRevisionPayload': 'No revision is active yet.',
  'member.usage.exactBytes': '{bytes} bytes exactly',
};
