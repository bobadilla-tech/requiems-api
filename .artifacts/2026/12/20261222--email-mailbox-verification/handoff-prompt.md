# Implementation handoff: email mailbox and catch-all verification

## Mission
Implement PR 1 and PR 2 of the reviewed plan. Stop before the gate.

## Context
Repo `requiems-api`, base `origin/main` (planned at eac0f0e3). Read, in order:
`AGENTS.md`, then `plan.md` and `review-log.md` in
`.artifacts/2026/12/20261222--email-mailbox-verification/`.
Today `valid` means syntax + MX only; no code does SMTP. Every batch endpoint
can overshoot the monthly quota (probe: limit 10, used 9, batch 50 -> 200, 59
recorded).

## Decisions already made
- One hosted instance, in Europe. No extra VM or paid infrastructure.
- Probe from inside the Go API; accepted risk: production IP is visible to
  recipient servers and exposed to blocklisting.
- Verification costs 10 credits, `unknown` costs 0. Separate endpoint.

## Ordered work (plan sections 3-6)
1. `fix/batch-quota-reservation` (base `main`): plan section 3 "Billing", PR 1
   bullets. Start with the failing test.
2. `feat/smtp-probe` (base `main`, after PR 1 merges): `platform/smtpprobe`,
   `cmd/verifier-eval`, Dockerfile build and copy lines, runbook. Not wired to
   any route.
PR 3 (data terms), PR 4 (endpoint) and PR 5 (claims) come after the human gate.

## Review findings to preserve
Atomic check-and-increment; compile-time `BillableUnits()`; tri-state DNS;
do not reuse `checkMX`; a 5.4.1 on the random recipient still probes the
target; SSRF check in `Dialer.Control`; throttle and breaker live in
`smtpprobe`; no address or SMTP reply text in logs, errors or Sentry.

## Verification (planned; none of the full suites were run while planning)
`cd apps/api && go test -race ./...` with `TEST_DATABASE_URL`, `DATABASE_URL`,
`REDIS_URL` on throwaway Postgres 16 and Redis 7; `golangci-lint run`. If the
OpenAPI description changes, keep `apps/mcp/openapi.json` byte-identical and
run `bun install --frozen-lockfile && bunx tsc --noEmit && bun test` there.

## Acceptance criteria
Plan section 8, items 1-4 and 7 for these two PRs.

## Constraints and blockers
- Do not send SMTP to real mail servers from tests; use the fake server.
- Do not deploy, SSH, or touch production or the dev database.
- The working tree has an uncommitted region fix in
  `apps/dashboard/app/lib/plan_config.rb`; keep it out of these PRs.
- Ask before changing prices, caps, or the contract.
- Open defaults: build (not resell); HELO/MAIL FROM domain undecided (needed
  for the gate, not for code).

## PR instructions
Open each PR against `main`; do not merge. Never push to `main`.

## First action
Read the files above, check `git status`, branch from `origin/main`, write the
failing quota test.
