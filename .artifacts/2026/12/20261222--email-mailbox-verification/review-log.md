# Review log

## Round 1 (two reviewers, combined lenses)

| Finding | Lens | Severity | Decision / change |
|---|---|---|---|
| Catch-all logic never probed M365 (5.4.1) | SMTP | blocking | fix: any non-policy 5xx on random RCPT continues |
| `checkMX` turns DNS errors into "no MX" | SMTP, billing | blocking | fix: tri-state DNS in verifier, probe original address |
| Privacy/DPA text landed after launch | privacy | blocking | fix: PR 3 before endpoint |
| Deploy, TLS, firewall, CD underspecified | ops | blocking | fix: section 3 and PR 2 |
| Gate not measurable | testing | blocking | fix: dataset and denominators |
| `HandleBatch` cannot know item count | correctness | blocking | fix: `BillableUnits()` |
| Verify without usage header bills 1 | billing | blocking | fix: `UsageCounter` 10/0 |
| Reservation holder; atomic extension | bug hunter | important | fix |
| `net/smtp` limits (deadline, size, STARTTLS, codes) | SMTP | important | fix |
| Reply classes 4.2.2, 421, 4.7.x | SMTP | important | fix |
| Destination rate cannot serve daily caps | capacity | important | fix: lower caps, per-minute cap, `throttled` |
| MCP 5s timeout; handler vs WriteTimeout | fit | important | fix |
| Extra SSRF ranges, `Dialer.Control` | security | important | fix |
| Playground "Try it out", tool demos | fit | important | fix |
| `apps/skills` regeneration omitted | fit | important | fix: PR 4 |
| Kill switch needs redeploy | ops | important | fix: Redis key |
| Verify does not need the PR 1 hook | simplicity | important | accept |
| Stale batch-apis doc; extra tests; HMAC domain key | misc | non-blocking | fix |
| Drop 24h catch-all cache | simplicity | non-blocking | accept |

## Round 2

| Finding | Severity | Decision |
|---|---|---|
| Multi-line CA env var breaks under Kamal; verifier deploy shape invalid | blocking | moot: no separate service |
| Rollout order vs auto-deploy | important | fix: ships disabled |
| Enterprise/unknown plan caps undefined | important | fix |
| No 429/403 path; router lacks Redis/config | important | fix: Wiring section |

User decision after round 2: no additional VM. Verifier moved in-process;
origin-IP disclosure mitigated by a Cloudflare-only Hetzner Cloud Firewall.

## Round 3

| Finding | Severity | Decision |
|---|---|---|
| `verifier-eval` missing from runtime image | important | fix |
| Gate would probe without throttle/breaker | important | fix: moved into `smtpprobe` |
| Banner/EHLO/MAIL refusals unmapped | important | fix |
| Firewall needs all vhosts proxied | important | fix: gate precondition |

No round was fully clean. Stopped here: findings are now implementation detail
and the gate and PR 4 get their own review.
