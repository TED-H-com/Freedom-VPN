# Freedom VPN Portal (`apps/portal`)

`apps/portal` is the single-page web application (TypeScript strict, React 19, Vite 6) serving both the **Admin Console** (`/admin/*`, §18.1–§18.3) and the **Member Center** (`/member/*`, §18.4–§18.5).

Per `AGENTS.md` §2 and Project Spec §18.4, the Portal is an untrusted browser client:
- It never holds a NetBird management API token, release/policy/lease Ed25519 private signing key, or raw payment card data.
- Traditional Chinese (`zh-TW`) is the default UI language, with English (`en`) as the secondary language.

---

## Architecture & Contract Dependency

### 1. Single Source of Truth (`@contracts/schema`)
- `contracts/openapi.yaml` is the single source of truth for the 49 `/api/v1` endpoints (info version `1.8.0`, Contract Revision 12), and `contracts/ts/schema.d.ts` is generated from it.
- `apps/portal/tsconfig.json` and `apps/portal/vite.config.ts` map `@contracts/*` to `../../contracts/ts/*`.
- `src/api/types.ts` imports `components`, `paths`, and `operations` from `@contracts/schema` and defines schema aliases (`NodeDetail`, `NodeUsageOutbox`, `AdminDevice`, `MemberDevice`, `MemberSelf`, `OperationResource`, `ApiErrorCode`, etc.). **No hand-written `/api/v1` wire types exist in `src/api/types.ts`.**

### 2. Separation of Wire Types, Browser Auth Routes, and View Models
| Module | Responsibility |
|---|---|
| `src/api/types.ts` | Generated OpenAPI contract types and schema aliases from `@contracts/schema`. |
| `src/api/auth.ts` | Browser session routes (`/auth/session`, `/auth/login`, `/auth/logout`) that live outside `/api/v1` and are not part of the 50-operation OpenAPI schema, plus session CSRF token handling. |
| `src/api/view-models.ts` | Portal-only UI view models and pure projection functions (`AdminOverviewViewModel`, `FupPolicyViewModel`, `DnsPolicyViewModel`, `deriveNodeSummaryPhrase`, etc.). Clearly separated from HTTP wire types. |
| `src/api/client.ts` | Operation-typed HTTP client (`FreedomVpnApiClient`). Every request is typed by path and HTTP method against `paths`/`operations` from `@contracts/schema`. |
| `src/api/errors.ts` | `ApiErrorCode` derived from `components['schemas']['ErrorCode']`, error envelope normalization, secret/SQL/stack-trace redaction, and `Retry-After` parsing. |
| `src/api/operations.ts` | Polling and step-status helpers for `202 Accepted` asynchronous `Operation` resources (§14.8). |

