# Members, entitlement, devices and billing

These packages implement the central Go services for §2, §9, §14.2–5, §15.1–2,
§15.5.2–3, §16.1–2 and §17.4.2. HTTP/session and worker adapters are described in
[the member integration guide](../members/README.md); that guide lists the
remaining binary startup hooks and node-enforcement boundary. No provider credentials, card fields or hosted checkout URLs
are emitted to logs; the packages do not install a logger.

## Entitlement state machine

`entitlement.Compute` is a pure function of explicit time, member state,
suspension, a plan revision, subscription facts and finite grants. `Store.Recompute`
locks the member, loads the sources, compares canonical JSON, and writes the
projection, immutable history, audit and exactly one policy event only when the
result changed. The caller owns the transaction. All source writers use the
same member lock. Member status is the coarse projection (`active` includes
period-end cancellation/grace); the detailed state remains in `entitlements`.
Every changed entitlement projection increments the member ETag version. Time-only changes are processed
by `Store.Sweep` using persisted `next_transition_at` deadlines.

| Input / transition | Result and service behavior |
| --- | --- |
| Login or checkout without paid invoice/grant | `pending_payment`, no service interval |
| Current paid service period | `active`, finite invoice-derived deadline |
| Period-end cancellation before deadline | `cancel_at_period_end`, paid rights remain |
| Cancellation reaches deadline | `expired`, withdraw all peers/node allow sets |
| `past_due` without a usable paid period/grace | `past_due`, deny |
| Approved grace after paid period | `grace` until the separately recorded end |
| Grace reaches its end | `expired`, deny |
| Finite manual/trial/compensation/migration grant | `active` during its interval, preserves billing facts |
| Full refund | Apply the configured policy to that invoice's original interval |
| Partial refund | Record it; do not derive or subtract service time |
| Manual suspension, including later successful payment | `suspended`; payment cannot clear the manual decision |
| Resume | Recompute from current facts; resume itself never grants time |
| Close | `closed`; tombstone account/devices and close their IP bindings |

Overlapping or adjacent periods of the same plan may form a continuous service
interval. Disconnected future periods never bridge a gap. Different simultaneously
active plan revisions are rejected as ambiguous rather than combined into wider
rights. A grant with no current plan needs an explicit `plan_revision_id`.
There is no automatic trial from a provider's `trialing` status; zero-value
trial invoices are recorded as `trial_invoice` and do not create paid entitlement. Trial entitlement
requires a finite reasoned grant. Existing authorized devices continue to count
against the limit while their member is suspended or expired; device revocation
releases a slot immediately in the local transaction.

`entitlement.Config` is mandatory: grace duration/reason, maximum grant/trial
length and configurable device default. `entitlement.TestConfig()` is **TEST ONLY**
(72-hour grace, seven-day trial maximum, 366-day grant maximum, three devices).
These are **待決策**, except the recommended configurable device default of 3.
Production must supply approved values. Zero grace/trial durations disable them.
No arbitrary far-future grant, permanent grace or node lease can create service
rights. Changing limits requires reviewing already issued grants/grace periods.

## Payment pipeline and recovery

