# Email mailbox and catch-all verification

Status: PR 1 and PR 2 ready to implement. The last round's four fixes (gate
tool in image, throttle in `smtpprobe`, early-session refusals, firewall
precondition) were not independently re-reviewed.
Date: 2026-12-22
Base: `origin/main` @ eac0f0e3

## 1. Context and outcome

Requiems is not considered an alternative to ZeroBounce and similar because it
cannot say whether a mailbox exists or whether a domain accepts every address.
Outcome: `POST /v1/validation/email/verify` answering
`deliverable | undeliverable | catch_all | unknown`, at honest coverage,
without storing addresses.

Facts: no endpoint does SMTP verification. `valid` = syntax + MX only
(`apps/api/services/validation/email/service.go:102-135`). `user_verify`,
`identity_risk/internal/scorer` and `input_validate` reuse that validator. No
PR or issue adds SMTP checks.

User decisions: one hosted instance, in Europe. **No additional VM or paid
infrastructure**; at most a new service.

## 2. Research (probes)

Probe files: `/private/tmp/claude-501/s/320737596716/scratchpad/probes/`.

| Probe | Result | Effect |
|---|---|---|
| RCPT TO random local parts, null sender, residential laptop (`rcpt.py`) | gmail, zoho, proton: `550 5.1.1` (0.8-6.9s). icloud: `550 5.7.1` Spamhaus PBL. outlook.com, yahoo.com: connection closed | Policy rejections are not "no such user"; re-measure from the real egress IP |
| Limit 10, used 9, batch reporting 50 through `UsageQuota.Middleware()` (throwaway PG16/Redis7) | 200; next single 429; 59 credits recorded | Existing overshoot bug: PR 1 |