### 3. Operation-Typed HTTP Client (`src/api/client.ts`)
- **Compile-time safety:** `apiClient.callOperation({ method, path, pathParams, query, body })` extracts allowed paths, path parameters, query parameters, request body, and response body directly from `paths` and `operations` in `@contracts/schema`. Passing an unknown path or wrong request body is a TypeScript compile error.
- **Session cookies:** All requests send `credentials: 'include'`.
- **CSRF protection:** Unsafe methods (`POST`, `PATCH`, `PUT`, `DELETE`) attach `X-CSRF-Token` from the session check’s response header unless a readable `__Host-fvpn-csrf` cookie supplies it first. Safe `GET` requests never attach `X-CSRF-Token`.
- **Idempotency (`§14.5`):** Mutating methods automatically attach a UUID `Idempotency-Key` scoped to the logical user action so retries reuse the same key. A command sent without an explicit action id keeps its key only until control answers: a valid 2xx response or a refusal (any 4xx except 408 and 429) ends it, so the next click on the same route, such as resuming a member after suspending them or adding a second grant, gets a new key instead of `409 IDEMPOTENCY_CONFLICT` or a replay of the first command. A lost or malformed response, including a 202 without a usable operation or batch receipt, or a 408, 429 or 5xx keeps the key so a retry replays the first command (`answerEndsAction` in `src/api/client.ts`, tests `TestAPI02_*` in `src/api/__tests__/api_client.test.tsx`). Saves that send an `If-Match` version (node settings, member settings, fleet settings and policy activation) build their action id from that version and what they send, so a retry after no answer replays the first request and a different change gets a new key; re-authorizing a device keeps a fresh key per click (tests `TestNODE03_ANodeSettingsSaveWithNoAnswerReplaysItsKey`, `TestD057_AMemberSettingsSaveWithNoAnswerReplaysItsKey`, `Test18_AFleetSettingsSaveWithNoAnswerReplaysItsKey` and `TestPolicy_AnActivationWithNoAnswerReplaysItsKey` in `src/pages/__tests__/unreachable_server.test.tsx`).
- **No answer:** A request that gets no answer (the network failed, the server is down or a proxy dropped the connection) rejects with `NetworkError` from `src/api/errors.ts` and keeps its idempotency key; a request the caller cancelled stays cancelled. `ApiErrorAlert` names no answer, or any other failure that is not the server's own answer, in the chosen language (`api.error.unreachable`, `api.error.unexpected`), keeps the browser's own text under the technical details, and shows a reference only when the server sent one. A sign-in check with no answer, or one the server failed, says it could not check the sign-in and offers a retry instead of asking the reader to sign in; a refused check (401) asks for a sign-in, as does a member page with only an administrator session (`RoleGuard.tsx`). A sign-out that did not finish says the reader is still signed in (`AppLayout.tsx`). The settings and getting-started pages show a failed load with a retry instead of an empty page or a loading line that never ends, and the groups form keeps its key after no answer so a second press replays the first request (tests `Test18_*` and `TestAUTH01_*` in `src/pages/__tests__/unreachable_server.test.tsx`).
- **Update batch reads:** An update batch the portal could not read leaves what it would have shown unknown, and the page says so with a retry. The node page marks the policy evidence as not loaded rather than not reported, the overview shows the update attention count as unknown rather than counting nodes still off their desired release, and the fleet updates page, with no batch named, says it could not check whether an update is already running while lookup by batch ID still works. The node page names the update state in words (`updateStateLabel`), as the fleet updates page does (tests in `src/pages/__tests__/update_batch_read_failures.test.tsx`). When the complete node list has no eligible node naming a batch, the fleet updates page says that no update is running and how to start one, rather than leaving the space under the batch lookup empty (`TestUPD_NoRunningUpdateSaysSo_<locale>` in `src/pages/__tests__/admin_fleet_updates.test.tsx`).
- **Setup guide:** The member getting started page gives each system its own four steps (install, point the app at this service, sign in, choose an exit), taken from the official NetBird apps' screens that `docs/poc/G1-app-checklist.md` lists as not yet tested on real devices, and links to NetBird's own install page for that system. It starts on the system the browser runs on (`systemFromBrowser` in `src/lib/memberSystem.ts`; an iPad that names itself a Mac counts as iOS, and ChromeOS or an unknown browser picks nothing and asks), and says it picked it. Linux also shows `netbird up --management-url` with the operator's address, quoted for the shell only when the address needs it. The Android Private DNS note shows only for Android (tests `TestMEM01_*` in `src/pages/__tests__/member_getting_started.test.tsx`).
- **Getting help:** Where a member screen says to get help (the help next step, a next step the page cannot show, the billing page when it offers nothing to pay, a device waiting for an operator to authorize it again, a member change that failed, a server failure or an error code the portal does not know, an answer it cannot read, and a screen that stopped working), it names the operator's `support_email` from `GET /member/me` as a mail link, or says to ask the team that runs the service when there is none (`MemberSupportContact` in `src/components/common/MemberSupportContact.tsx`). The link is made only for a plain address, with the characters that would start a mail link's own fields kept inside the address (`mailtoHref` in `src/lib/mailto.ts`); any other address is shown as text (tests `TestMEM01_*` in `src/pages/__tests__/member_support_contact.test.tsx`). Error messages say to ask for help only for those failures (`errorAsksForHelp` in `src/api/errors.ts`); a refusal says what to change and a busy or unreachable server says when to try again, so neither carries the line, and the admin console never does (`src/pages/__tests__/member_error_help.test.tsx`). The help line reads `GET /member/me` only when nothing has been read yet, so a help line shown because that read failed does not start it again.
- **Failed loads:** A page whose main read failed keeps its heading (`PageLoadFailed`), so the reader still knows where they are, and every failed read offers a retry when reading again could help: no answer, a server failure, a busy server (408, 429) or an answer the server marked as retryable (`retryCanHelp` and `loadRetry` in `src/lib/loadRetry.ts`). A refusal or a missing record would answer the same way again, so it offers none (tests in `src/pages/__tests__/page_load_failures.test.tsx`).
- **Optimistic concurrency (`§14.5`):** `ETag` headers are captured on reads and sent as `If-Match` on `PATCH /admin/nodes/{node_id}`, `PUT /admin/nodes/{node_id}/publication`, `POST /admin/nodes/{node_id}/revoke`, `DELETE /admin/nodes/{node_id}`, `PATCH /admin/members/{member_id}`, and `POST /admin/policies/{definition_id}/activate` (`412 Precondition Failed` surfaces `ConflictDialog`; `428 Precondition Required` surfaces a reload prompt).
- **Large integers (`§10.4`, `§14.1`):** All byte counters, bps capacities, generations, revisions, and resource versions stay decimal strings on the wire and in React state, converting to `BigInt` via `src/lib/decimal.ts` only for arithmetic and comparison—never `Number` or `float64`. On screen, byte and speed figures (GB, GiB, Mbps, the exact byte counts on the member usage page and the node page's usage outbox sizes) group the whole part in threes with commas, as both portal languages write numbers, using `groupDigits`; fractions, sequence numbers, revisions and form inputs stay ungrouped.

### 4. Production Bundle Isolation vs. Contract-Backed MSW Mocks (`src/mocks/`)
- Production builds (`npm run build`, `import.meta.env.PROD === true`) tree-shake out MSW, mock handlers, and the top-bar persona switcher (`src/main.tsx`, `src/context/SessionContext.tsx`, `src/components/layout/AppLayout.tsx`).
- Mock mode is enabled **only** in non-production environments when `VITE_API_MOCK=1` (or `MODE === 'test'` in Vitest).
- Only the dev server registers the mock service worker; `src/main.tsx` skips it in every build. `vite.config.ts` therefore removes `mockServiceWorker.js`, which Vite copies from `public/`, from the build output, so the production site carries no worker that could answer the portal's requests itself. `TestSEC01_ProductionBuildShipsNoMockServiceWorker` in `e2e/portal.spec.ts` checks the built portal the live stack serves.
- `src/mocks/data.ts` imports canonical valid JSON fixtures directly from `contracts/examples/valid/*.json`.
- `src/mocks/handlers.ts` serves responses derived from those fixtures so mock responses cannot drift from `contracts/openapi.yaml`.
- `src/mocks/__tests__/contract_examples.test.ts` verifies every imported example's required keys, decimal-string fields (`^(0|[1-9][0-9]*)$`), UTC RFC 3339 timestamps ending in `Z`, and enum values against the generated union members.
- Control does not serve the production bundle; the HTTPS front does, so the front must also send the browser protections control sends on `/api/v1/*` and `/auth/*`. `nginx/portal-headers.conf` holds those lines: a Content-Security-Policy that lets the page load only its own scripts, styles, images, fonts and API, refuses `<object>`, other base addresses and forms to other sites, and refuses framing by any site (`frame-ancestors 'none'`), plus `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer` and `Strict-Transport-Security: max-age=31536000`, the values control uses. The front includes the file in each location that serves portal files, not at server level, because nginx drops inherited `add_header` lines in a location that sets its own and the control routes already carry control's headers. `e2e/front-headers.test.mjs` (run by `npm test`) checks that the file holds only `add_header ... always;` lines with exactly that policy and no `'unsafe-inline'`, `'unsafe-eval'`, `data:` or wildcard source, and that `index.html` and the production sources need nothing the policy refuses: no inline script, style or handler, no HTML written from strings, no `eval` or `new Function`, no stylesheet `url()` or `@import`, and no imported image or font that Vite could turn into a `data:` address. `e2e/dev-stack.mjs` serves the bundle with the same lines (read through `e2e/front-headers.mjs`), and `TestSEC01_PortalPagesLoadUnderTheFrontsBrowserProtections` in `e2e/portal.spec.ts` opens a member page and two admin pages under them and fails on any refusal the browser reports.
- The nginx example discards this server’s error log because it can expose sign-in codes and client addresses. Check the access log for the server name, request method, response status and upstream status. Connection and TLS error details are unavailable there.
- `nginx/portal-site.conf` is the whole HTTPS front server block: the control routes proxied unchanged, as in the first-deployment guide, and three locations for portal files that each include the header file. `index.html` and every page address answer with `Cache-Control: no-cache`, so a browser asks again on each visit and picks up a new release's file names. Files under `/assets/` are named by Vite after their content, so they answer with `Cache-Control: public, max-age=31536000, immutable`, and a missing one is a 404 rather than `index.html`: a page left open from an older release then fails plainly instead of loading HTML as a script. The keep line has no `always`, so that 404 is never kept. `e2e/front-site.test.mjs` reads the server block the way nginx picks a location and follows `try_files`, and checks the proxy location, the headers and caching of each answer, the 404 for a missing built file, the log format, and that nothing in `vite.config.ts` or `public/` puts an unrenamed file under `/assets/`. `e2e/dev-stack.mjs` answers portal paths through the same reading of the file (`e2e/front-site.mjs`), and `TestPortalFront_UpgradedPortalIsFetchedAgainAndOldFilesFailPlainly` in `e2e/portal.spec.ts` checks the built page, its files and a missing file against the live stack.
- `index.html` holds a `<noscript>` message in both portal languages, each paragraph marked with its `lang`, so a browser with JavaScript turned off says to turn it on and reload instead of showing an empty page. `e2e/index-page.test.mjs` checks the message, and `TestPortalFront_PortalWithoutScriptsSaysToTurnThemOn` in `e2e/portal.spec.ts` loads a page with scripts off against the live stack.

### 4a. Page names, focus after navigation, the missing page and the stylesheet
- Every routed address names its page in the browser tab, in the chosen language, as "page name | Freedom VPN" (`pageTitleKey` and `documentTitle` in `src/lib/pageTitles.ts`, set by `AppLayout.tsx` on every address and language change). A new route needs a row in `PAGE_TITLES`; `Test18_EveryRoutedAddressHasAPageName` in `src/lib/__tests__/page_titles.test.ts` lists the routed addresses.
- Each page in the side menu has one name, shown in its menu entry, its heading and the browser tab, so a reader who picks "Releases & Updates" lands on a page headed "Releases & Updates". The names are the page names in the product spec (§18.1 for the administrator pages, §18.4 for the member pages; "Add a Node", "Member & Exit Groups", "Member Devices" and "Fleet Settings" name the pages the spec does not list). A page draws its heading from its `nav.*` dictionary entry, so the three cannot drift apart; `Test18_EachMenuPageIsHeadedByItsMenuName_<locale>` in `src/pages/__tests__/page_titles.test.tsx` opens every menu page in both languages and checks the current menu entry, the heading and the tab against names written out in the test.
- The browser tab shows the product's mark (`public/favicon.svg`, linked from `index.html`), and the top bar draws the same mark beside the product name (`BrandMark.tsx`, hidden from screen readers so the name is heard once). `Test18_TheTopBarMarkIsDrawnLikeTheTabIcon` in `src/components/layout/__tests__/brand_mark.test.tsx` keeps the two drawings the same; an operator who changes one changes both.
- Moving to another page, by the side menu or a link inside a page, puts focus on the main region (`#main-content`), so a keyboard or screen reader user starts at the new page instead of on a link that is no longer what they read. The first page, the start address that only sends the reader on, and a language switch leave focus where it was (`AppLayout.tsx`; tests `Test18_*` in `src/pages/__tests__/focus_on_navigation.test.tsx`). The main region draws no focus ring, since it is not a control.
- Every table says what it lists: screens draw tables through `TableRegion` (`src/components/common/TableRegion.tsx`), which names the table after its page or section heading, so a screen reader announces the list instead of a bare table. A table wider than the screen scrolls sideways inside a region with the same name that takes keyboard focus, so a reader without a mouse can reach it with Tab and scroll it with the arrow keys; a table that fits adds no stop to the Tab order. On screen, header rows with five or more columns keep Chinese words together so the Nodes list can scroll without stacking individual characters. Compact tables and printed headings retain normal wrapping. `Test18_EveryTableTheScreensDrawIsATableRegion` in `src/components/common/__tests__/table_region.test.tsx` fails when a screen draws a table or a `table-wrapper` box of its own.
- Every dialog that asks for a decision is a real modal: screens draw it through `ModalDialog` (`src/components/common/ModalDialog.tsx`), which opens it in the browser's top layer so the page behind cannot be reached, moves focus to the first control inside it (or the reason field, where the dialog asks for one), and puts focus back on the control that opened it when it closes. Escape closes a dialog only where closing is a safe answer, as in the re-authorize and policy activation questions while nothing is being sent; the edit conflict dialog stays open until the record is reloaded. `Test18_EveryDialogTheScreensDrawIsAModalDialog` in `src/components/common/__tests__/modal_dialog.test.tsx` fails when a screen draws a `<dialog>`, a `role="dialog"` box or a backdrop of its own. Because the page behind an open dialog cannot be read, an error from the dialog's own action shows inside the dialog, and on the card once the dialog closes (`Test18_AnActivationErrorShowsInsideItsDialog` in `src/pages/__tests__/unreachable_server.test.tsx`).
- Moving between the member and administrator areas reloads the document and checks the [destination role’s session and CSRF token](AUTH.md#2-session-bootstrap-get-authsession).
- The start address (`/`) waits for the sign-in check, then sends a signed-in administrator to `/admin` and everyone else to `/member`, so a member who opens the bare address signs in as a member instead of reaching the administrator sign-in, which control refuses without the administrator claim. Its session check asks for the member session (`sessionRoleForPath` in `src/api/auth.ts`): with one role signed in control answers with that role whatever is asked, and with both it would refuse a check that names neither. Administrators sign in from `/admin` (tests `TestAUTH01_*` in `src/pages/__tests__/start_address.test.tsx`).
- An address the portal has no page for shows `NotFoundPage` (`src/pages/common/NotFoundPage.tsx`), which says the page was not found and links back to the start page, instead of an empty frame (tests `Test18_*` in `src/pages/__tests__/page_titles.test.tsx`).
- A sign-in that control refuses lands on `/sign-in-problem` (`SignInProblemPage.tsx`), which needs no sign-in to read. It says in the chosen language why the sign-in did not go through (cancelled or expired, not an administrator, no second factor for an administrator, too many sign-ins, a closed account, or a server problem), shows control's request ID as the reference, and offers the one step that can help: sign in again, the member pages, or where to ask for help. Control sends a navigating browser there instead of showing its error envelope; the reasons are listed in [AUTH.md](AUTH.md#refused-sign-ins) (tests `TestAUTH01_*` in `src/pages/__tests__/sign_in_problem.test.tsx`).
- The operation progress panel (`OperationBanner.tsx`) names each step and its status in words for admins too; admins also see the step's diagnostic (error code and message) as the server sent it. Every step name the server creates has words in `STEP_NAME_KEYS` and an `op.step.*` entry in both languages: `TestOperations_EveryCreatedStepHasAdminWords` in `internal/operations/step_words_test.go` reads the server's Go and SQL for step names and fails when one has no words, and `src/components/common/__tests__/operation_banner_admin_words.test.tsx` checks the words in both languages. A step the portal has no words for still shows by its name.
- The audit log names each recorded action in words, with the action's code under it, and its search also matches those words. Every action the server records has an `admin.audit.action.*` entry in both languages through `ACTION_LABELS` in `src/lib/auditWords.ts`: `TestAudit_EveryRecordedActionHasAdminWords` in `internal/audit/action_words_test.go` follows each `audit.Entry` and `db.AuditEvent` the server's Go builds, and each `audit_events` insert in the migrations, to the action names they can record, and fails when one has no words or the table keeps words for an action nothing records. `src/pages/__tests__/admin_audit_words.test.tsx` checks the words in both languages. An action the portal has no words for still shows by its code.
- The audit log shows what each event changed in its own column, one field per line: the field as the server records it, then the value before and after (`src/lib/auditWords.ts` `auditChangeLines`). A field missing on one side or recorded as null reads as not set, the server's `[REDACTED]` placeholder reads as hidden, true and false read as yes and no, and a nested value stays as compact JSON. An event with no recorded fields says so. The request and operation references show only when the event has them, and an event with neither shows none, never `null` (tests `TestSEC01_AuditChanges*` in `src/lib/__tests__/audit_words.test.ts` and `TestSEC01_AuditLogShowsEachChangedFieldOnItsOwnLine_*` and `TestSEC01_AuditLogNamesMissingAndHiddenValuesInWords_*` in `src/pages/__tests__/admin_audit_words.test.tsx`).
- The Traditional Chinese screens and error messages address the reader with the polite 您 throughout, never 你, so every screen reads as one product. `TestLocaleParity_ChineseTextAddressesTheReaderOneWay` in `src/i18n/__tests__/i18n.test.tsx` fails when a string in `zh-TW.ts` or an error message uses 你.
- A badge names its state in words. `TestLocaleParity_ScreensShowNoFixedEnglishText` in `src/i18n/__tests__/screen_text.test.ts` also fails when a badge's whole text is a code such as `lease_expired`.
- Every entry in `en.ts` and `zh-TW.ts` is text a reader can meet: a shipped screen, component or library names the entry, whole or through a template prefix such as `` `node.summary.${state}` ``. An entry no screen names is removed rather than kept for later, so translators and reviewers work only on words a reader sees. `TestLocaleParity_EveryDictionaryEntryIsShownSomewhere` in `src/i18n/__tests__/used_keys.test.ts` reads the shipped sources (not tests or the mock API) and fails on an entry none of them names.
- The text keeps one style in each language. English is in sentence case: a heading, label, button or sentence capitalises its first word and names such as NetBird, Windows or Freedom VPN, nothing else. The menu's page names are names too, so they keep their capitals ("Getting Started") and a sentence may name a page as the menu shows it. A sentence that names a button or field quotes it as the button or field reads, such as "Update all nodes". Setup steps that quote the NetBird app's own buttons and Android's own settings keep those apps' wording. Traditional Chinese uses full-width parentheses and slashes (（）and ／) beside Chinese text, as the rest of the Chinese text does; an address such as `https://` and a count such as `{count} / {limit}` keep their ASCII slash. `TestLocaleParity_EnglishTextUsesSentenceCase` and `TestLocaleParity_ChineseTextUsesFullWidthPunctuation` in `src/i18n/__tests__/text_style.test.ts` check every entry.
- `src/styles.css` styles every class name the screens use and defines every colour and size name their inline styles use, so the top bar, side menu, secondary buttons, form fields and summary cards render as designed. A screen that uses a class or a `var(--name)` the stylesheet does not define fails `Test18_EveryClassTheScreensUseIsStyled` or `Test18_EveryColourAndSizeNameTheScreensUseIsDefined` in `src/lib/__tests__/stylesheet.test.ts`. Screens take every colour from the stylesheet, so a colour changes in one place: no source file writes a hex, `rgb()` or `hsl()` colour of its own, which `Test18_ScreensTakeTheirColoursFromTheStylesheet` checks. The one exception is `src/components/layout/BrandMark.tsx`, whose mark keeps the fixed colours of the tab icon.

### 5. Live Control Plane Dev Stack & Playwright E2E (`apps/portal/e2e/`)
- `apps/portal/e2e/dev-stack.mjs` (`make -f mk/portal.mk portal-dev-stack`) provisions an isolated disposable PostgreSQL database from `$FVPN_TEST_DATABASE_URL` (and drops it on exit), runs forward migrations (`fvpn-control -migrate-on-start`), starts real `fvpn-control` and `fvpn-worker` binaries with test OIDC, fake NetBird, and fake Stripe + HTTPS CONNECT proxy, enrolls a live mTLS exit node, and serves the production portal bundle on `http://127.0.0.1:4173`.
- `apps/portal/e2e/portal.spec.ts` (`make -f mk/portal.mk portal-e2e`) runs Playwright end-to-end tests against the live stack covering AT01–AT04, AT06–AT07, AT23–AT24, 412 `If-Match` conflict handling, policy activation, and audit event inspection.
- **412 Optimistic Concurrency Testing Rule:** A `412 Precondition Failed` test must always wait for the post-save (or post-reload) `GET` refetch to settle—and for the page to hold the settled `ETag`—before bumping `resource_version` out-of-band to make the `ETag` stale. On the page side (`AdminNodeDetailPage.tsx`), the visible "saved" banner (`node-saved-banner`, shown for a name, region or notes change) or the progress panel (for a group or capacity change) renders only after `queryClient.invalidateQueries` finishes refetching the resource (and immediately updates the cached `ETag` when the write response carries one), while the Playwright test registers `page.waitForResponse` for the post-save `GET` before clicking save and awaits both the response and the rendered `ETag` before invoking `/__e2e/bump-node-version` or a concurrent API write. This prevents an in-flight post-save `GET` from completing after the out-of-band bump and silently refreshing the form's `If-Match` header.

### 6. Operator Node Detail Notes: Provisional Lease Waiting Copy & Identity Conflict (D-067, D-071, D-072)
- **Provisional lease waiting state (`awaiting_member_grants` / `AWAITING_MEMBER_GRANTS`, D-067, D-071):**
  - During the AT09-style provisional enrollment/publish window—when a node holds a valid signed `ServingLease` with `members: []` while desired `device_bindings` is non-empty—`AdminNodeDetailPage.tsx` renders `forwarding_block_reasons` containing `awaiting_member_grants` and the `lease`, `qos`, and `source_binding` checks carrying `error_code: "AWAITING_MEMBER_GRANTS"` as a **waiting state** (`badge-warning` / `banner-info`, the banner's badge reading `等待中` / `Waiting`), never as a failure (`badge-danger` / `failed`):
    - `zh-TW`: `等待會員授權；節點會自動續租（最長 60 秒）`
    - `en`: `Waiting for member grants; the node renews automatically (within 60 s)`
  - True lease expiration (`lease_expired` / `LEASE_EXPIRED`) retains its failure badge (`badge-danger`, reading `租約已過期` / `Lease expired`) and failure copy (`節點的服務租約已過期，已停止轉送會員流量。` / `Node serving lease has expired; member forwarding has stopped.`).
- **Node identity conflict projection (`NodeDetail.identity_conflict`, D-072):**
  - Absent (`undefined`) or `null` (for example on an offline node that has not yet submitted an mTLS observation): nothing is rendered (no placeholder text).
  - `{ mapping_frozen: false, conflict_count: 0 }`: renders a quiet line in the node identity header (`沒有身分對應衝突` / `No identity conflict`).
  - `mapping_frozen: true`: renders a prominent `badge-danger` badge (`身分映射已凍結` / `Identity mapping frozen`), `conflict_count`, `last_conflict_at` formatted in the operator's locale with UTC, and the resolution link (`請撤銷此節點並重新註冊；系統不會自動解除凍結` / `Revoke this node and enrol it again; there is no automatic unfreeze`) pointing directly to the existing `#revoke-node-identity-btn` action. No unfreeze button exists, and endpoint hashes or addresses are never shown.

### 7. Contract Revision 12 Consumers: Device Restore Fences, `/admin/devices` Re-authorize, and Node `usage_outbox` (D-076, D-077, D-081, SECOPS-19)
- **Three member device states on `/member/devices` (`MemberDevicesPage.tsx`, `MemberDevice.authorization_unconfirmed`, D-076):**
  - `status: "authorized"` (`authorization_unconfirmed: false` or absent): normal authorized badge (`badge-success`) with the member's own revoke button.
  - `status: "pending"` with `authorization_unconfirmed: false` (or field absent on an older server): fresh pending state showing `等待授權中` / `Waiting for authorization` (`data-testid="device-pending-waiting-{device_id}"`).
  - `status: "pending"` with `authorization_unconfirmed: true`: fenced after a service/ledger restore until an operator re-authorizes it; renders a distinct badge (`data-testid="device-auth-unconfirmed-badge-{device_id}"`) and note (`data-testid="device-auth-unconfirmed-note-{device_id}"`, "needs re-authorization by an operator after a service restore; nothing you do changes this — contact support"). No new member action is shown.
  - The list pages with `cursor` and `next_cursor`: previous and next buttons with the page number (`第 2 頁` / `Page 2`), never the cursor token. A device never seen reads `最近活動：從未` / `Last seen: Never`, the authorized time shows only on an authorized or revoked device (a pending device that keeps an earlier time does not show it), the revoked time shows once control sets it, an empty list says how to add a device, and a later page that fails to load keeps the previous button.
  - The revoke button sends nothing by itself. It opens a panel that names the device, says it loses its VPN connection and frees its place in the allowance, and that a revoked device cannot be authorized again; only the confirm button sends `DELETE /api/v1/member/devices/{device_id}`, with a key that lasts until control answers. A refusal shows in `member-device-action-error` and keeps the panel (tests `TestMEM03_*` in `src/pages/__tests__/member_device_revoke.test.tsx`).
  - When every place in the allowance is in use (`authorized_count` at or above `device_limit`), the warning `device-limit-warning` says what happens to a new device instead of repeating the count the header badge shows: it can still sign in to the app but gets no exit until the member revokes one of the listed devices, and the service then authorizes it the next time it checks for new devices. Control refuses a new peer over the allowance without storing it, and the worker's `devices.discover` sweep, which runs every `device_sync_seconds`, admits it once a place is free (`internal/devices/netbird_adapter.go`). Tests `TestMEM02_AFullAllowanceSaysWhatHappensToANewDevice_*` and `TestMEM02_ADeviceListWithRoomShowsNoFullAllowanceWarning_*` in `src/pages/__tests__/member_device_pages.test.tsx` cover both languages.
- **Operator devices list at `/admin/devices` (`AdminDevicesListPage.tsx`, `GET /api/v1/admin/devices` & `POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize`, D-077, D-081):**
  - Linked from the admin navigation (`nav-admin-devices`) and from `AdminMemberDetailPage.tsx`.
  - Supports filtering by `authorization_unconfirmed` (defaults to `true` when opened via the restore runbook link `/admin/devices?authorization_unconfirmed=true`, `false` when `?authorization_unconfirmed=false`, and unfiltered otherwise), `status` (`pending`, `authorized`, `revoked`, `rejected_over_limit`), and `member_id`, with filter-bound cursor pagination (`cursor`, `next_cursor`) that resets the cursor on any filter change.
  - Displays member link (`/admin/members/{member_id}`), device name / ID / platform, `status` + `authorization_unconfirmed` badge, `authorization_unconfirmed_since` in locale + UTC, and the **Re-authorize** row action.
  - Clicking **Re-authorize** opens a confirmation dialog (`reauthorize-confirm-dialog`), sends `POST /api/v1/admin/members/{member_id}/devices/{device_id}/authorize` with a fresh UUID `Idempotency-Key` per click, displays the `202` `member.device_authorize` operation receipt (`reauthorize-operation-receipt` + `OperationBanner`), and reads the device independently every two seconds until it is `authorized` with no authorization-unconfirmed flag. The receipt links to its real `/api/v1/admin/operations/{id}` resource through the shared `OperationBanner`.
  - A fenced re-grant can return an old, already successful operation. The neutral receipt never presents that status as proof of the new grant. Read-back follows all cursor pages for the target member even after the device leaves the operator’s filter. Clearing the fence while status remains `pending` still displays “waiting”; the device read-back must confirm both conditions. There is no ten-second success timeout. Dismissing the receipt stops this observation.
  - The member filter is submitted with **Apply member filter**. It sends a full member ID as it is and finds the member for any other text by name, email address or part of the ID (section 9zzb), so typed text never reaches control as a member ID. Native confirmation dialogs support Escape, focus containment and return focus to the initiating action.
  - Member detail currently lists entitlement grants, not device rows, so it links to the member-filtered devices list and the restore runbook filter rather than adding a second device table.
  - Inline error alerts key copy strictly on `error.code` from `src/api/errors.ts` (`STATE_CONFLICT` on a revoked device, `DEVICE_LIMIT_REACHED` when over the member's device allowance — never keyed on HTTP status code per D-081).
- **Manual access grants on member detail (`AdminMemberDetailPage.tsx`, `POST /api/v1/admin/members/{member_id}/grants/{grant_id}/revoke`):**
  - Each grant row says in words whether it is in effect, starts later, has ended (its `valid_until` has passed) or was withdrawn, with the withdrawal time in locale + UTC (`grantStanding` in `src/lib/memberWords.ts`). A member with no grants says so.
  - Only a grant in effect or starting later offers **Withdraw**. The panel names the grant's source and the end it replaces, asks for the operator's reason (saved in the audit log) and sends only `{reason}`; the `202` `member.grant_revoke` operation shows in the shared `OperationBanner` and the member is read again. A refusal (`409 STATE_CONFLICT` for a grant already withdrawn or ended) shows in `grant-withdraw-error` and the member is read again (tests `TestMEM03_*` in `src/pages/__tests__/admin_grant_withdraw.test.tsx` and `src/lib/__tests__/member_words.test.ts`).
- **Read-only node `usage_outbox` block (`AdminNodeDetailPage.tsx`, `NodeDetail.usage_outbox`, D-077, SECOPS-19):**
  - Informational only (`node-usage-outbox-section`): no alarm colouring (`badge-danger` / `alert-danger`), no thresholds, and never affects `safety_status` or serviceability.
  - Renders all three states explicitly:
    1. Field absent (`!('usage_outbox' in node)` / `undefined`): `此伺服器尚未提供這項資料` / `This server does not report this yet` (`node-usage-outbox-absent`).
    2. `null`: `尚無回報紀錄` / `No report yet` (`node-usage-outbox-null`).
    3. Object (`NodeUsageOutbox`): unacked count / bytes (`unacked_event_count` / `unacked_payload_bytes`), acked-through / last durable seq (`central_acked_through` / `last_durable_event_seq`), oldest unacked age computed relative to `observed_at`, archive bytes (`acked_archive_bytes`), and `observed_at` (`node-usage-outbox-values`).
- **A new enrollment code (`AdminAddNodePage.tsx`, `POST /api/v1/admin/enrollments`):**
  - Requesting another code immediately clears the previous code and its copy confirmation. If a retry returns an existing enrollment without its code, choose `查看啟用狀態` / `View enrollment status`. Revoke the unused code before creating a replacement.
  - The panel says the code is shown only this once and takes focus when it appears. Its link reads "Hide the code and show its status" and hides the code before opening the enrollment. The copy button says copied only when the browser wrote the code to the clipboard; a missing or refused clipboard shows `copy-enrollment-token-failed`, which says to select the code and copy it by hand, and the code stays on screen (`useCopyText` in `src/lib/copyText.ts`; tests `TestAT06_*` in `src/pages/__tests__/admin_enrollment_code_banner.test.tsx`). The member getting started page copies the server address the same way (`copy-mgmt-url-failed`).
- **Revoking an unused enrollment (`AdminEnrollmentDetailPage.tsx`, `POST /api/v1/admin/enrollments/{enrollment_id}/revoke`):**
  - The button opens a panel that says the install command stops working and the step cannot be undone, and asks for the operator's reason (saved in the audit log, spaces alone do not count); only `{reason}` is sent. A refusal shows in `enrollment-revoke-error` and keeps the panel and the typed reason. The page shows when the enrollment was used or revoked, and a missing planned name or region as none (tests `TestENR01_*` and `TestENR02_*` in `src/pages/__tests__/admin_enrollment_revoke.test.tsx`).
  - The API client takes no default reason for any command: `revokeEnrollment`, `publishNode`, `unpublishNode` and `disableNode` each need the operator's reason.
- **Publishing, unpublishing and stopping forwarding (`AdminNodeDetailPage.tsx`, `PUT /api/v1/admin/nodes/{node_id}/publication`):**
  - The three buttons share one reason field (saved in the audit log, spaces alone do not count). Nothing is sent until a reason is typed; the trimmed reason goes in `PublicationRequest.reason` with the selected exit groups, and the field clears once control accepts the change (tests `TestNODE03_*` in `src/pages/__tests__/admin_node_publication_reason.test.tsx`).
- **Revoking or retiring a node (`AdminNodeDetailPage.tsx`, `POST /api/v1/admin/nodes/{node_id}/revoke`, `DELETE /api/v1/admin/nodes/{node_id}`):**
  - Neither button sends anything by itself. Each opens a panel that says the step cannot be undone and what stops; only one panel is open at a time. The revoke panel promises no instant stop (§18.3): control stops trusting the node's certificate and stops offering its exit at once, then removes its NetBird peer and routes, and the node confirms only when it next reports, so an offline node stays unconfirmed. It also says the machine needs a new one-time enrollment code to join again and that its usage history and audit records are kept, as the note beside the button does (`node-revoke-explain`, `node-revoke-afterward`, `node-revoke-distinct-note`). The revoke panel asks for the operator's reason (saved in the audit log, spaces alone do not count) and sends only `{reason}`; the retire panel only asks to confirm, since the contract gives a retire no body. A refusal shows in `node-action-error` and keeps the panel and the typed reason. The revoke's action id carries the reason, as publish, unpublish and stop forwarding do: a retry after no answer with the same reason replays the same request, and a changed reason sends a new key instead of a `409 IDEMPOTENCY_CONFLICT` (tests `TestNODE03_*` in `src/pages/__tests__/admin_node_end.test.tsx`).
- **Installs of a node (`NodeInstallsSection.tsx` on `AdminNodeDetailPage.tsx`, `GET /api/v1/admin/nodes/{node_id}/incarnations`):**
  - Lists every install (incarnation) newest first, 50 to a page with a page number: whether it is in service or retired and, in words, why it was retired (replaced by a reinstall, the node revoked or retired, or replaced by a newer install), which one is current, its enrollment, install and retire times in locale + UTC, the full node key fingerprint, and its own upload and download with the time of its last usage report (`incarnationStateLabel` and `incarnationRetireReasonLabel` in `src/lib/nodeStateWords.ts`).
  - A node never installed says so. A read error shows in `node-installs-error` and the rest of the node page stays. Revoking or retiring the node refetches the list, so the install in service shows as retired (tests `TestNODE02_*` in `src/pages/__tests__/admin_node_installs.test.tsx` and `src/lib/__tests__/node_state_words.test.ts`).

---

### 8. Revision 12 Live Fixtures and Verification

The live suite uses real control/worker binaries and an isolated database. Existing fake-NetBird discovery produces authorized devices, and the product revoke endpoint produces the revoked-device conflict case. The revision 12 helper inserts a restore fence and clears its local observation while withdrawing the peer from the fake paid group; a small synthetic pending row represents a device without a historical binding, since the discovery helper immediately authorizes eligible peers. The pending row follows the database’s retention rule and remains until stack teardown drops the entire isolated database. Playwright sends SIGTERM with a ten-second grace period so that the stack can drop its database and remove temporary keys before exiting. No helper clears the target fence after re-authorization; that happens through the product API and worker.

The existing mTLS observation reporter sends a usage block with two unacked events; the secondary node has no accepted usage block. Live assertions compute age from the returned central `observed_at` and `oldest_unacked_at`, rather than assuming report creation and receipt times match. Absent fields, delayed read-back, cursor reset and both 409/422 limit-copy cases are covered by unit tests. See [DESIGN.md](DESIGN.md) for the existing UI tokens and responsive conventions.

### 9. Member service entitlement states (AT04 / F4-04)

The member service screen uses the authoritative `entitlement.state` from
`GET /api/v1/member/me` (§9.2, §18.4). Labels are localized; the badge retains
`data-state` for support and tests. “Allows exit access” describes entitlement,
not exit health or reachability. Unknown runtime states fail closed.

Service and Usage share `MemberFairUseNotice` (§11.2, §11.6, §18.4). An adjustment
notice appears only for `fair_use.state: adjusted`; its reason comes from the usage
response, including administrator overrides at tier zero. `{date}` below is
`fair_use.resets_at` formatted with `formatLocaleWithUtc` in the interface language.
It never borrows `MemberSelf.fair_use_reset_at`: the separate Service reset card
uses that accounting-period field alone, or `無` / `None` when it is absent.

| Condition | zh-TW notice | English notice |
|---|---|---|
| `fair_use_tier`, dated | 本期大量使用，速度已依公平使用政策調整；下次重置為 {date} | High usage this period: speed has been adjusted under the fair use policy; next reset is {date} |
| `fair_use_tier`, undated | 本期大量使用，速度已依公平使用政策調整。 | High usage this period: speed has been adjusted under the fair use policy. |
| `admin_override`, dated | 您的速度已由管理員暫時調整；將於 {date} 重新計算。 | An administrator has temporarily adjusted your speed; it will be recalculated at {date}. |
| `admin_override`, undated | 您的速度已由管理員暫時調整。 | An administrator has temporarily adjusted your speed. |
| Null reason, dated | 您的速度目前已調整；將於 {date} 重新計算。 | Your speed is currently adjusted; it will be recalculated at {date}. |
| Null reason, undated | 您的速度目前已調整。 | Your speed is currently adjusted. |
| `applying: true`, adjusted or normal | 速度設定正在套用到出口節點，部分節點可能尚未生效。 | Your speed setting is still being applied; some exit nodes may not have it yet. |

Applying is shown next to the adjustment notice, or alone for a normal policy.
Recalculation does not promise normal speed after an override. Service and Usage
name the speed from `fair_use` alone (`src/lib/speedWords.ts`): the operator's
tier name in the reader's language, else its Traditional Chinese name. Without a
tier name the words follow `fair_use.state`, so an adjusted speed reads `速度已調整`
/ `Speed adjusted` and is never called `正常速度` / `Normal speed`. On Usage, an
adjusted non-tier reason adds a badge: `管理員暫時調整` / `Temporarily adjusted by
an administrator` for overrides, or `速度已調整` / `Speed adjusted` for a null
reason unless the speed line already says those words. A null `fair_use.rate`
means no fair-use cap applies now (shadow mode or no evaluation yet), so Usage
says `目前沒有公平使用速率上限` / `No fair-use speed cap applies right now`, never a
cap of `無` / `None`; an absent reset time still uses `無` / `None`. Until the
usage read answers, Service says the speed is loading, and if it fails, that the
speed status is unavailable; it never assumes a normal speed
(`TestFUP_*` in `src/lib/__tests__/speed_words.test.ts`,
`AdjustedWithoutTierNameIsNeverCalledNormal_*` and `ServiceSpeedSays*` in
`TestAT19_FUP03_MemberFairUse_*`).

Billing uses `deriveMemberServiceState` for both its state badge and details row,
matching the Service labels below, with the raw state retained in `data-state`.
The separate checkout-confirmation indicator remains visible while awaiting
confirmation. Missing paid-through and effective-service-end dates use `無` /
`None`; present dates retain locale + UTC formatting (§9.2).

Billing offers a new checkout only while service is not usable, paying could
restore it, and the member has no subscription that is still open with the
payment provider. `subscriptionIsOpen` treats every provider status except
`canceled` and `incomplete_expired` as open, the same statuses the billing worker
leaves out of `is_active`; the API refuses a checkout while the primary
subscription is open. An overdue or unpaid open subscription is settled on the
provider's billing page instead, so Billing makes that button the main one and
says so (`billing-settle-with-provider`). If the API still refuses a checkout
with `STATE_CONFLICT` (the subscription reopened after the page loaded), Billing
rereads the member and shows `billing-checkout-refused` in place of the error
box. `TestBILL01_BillingPageOffersOnlyFittingActions` in
`src/pages/__tests__/member_service.test.tsx` covers every state with no
subscription, an open one and an ended one, and both messages in both languages.

Billing lists the plans that `GET /member/me` offers in `checkout.plans`, each
with its name in the chosen language, its price (`formatOfferedPrice` in
`src/lib/checkout.ts`, exact minor-unit digits matching the server's currency
table) and its device limit, and sends the chosen `plan_id`. With more than one
plan the member picks one; choosing another plan starts a new checkout request
with a new idempotency key. The return URL comes from `checkout.return_urls`
(`pickReturnUrl`): this portal's own `/member/billing` first, then any listed
page on this origin, then the first listed URL; the provider's billing page uses
the same URL. With no plan to buy, Billing says so (`billing-no-plans`) in place
of the checkout button, and without `checkout` it sends neither request. The
page never sends a plan or return URL the server did not list, and the mock API
refuses one as the real API does. `TestMEM01_BillingPageOffersTheServersPlans`
covers the list, the choice, the request bodies and the empty and missing cases.

`TestAT19_FUP03_MemberFairUse_*` and `TestAT03_EntitlementBilling_*` in
`src/pages/__tests__/member_fair_use.test.tsx` check exact bilingual text, date
sources, tier-zero overrides, normal/applying combinations, all eight entitlement
states and both pending-payment variants, and accessibility. Cases use per-test
MSW response overrides; `member_throttled` remains the contract example. No live browser test exercises
the fair-use notices or the usage card's badge; the existing live member journey checks the billing state's
`data-state` and its zh-TW label at three points, and no real fair-use enforcement on nodes was exercised by this change.

| State | zh-TW label | English label | Allows exit access | Next step | Verification |
|---|---|---|---|---|---|
| `pending_payment` | 待付款 / 開通中 | Awaiting payment / Confirmation in progress | No | Complete payment on Billing; wait when `wait_for_payment_confirmation` is returned | DOM in both languages; live journey covers both variants |
| `active` | 有效 | Active | Yes | Install app / check devices, or, when every device place is in use, revoke a device to add another | DOM in both languages; live journey |
| `cancel_at_period_end` | 有效（期末取消） | Active (ends at period end) | Yes | Install app / check devices, or, when every device place is in use, revoke a device to add another | DOM only |
| `grace` | 寬限期 | Grace period | Yes (effective service end can include contiguous grants) | Install app / check devices, or, when every device place is in use, revoke a device to add another | DOM only |
| `past_due` | 付款逾期 | Payment overdue | No | Renew on Billing | DOM only |
| `expired` | 到期 | Expired | No | Renew on Billing | DOM and live browser in both languages |
| `suspended` | 停權 | Suspended | No | Contact support; payment/renewal does not lift suspension | DOM and live browser in both languages |
| `closed` | 帳號已關閉 | Account closed | No | Contact support | DOM only |

Next steps always follow the returned `next_actions`; the state supplies a
fallback only when that list is empty. Unknown actions are ignored when a known
action is present; an entirely unknown list shows a translated reload/contact-support
notice instead of an invented instruction. A serving entitlement without a serving
exit group can receive `renew_subscription` instead of device actions. Only
`closed` shows the closed-account banner. Expiry and grace deadlines use the
existing locale + UTC date formatter; suspension never claims closure or device
authorization revocation (§18.3).

`TestAT04_F404_*` in `src/pages/__tests__/member_service.test.tsx` checks all eight
states, both pending-payment variants, exact bilingual copy for all seven next
actions, exact destinations and navigation through the application routes, unknown
actions/state handling and accessibility. Active reasons claim entitlement only,
including grant-only, grant-with-past-due-subscription and paid-subscription cases
on both Service and Billing. The live tests in `e2e/portal.spec.ts` create fresh
members through OIDC, suspend via the administrator page, and let a real finite
administrator grant expire. They compare the rendered screen to the member API,
switch languages through the UI, and optionally save screenshots and visible text
when `PORTAL_E2E_EVIDENCE_DIR` is an absolute directory (see [DEV.md](DEV.md)).
Unset/empty disables evidence capture without skipping assertions; CI leaves it
unset. Playwright still writes its own output, including failure artifacts when
applicable. The make target removes `test-results` and `playwright-report` after
the run, whether it passes or fails, preserving the suite exit status. A direct
`npm run e2e` leaves those outputs in place (ignored by git); additional member
evidence files are written only when `PORTAL_E2E_EVIDENCE_DIR` is set to an
absolute directory.
The finite grant lasts five seconds to allow slow-runner observation margin, not
to impose a product minimum. A fixture scoped to the two tests restores the default
member session after success, failure or timeout using its own request context and
15-second fixture budget; it verifies the restored member ID through the member API.
A following test reads that API before doing anything else and checks the default
member independently. The fixture also invalidates a reset still in flight. No clocks or entitlement rows are edited for these tests.

The live suite uses local fakes for OIDC, NetBird and Stripe. It does not exercise
the assembled Docker stack, real client apps, traffic withdrawal or a production
deployment (§19.1). The members acceptance record retains its own **F4-04** entry
until its owner reruns that acceptance; these portal checks do not close it.

### 9a. Admin member fair-use tier (§18.1)

The admin member list and member page show the tier that control reports in
the member summary's `usage.fair_use_tier_index`, through `MemberTierBadge` and
`memberTierWords` (`src/lib/speedWords.ts`). Null means no tier applies this
month, in shadow mode or before the member's first evaluation, and reads
`未套用級距` / `No tier applied`. Tier 0 reads `正常` / `Normal`. A higher tier
reads `已調整（級距 {index}）` / `Adjusted, tier {index}` on a warning badge,
numbered from 0 as the fair-use page numbers tiers. Control fills the field
from the stored fair-use state for the summary's month
(`fup.Engine.MemberTierIndex`), the tier the member's own status reports; it
used to leave the field null, which the list showed as normal. The member page
also shows the month's usage total in GB and GiB. `TestFUP03_*` in
`src/pages/__tests__/admin_member_fair_use.test.tsx` and
`src/lib/__tests__/speed_words.test.ts` cover the words and badges in both
languages; `TestFUP03_*` in `internal/fup` and `internal/members/httpadapter`
cover control.

### 9b. Admin member summary words (§18.1)

The admin member list and member page name what the member summary reports in
the operator's language (`src/lib/memberWords.ts`). The plan reads its
`display_name` in the reader's language, else its Traditional Chinese name,
else its code (`planName`, which the member service page shares); a member
with no plan reads `沒有方案` / `No plan`. A missing name or email reads
`未提供名稱` / `No name given` or `未提供電子郵件` / `No email address`, and
times use the local format with `無` / `None` for a missing one. A plan with no
device limit shows the authorized device count alone. The list's payment
column adds the grace period end and a line when the subscription cancels at
the end of the paid period, and is headed `付款與停權` / `Payment and
suspension`, since it holds no check against the payment provider. The member
page adds the plan, the grace period end and the cancellation, and a payment
provider subscription section: the provider, its subscription status in words
(the eight Stripe statuses the billing worker accepts; any other value shows as
sent), the last check's result on a badge (`與服務商相符` / `Matches the
provider`, `尚未核對` / `Not checked yet`, `發現不一致` / `Mismatch found`) and
the last check time, or a line saying the member has no subscription. The
usage section says when the month was last counted, or that nothing is
counted yet, and lists the usage notes members see (`不完整` / `Incomplete`,
`核對中` / `Being checked`, `含估算` / `Estimated`, or `完整` / `Complete`),
which the list shows beside the total when any apply (`UsageQualityBadges`).
`TestENT01_*`, `TestBILL01_*` and `TestMTR04_*` in
`src/pages/__tests__/admin_member_summary_words.test.tsx` and
`src/lib/__tests__/member_words.test.ts` cover both languages.

### 9c. Missing values in words (§18.1)

Admin screens say in words what control has not reported or what is not set,
where they used to show a dash, following what the contract says each empty
field means. The node page names a missing installation or applied generation
`尚無` / `None yet`, a release not targeted `尚未指定版本` / `No release
targeted` and one not reported `尚未回報` / `not reported`, and capacity not
set `未設定` / `Not set`. A node update job that belongs to no batch reads `不屬於任何批次`
/ `Not part of a batch`, and a missing error code, check detail, DNS evidence
error or usage backlog age reads `無` / `None`. A fleet update target with no
reported release reads `尚未回報` / `Not yet reported`. A threat feed with no
refresh status says so on a neutral badge (`尚未回報更新狀態` / `No refresh
status reported yet`) and no longer shows an invented zero failure count; a
feed that has never refreshed reads `尚無驗證通過的版本` / `No verified copy yet`
and `尚未排定` / `Not scheduled yet`. A policy definition with no active
revision says so in the definition list and in the activation dialog, and an
operation no node has confirmed shows its observed generation as `尚無` /
`None yet`. `TestNODE02_*`, `TestUPD02_*`, `TestDNS01_*`, `TestDNS_*` and
`TestD077_*` in `src/pages/__tests__/admin_missing_words.test.tsx` cover both
languages.

### 9d. Node status and differences from the target (§18.1, NODE02)

The node page opens with a node status card that names, in words, the node's
connection to control, the check on its member traffic path
(`data_health`), how far it has applied its own settings
(`provisioning_state`), its system (for example `Ubuntu 24.04，ARM 64 位元` /
`Ubuntu 24.04, ARM 64-bit`), the IPv4 and IPv6 exit addresses control has seen,
when the node was added and, for a retired node, when it was retired. A value
the node has not reported reads `尚未回報` / `Not yet reported`, and member
forwarding the node never reported is no longer shown as `否` / `No`. The
safety check cell no longer carries the exit address. A card below the target
and reported state table lists each field control records as different from
the target: the NetBird exit route, its settings, reading it back, and the new
report a node owes after a restore. Route states read in words; read-back
failures, settings fingerprints and restore notes show as control wrote them,
and a field the portal does not know yet shows its name as control sends it.
With no differences the card says `未記錄任何差異。` / `No differences recorded.`
`TestNODE02_*` in `src/pages/__tests__/admin_node_status.test.tsx` covers both
languages.

### 9e. Releases named by version (§18.1, NODE02, UPD02)

The node list, the node page and an update batch name each release by its
version from the release list (`GET /admin/releases`, every page read once and
shared), not by its release ID: the node list's current and target release, the
node page's target, current and last good release, the batch's target release
(`目標版本：1.1.0` / `Target release: 1.1.0`), each target's current release,
and a rolled back target's restored and failed candidate releases. A release the
list does not have, or one listed with an empty version, keeps its ID, and so
does every release while the list has not loaded or cannot be read, so a screen
never names a version it cannot see. A current release the node has not
reported reads `尚未回報` / `Not yet reported` in the node list, where it used to
read `無` / `None`. `TestNODE02_*` and `TestUPD02_*` in
`src/pages/__tests__/admin_release_names.test.tsx` cover both languages.

### 9f. Node list groups and latest update (§18.1, NODE01, UPD02)

The node list has an allowed member groups column and names each node's
groups as `code (name)` from the group list (`GET /admin/groups`, every page
read once and shared with the node page), the way the node page does. A node
with no groups reads `尚未綁定任何群組` / `No groups attached`. A group the list
does not have keeps its ID, and so does every group while the list has not
loaded or cannot be read. Under the current and target release, a node with an
update job shows its state in words (`最近一次更新：已自動退回` /
`Latest update: Rolled back`); a state the portal does not know keeps its code,
and a node with no update job shows no line. `TestNODE01_*` and `TestUPD02_*`
in `src/pages/__tests__/admin_node_list_groups.test.tsx` cover both languages.

### 9g. Registered releases (§18.1, UPD02)

When control accepts registration with a `202`, the page follows verification
to success or failure and refreshes the release list. Acceptance alone does
not confirm registration. Use `載入更多版本` / `Load more releases` when
only part of the list is shown. The page lists the releases it has read under
`已登錄的版本` / `Registered releases`, in the order control returns them, with
its version and sequence, a fleet default badge on the fleet default, its
architectures (`x86 64 位元, ARM 64 位元` / `x86 64-bit, ARM 64-bit`), its
signature check and approval for updates in words (the signature words are
the release support form's), whether nodes may keep running it, what it needs
(control API version, minimum updater, node state schema and whether it
restarts the data-plane service) and when it was registered. A rejected
signature check shows the error in words when the portal knows its code. A
state, architecture or error code the portal does not know keeps its code. With
no release registered the page says `還沒有登錄任何版本。` /
`No release is registered yet.` The target release picker names architectures
in words too. `TestUPD02_*` in
`src/pages/__tests__/admin_registered_releases.test.tsx` and
`src/lib/__tests__/update_words.test.ts` cover both languages.

### 9h. Nodes with no name or region (§18.2, NODE01)

A node may be added with no name or region. The node list then says
`未提供名稱` / `No name given` in the name line and `未提供地區` /
`No region given` in the identity line, which still shows the node's ID once.
The node page title and the fleet update target row and target detail title
say `未提供名稱` / `No name given` too; the target detail link to the node page
reads `開啟節點頁面` / `Open node page`. The update target column is headed
`節點` / `Node`, since a target carries only the node's name and ID.
`TestNODE01_*` and `TestUPD02_*` in
`src/pages/__tests__/admin_unnamed_nodes.test.tsx` cover both languages.

### 9i. Update batch details (§18.1, UPD02)

The update batch card is headed `更新批次進度` / `Update batch progress` and
says when the batch started and who started it (`由您於 … 開始` /
`Started … by you` for the signed-in administrator, otherwise the
administrator's ID), the reason given (`未記錄原因` / `No reason recorded` when
it is empty), whether nodes restart their data-plane service during the update,
when the batch last changed, and its ID once as a reference. The node page links
to its batch as `開啟更新批次` / `Open update batch` rather than by the batch's
ID. `TestUPD02_*` in `src/pages/__tests__/admin_batch_details.test.tsx` cover
both languages.

### 9j. One record's audit history (§18.1, SEC01)

The node page and the member page each link to their own history in the audit
log (`此節點的稽核紀錄` / `Audit history of this node`,
`此會員的稽核紀錄` / `Audit history of this member`), so the node page shows
its update history as the spec's node page asks. The link opens
`/admin/audit?resource_type=…&resource_id=…`; the log then asks control for
that one record (`resource_id`), says `只顯示單一項目的事件：` /
`Events for one record only:` with the record's type in words and its ID, and
offers `顯示所有項目的事件` / `Show events for all records`, which keeps the type
filter. Choosing another type drops the record too, and the record's ID is
never sent with another type or page token. An ID that is not a UUID, or one
without a type control accepts, limits nothing. A log with nothing to show says
`找不到事件` / `No events found`. `TestSEC01_*` in
`src/pages/__tests__/admin_audit_history.test.tsx` cover both languages.

### 9k. Node update line names the release (§18.1, UPD02)

The node page's update line names the release the node's batch installs, by its
version (`更新至 1.1.0 · 世代 … · 狀態 …` / `Update to 1.1.0 · generation … ·
state …`), instead of the batch's ID. The batch ID stays in the line only while
the batch cannot be read, since the page then cannot see the release; a job
outside any batch still says `不屬於任何批次` / `Not part of a batch`.
`TestUPD02_*` in `src/pages/__tests__/admin_node_update_summary.test.tsx` cover
both languages.

### 9l. Member suspension and closed accounts (§18.1, AT04)

The member page says whether the member is suspended: since when, by whom
(`由您停權` / `Suspended by you`, or the other administrator's ID) and the
reason given, or `目前未停權` / `Not suspended`. A suspension without a recorded
administrator, time or reason says which part is missing. The page offers only
the step that fits, suspend or resume, and a finished step clears the reason
field so the next one is recorded with its own reason. A closed account shows
when it was closed; control refuses its settings, suspension and new access
grants with `409 STATE_CONFLICT`, so the page shows the settings without a way
to send them and offers neither step nor a new grant. Withdrawing an existing
grant stays possible, since control still accepts it. `TestAT04_*` and
`TestENT01_*` in `src/pages/__tests__/admin_member_suspension.test.tsx` cover
both languages and the mock's refusals.

### 9m. Retry a node's failed update (§18.1, UPD02)

The node page offers `重試這個節點的更新` / `Retry this node's update` when the
node's update failed and control reports the job as retryable, and the node is
not revoked or retired. The retry asks for the operator's reason and names only
this node's target, so the other nodes in the batch are untouched; the progress
panel then follows the retry. A failed update that control will not retry
(an error a retry cannot fix, or too many tries) says so instead of offering
the button. The page finds the node's target on any page of the batch, not only
the first, and says the update evidence is unavailable if it stops looking
before it finds it. The mock refuses a retry as control does: `404
RESOURCE_NOT_FOUND` for a target outside the batch and `409 STATE_CONFLICT`
when the target cannot be retried. `TestUPD02_*` in
`src/pages/__tests__/admin_node_update_retry.test.tsx` and
`src/lib/__tests__/batch_target.test.ts` cover both languages.

### 9n. Retry failed nodes only when control would (§18.1, UPD02)

The update page offers `重試失敗的節點` / `Retry failed nodes` only when control
would retry at least one node: it asks control for the batch's failed nodes
(`target_state=failed`) and looks for one that control reports as retryable.
With no failed node it says there is nothing to retry; when every failed node
has an error a retry cannot fix, or was tried too many times, it says so
instead of offering a button that control would refuse. If the page cannot
finish the check, it still offers the retry and control decides. The mock
answers `target_state` as control does. `TestUPD02_*` in
`src/pages/__tests__/admin_fleet_retry_offer.test.tsx` and
`src/lib/__tests__/batch_target.test.ts` cover both languages.

### 9o. Follow a change to its last step from the audit log (§18.1, SEC01, ENT01)

A change that control carries out in the background, such as suspending a
member or publishing a node, names its operation in the audit log. Each such
row offers `查看處理進度` / `Show progress`, which reads the operation
(`GET /admin/operations/{operation_id}`) and lists every step in words: for a
member, whether the new access reached NetBird (`netbird`) and the exit nodes
(`nodes`). This is how the member page's "view access sync" works: the member
page opens its own audit history (9j), and each change there shows its
progress. The member page also says when control last recalculated the
member's access (`entitlement.computed_at`). `TestSEC01_*` and `TestENT01_*` in
`src/pages/__tests__/admin_audit_progress.test.tsx` cover both languages.

### 9p. Grant and device history (§18.1, ENT01)

Control records an access grant, its withdrawal and a device's authorization
under the grant (`entitlement_grant`) or the device (`member_device`), not
under the member, so the member's own history (9j) does not list them. Each row
of the member page's grant table and of the device list offers `稽核紀錄` /
`Audit history`, which opens the audit log for that one grant or device. A
grant change shows its progress there (9o); an admin re-authorization has no
operation in the log, so its row offers none. `TestENT01_*` in
`src/pages/__tests__/admin_audit_records.test.tsx` covers both languages.

### 9q. Node settings until the node applies them (§18.3, NODE03)

Control stores a node's name, region or notes at once and answers `200`, so
the node has nothing to apply; the page says `已儲存。…` / `Saved. …`
(`node-saved-banner`). A group or capacity change gets a new configuration
generation and a `node.update` operation (`202`). Publication waits for
the refreshed node and its own `ETag`. The selected groups keep their UUIDs
even if a different group uses one of those UUIDs as its code.
The page follows the operation in the progress panel: `已儲存，等待套用` / `Saved, waiting to apply`
with both generations until the node reports the new one applied, then
`已套用` / `Applied` with the time control confirmed it (`確認時間：` /
`Confirmed at`). Every admin progress panel shows that time for a finished
change, so the last success time stays in view. `TestNODE03_*` and
`TestNODE02_FinishedChangeKeepsTheTimeItWasConfirmed_*` in
`src/pages/__tests__/admin_node_apply.test.tsx` cover both languages.

### 9r. Node list search and empty lists (§18.1, NODE01, MEM01)

Control pages the node list and has no name search, so a search on the node
list reads every node that fits the chosen filters (100 a page, up to 20 pages)
and matches name, region or node ID there. The page says how many of the nodes
it read match (`nodes-search-scope`) and hides the page buttons while a search
is in place. If it could not read every node, it says so and asks for narrower
filters. The node and member lists also say when they are loading, could not
load, or hold nothing: a fresh install says that it has no nodes or members
yet, and a filter with no match says so (`nodes-empty-row`,
`members-empty-row`). `TestNODE01_*` and `TestMEM01_*` in
`src/pages/__tests__/admin_list_search_and_empty.test.tsx` cover both
languages.

### 9s. Audit log search (§18.1, SEC01)

The audit log is paged, so its search box looks only at the events on the
page on screen and says so in its label. A request ID, an actor ID and a
from and until date go to control instead (`request_id`, `actor_id`,
`occurred_from`, `occurred_to`), which searches the whole log: the request ID
an error message shows finds its event wherever it is. The dates are the
browser's local days, sent as the start of the from day and of the day after
the until day. The portal sends an ID only once it is whole and sends nothing
while the until date is before the from date, and says what to fix beside the
field (`audit-request-id-problem`, `audit-actor-id-problem`,
`audit-dates-problem`). Changing any of these starts again from the first
page, since control refuses a page token made for other filters.
`TestSEC01_*` in `src/pages/__tests__/admin_audit_search.test.tsx` cover both
languages.

### 9t. Overview cards open the filtered node list (§18.1, NODE01)

The overview's node cards each open the node list filtered to the nodes they
count: the connectivity card to offline nodes and to nodes that report late
(`?control_status=offline`, `?control_status=stale`), the isolation card to
nodes whose check failed or expired (`?attention=safety`) and the enrollment
card to nodes still joining or whose local setup is not finished or failed
(`?attention=setup`). The node list keeps its filters in the address, so a
filtered list can be reloaded or shared, and ignores a value it does not know.
Control has no filter for these kinds of attention, so the list reads every
node that fits its other filters, as a search does (9r), and keeps the ones
that need it with the same test the overview counts by (`nodeNeedsAttention`
in `api/view-models.ts`), so the card's count and the list it opens agree.
`TestNODE01_*` in
`src/pages/__tests__/admin_overview_filters.test.tsx` cover both languages.

### 9u. Member list state filter (§18.1, MEM01)

The member card on the overview counts suspended and expired members together
and opens the member list filtered to each (`?entitlement_state=suspended`,
`?entitlement_state=expired`). The member list keeps its access state filter
in the address, ignores a state it does not know, and starts again from the
first page when the filter changes, since a page token belongs to the filter
it was made for. Control filters by effective entitlement at one instant
before it limits each page. `TestMEM01_*` in
`src/pages/__tests__/admin_member_filters.test.tsx` cover both languages.

### 9v. Fleet update targets by state (§18.1, §18.3, UPD02)

The batch on the releases and updates page lists its nodes with a "Show
nodes" filter that offers every update state. The filter lives in the address
next to the batch (`?batch_id=…&target_state=failed`), the page asks control
for only the nodes in that state (`target_state`), and the progress counts
above the table still cover the whole batch. A state with no node says so, a
value that is not an update state (such as the folded `cancelled` count)
shows every node, and a filter change starts again from the first page. While
another page or state of the same batch loads, the batch stays on screen. The
overview's update card opens the latest batch's failed, rolled-back and
waiting nodes, offering a link only for a state that has nodes.
`TestUPD02_*` in `src/pages/__tests__/admin_fleet_target_filter.test.tsx`
cover both languages.

### 9w. A node opens its batch at its own state (§18.1, UPD02)

The node list's "Latest update" line links to the node's batch, already
showing only the nodes in the node's own update state, so its row is among
the few shown however large the batch. A fleet-default sync job is in no
batch, so its line stays text; a state the portal does not know opens the
whole batch. The node page's "Open update batch" link does the same with the
state the batch itself reports for the node; while the batch cannot be read,
it opens the whole batch rather than filtering by the node's own summary. One
helper builds these addresses and the overview's update card links.
`TestUPD02_*` in `src/pages/__tests__/admin_node_batch_links.test.tsx` cover
both languages.

### 9x. Waiting for a payment to be confirmed (§18.4, BILL03)

Billing shows "確認中" / "Verifying" until `GET /member/me` reports a usable
state; coming back from the payment provider is never taken as payment. While
it waits it rereads the member every second for the first minute, then every
ten seconds, and it stops by itself ten minutes after it started waiting. The
server reports a checkout as waiting for a day, also when the member left the
provider's page without paying, so the page no longer rereads every second for
that long. Once it stops, the "確認中" badge and banner stay and the banner says
that the provider has not confirmed a payment yet, offers "Check again" (which
reads at once and starts the wait over) and, where a checkout is offered, says
the member can start the payment again. `paymentWaitInterval` and
`waitsForPaymentConfirmation` are in `src/lib/paymentWait.ts`; `TestBILL03_*`
in `src/pages/__tests__/member_billing_wait.test.tsx` run the wait on fake
timers in both languages.

### 9y. Billing plan, payment status and renewal (§18.4, MEM01, BILL02)

Billing names the current plan (or "無" / "None" before the first payment),
the payment status in words for every status the payment provider reports
(for example "付款正常" / "Payments are up to date", "最近一次付款沒有成功" /
"The latest payment did not go through" and "尚未訂閱" / "No subscription
yet"), and a status the page has no words for says so instead of showing the
provider's code. A renewal line says whether the subscription renews at the
end of each paid period or ends when the paid period ends after a cancellation
at period end; it is left out where neither can be said, such as a failed
payment or an ended subscription. `memberPaymentStatusLabel` and
`memberRenewalLabel` are in `src/lib/memberWords.ts`; `TestMEM01_*` and
`TestBILL02_*` in `src/pages/__tests__/member_billing_summary.test.tsx` check
both languages.

### 9z. Stopping an exit and replacing a device (§18.5, MEM01)

Getting Started ends each system's exit step with how to stop using an exit:
on Windows and macOS, open "Exit Nodes" again and deselect it, as NetBird's
desktop app describes; on Linux, deselect it in the desktop app or run
`netbird networks deselect` with the same name; on iOS and Android, choose
None. A section on a lost or replaced device, shown whichever system is
chosen, says to revoke the old device on My Devices, which ends its VPN
connection and frees its place in the device allowance, and then to follow the
setup steps on the new device. It links to My Devices and never says that a
revoked device can be authorized again. `TestMEM01_EverySystemSaysHowToStopUsingAnExit_*`
and `TestMEM01_ALostOrReplacedDeviceIsRevokedOnMyDevices_*` in
`src/pages/__tests__/member_getting_started.test.tsx` check both languages.

### 9za. Using a new enrollment code (§18.2, AT06, AT07)

The panel that shows a new enrollment code no longer says to paste it into a
config file. It says that only a hash is stored, that the code is never put in
browser storage, the address bar or logs, and that it must not go on a command
line, where it would stay in the shell history. Under "How to use the code" it
says the code enrolls one node once and shows until when, in local time with
the UTC time beside it. For an installer code it says to type the code at the
installer's prompt, where it is not shown, or to save it in a file only root
can read (mode 0600) and pass it with `--token-file`; the installer removes the
file once the node has enrolled. A code for reinstalling a node also names the
`reenroll` command. For a preinstalled box it says to save the code as
`/var/lib/vpn-node/firstboot.token` (mode 0600) before the first boot, that the
image keeps no code, and that each box needs its own code, as
[the node install guide](../node/install.md) describes.

Use a token for the same node record with `reenroll`. Before moving an identity, the installer verifies that the active agent protects `agent.db` during retirement. If verification fails, services and the token stay untouched. A proven conflict between the committed identity and retained usage stops activation before the `setup.key` wait. That token is spent. Check both records in control. With a compatible agent and a recorded token path hash, retry with a fresh token for the original node at the same `--token-file` path and enrollment address. A pending request blocks ordinary `remove`, `install`, release upgrades and `image-prepare`. If an older agent blocks a pending move, preserve all files and seek [operator recovery](../node/install-troubleshooting.md#re-enrollment-stopped).

請用同一筆節點紀錄的權杖執行 `reenroll`。移動身分前，安裝程式須確認目前的代理程式能在移動期間保護 `agent.db`。若無法確認，就不會停止服務或耗用權杖。若已寫入的身分與保留用量確屬不同節點，安裝程式會在等待 `setup.key` 前停止啟用。此時權杖已耗用，請在控制端核對兩筆紀錄。只有目前的代理程式相容且已記錄權杖路徑雜湊時，才能把原節點的新權杖放在原來的 `--token-file` 路徑，沿用原註冊位址重試。請求未完成時，系統會拒絕一般移除、`install`、版本升級與 `image-prepare`。若舊版代理程式使移動無法繼續，請保留所有檔案並洽[維運人員處理](../node/install-troubleshooting.md#排除安裝問題)。

When recovering an unfinished installation made by the preview build, rollback may start a unit that was inactive before, because that installer recorded stop requests without recording whether the unit was active.

復原預覽版本未完成的安裝時，由於當時的安裝程式只記錄停止要求，未記錄服務原本的執行狀態，因此可能會啟動原本已停止的服務。

`TestAT06_APreinstalledBoxCodeGoesInTheFirstBootFile_*`,
`TestAT06_AnInstallerCodeIsTypedAtThePromptOrReadFromAFile_*` and
`TestAT07_AReinstallCodeAlsoNamesTheReenrollCommand_*` in
`src/pages/__tests__/admin_enrollment_code_banner.test.tsx` check both
languages.

### 9zb. What the enrollment page shows (§18.2, AT06)

The enrollment page names how the code was meant to reach the node (install
script or pre-installed box), the planned groups by name, the notes, and when
the enrollment was made, and it opens the node the enrollment reserved. It
still says the code cannot be read again; the advice to revoke a lost code and
make a new one shows only while nobody has used it. While a pre-installed
box's code is unused, the page says what the box needs to enroll by itself on
first start: a network that gives it an address and DNS, the correct time, and
a way to reach control. It also says the box cannot get past a captive portal,
a sign-in page or a network that blocks outgoing connections.
`TestAT06_TheEnrollmentPageNamesItsDeliveryGroupsNotesAndNode_*`,
`TestAT06_AnInstallerCodeHasNoBoxNetworkNote_*` and
`TestAT06_AUsedCodeDropsTheLostCodeAdviceAndTheNetworkNote_*` in
`src/pages/__tests__/admin_enrollment_words.test.tsx` check both languages.

### 9zc. Keeping web protection working (§12.6, §18.4, AT21, DNS04)

The member web protection page says how to keep protection working on the
member's own devices: on Android, search the settings app for Private DNS and
set it to Off (automatic mode also works, a provider hostname does not); in
Chrome and Edge, turn off the secure DNS setting (Edge may instead use the
current service provider); in Firefox, turn off DNS over HTTPS. It says that
some apps use their own encrypted DNS that protection cannot cover, and that a
browser or app needs a restart after a change. It also says plainly that a
device or app set to use other DNS is not protected and that web protection is
not a filter that cannot be bypassed.
`TestAT21_WebProtectionSaysHowToTurnOffPrivateDnsAndSecureDns_*` and
`TestDNS04_WebProtectionIsNotCalledAFilterThatCannotBeBypassed_*` in
`src/pages/__tests__/member_dns_protection.test.tsx` check both languages.

### 9zd. What one update reaches and keeps (§13.1, §13.12, UPD01, UPD03)

The release and update page counts every node except those revoked or
retired. If the list is incomplete, choose `載入更多節點` / `Load more nodes`
to finish the count and find the current batch before pressing `Update all nodes`.
It says that nodes that are offline, not
published or still enrolling are included and update when they connect or
finish enrolling, and that a node added later gets the release on its first
sync without being counted in this update. It also says that an update changes
only the node's software and keeps each node's identity and publication
setting and members' usage. The page no longer asks for an expected fleet
generation: it sends the generation it read with the release list, and when
another update has moved the fleet on, control refuses the request with a
state conflict and the page reads the release list again. The mock refuses an
older generation and moves the fleet generation on by one, as control does.
If the answer is lost, retry on the same page with the same release and
reason. The portal replays the original generation, request body and key
even after a refresh of the list. Changing the release or reason starts a
different command with its own key.
`TestUPD01_UpdateAllNodesCountsEveryNodeNotRevokedOrRetired_*`,
`TestUPD03_UpdateAllNodesSaysWhatAnUpdateKeeps_*`,
`TestUPD01_AnUnreadableNodeListSaysTheNodesCannotBeCounted_*`,
`TestUPD01_UpdateStartsFromTheFleetGenerationThePageRead` and
`TestUPD01_AnUpdateFromAnOlderFleetGenerationIsRefused` in
`src/pages/__tests__/admin_fleet_update_scope.test.tsx` check them.

### 9ze. Reinstalling a node (§6.1, §18.2, AT07)

The add node page no longer asks for a node ID to reinstall. Its first field
offers a new node or, by name and region, one of the revoked nodes, read from
the node list, because control accepts a reinstall only for a node whose
installs are all revoked. A revoked node's page says how to bring the same
node back and links to the add node page with that node already chosen. For a
reinstall the form leaves out the name, region and groups, says that the node
keeps them and its history and stays disabled after it enrolls again until it
is published on its node page, and sends only the node, the delivery, the
validity and any notes. A link to a node that is not revoked says so and sets
the form for a new node. When a partial list of revoked nodes omits the
linked node, the page looks it up directly. While the target is unknown,
the link stays selected and the form cannot be sent until the lookup
succeeds or the operator chooses another target. The code's validity can be from 1 minute to 720 hours
(30 days), as the API allows; a value outside that is refused in words instead
of being quietly changed, and an empty field leaves the default for the
delivery to control. The mock refuses a reinstall for an unknown node, a
retired node or a node whose install is still trusted, as control does, and
the portal names the last two in plain words.
`TestAT07_ReinstallPicksARevokedNodeByName_*`,
`TestAT07_NodePageOpensTheReinstallForARevokedNode_*`,
`TestAT07_ALinkToANodeThatIsNotRevokedMakesANewNode_*`,
`TestAT07_ReinstallSendsOnlyTheNodeAndKeepsItsDetails`,
`TestAT07_ANodeRetiredMeanwhileIsRefusedInWords`,
`TestAT07_AnUnreadNodeListKeepsTheNodeFromTheLinkAndWaits`,
`TestAT07_ANodeStillInServiceOffersNoReinstall`,
`TestAT06_EnrollmentCodeCanLastUpTo30Days`,
`TestAT06_AnEmptyValidityLeavesTheDefaultToControl` and
`TestAT06_AValidityOver30DaysIsRefusedInWords_*` in
`src/pages/__tests__/admin_node_reinstall.test.tsx` check them.

### 9zf. The current update (§13.1, §13.12, §18.1, UPD01)

The overview's update card and the release and update page, when no batch is
named in its address, open the current update. They find it in the node list:
an update reaches every node that is not revoked or retired, and each such
node names the batch of its current update job. A revoked or retired node
keeps naming the batch it last ran, so both pages leave it out, and when the
nodes name several batches, each is read and the one created last is the
current update. The release and update page waits for the complete node
list before it reports that no batch was found. The overview marks partial
counts separately. With no such node naming a batch, the overview counts the
nodes an update reaches that are not on their desired release, and the page
says that no update is running. When the node list or one of the batches
cannot be read, the overview says the count is unknown and the page says it
could not check for a running update, each with a retry. Mock mode no longer
opens a fixed batch: it finds the mock's batch through its nodes, as
production does. `batchesNamedByLiveNodes`, `newestBatchId` and
`useCurrentBatchId` in `src/lib/currentBatch.ts` do this, and the tests in
`src/lib/__tests__/current_batch.test.ts` and
`src/pages/__tests__/admin_current_batch.test.tsx` check it.

### 9zg. Audit rows open their record (§18.1, §18.2, SEC01)

Each audit log row opens the page of the record it names when the portal has
one: a node, an enrollment, a member or an update batch, which opens on the
release and update page. A row that a node recorded about something else,
such as its part in an update, also opens that node's page; a node's record
about itself opens it once. Other records, such as a release, a policy or a
device, have no page of their own, and an ID that is not whole opens nothing.
The API has no list of enrollments, so the log is how an admin finds an
enrollment page again: filter by enrollment and open the row. On the node
page, each past install opens the enrollment it used. `auditRecordPage` and
`auditActorPage` in `src/lib/auditWords.ts` pick the page, and the tests in
`src/lib/__tests__/audit_record_page.test.ts` and
`src/pages/__tests__/admin_audit_record_links.test.tsx` check it.

### 9zh. A failed change in words (§18.3, SEC01)

When a change an admin made fails or only partly finishes, the progress panel
first says in words what the failure means and what to do, from the error
code control gives the operation, then the error code itself, then the
operation ID and request ID. The words are the ones the portal shows for the
same code when a request fails (`getUserErrorMessage` in
`src/api/errors.ts`), so a code the portal does not know reads as a general
failure with the reference to give. A failed step keeps its own code and
note beside it. A change still under way, one that succeeded or was
replaced by a newer one, and a reused receipt show no error line. Members keep their own words and the help line,
never the code. The tests in
`src/components/common/__tests__/operation_error_words.test.tsx` check it.

### 9zi. A change opens its audit record (§18.1, SEC01)

Control writes the request that made a change into the change's operation
and into the audit events it records for it. The admin progress panel shows
that request ID beside the operation ID, and its link "Find this change in the
audit log" opens `/admin/audit?request_id=…`. The audit log takes the request
ID from its address into its request box and searches the whole log for it
from the first read, so the admin sees who made the change, when and why.
Following the link again searches again, also after the box was cleared;
picking a type keeps the request being searched. The operation ID still
links to the operation itself. A member's progress panel has no audit log
link, and a panel shown outside the portal pages keeps the request ID as
text. In mock mode each change gets its own request ID, which its audit
record carries. The tests in
`src/pages/__tests__/admin_operation_audit_link.test.tsx` check it.

### 9zj. The node list changes a node's publication from its row (§18.1, NODE03)

Each node row offers the publication changes that differ from the node's own
intent: "Publish exit", "Unpublish" and "Stop exit forwarding". A revoked or
retired node offers none; it comes back only through a reinstall, which a
revoked node's row opens (section 9zk). Each button names its node for a
screen reader. Pressing one opens a dialog that names the node, says what
the change does (publishing is refused while the node is not ready,
unpublishing keeps the node enrolled, and stopping forwarding starts at once
but waits for an offline node to confirm), and asks for the operator's
reason. Nothing is sent without one. The request carries the version the row
was read at in `If-Match` and no group list, so the node's member groups
stay as they are. If someone changed the node since the list was read,
control's version conflict shows the conflict dialog, whose reload reads the
list again; the change is never sent over the newer version. A refusal such
as a node that is not ready shows inside the dialog, which keeps the reason.
Once control accepts the change, the list says so above the table with the
progress panel, and the row shows the new intent. The tests in
`src/pages/__tests__/admin_node_list_actions.test.tsx` check it.

### 9zk. The node list revokes a node from its row (§18.1, NODE03)

Each row of a node that is still enrolled also offers "Revoke", which names
its node for a screen reader. It opens the row's dialog in the node page's
own words: revoking cannot be undone, control stops trusting the node's
certificate and stops offering its exit at once, an offline node confirms
that it stopped forwarding only when it is back, and the machine joins again
only with a new code. Nothing is sent without the operator's reason.
"Revoke node identity" sends it with the version the row was read at in
`If-Match`; "Keep the node" or Escape closes the dialog without sending
anything and puts focus back on the row's button. If someone changed the
node since the list was read, the conflict dialog shows and nothing is
revoked. Once control accepts the revoke, the list says so above the table
with the progress panel, and the row reads the node as revoked. It then
offers no more changes, only "Make a reinstall code", which opens the add
node page with that node chosen (section 9ze).

`TestNODE03_RevokingFromTheListSaysWhatHappensAndAsksForAReason_*`,
`TestNODE03_KeepingTheNodeSendsNothingAndReturnsFocus_*` and
`TestNODE03_ARevokeAfterAChangeIsAConflictToReload_*` in
`src/pages/__tests__/admin_node_list_revoke.test.tsx` check it.

Revoking a node removes its route and peer from NetBird and revokes its setup key. The exit’s access policy and group stay in place. They grant nothing without the peer and are reused if the exit is published again. Withdrawing the revoked installation’s route needs no peer, nameserver or policy list. Unpublishing or disabling an exit still removes both the route and the access policy.

撤銷節點時，系統會移除該節點在 NetBird 的路由與對等端，撤銷設定金鑰，並保留該出口的存取政策與群組。對等端刪除後，這些設定不再授予任何存取權，日後重新發布該出口時會沿用。撤回該節點的路由時，無須讀取對等端、名稱伺服器或政策清單。取消發布或停用出口時，仍會移除路由及存取政策。

### 9zl. The member list searches every member (§18.1, MEM01)

An admin finds a member by name, email address or member ID. Control pages
the member list and has no member search, so a search reads every member
that fits the access state filter (100 a page, up to 20 pages) and matches
any part of the name, email address or ID, in any case. A member with no
name is found by email address, and one with no email address by ID. The
page says how many of the members it read match (`members-search-scope`)
and hides the page buttons while a search is in place. If no member
matches, the list says so (`members-empty-row`). If it could not read every
member, it says that a match may be missing and asks for an access state
to narrow the list. Clearing the search shows the first page again.
`TestMEM01_Search*` in `src/pages/__tests__/admin_member_search.test.tsx`
cover both languages.

### 9zm. The member list suspends or resumes a member from its row (§18.1, MEM03)

Each row of a member whose account is open offers "Suspend", or "Resume" for
a member an administrator suspended, and names its member for a screen
reader. The row's dialog names the member by ID and email address and says
what the step does: a suspension stops all of the member's devices from
using the exits once the nodes apply it, whatever the member has paid, and a
later payment does not lift it; resuming gives exit access back only if the
member's plan, payments or grants still cover today. Nothing is sent without
the operator's reason. "Suspend member now" or "Resume member" sends it with
the version the row was read at in `If-Match`; "Cancel" or Escape closes the
dialog without sending anything and puts focus back on the row's button. If
someone changed the member since the list was read, the conflict dialog
shows and nothing changes. When control accepts a change to exit access, the
list says so above the table with the progress panel, and the row shows the
new access state. A change that leaves exit access as it was is saved, and
the list says there is nothing more to apply. A closed account offers
neither step, as on its member page (section 9l). `TestMEM03_*` in
`src/pages/__tests__/admin_member_list_suspend.test.tsx` cover both
languages.

### 9zn. The member page names its sections in plain words (§18.1, MEM03)

The member page heads its sections "Access and service dates",
"Suspend or resume service", "Give access for a limited time" and
"Registered devices", in place of the earlier internal terms. Before the
reason field, the suspension section says what the step does, in the same
words as the member list's row dialog (section 9zm): a suspension stops all
of the member's devices whatever they paid, and resuming gives exit access
back only if the member's plan, payments or grants still cover today. The
grant section says that a grant gives exit access until its end time even
without a payment, that it does not lift a suspension, and that a longer
paid period still counts. Its fields ask when access ends, in UTC, and for
the reason with an example, and the button reads "Give access until then". A
closed account shows neither explanation, since it offers neither step.
`TestMEM03_MemberPageNamesItsSectionsAndSaysWhatEachStepDoes_*` and
`TestMEM03_SuspendedMemberPageSaysWhenResumingGivesAccessBack_*` in
`src/pages/__tests__/admin_member_suspension.test.tsx` check it.

### 9zo. The member list gives a member access for a limited time from its row (§18.1, ENT01)

Each row of a member whose account is open also offers "Give access",
whether or not the member is suspended, and names its member for a screen
reader. The row's dialog names the member by ID and email address and says
what a grant does, in the member page's words (section 9zn). If the member
has no plan, both the dialog and the member page require
`本次授權的方案版本` / `Plan revision for this grant`. Choose a revision
even if there is only one. Use `載入更多方案` / `Load more plans` when needed.
If there are none, create a plan revision first. A new grant after withdrawal
gets a new request key even if its terms match the earlier grant.

The end field starts 14 days ahead in UTC, as on the member page, and shows
the typed time on the operator's own clock. Nothing is sent until the end is a UTC time in
the form `2027-01-31T00:00:00Z` and the operator has typed a reason; the
dialog says which one is missing next to its field. "Give access until then"
sends the grant with its end, reason and any selected plan revision. "Cancel" or Escape closes the
dialog without sending anything and puts focus back on the row's button. For
a suspended member, the dialog says that the grant gives exit access only
after an administrator resumes them, and only until its end time. When
control accepts the grant, the list says so above the table with the
progress panel, and the row shows the member's new end of service once
control has applied it. If control refuses, for example because the account
was closed after the list was read, the dialog stays open and says why. A
closed account offers no grant (section 9l). `TestENT01_*` in
`src/pages/__tests__/admin_member_list_grant.test.tsx` cover both languages.

### 9zp. The node list filters by region and member group (§18.1, NODE01)

The node list also filters by "Region" and by "Allowed member group", and
keeps both in the address like its other filters (section 9t), as `?region=`
and `?group=`. The region picker offers "All" and every region the nodes
have, read from every page of the list with no filter, so it never offers a
region no node has. Control matches a region exactly, so the list sends it
with the other filters and pages as before. A region longer than control
takes (64 characters) is not sent. The group picker offers "All", the
operator's member groups by code and name, and "No groups attached" for
nodes no member may use. Control has no group filter, so a group reads every
node that fits the other filters and matches here, and the list says how
many of the nodes it read match, as a search does (section 9r). A region or
group in the address that the pickers do not have stays chosen and is
offered, so the list says that no node fits rather than dropping the filter.
`TestNODE01_*` in
`src/pages/__tests__/admin_node_list_region_group.test.tsx` cover both
languages.

### 9zq. Fixing a false block from the domain check (§12.5, §18.1, DNS01)

`依啟用中的 DNS 設定檔檢查網域` / `Check a domain against the active DNS profile`
uses matching rules from every rule set revision the active profile references
and only the threat feeds it names. A first draft is never active. If the
profile or a referenced revision is unavailable, the result is unknown.
If a feed lacks current approval or a usable copy, the page shows the
configured rules and warns that the resolver result is unknown.

When no rule matches and the profile uses a threat feed, a resolver may
still block the domain. If the profile uses the editable set’s active
revision and no pending change already answers the question, the check
offers `允許這個網域` / `Allow this domain`.
The button fills the add-rule form with an allow rule for the exact
name checked, with subdomains off, and moves to the reason field; nothing is
sent until the operator gives a reason and adds the rule, which lands in the
revision waiting to be published. Publish the rule set, activate a DNS
profile revision that references it and check that each node applied it.
Publishing the rule set alone leaves the active profile unchanged.
When the waiting revision answers the domain differently, the check
identifies the rule and revision that would change the answer and
offers no second rule. When a block rule
in use matches, the check says that an allow rule cannot override it and
names the block rule. With no threat feed enabled there is nothing to fix and
no button. `TestDNS01_*` in `src/pages/__tests__/admin_dns_policy.test.tsx`
cover both languages.

### 9zr. Removing a domain rule (§12.5, §18.1, DNS01)

Each rule the next revision builds on has a `移除` / `Remove` button: the
rules waiting to be published when a revision waits, otherwise those in
`已啟用的規則集（{count}）` / `Active rule set ({count})`. The button asks
first, names the rule and explains how to update a profile that uses it.
The operator must give a reason before the portal requests a new revision
without the rule. If control refuses, the dialog shows the error and keeps
the reason.
The domain check (section 9zq) offers `移除這條封鎖規則` / `Remove this block
rule` only for a winning block in the editable set, and says when the waiting revision no
longer has a rule for the domain. `TestDNS01_*` in
`src/pages/__tests__/admin_dns_policy.test.tsx` cover both languages.

### 9zs. Fair-use overrides that have ended (§11.1, §18.1, FUP04)

An override on the fair-use page whose end time has passed no longer changes
any speed, and control refuses a fair-use revision that still holds one. The
page marks such a row `已於 {time} 結束` / `Ended {time}`, says above the
table that the next revision leaves it out while earlier revisions keep it,
and sends the next revision without it. A new override that ends at or before
the current time is refused before it is added, with control's own reason in
words. Each override row opens its member's page, and its `移除` / `Remove`
button names the member to screen readers. `TestFUP04_*` in
`src/pages/__tests__/admin_fup_plan.test.tsx` and
`src/lib/__tests__/fup_override.test.ts` cover both languages.

### 9zt. Node and update section names (§18.1, NODE01)

The node page, the node list and the update page name their sections in
plain words instead of internal terms such as "policy evidence", "usage
outbox" or "publication intent vs observed". The node page reads
`這個節點的更新` / `This node's update`, `上架、設為未上架或停用出口轉送` /
`Publish, unpublish or stop forwarding`, `修改節點設定` / `Change node settings`,
`節點上的安全與健康檢查` / `Safety and health checks on the node`,
`最近一次記錄的服務檢查` / `Last recorded serving check`,
`節點回報套用的 DNS 政策` / `DNS policy the node reports applying` and
`節點上的用量紀錄` / `Usage records on the node`, and the usage records
section names each figure, such as `控制台尚未確認的紀錄數／位元組` /
`Records and bytes control has not confirmed`. The node list's column reads
`出口上架狀態` / `Exit publishing` with `目標：` / `Target:` and `回報：` /
`Reported:`, and the update page names a node's details
`{hostname} 的更新詳情` / `Update details for {hostname}` and its policy
column `節點套用的政策` / `Policy the node applied`. A node that has not
reported an update result says so for that node, not for the whole batch.
`TestNODE01_*` in `src/pages/__tests__/admin_node_state_words.test.tsx`
covers both languages.

### 9zu. Policy, settings, DNS and update headings (§18.1, DNS01, UPD02)

Headings and buttons on the policy, settings, DNS and update pages say what
they hold or do in plain words, with no "&" joining two ideas and no terms
such as "candidate" or "semantics". The policy list reads `政策修訂與啟用` /
`Policy revisions and activation`, its button `檢視變更後啟用` /
`Review changes and activate`, and its dialog `要啟用這個政策修訂嗎？` /
`Activate this policy revision?` with `啟用修訂` / `Activate revision`. The
fair-use page publishes with `驗證並發布新修訂` /
`Check and publish a new revision`. The settings page says
`新的上限何時生效` / `When a new limit takes effect` and labels the default
`預設值與上限` / `Default and maximum`. The DNS page names its feed section
`威脅名單更新狀態` / `Threat feed updates`. On the update page a rolled-back
node shows `失敗版本的健康檢查` / `Health checks of the release that failed`
and `新版本健康檢查：` / `New release health checks:`. The node list numbers
its columns `3. 政策與隔離有效` / `3. Policy and isolation valid` and
`4. 更新狀態與版本` / `4. Update and release`. Tests in
`src/pages/__tests__/admin_heading_words.test.tsx` cover both languages.

### 9zv. Web protection page and member labels in plain words (§12.6, §18.4, DNS04)

The member web protection page says what it blocks and what it cannot see
without resolver, interception or allowlist terms. Its sections read
`網站防護會阻擋什麼` / `What web protection blocks`, `網站防護不生效的情況` /
`When web protection does not apply`, `如何讓網站防護保持有效` /
`How to keep web protection working` and `正常網站被誤擋時` /
`If a safe site is blocked`. The first section says the service checks the
name of each site a device looks up and does not decrypt HTTPS traffic, so it
never sees pages, downloads or the rest of a web address after the site name.
To report a site blocked by mistake, a member sends only the site name and
leaves out the rest of the address. The billing page labels the status
explanation `狀態說明` / `About this status`, the usage page's speed card reads
`目前速度與公平使用級距` / `Current speed and fair-use level`, and the node
settings form labels its notes `備註，例如節點來源（不影響存取權限）` /
`Notes, such as where the node came from (never changes access)`.
`TestDNS04_WebProtectionSaysWhatItBlocksInPlainWords_*` in
`src/pages/__tests__/member_dns_protection.test.tsx`,
`TestMTR04_SpeedCardAndBillingStatusNameThemselvesInPlainWords_*` in
`src/pages/__tests__/member_screen_words.test.tsx` and
`TestNODE03_NodeNotesLabelSaysWhatTheNotesHold_*` in
`src/pages/__tests__/admin_heading_words.test.tsx` cover both languages.

### 9zw. Exit names in the NetBird app (§18.4, §18.5, EXIT02)

NetBird apps list an exit by its route network ID, which starts with
`fvpn-exit-` and never changes when the exit is renamed, not by the display
name the portal shows. So the member exits table adds a column
`應用程式中的名稱` / `Name in the app` beside each exit's name, and its notice
says the app lists each exit by that name. The setup guide says the same once a
system is chosen and links to the exits page, and the Linux step that selects
an exit from the command line asks for the exit's name in the app. The admin
node page shows the same value as `NetBird 應用程式中的出口名稱` /
`Exit name in the NetBird app`, so an operator can match a member's report to
the node. The portal computes the name from the exit ID in
`src/lib/appExitName.ts` with the same rule control uses when it creates the
route (`stableName` in `internal/netbird/reconcile.go`).
`TestEXIT02_NamesAnExitAsTheRouteNetworkIDThatNetBirdLists` in
`src/lib/__tests__/app_exit_name.test.ts` and
`TestEXIT02_RouteNetworkIDIsTheNamePortalShowsMembers` in
`internal/netbird/appname_test.go` pin the same example ID and name on both
sides. `TestEXIT02_EachExitShowsItsNameInTheApp_*` in
`src/pages/__tests__/member_exits.test.tsx`,
`TestEXIT02_TheGuideSaysWhereToFindEachExitsNameInTheApp_*` in
`src/pages/__tests__/member_getting_started.test.tsx` and
`TestEXIT02_NodePageNamesTheExitAsMembersSeeItInTheApp_*` in
`src/pages/__tests__/admin_node_status.test.tsx` cover both languages.

### 9zx. Copy an exit's name in the app (§18.5, EXIT02)

A member who selects an exit from the command line has to type its name in the
app, which is 34 characters long. Each row of the member exits table has a
`複製` / `Copy` button beside that name. The button's accessible name says
which exit's name it copies, it reads `已複製至剪貼簿` / `Copied to clipboard`
once the browser accepts the copy, and a browser that refuses the copy shows a
warning that says to select the name and copy it by hand, while the name stays
on the screen. `TestEXIT02_CopiesAnExitsNameInTheApp_*` and
`TestEXIT02_SaysToCopyTheNameByHandWhenCopyingFails_*` in
`src/pages/__tests__/member_exits.test.tsx` cover both outcomes.

### 9zy. A group opens the nodes it may use (§18.1, NODE01)

The "Member & Exit Groups" page counts each group's attached exits. A group
with at least one exit has a `查看節點` / `Show nodes` link beside the count,
whose accessible name names the group. It opens the node list with
`?group=` set to that group's ID (section 9zp), so the list shows the nodes
offered to that group. A group with no exits has no link.
`TestNODE01_AGroupWithExitsOpensTheNodesItMayUse_*` in
`src/pages/__tests__/admin_node_list_region_group.test.tsx` covers both
languages.

### 9zz. The device list names each device's member (§18.1, MEM01)

The "Member Devices" page's `所屬會員` / `Member` column names each
device's member using `member_display_name`. An explicitly cleared name
shows `未提供名稱` / `No name given` without a separate member read.
Only older responses that omit the field need a member lookup, shared
across that member’s devices. This lookup can fall back to the member’s
email or the same missing-name label. The member ID stays under the name,
and the name opens the member’s page. While a lookup is pending or if it
fails, the ID alone opens that page. `TestMEM01_DeviceListNamesEachDevicesMember_*` and
`TestMEM01_DeviceListNamesAMemberWithNoNameByEmailOrInWords_*` in
`src/pages/__tests__/admin_device_grant_words.test.tsx` cover both languages.

### 9zza. The device list says whose devices it shows (§18.1, MEM01)

When the "Member Devices" page is filtered to one member (its `member_id`
address parameter, which the member page's "Manage this member’s devices"
link sets), a line under the filters names that member, by name, else
email, else `未提供名稱` / `No name given`, with a `開啟會員頁面` /
`Open member page` link whose accessible name names the member. A member ID
that names no member says so instead, because the list is then empty with
no other reason given. Until the member record is read, or if the read fails
another way, no line is added. `TestMEM01_DeviceListFilteredToAMemberSaysWhose_*`
and `TestMEM01_DeviceListFilteredToAnUnknownMemberSaysSo_*` in
`src/pages/__tests__/admin_device_grant_words.test.tsx` cover both languages.

### 9zzb. The device list's member filter finds a member by name or email (§18.1, MEM01)

The "Member Devices" page's member filter, `會員名稱、電子郵件或 ID` /
`Member name, email or ID`, takes what an operator knows about the member.
A full member ID filters the list as before. Any other text is matched, in any
case, against every member's name, email address and member ID, the way the
member list's search matches (section 9zl). Control has no member search, so
the portal reads every page of the member list first and says
`正在尋找會員…` / `Looking for the member…` while it reads.

- One member fits: the list is filtered to that member, the field shows the
  member ID, and the line from section 9zza names the member.
- Several fit: the list is left as it is and the members are listed with
  their name, email address and ID, ten at a time, each with a
  `顯示裝置` / `Show devices` button whose accessible name names the member.
  The rest are counted, with a hint to type more.
- None fits: the page says so and leaves the list as it is.
- The member list could be read only in part: even one match is offered as a
  choice, not taken, with a note naming how many members were searched,
  because a member on a page not read may fit as well.
- The member list cannot be read: the error is shown and the list is left as
  it is.

A late search result or error cannot replace a newer filter.
Typed search text never reaches control as a member ID.
`TestMEM01_DeviceListFindsAMemberByNameOrEmail_*`,
`TestMEM01_DeviceListMemberFilterOffersAChoiceOrSaysNoneMatch_*`,
`TestMEM01_DeviceListMemberFilterSaysWhenItReadOnlyPartOfTheList_*` and
`TestMEM01_DeviceListMemberFilterShowsWhyItCouldNotLook_*` in
`src/pages/__tests__/admin_device_grant_words.test.tsx` cover both languages.

### 9zzc. Publishing says what members will see (§18.2, NODE01)

Before a node is published, its publish dialog on the node list (section 9zj)
and the publication section of its node page show `會員會看到的內容` /
`What members will see`: the name members see in their exit list, its region,
and the member groups that can choose it. The dialog shows the node's own
groups; the node page shows the groups ticked there, and follows the boxes as
they change. Control publishes a node that has no name, no region or no
member group, so the screen says what that means first:

- No member group: no member could choose the exit once it is published.
  The node list's publish dialog also opens the dialog that picks the
  node's groups (section 9zze).
- No name or no region: members see that the name or region was not given
  (section 9zzd), which makes the exit harder to pick. The warning says where
  to set both, on the node page or in the node settings further down the
  same page; the node list's publish dialog also opens the dialog that
  sets both (section 9zze).

The warnings inform; publishing still goes ahead when the operator chooses
to. Unpublishing and stopping forwarding show none of it, and neither does a
revoked or retired node's page.
`TestNODE01_NodeListPublishSaysWhatMembersWillSee_*`,
`TestNODE01_NodeListPublishWarnsWhenNoMemberCouldChooseTheExit_*`,
`TestNODE01_NodePageSaysWhatMembersWillSeeOfTheTickedGroups_*`,
`TestNODE01_NodePageSaysWhereToNameAnUnnamedNode_*` and
`TestNODE01_RevokedNodePageShowsNoPublishPreview_*` in
`src/pages/__tests__/admin_node_publish_preview.test.tsx` cover both
languages.

### 9zzd. An exit with no name or region says so (§18.4, EXIT02)

Control lists a published exit even when the operator gave it no name or no
region; section 9zzc warns the operator before publishing. The member exits
table then shows `未提供名稱` / `No name given` and `未提供地區` /
`No region given` in those cells instead of a blank. The exit's name in the
app still shows with its `複製` / `Copy` button, whose accessible name then
names the exit by its name in the app. A named exit shows its own name and
region as before. `TestEXIT02_AnExitWithNoNameOrRegionSaysSoInWords_*` and
`TestEXIT02_AnExitShowsItsOwnNameAndRegion_*` in
`src/pages/__tests__/member_exits.test.tsx` cover both languages.

### 9zze. The node list names a node and picks its groups from its row (§18.1, §18.2, NODE01)

Each node row that offers publication changes (section 9zj) also offers
`名稱、地區與群組` / `Name, region and groups`, whose accessible name names
the node. It opens a dialog that shows the node ID, says what members see
once the node is published, and starts from the node's current name, region
and member groups. The groups are the operator's own, read from every page
of the group list, ticked where the node has them; a group the node has that
the list does not still shows, so unticking it can be undone. With no group
ticked, the dialog says that no member could choose the exit once it is
published.

`儲存變更` / `Save changes` sends only what changed, at the version the row
was read at, through the contract's node update; the capacity is left out,
so it stays as it is. A new name or region alone is stored at once, so the
list says `已儲存「{node}」的名稱與地區。` /
`Saved the name and region of {node}.` and starts no operation. A change of
groups changes the node's policy, so the list shows the change's progress
under the node's new name until the node applies it.

Nothing is sent when nothing changed; the dialog says so. A name or region
cannot be cleared or made longer than control takes; the dialog names the
field and what is wrong. A change someone made since the list was read is a
conflict to reload, never overwritten, and any other refusal shows inside
the dialog with what was typed. A revoked node's row offers no such change.

When the publish dialog warns that a node has no name, no region or no
member group (section 9zzc), it also offers `先設定名稱、地區與群組` /
`Set name, region and groups first`, which opens the same dialog for that
node. `TestNODE01_NodeListNamesANodeFromItsRow_*`,
`TestNODE01_NodeListNameDialogSaysWhenNothingChangedOrAFieldIsCleared_*`,
`TestNODE01_NodeListPicksANodesMemberGroupsFromItsRow_*`,
`TestNODE01_PublishingAnUnnamedNodeOffersToNameItFirst_*`,
`TestNODE01_PublishingANodeWithNoGroupOffersToPickOneFirst_*`,
`TestNODE01_NodeListNameChangedSinceReadIsAConflictToReload_*`,
`TestNODE01_ARefusedNameShowsInsideTheDialog_*` and
`TestNODE01_ARevokedNodeOffersNoNameChangeFromItsRow_*` in
`src/pages/__tests__/admin_node_list_name.test.tsx`, and the
`TestNODE01_NameDialog*` tests in `src/lib/__tests__/node_settings.test.ts`,
cover both languages.

### 9zzf. The node page lists its recent errors (§18.1, NODE02)

The node page's `節點最近回報的錯誤` / `Recent errors from the node` section
shows every error control has for the node, not only the first. Control can
add its own error, such as the node not being serviceable, after the ones the
node reported, so the newest comes first and errors seen at the same time keep
the order they were listed in. With more than one, the section says
`共記錄 {count} 項錯誤，最新的在最前面。` /
`{count} errors recorded, newest first.`; the newest keeps its list of checks,
and each earlier one shows its words, what the node sent and its reference
line. Each reference line names the error code and the step the node was at,
which is what an operator searches the node's logs for, and leaves the step
out when the node named none.
`TestNODE02_NodePageListsEveryRecentErrorNewestFirst_*` and
`TestNODE02_NodePageSaysWhatEachErrorCodeMeans_*` in
`src/pages/__tests__/admin_node_error_words.test.tsx`, and
`TestNODE02_RecentErrorsReadNewestFirst` in
`src/lib/__tests__/node_error_words.test.ts`, cover both languages.

### 9zzg. Threat feeds say when they last updated and what went wrong (§18.1, DNS01)

The DNS page's `威脅名單更新狀態` / `Threat feed updates` table shows, under
each feed's last verified copy, `最後更新：{at}` / `Last updated: {at}` in the
operator's local time beside UTC, then its rule count and age. A feed with no
verified copy yet shows no update time. When a feed's last refresh failed, the
failure cell says in words what went wrong, then `錯誤碼 {code}` /
`Error code {code}`. Control turns every reason a refresh can fail into one of
five codes before it leaves the server (`feedPublicErrorCode` in
`internal/policies/feed_status.go`), and `src/lib/threatFeedWords.ts` has words
for each: the feed address did not answer, the first download is not the
approved copy, the list is too large, the download or the feed's settings did
not pass control's checks, or a reason control does not show. Control's own
message only repeats the status badge in English, so the page shows it only for
a code it has no words for. `TestDNS01_PortalHasWordsForEveryFeedErrorCode` in
`internal/policies/feed_status_test.go` fails when control can send a code the
portal has no words for, or the portal lists a code control never sends; the
DNS workflow runs on a change to either file.
`TestDNS01_ThreatFeedSaysWhenItsCopyWasLastUpdated_*`,
`TestDNS01_ThreatFeedErrorSaysWhatWentWrongThenItsCode_*` and
`TestDNS01_ThreatFeedErrorWithNoWordsShowsControlMessage_*` in
`src/pages/__tests__/admin_threat_feed_words.test.tsx`, and
`TestDNS01_FeedErrorCodesReadAsWords_*` in
`src/lib/__tests__/threat_feed_words.test.ts`, cover both languages.

### 9zzh. Threat feeds show their source, license and approval period (§18.1, DNS01)

The DNS page's `威脅名單來源與核准` / `Feed sources and approval` table lists
every threat feed with the details control uses for it, so an operator can
check a feed's license and commercial use before relying on it (AT22). Each row
names the feed's code and provider, the categories it blocks and its list
format, its source address as plain text, and its license: the license name
links to the license page only when that address is `https`, then why it may be
used commercially and, when set, its attribution. The approval cell shows
`核准中` / `Approved`, `尚未到核准期間` / `Not approved yet` or `核准已結束` /
`Approval ended`, then the approval period in the operator's local time beside
UTC. An approved feed adds `剩餘時間：{duration}` / `Time left: {duration}`. A
feed not approved yet, or whose approval ended, says that control does not
download it or serve a DNS profile that uses it, which is how control treats a
revision outside its `valid_from` to `valid_until` window
(`internal/dnsfeeds/fetch.go`). A feed with no active revision says
`未使用：沒有已啟用的版本` / `Not in use: no revision is active`, and a newer
revision that waits says `版本 {revision} 正等待啟用` /
`Revision {revision} is waiting to be activated`; the row shows the active
revision's details. `src/lib/threatFeedSource.ts` picks the revision and the
approval state. `TestDNS01_FeedSourceShowsProviderSourceLicenseAndBlocks_*`,
`TestDNS01_FeedApprovalSaysWhetherControlUsesTheFeed_*`,
`TestDNS01_FeedSourceSaysWhenNoRevisionIsActiveOrOneWaits_*` and
`TestDNS01_FeedSourcesSayWhenThereAreNone_*` in
`src/pages/__tests__/admin_threat_feed_source.test.tsx`, and the
`TestDNS01_Feed*` tests in `src/lib/__tests__/threat_feed_source.test.ts`, cover
both languages and the period's edges.

### 9zzi. On a narrow screen the menu folds behind a Menu button (§18.1, §18.4)

On a screen up to 768 pixels wide the side menu folds behind a `選單` / `Menu`
button at the top of the page, so a member on a phone sees the page first
instead of every menu entry above it. The button says whether the menu is open
(`aria-expanded`) and names the menu it opens (`aria-controls`); an
administrator finds both the administrator and member menus behind the same
button. Choosing a page, the current one included, folds the menu again, and
moving to another page puts focus on the page as it does on a wide screen
(section 4a). Escape
pressed inside the open menu folds it and puts focus back on the button. On a
wider screen the button is hidden and the menu stays open beside the page. The
stylesheet decides when the menu folds (`src/styles.css`); `AppLayout.tsx`
keeps only whether it is open. `Test18_TheMenuButtonSaysWhetherTheMenuIsOpen_*`,
`Test18_ChoosingAPageClosesTheMenu_*`,
`Test18_EscapeInsideTheMenuClosesItAndReturnsToItsButton`,
`Test18_AnAdminSeesBothMenusBehindTheSameButton` and
`Test18_TheMenuFoldsOnlyOnANarrowScreen` in
`src/pages/__tests__/app_menu.test.tsx` cover both languages and the
stylesheet's narrow-screen rules.

### 9zzj. The usage page draws the month as one bar per day (§18.4, MTR04)

Above the daily table, `用量與速度` / `Usage & Speed` draws one bar for each day
the server lists, oldest first, scaled to the busiest day, so a member sees how
the month went at a glance. The caption says what a bar is and names the
busiest day with its amount (`用量最多的一天：{date}，{amount}。` /
`Busiest day: {date}, {amount}.`), or says
`這些日子還沒有記錄到用量。` / `Nothing has been recorded on these days yet.`
when every listed day is zero. A day whose data is incomplete, estimated or
still being checked has a dashed outline and shows only what was recorded so
far, and the caption then explains the outline
(`虛線外框的長條代表該日資料尚未確定，只顯示目前已記錄的用量。` /
`A bar with a dashed outline is a day whose data is not final yet, so it shows only what was recorded so far.`).
The chart never draws a day the server did not list, and a response with no
days draws no chart. The bars are hidden from screen readers, because the
table below carries the same figures. `src/lib/usageChart.ts` finds the busiest
day with `BigInt`, since day totals can pass 2^53, and only the resulting
share of the busiest day becomes a number. `TestMTR04_Chart*` in
`src/lib/__tests__/usage_chart.test.ts` and `TestMTR04_UsageChart*` and
`TestMTR04_UsageWithNoListedDaysDrawsNoChart` in
`src/pages/__tests__/member_usage_chart.test.tsx` cover both languages. In
mock mode the active member's month lists 28 complete days that add up to its
monthly totals.

### 9zzk. The portal follows the system's dark setting (§18.1, §18.4)

When the device asks for dark colours, every page of the portal, the member
pages and the administrator pages alike, draws light text on a dark background
without a setting of its own; otherwise it keeps the light colours shown in the
screenshots. The colours live only in the stylesheet (`src/styles.css`): its
first `:root` rule holds the light ones, and a `prefers-color-scheme: dark`
block for the screen chooses a dark value for every one of them (a printed
page keeps the light ones, see 9zzo), including form fields, the
red buttons that stop or remove something, command boxes and the rows of the
progress panel. The top bar and the product's mark look the same in both, and
`index.html` names both colour schemes, so a dark device draws a dark page from
the start instead of a white one before the stylesheet loads. In both schemes
every text is at least 4.5 to 1 against what it sits on, and focus rings and
field borders at least 3 to 1.
`Test18_ThePageFollowsTheSystemLightOrDarkSetting`,
`Test18_TheDarkSettingChoosesEveryColour`,
`Test18_TextIsReadableInBothColourSchemes`,
`Test18_FocusAndFieldOutlinesStandOutInBothColourSchemes` and
`Test18_OnlyTheTopBarAndDialogShadowKeepFixedColours` in
`src/lib/__tests__/colour_scheme.test.ts` measure the contrast of each pair
from the stylesheet itself, and
`TestPortalFront_PageFollowsTheSystemColourSettingBeforeItsStyles` in
`e2e/index-page.test.mjs` covers the page head. The README screenshots stay
in the light colours (`colorScheme: 'light'` in
`e2e/readme-screenshots.config.ts`).

### 9zzl. Usage bars and the menu icon stay visible in a contrast theme (§18.1, §18.4)

A forced-colours mode, such as a Windows contrast theme, replaces every
background colour with the theme's own and drops shadows. Text, borders and
outlines then take the theme's colours by themselves, but two shapes are drawn
only by their background and would vanish: the day bars of the usage chart
(section 9zzj) and the three lines of the narrow-screen menu button
(section 9zzi). A `forced-colors: active` block at the end of `src/styles.css`
draws them in the theme's text colours instead (`CanvasText` for the bars,
`ButtonText` for the icon), and keeps the dashed outline of a day that is not
final in the theme's text colour on the theme's background.
`Test18_ShapesDrawnOnlyByTheirBackgroundStayVisibleInForcedColours` in
`src/lib/__tests__/colour_scheme.test.ts` checks both shapes, and that the
screens still draw them.

### 9zzm. The portal can be added to a phone's home screen (§18.1, §18.4)

A member who checks their usage or devices from a phone can add the portal to
the home screen and open it like an app, without the browser's address bar.
`index.html` names `public/manifest.webmanifest`, which gives the app the
page's own title, opens it at `/` (the start address sends each person to the
admin or member pages, section 4a), and colours the phone's bar like the
portal's top bar. The home-screen icons are the product mark from
`public/favicon.svg`, drawn by `home-icons.mjs` in every build and by the dev
server, so the repository keeps one drawing and no image files made from it:
rounded with clear corners at 192 and 512 pixels, a full square for iPhones
(`apple-touch-icon.png`), and a full square with the mark kept inside the
circle a phone may cut out (`icon-maskable-512.png`). The drawing may use only
rectangles, circles and straight strokes along the axes; anything else stops
the build. The portal adds no service worker, so the app always loads the
current release. Sign-in and payment pages on other sites open in the
browser's own window over the app and return to it. `e2e/home-screen.test.mjs`
checks the manifest and the page's links to it, draws each icon and checks
that it is the mark in its colours, and checks that the drawing stops on a
mark it cannot read. `TestPortalFront_PublicFilesAreServedAsThemselves` in
`e2e/front-site.test.mjs` checks that the front serves every public file and
drawn icon as itself.

### 9zzn. A fresh install's overview says how to add the first exit (§18.1, §18.2)

On a fresh install every overview card reads 0, which tells the administrator
nothing about what to do. While no node that is not revoked or retired is
published, the overview opens with the steps that give members their first
exit, in the order of the add-node procedure: add a node enrollment, start the
node with its one-time code so it joins and sets itself up, then give it the
name, region and member groups members see and publish it. A step is marked
done once some node has got that far (a node record exists; a node has
enrolled and finished its local setup), and only the next step carries a link:
the add node page, the nodes not yet set up, or the nodes list. The guide goes
away as soon as a node is published, and stays away when the node list was cut
short, since a published node could be on a later page. The count of exits
that serve is green only when one serves, red when a node is published but
none serves, and muted when nothing is published yet, so 0 of 0 reads neither
as healthy nor as a fault. `src/lib/firstExit.ts` decides both, and
`src/lib/__tests__/first_exit.test.ts` and
`src/pages/__tests__/overview_first_exit.test.tsx` check the steps, the links
and the colour in both languages.

### 9zzo. Pages print readably (§18.1, §18.4)

A member may print Getting Started or their usage, and an operator a node,
enrollment or audit page. Browsers leave out backgrounds when printing, so the
print rules in `src/styles.css` make each page readable on paper: the dark
colours apply only to the screen, so a printed page keeps the light colours
whatever the device's setting; the top bar and command boxes, which draw light
text on a dark background on screen, print dark text with a plain border, and
a long command wraps instead of being cut at the paper's edge; the usage bars
keep their colour; and a wide table prints whole instead of scrolling. The
menu, the top bar's language and sign-out controls and every button do nothing
on paper and are left out. A link that opens another site, such as NetBird's
install page or a threat feed's license, prints its address after its text.
The one-time code on a new enrollment is never printed, so no copy of it is
left on paper; copy it from the screen instead.
`src/lib/__tests__/print_styles.test.ts` reads each of these from the
stylesheet, checks that the printed top bar and command box text is at least
4.5 to 1 against white paper, and checks that the enrollment code carries the
class that print leaves out.

### 10. Node summary (§18.1)

`deriveNodeSummaryPhrase` (`src/api/view-models.ts`) evaluates these 13 rules in
order and returns the first matching key. From rule 6 on, `control_status` is
`online`. A release mismatch (`current_release_id !== desired_release_id`) alone
never produces `rolled_back_serving` (§5.1). `AdminNodeDetailPage.tsx` renders
the summary in a `badge-info` badge (`node-detail-summary-badge`);
`AdminNodesListPage.tsx` uses `badge-success`, `badge-warning` or `badge-danger`
as listed below.

| # | Condition | Key | zh-TW | English | List badge |
|---|---|---|---|---|---|
| 1 | `lifecycle_state` is `revoked` or `retired` | `revoked_not_serving` | 裝置身分已永久撤銷，停止服務 | Machine identity permanently revoked, not serving | `badge-danger` |
| 2 | `lifecycle_state` is `enrolling` | `enrolling_not_serving` | 註冊中，未提供服務 | Enrolling, not serving traffic | `badge-danger` |
| 3 | `control_status` is `offline` and `publication_observed` is `withdrawn` | `offline_route_withdrawn_unconfirmed` | 中央已撤銷路由；設備撤權尚未確認／受租約限制 | Central routes withdrawn; device revocation unconfirmed / bounded by lease | `badge-danger` |
| 4 | `control_status` is `offline` | `offline_unconfirmed` | 離線，目前服務狀態未能確認 | Offline, current serving state unconfirmed | `badge-danger` |
| 5 | `control_status` is `stale` | `stale_unconfirmed` | 回報延遲，目前服務狀態未能確認 | Reports late, current serving state unconfirmed | `badge-warning` |
| 6 | `safety_status` is `failed` | `online_safety_failed_not_serving` | 在線，隔離檢查失敗，未提供服務 | Online, isolation check failed, not serving traffic | `badge-danger` |
| 7 | `safety_status` is `expired` | `online_safety_expired_not_serviceable` | 在線，隔離檢查已過期，服務條件未符合 | Online, isolation check expired, serving conditions not met | `badge-danger` |
| 8 | `publication_intent` is `disabled` | `online_disabled_not_serving` | 在線，管理員已停用出口，未提供服務 | Online, disabled by admin, not serving traffic | `badge-danger` |
| 9 | `publication_intent` is `unpublished` and `provisioning_state` is `ready` | `ready_unpublished_not_serving` | 已就緒，尚未上架，未提供服務 | Provisioned ready, unpublished, not serving traffic | `badge-danger` |
| 10 | `publication_intent` is `unpublished` | `online_unpublished_not_ready_not_serving` | 在線，本機配置未就緒，尚未上架，未提供服務 | Online, provisioning not ready, unpublished, not serving traffic | `badge-danger` |
| 11 | `isNodeServiceable(node)` and `update?.state === 'rolled_back'` | `rolled_back_serving` | 在線，上次更新已回復至最後正常版本 | Online; the last update was rolled back to the last good release | `badge-warning` |
| 12 | `isNodeServiceable(node)` | `online_serving` | 在線，正常提供出口服務 | Online, actively serving exit traffic | `badge-success` |
| 13 | otherwise (`online`, `published`, not serviceable) | `online_published_not_serviceable` | 在線，已上架，服務條件未全部符合 | Online, published, not all serving conditions met | `badge-danger` |

On the Admin Overview (`AdminOverviewPage.tsx`, `buildAdminOverviewViewModel`),
`as_of` is the latest `last_seen_at` among the listed nodes compared as instants
(`Date.parse`, to the millisecond; the first in list order wins a tie; an
unreadable value is skipped), shown in the chosen language's local format
followed by the string the API returned (`formatLocaleWithUtc`), with no
fixed floor, or `null` when no listed node has a readable report
(`admin.overview.asOf`: `最近節點回報：{asOf}` /
`Latest node report: {asOf}`; `admin.overview.asOfNone`: `尚無節點回報` /
`No node report yet`, `data-testid="admin-overview-as-of"`). The safety card
description (`admin.overview.card.safetyFailedDesc`,
`data-testid="card-safety-failed-desc"`) reads `隔離檢查結果為失敗或已過期的節點` /
`Nodes whose isolation check failed or expired`, matching `safety_failed_nodes`
without claiming that all counted nodes are online.

The overview counts every node and member, not the first page of each list.
`readAllPages` (`src/lib/allPages.ts`) follows `next_cursor` at `limit=100`,
one GET per page in sequence, and stops after 20 pages (2,000 items) or when
control repeats a cursor. When it stops early, the overview says the counts
cover only the items it read (`admin.overview.nodesCutShort` /
`admin.overview.membersCutShort`, `data-testid="admin-overview-nodes-cut-short"`
and `admin-overview-members-cut-short`). The same reader fills the group
pickers (add node, node detail, member detail, fair-use), the release pickers
(fleet updates, DNS release support) and the policy definitions behind the
fair-use and DNS pages, so a group, release or policy on a later page is
offered too. After this initial read, the add node page offers
`載入更多群組` / `Load more groups`. Fleet updates offers
`載入更多節點` / `Load more nodes` and `載入更多版本` / `Load more releases`.
A failed page can be retried. On a repeated cursor, `重試` / `Retry`
starts the list again. On member detail, enter the exact `群組代碼` /
`Group code` and choose `查找群組` / `Find group` to look beyond a partial list.

The member exit list (`/member/exits`) follows the same initial bounds.
Control pages by immutable exit ID using version 2 cursors. It rejects
version 1 cursors. The portal uses the page language to sort all loaded
exits by region (missing regions last), then display name, then exit ID. It has
no continuation button beyond that read.
If the page limit or a repeated cursor leaves another page unread, a note
above the table says `目前只顯示部分出口。` / `Only part of the exit list is shown.`
The note disappears when the list is complete.

If the member exits endpoint rejects a previous cursor with `HTTP 400 MALFORMED_REQUEST`, discard the accumulated pages and start again without a cursor. In the portal, refresh the page.

若會員出口清單 API 拒絕舊版游標並傳回 `HTTP 400 MALFORMED_REQUEST`，請捨棄已取得的各頁資料，重新從第一頁查詢，且不要帶入游標。若您使用入口網站，請重新整理頁面。

The operator still browses nodes, members, groups, devices, audit events
and update targets one page at a time. Node and member searches also read
across pages within the selected filters. See the [request counts](../control/AUTH.md)
for region choices, update discovery and retry checks. `src/lib/__tests__/all_pages.test.ts` and
`src/pages/__tests__/admin_read_all_pages.test.tsx` cover this, and
`TestEXIT02_ExitsOnALaterPageAreListed` in
`src/pages/__tests__/member_exits.test.tsx` covers the member exit list.

`src/pages/__tests__/node_summary.test.tsx` covers the 13-rule table, all
207,360 state combinations, all 13 list badges, the detail badge, the overview
badge and safety card in both languages, and
`Test6_AdminOverview_LatestReportByInstant` for instant-based `as_of` selection.
What the tests do not cover: the live browser suite was not extended, and no
real node went stale or offline in a browser run.

## Verification Commands

On v1.0.0, `npm run test` passed 1,701 tests in 157 test files. After
`npm run build` the initial member script measured 429,530 bytes
(132,625 with `gzip -9`). The separately loaded `AdminRoutes` script
measured 467,992 bytes (110,229 compressed).

From `apps/portal`:
```bash
npm ci
npm run typecheck
npm run lint
npm test
npm run build
npm run format:check
npm run e2e
```

From the repository root:
```bash
make -f mk/portal.mk portal-verify
make -f mk/portal.mk portal-dev-stack
make -f mk/portal.mk portal-e2e
```