1. Verify the provider signature over the exact raw body before parsing or
   persisting anything. Remove card/payment-method metadata before storage; reject unexpected full
   card inputs or credentials. A payload that is not exactly one JSON value, that
   repeats a member name within an object or that is itself a card object is
   refused, and member names are compared with `strings.EqualFold`, as Go's JSON
   decoder matches them, so no spelling the decoder accepts for a card member's name
   hides card data from the scrub (#674). Configure only the required event types
   and do not expand payment methods into webhooks.
2. Encrypt the authenticated, minimized payload with AES-256-GCM. Raw bytes are
   retained unchanged when no card metadata needs removal. For an event whose type
   billing does not route, only the members that identify the event are kept: `id`,
   `object`, `type`, `api_version`, `livemode` and `created`, each only with a value
   of the kind Stripe sends (#676). The encrypted envelope has a key ID, random
   nonce and ciphertext; provider/event identity is authenticated associated data.
   `UNIQUE(source,external_event_id)` is the durable dedupe key. Only return 2xx
   after the insert commits. A conflicting body under the same event ID fails with
   idempotency conflict. The digest always covers the original authenticated raw
   bytes through a canonical JSON base64 envelope, accommodating provider decimals
   without float parsing.
3. `ProcessOne` claims pending/failed work with a recoverable lease, then fetches
   the provider's **current** subscription and invoice/refund state. Webhook event
   type and `created` never select a newer state or add a fixed number of days.
4. A second lease serializes reads for each subscription. A stale worker cannot
   commit after lease expiry or replacement. No provider call runs in a database
   transaction. In one transaction, lock the member, verify the lease, append
   billing evidence, rebuild the paid intervals, update the subscription,
   recompute entitlement, append audit and enqueue changed policy.
5. Paid invoice and refund references are unique permanently. Retries never add
   the same period twice. Existing recorded paid evidence is retained when a
   late event or a provider listing omits a newer invoice. Conflicting immutable
   invoice facts fail closed. Reconciliation anomalies are sanitized codes.
6. Failed inbox work retries after a bounded delay; expired claims are reclaimable.
   The host worker should apply backoff to provider errors, drain available work,
   and schedule periodic reconciliation/sweeps. `Reconcile(runID,after,limit)`
   pages through known subscriptions and durably queues synthetic events. Reusing
   a run ID deduplicates scheduling. Canceled subscriptions are included so later
   refunds can be found. Successful processing sets `last_reconciled_at`.

`Vault` supports overlapping key IDs for rotation. `NewVaultFromFile` reads a
32-byte raw key from a service-readable file. Keep old keys until ciphertext
retention expires; back up keys independently from the database. Key and file
errors omit file paths and payloads. Never put a key in a URL or environment log.
No billing retention period is invented here: it remains a production decision.

New subscriptions bind through `fvpn_checkout_id` metadata set by the server,
then validated against the stored checkout intent, pinned plan/price and central
customer mapping. Unknown subscriptions without this proof stay unprovisioned.
`billing_customers` is unique by member/provider and provider/customer. Portal
session creation derives the customer exclusively from this table. Return URLs
match an explicit HTTPS URL allowlist exactly; return pages only poll the central
state and cannot create billing evidence or entitlement.

A member whose primary subscription is active (`is_primary AND is_active`, the
condition of `subscriptions_primary_active_key`) cannot start a checkout: the
request answers 409 `STATE_CONFLICT` and writes no session, operation or audit row
(#677). The check runs under the member row lock, because the subscription a
second checkout created could never bind while the provider still charged for it.
Such a member manages the subscription in the billing portal; once the
subscription stops being active, a checkout works again.

A checkout started before the subscription became active stops working once it is:
a read of its session or a replay of its request answers the same 409, and a
checkout reserved but not yet created at the provider is never created. After the
worker syncs the subscription, it asks the provider to expire every checkout
session the member could still pay, ends each session row, and records
`billing.checkout_closed` for each session the provider expired; while the
provider is unavailable, the webhook event fails and is retried (#682).

Checkout intents and their operation references commit before calling the provider;
new sessions do not emit an outbox event. The response is synchronous 201 only
after the encrypted hosted result is persisted.
A stable UUID is also the provider idempotency key. Hosted responses are encrypted.
Ambiguous requests older than 23 hours are refused for operator reconciliation,
so a provider-pruned key cannot create an accidental second session. API adapters
must send `Cache-Control: no-store` for member/billing/secret-bearing responses.

## Subscription inventory after a restore

A point-in-time restore loses every subscription that started after the restore
point, and `billing.reconcile` only reads subscriptions the restored database
holds. `fvpn-billing-inventory` lists every Stripe subscription of the configured
account and mode, in every status, and compares each with the restored
`subscriptions`, `billing_sessions` and `billing_customers` rows. It reads the
members configuration that `control.json` names, uses control's DSN, reads the
database in one read-only, repeatable-read transaction and changes nothing at
Stripe. Without `-replay` it changes nothing in the database either:

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-billing-inventory -config /etc/fvpn/control.json -restore-point 2027-01-15T03:00:00Z
```

It prints one JSON line per subscription and then a summary. Each line has an
`action`:

| Action | Meaning | What to do |
|---|---|---|
| `expected` | The database holds the subscription. | Nothing; `billing.reconcile` reads its current state. |
| `replay` | The database lacks the subscription, but holds the checkout intent that its `fvpn_checkout_id` metadata names, with the same price, for a member that is not closed and has no other provider customer. | Run it again with `-replay`, below. Processing the queued event binds the subscription to that member through the normal path. |
| `manual` | The database lacks the subscription and cannot bind it: it has no checkout reference, its checkout intent was created after the restore point, its price or item shape differs, its member is closed, its member already has another active subscription, or its customer is mapped to another member. | Decide which member it belongs to. `member_id` names the checkout's member, or the member already mapped to its customer, when the database knows one. A member with another active subscription paid twice; the reason names the active subscription, and the line reads `replay` once that one is no longer active ([a second paid subscription](#a-second-paid-subscription)). |
| `review` | Nothing to grant: its first payment never completed (`incomplete_expired`), it is stored with another provider customer, or it is stored but Stripe's list for this key and mode does not include it. | Check the API key's account and mode, then the subscription itself. |

With `-replay`, the command also queues one synthetic billing event for each
`replay` line, through the inbox and `billing.inbox_received` dispatch that a
webhook uses, and marks the line `queued` with its `inbox_id`. The event is keyed
by the subscription ID, so a rerun queues nothing new and marks the line
`already_queued`. When the worker processes it, it fetches the subscription's
current state from Stripe and binds it through the stored checkout intent, as a
webhook for it would; Stripe's own event history is not needed, however old the
subscription is. `billing.inbox_received` is a recovery type, so this happens
while the ledger is still reconciling. `-replay` also needs the vault keys that
`members.json` names, which control already reads. Run the command again without
`-replay` once the worker has processed the queue; those lines then read
`expected`. Nothing queues `manual` lines.

`-restore-point` adds `created_after_restore_point` to each line. Exit status 3
means at least one `replay` or `manual` line, 2 a usage error and 1 any other
failure, including a subscription from the other mode in the list. A list longer
than 100,000 subscriptions fails rather than being cut. `-h` prints usage on
stderr and exits 0. Check `api_key_file`, webhook secret files and `live_mode`
first. A failed Stripe call reports the reason and any HTTP status without
printing the key.

A database failure reports the reason without the database address. If
`-replay` stops partway, the command reports how many replays or recoveries
it already queued. Repeat the same command. An `already_queued` line
identifies work that does not need a second queue entry.

### Provider events after the restore point

The subscription inventory restores what Stripe holds now for subscriptions the
database lacks. Subscriptions the database holds also changed after the restore
point: a renewal was paid, a payment failed, a refund went through. Stripe does
not send those webhooks again, because the lost database already acknowledged
them. `billing.reconcile` reads every stored subscription eventually; `-events`
finds the affected ones now:

```sh
runuser -u fvpn -- /usr/local/bin/fvpn-billing-inventory -config /etc/fvpn/control.json -restore-point 2027-01-15T03:00:00Z -events
```

It lists every Stripe event of the types billing processing routes
(`customer.subscription.*`, `invoice.*`, `checkout.session.completed` and
`charge.refunded`) created from 72 hours before the restore point, because
Stripe retries a failed live-mode delivery for up to three days, and compares
each with the restored inbox. Stripe lists events for 30 days only: the list
starts no earlier than that, `listed_from` in the summary says where it started,
and a restore point more than 30 days ago is refused. Each event line has an
`action`:

| Action | Meaning | What to do |
|---|---|---|
| `expected` | The inbox holds the event (`inbox` is `event`), or a recovery queued it earlier (`recovered`), and processing it succeeded. | Nothing. |
| `pending` | The inbox holds the event, but processing it has not succeeded yet; `inbox_status` is `pending`, `processing` or `failed`. | Wait for the worker. A `failed` line that stays failed is a billing anomaly to look into; the worker's `fvpn_worker_billing_inbox{status="failed"}` counts such events (#662). |
| `replay` | The inbox lacks the event, and its subscription is stored, or it names only a customer that has stored subscriptions. | Run it again with `-replay`. |
| `review` | The inbox lacks the event, but processing it would bind or grant nothing: its subscription is not stored, its customer has no stored subscription, or it names neither. | Run the subscription inventory above, which marks and can bind a subscription the database lacks. |

With `-replay`, the command queues one synthetic billing event for each
`replay` line, through the same inbox and `billing.inbox_received` dispatch, and
marks the line `queued` with its `inbox_id`. The event carries only the
subscription and customer. Processing it reads the current state of each stored
subscription it names from Stripe, as processing the original webhook would
have; nothing in the event body is taken as a grant. It is stored under
`recovered:` and the Stripe event ID, not the event ID itself, because an event
read from the list is not byte for byte the delivery Stripe signed: if Stripe
still delivers the event later, that delivery is stored and processed as usual
instead of being refused as a conflicting duplicate. A rerun queues nothing
new and reads the queued events as `pending` with `inbox` set to `recovered`,
until the worker has processed them and they read `expected`.

Exit status 3 means at least one `replay` or `pending` line; `review` lines do
not set it. A list longer than 100,000 events, or an event from the other mode,
fails the run before anything is printed or queued.

## A second paid subscription

A member has at most one active primary subscription. Checkout refuses a member
whose subscription is active, and binding a subscription expires the member's
other open checkouts, but two checkouts paid before either subscription binds
still create two subscriptions at Stripe, and Stripe takes both payments. The
worker binds the first. It refuses the second while the first is active
(`billing.ErrSecondSubscription`): the webhook stays `failed` with
`last_error_code` `MEMBER_ALREADY_SUBSCRIBED`, the dispatcher retries it like any
other failure, and it binds on a retry once the first is no longer active. The
subscription inventory lists the second subscription as `manual`, naming the
active one, while the first is active, and as `replay` after.

Nothing refunds either payment. Decide with the member which subscription to
keep, and cancel and refund the other at Stripe. If you end the first, the
second binds on a retry, or with `-replay` once its dispatch was dead-lettered.
If you end the second, it stays unbound while the first is active: its webhooks
stay `failed` with this code, and `fvpn_worker_billing_inbox{status="failed"}`
keeps counting them.

## Plan prices against Stripe

The member billing page shows the amount, currency and interval stored in the
plan revision; Stripe charges what the plan's `provider_price_ref` says, and
nothing at activation or checkout compares the two. `fvpn-billing-inventory
-prices` is the read-only check: it reads each offered plan's price with
`GET /v1/prices/{id}` and marks the plan `match` or `mismatch` with every
difference, using the same candidate query and `price_ids` allowlist as
checkout (`billing.CheckoutCandidates`). Exit status 3 means a mismatch or no
plan to offer. [Checking plan prices against Stripe](../members/README.md#checking-plan-prices-against-stripe)
gives the command and each line's meaning.

## Refund policy — 待決策

`billing.Config.FullRefundPolicy` is required. `revoke_original_period` removes a
fully refunded invoice's original service interval; independent payments/grants
remain. `keep_original_period` retains it. `billing.TestConfig()` chooses the first
policy **TEST ONLY**. Cumulative successful partial refunds can reach a full refund;
pending/failed refunds do not revoke. Individual refund amounts and original
invoice references are append-only. Partial refunds never imply hours/days.
`paid_through` stays the historical paid billing fact even after a full refund.

Amounts use integer `amount_minor` plus currency. `CurrencyDigits` is an explicit
supported-currency table and rejects unknown currencies; it handles zero-, two-
and three-decimal units without floating point. Extending the table requires a
review of provider currency rules and applicable amount limits. Prices and FUP
thresholds/rates have no production defaults in these packages.

## Service integration

- Construct `Actor` from verified central identity; never from request JSON.
  The control framework enforces OIDC audience/issuer, MFA, CSRF and request IDs.
- `members.Service`: `List`, `Get`, `Patch`, `Close`, `Grant`, `RevokeGrant`.
  PATCH takes the generated `api.MemberPatch`, an explicit resource version and
  command key. Validate unknown JSON fields at the HTTP boundary. Suspension
  requires a reason. Grant source and end are mandatory. Internal close/revoke
  APIs do not introduce extra contract HTTP endpoints.
- `devices.Service`: `ObserveAndAuthorize`, `AuthorizeDevice` (trusted observed
  peer only), member-scoped `List`/`Get`, `RevokeDevice`, `SyncDevice`/`SyncMember`.
  Row locking makes the last-slot race atomic; unmapped/setup-key peers cannot
  get member rights. Changed peer ownership/IP is denied pending explicit rebinding.
- `billing.CreatePlanRevision` takes generated `api.PlanPayload` and caller-owned
  definition/revision IDs in the policy store's transaction. It validates group,
  FUP and DNS references, and never edits old revisions/subscribers. Activate with
  the definition version. `ReadPlan`/`ListPlans` expose immutable/offered data.
- `billing.Service`: durable `Checkout`, `CreateBillingPortalSession`, scoped
  `SessionResult`, `Ingest`, `ProcessOne`, `Reconcile`, `FulfillSession`.
- Map domain errors via `pkg/apierr.Write`: invalid signature 401 `WEBHOOK_SIGNATURE_INVALID` (the binding OpenAPI
  contract overrides the task prose's 400); invalid payload 422 as required by the route; missing version 428; version conflict 412; foreign IDs
  404; device limit 409 `DEVICE_LIMIT_REACHED`; unavailable entitlement 403
  `FORBIDDEN`; idempotency conflict 409; provider errors 503. Never
  expose raw database/constraint/provider errors. Strict handlers now live in `internal/members/httpadapter`; see the member
  integration guide for composition and replay.
- Dispatch policy work as described in [EVENTS.md](EVENTS.md). Expiry and revocation
  of existing TCP/UDP flows require the node consumer; these central tests do not
  claim real gateway enforcement or convergence timing.

## Verification and acceptance scope

Run `make -f mk/billing.mk billing-verify`. Integration tests require
`FVPN_TEST_DATABASE_URL` and create/drop isolated databases using `dbtest`.
All test scratch is private disk storage under `.agent/tmp`; no tmpfs or host
network changes are used. No container is required when the shared test DSN exists.

| Acceptance | Automated evidence here | Evidence owned elsewhere / still required |
| --- | --- | --- |
| AT01 / ID01 / MEM01 | Verified cross-client binding, unmapped/setup-key rejection, member-scoped reads | Four real native clients, common-issuer setup, actual exit selection and controlled traffic |
| AT02 / MEM02 / MEM03 | Two simultaneous requests/one slot, exactly one winner; foreign read/revoke 404; revoke frees slot; adapter read-back failure does not complete | Gateway rejects loser; real NetBird adapter wiring |
| AT03 / BILL01 / BILL03 / ENT01 | Ten duplicate deliveries; all six event orders; forged return cannot grant; invalid signature no insert; late failure cannot regress renewal; encrypted inbox; missed-webhook repair | Stripe sandbox credentials and actual gateway authorization |
| AT04 / BILL02 / ENT02 / MEM03 | Cancel until deadline; full/partial refunds; renewal; suspend followed by paid; finite grace expiry; one changed projection/one policy event; rollback atomicity | Existing TCP/UDP flow termination on all exits, convergence timing and portal rendering |

No real payment or NetBird credentials are needed for the fake-provider tests.
See [SANDBOX.md](SANDBOX.md) for provider configuration and current Stripe sources.


D-029–D-031 review integration: see [member composition](../members/README.md)
for the shared serving readers, reserved assignments table, typed operation/audit
resources, and synchronous checkout. `Checkout` completes provider work before
returning its populated URL; HTTP uses `ReserveCheckout` inside its transaction
and `CompleteSession` only after commit. Migration 00121 adds the effect state
for durable failed reservations. Provider errors are persisted only as fixed
safe codes/messages; same-key retries preserve the provider idempotency key.