Web research (secondary; verify): Hetzner blocks outbound 25/465 by default,
unblock is discretionary
(https://blog.hqcodeshop.fi/archives/553-Hetzner-outgoing-mail-SMTP-blocked-on-TCP25.html);
Microsoft/Yahoo often accept or refuse all probes
(https://emailshield.co/blog/how-email-verifiers-work-smtp-vs-dns/); per 1,000:
MillionVerifier ~$0.45, NeverBounce ~$8, ZeroBounce ~$10
(https://www.millionverifier.com/blog/email-verification-pricing-compared-what-10k-100k-and-1m-checks-cost/);
Reacher is AGPL/commercial
(https://github.com/reacherhq/check-if-email-exists/blob/master/LICENSE.md).
Production port 25 is **not checked**. Full test suites were not run.

## 3. Design

### Build vs buy

Build a small Go prober behind a `Verifier` interface **inside the existing Go
API**, with a go/no-go gate. No new host, data processor or per-check fee.
Rejected: separate verifier VM (user decision); separate container on the same
host (same egress IP, so no reputation or origin isolation, only extra deploy
surface); vendor resale (per-check fee, new sub-processor); Reacher (licence,
extra service).

```
Client -> Cloudflare -> Caddy -> Kamal -> Go API (verify package) --:25--> recipient MX
```

- `apps/api/services/validation/email/verify/`: handler and per-user caps.
- `apps/api/platform/smtpprobe/`: DNS + SMTP logic, injectable resolver/dialer,
  plus the per-destination concurrency limit, rate (`VERIFIER_DEST_PER_MIN`,
  default 30) and breaker, shared by the handler and `verifier-eval` (PR 2).
- `apps/api/cmd/verifier-eval/`: gate tool, run on the host.
- Env: `EMAIL_VERIFY_ENABLED` (default false), `VERIFIER_HELO_HOST`,
  `VERIFIER_MAIL_FROM`, `VERIFIER_DENY_IPS` (our public IPs),
  `EMAIL_VERIFY_DENY_USER_IDS`. Disabled, or Redis key `verify:disabled`
  (runtime kill switch) = 503, nothing charged.

### Accepted risk of sharing the host

- Recipient mail servers see the production IP. `requiemsapi.com` and
  `mcp.requiems.xyz` have no origin-pull mTLS (`infra/caddy/Caddyfile`), so
  today that would allow bypassing Cloudflare. **Required before enabling:** a
  Hetzner Cloud Firewall (free) allowing 80/443 only from Cloudflare's
  published ranges, SSH still reachable by CI. It does not stop volumetric
  traffic at the IP.
- An IP blocklisting or a Hetzner abuse action lands on the production server.
  Dashboard mail goes through Resend (`infra/kamal/deploy.dashboard.yml:64`),
  so outbound app mail does not depend on this IP. Controls: written Hetzner
  permission, low rates, breaker, kill switch, weekly blocklist check.

### Contract

`POST /v1/validation/email/verify` `{"email":"a@b.com"}` returns
`{email,status,reason,catch_all,disposable,role_account,domain,checked_at}`.
`/email` is unchanged.

| status | reason |
|---|---|
| deliverable | accepted |
| undeliverable | invalid_syntax, no_domain, null_mx, mailbox_not_found |
| catch_all | accept_all |
| unknown | greylisted, mailbox_full, blocked, throttled, dns_error, timeout, connection_failed, unsupported_address, ambiguous_reply |

`catch_all` is `null` when not determined.

### Probe algorithm (`smtpprobe`)

1. Syntax via the existing `addrSpecRe` (export a helper). Reject domain
   literals, single-label domains, quoted local parts, non-ASCII
   (`unsupported_address`). Probe the **original** address, not the normalized
   one. Do not call `ValidateEmail`/`checkMX` (they turn DNS errors into "no
   MX").
2. Tri-state DNS done by `smtpprobe`: NXDOMAIN = `no_domain`; null MX =
   `null_mx`; no MX -> A fallback (RFC 5321 5.1), none = `no_domain`;
   SERVFAIL/timeout = `unknown/dns_error`.
3. SSRF guard enforced in `net.Dialer.Control` (checks the actual IP): refuse
   loopback, private, link-local, CGNAT, multicast, 0/8, 192.0.0/24,
   198.18/15, 240/4, ULA, IPv4-mapped forms, and `VERIFIER_DENY_IPS`. The API
   can reach Postgres and Redis on the Docker network, so this is critical.
   IPv4, port 25, at most 2 MX hosts.
4. `net/smtp` with these constraints: dial with context and `SetDeadline`; wrap
   the conn in a byte limit (16 KB per session); `Hello(VERIFIER_HELO_HOST)`;
   STARTTLS if offered with `InsecureSkipVerify` (opportunistic, as MTAs do);
   if it fails, reconnect once without it. Enhanced codes exist only in
   `textproto.Error.Msg`; parse them there.
5. `MAIL FROM` (one fixed choice, `VERIFIER_MAIL_FROM`; the gate compares it
   with `<>`), then `RCPT TO:<random-24-chars@domain>`:
   - 250/251: `catch_all`, stop.
   - any permanent (5xx) reply that is not a policy reply: not accept-all,
     continue with the target (includes Microsoft 5.4.1).
   - temporary or policy reply: `unknown`.
6. `RCPT TO:<target>`: 250/251 deliverable; 550/551/553 with 5.1.1 or 5.1.10 =
   mailbox_not_found; 4.2.2 or 5.2.2 = mailbox_full; 421 and 4.7.x = blocked;
   other 4xx = greylisted; 5.7.x or policy text = blocked; anything else
   (including 5.4.1) = ambiguous_reply. Never DATA. QUIT.
7. One 10s deadline covering DNS, slot wait, both hosts and the STARTTLS retry.
   A 4xx/5xx refusal at the banner, EHLO/HELO or MAIL FROM is
   `unknown/blocked` and counts toward the breaker.
8. Errors leaving `smtpprobe` are sanitized (reply lines can echo the address):
   never log, return or send to Sentry any reply text or address.

### Abuse and capacity

- Prober (in-memory; one API instance): 20 concurrent; per destination (MX registrable domain) 2
  concurrent and a configurable rate (start 30/min, raise only on gate
  evidence). No slot immediately = `unknown/throttled`, never a queue. After 5
  consecutive `blocked` from a destination, short-circuit 15 min.
- API (Redis): daily cap per user: free 20, developer 500, business 2,000,
  professional 5,000, enterprise 5,000; unknown plan name = the free cap; per user per minute 10 (so one user cannot take a whole
  destination's budget); per (user, HMAC(target domain)) 200/hour. Over = 429.
  Redis error = 503. Published wording must state these caps and that popular
  destinations are shared capacity. Raise after the gate shows headroom.
- Playground: block `/v1/validation/email/verify` (normalizing trailing
  slashes and case) in `ApiProxyService` (shared by `ApiProxyController` and
  `ToolDemosController`); add a `playground: false` flag honoured by
  `partials/apis_show/_endpoint_documentation.html.erb:104`. The API also
  rejects the playground key's account on this route (403).
- No per-address cache; no address in logs, DB or Redis keys. No catch-all
  cache in v1.

### Wiring

- `svcerr` kinds map only to 404/400/422/503 (`platform/svcerr/svcerr.go`):
  add kinds for 429 and 403. Return the disabled/kill-switch 503 with a kind
  that is **not** `KindUpstream` (`httpx/handler.go` sends those to Sentry).
- `validation.RegisterRoutes(r)` gets no Redis client or config: change its
  signature and the call in `apps/api/app/routes_v1.go`; add fields to
  `platform/config/config.go`. Env values are non-secret `env.clear` entries in
  `deploy.api.yml`, so `required-secrets` in `cd.yml` does not change.
- Merging PR 4 auto-deploys the API with the feature disabled. Enabling it is a
  later one-line config change.

### Billing

- 10 credits for a conclusive result (deliverable, undeliverable, catch_all);
  0 for `unknown`, 4xx, 5xx. Developer $30 = 10,000 verifications = $3/1,000.
- Verify needs **no** new hook: `requestCredits` returns 10 for this POST
  route (existing admission rejects over-quota), and the response implements
  `UsageCounter` returning 10 or 0 (an explicit "0" header charges nothing;
  an absent one would charge 1).
- PR 1 (batch bug, independent): batch request types implement
  `BillableUnits() int` as a type constraint of `HandleBatch` (field names
  differ; advice/quotes/jokes/chucknorris/random-user use `Count`).
  `input_validate_batch` uses `Handle`: reserve explicitly. After validation,
  extend the reservation through a context hook using an **atomic Lua
  check-and-increment** (no INCR-then-rollback). The reserved amount lives in a
  per-request holder, updated only on success, and `settle` reconciles from it.
  Over limit = 429 `quota_exceeded`, handler not run.

### Timeouts

API handler: one 12s context around caps + probe (probe 10s); server
`WriteTimeout` is 15s (`apps/api/main.go:61`). MCP tools abort at
5s by default (`apps/mcp/generated/runtime.ts:82-84`): teach the generator a
per-operation timeout (15s here), else the client aborts and is still billed.

### Non-goals (v1)

Batch/bulk/CSV/async verification, greylist retry, proxies, spam-trap data,
scores, changing `/email` or the composed identity/data endpoints, list UI.

## 4. PR stack

All based on `main`, merged in order (stacked PRs get no CI). Leave the
uncommitted `plan_config.rb` region fix out of them; it is its own change.

1. **PR 1 `fix/batch-quota-reservation`**: `platform/middleware/usage.go`,
   `platform/httpx/handler.go`, every batch request type,
   `input_validate_batch`, tests, rewrite the stale "gateway" text in
   `docs/core/batch-apis.md`, OpenAPI description. Behaviour change: an
   over-quota batch is rejected whole. No price changes.
2. **PR 2 `feat/smtp-probe`**: `smtpprobe`, `cmd/verifier-eval`, fake-server
   tests, `infra/docker/api.Dockerfile` builds `verifier-eval` **and** adds
   `COPY --from=build /out/verifier-eval /app/` to the runtime stage (run with
   `kamal app exec -c infra/kamal/deploy.api.yml`), runbook in `docs/core`
   (firewall, DNS, kill switch, blocklist check). Not reachable from the API.
3. **Gate (human + ops)**: request port 25 from Hetzner, stating it is
   verification, and get written permission; confirm `requiemsapi.com`,
   `mcp.requiems.xyz`, `requiems.xyz` and `api.requiems.xyz` are all
   Cloudflare-proxied (a DNS-only name would lose traffic and certificate
   renewal), apply the Cloudflare-only firewall, then check each name and its
   HTTP-01 path still reach Caddy (TLS-ALPN-01 cannot pass the proxy); rDNS = HELO host, A, SPF, web page and abuse@ on a dedicated
   domain. Dataset: >=1,000 consented addresses with known truth, >=300
   known-nonexistent, >=50 per class (Gmail, Workspace, M365, Outlook.com,
   Yahoo, iCloud, Zoho, Proton, self-hosted), >=100 on known catch-all
   domains. **Go** if all hold:
   - conclusive on Workspace+M365+Zoho+self-hosted >= 70% of those addresses;
   - existing addresses reported undeliverable <= 1% of existing;
   - nonexistent reported deliverable <= 3% of nonexistent;
   - catch-all domains reported catch_all >= 80%;
   - p95 <= 8s; over 7 days ramping 200 -> 1,000 probes/day (repeats
     allowed): `blocked` <= 5% and no listing on Spamhaus ZEN, SpamCop or
     Barracuda.
   Consumer Outlook/Yahoo are reported, not gated. Stop at the first listing
   or abuse notice.
4. **PR 3 `docs/email-verify-data-terms`** (live before launch): privacy
   page (en/es/fr), DPA template PDF (addresses are sent to the recipient's
   mail server, which may be outside the EU). Sub-processors are unchanged.
5. **PR 4 `feat/email-verify-endpoint`**: handler, caps, `requestCredits`,
   config, env in `infra/kamal/deploy.api.yml` and
   `infra/docker/.env.example`,
   `apps/api/app/openapi.json` and identical `apps/mcp/openapi.json`, generator
   timeout, `bun run generate`, `cd apps/skills && npm run regenerate &&
   npm run validate`, playground block, `api_docs/email-validate.yml`,
   `api_catalog.yml` endpoints_count, `docs/apis/validation/email-validate.md`.
   SDKs regenerate weekly.
6. **PR 5 `docs/email-verify-claims`** (after 14 days live): FAQ answers
   (`_faq.html.erb`, `api_docs` yml, es/fr), tool page, comparison pages in
   `comparisons.*.yml` (check each SMTP/catch-all row against measured
   coverage).

## 5. Steps and completion signals

1. PR 1: failing test (limit 10, used 9, batch 50 -> 429, 9 recorded) ->
   implement -> green.
2. PR 2: table tests for every status/reason; `verifier-eval` runs against
   the fake server.
3. Gate: report with the numbers saved in this folder; human signs off.
4. PR 3 merged and deployed.
5. PR 4: 503 when disabled; each status against the fake server; MCP tool
   present with its timeout. Deploy disabled, then enable. Rollback: set
   `verify:disabled` in Redis (immediate), then revert. No migrations.
6. PR 5.

## 6. Tests

- Fake SMTP: every reply class; 5.4.1 on the random RCPT still probes target;
  multiline; refusal at banner/EHLO/MAIL FROM; oversized; slow server; disconnect; STARTTLS failure then retry;
  DATA never sent; DNS NXDOMAIN vs SERVFAIL vs null MX.
- Security: each blocked range incl. `::ffff:127.0.0.1` and our own IPs; CR/LF
  input; address absent from logs, errors,
  Redis keys; playground and deny-listed account refused, incl. path variants.
- Billing: verify at limit-9 rejects; unknown records 0 in Redis and ledger;
  success records 10; each batch request shape reserves correctly; rejected
  extension then settle leaves no residue; small request racing a rejected
  batch is not 429; 20 concurrent batches never exceed the limit; panic, 4xx,
  route miss, client disconnect mid-probe; daily/minute caps; Redis down.
- Regression: `/email`, `/email/batch`, existing usage tests.
- Commands: `cd apps/api && go test -race ./...` (throwaway
  `TEST_DATABASE_URL`, `DATABASE_URL`, `REDIS_URL`), `golangci-lint run`;
  `cd apps/mcp && bun install --frozen-lockfile && bunx tsc --noEmit && bun test`;
  `cd apps/dashboard && RAILS_ENV=test bin/rails db:prepare && bin/rails test && bundle exec i18n-tasks missing && bundle exec brakeman`.

## 7. Risks

Low consumer Microsoft/Yahoo coverage (say so publicly); port 25 refused (new
provider or vendor adapter); production IP blocklisted or server actioned
(section 3); probes compete with API goroutines (20 cap); some operators treat probing as
abuse; PR 1 turns some accepted over-quota batches into 429.

## 8. Acceptance criteria

1. Recorded credits never exceed the plan limit, incl. 20 concurrent batches.
2. Only the documented status/reason pairs are returned.
3. Policy or DNS failures never produce `undeliverable`.
4. No target address in logs, Redis, Postgres or Sentry after the test run.
5. Direct 80/443 requests to the origin from a non-Cloudflare address fail.
6. Anonymous/playground users cannot run `/verify`.
7. `/email` unchanged.
8. Privacy and DPA text is live before the endpoint.

## 9. Open questions (defaults)

| Question | Default |
|---|---|
| Build or resell? | Build, gated |
| HELO / MAIL FROM domain? | New dedicated domain (blocks the gate, not coding) |
| Price | 10 credits, unknown free |
| Free plan | 20/day |
| Caps and gate thresholds | As above |

## 10. Buyer checklist answers (current product)

- Mailbox / catch-all: not supported today.
- 50-email batch: 50 credits, one per submitted address including invalid
  syntax; 4xx/5xx free; one request against the per-minute rate limit. Can
  currently overshoot the monthly quota (PR 1).
- Plans (`plan_config.rb`): Free $0, 500/mo, 30/min; Developer $30/mo or
  $300/yr, 100k, 5,000/min; Business $75/$750, 1M, 10,000/min; Professional
  $150/$1,500, 10M, 50,000/min. One instance, EU.
- Data terms: payloads not stored; request metadata kept; DPA at
  `/documents/dpa-template.pdf`; sub-processors Hetzner and Cloudflare.
  **Confirm before telling a buyer:** the privacy page says usage logs are kept
  90 days, but no purge job was found in `apps/`.
