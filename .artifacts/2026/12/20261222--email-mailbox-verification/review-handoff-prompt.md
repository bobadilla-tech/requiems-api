# Review handoff

Use the `pr-review` skill on: PR 1 `fix/batch-quota-reservation` (number: ___)
and PR 2 `feat/smtp-probe` (number: ___). Plan and log:
`.artifacts/2026/12/20261222--email-mailbox-verification/`.
Write notes and draft comments first, verify by running code, do review rounds,
and get human approval before posting.

Checklist: plan section 8 (items 1-4, 7); quota under concurrency; rejected
reservation leaves no residue; every batch request shape; SSRF ranges including
IPv4-mapped; DNS failure and policy replies never yield `undeliverable`; no
address in logs or errors; `verifier-eval` present in the runtime image; no
public route added by PR 2.
