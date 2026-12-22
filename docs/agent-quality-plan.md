# Agent quality plan

This plan turns the targeted review of Eve and Vercel's agent-desktop into changes for
Phoenix. It is a roadmap, not a claim that either reference repository was reviewed file by
file.

## Phase 1: Make goal behavior repeatable

- Exercise the real Phoenix goal continuation loop with deterministic provider responses and
  synthetic tools, including no results, a real blocker, and verified completion.
- Keep the existing HTTP-provider browser evaluations and add goal-specific checks there when
  the Windows task orchestration can be driven without a real account or paid model.
- Treat a missing result as a reason to continue useful work or report blocked, never as proof
  that a search goal succeeded.

## Phase 2: Make long goals resumable

- Persist progress checkpoints, completed actions, blockers, and the latest evidence while a
  goal is running; recover unfinished work after a restart.
- Keep the existing task run history and chat session as the user-visible audit trail.

## Phase 3: Reduce wasted context and spend

- Measure prompt, tool-schema, and history token costs per goal iteration.
- Send only tools relevant to the task and trim repeated context while retaining needed evidence.
- Add a bounded per-run budget and expose actual usage in the task result.

## Phase 4: Make completion evidence-based

- Define task-specific completion checks for measurable goals such as job search.
- Require evidence for claimed outcomes and distinguish completed, blocked, and exhausted
  searches in stored task results.
- Keep human authorization as a hard boundary for applications and other external submissions.

## Phase 5: Preserve structured research state

- Track discovered, rejected, and actionable results with source, reason, and evidence so later
  iterations do not repeat the same searches or lose useful findings.
- Retain a concise user-readable summary alongside that structured state.

## Phase 6: Standardize tool outcomes

- Represent tool success, failure, denial, and retry safety explicitly, then use those outcomes
  to decide whether the goal loop should retry, recover, or stop as blocked.
- Keep desktop/browser actions verified against fresh UI state after consequential changes.

## Current implementation

Goals stop after 12 provider turns or 30 minutes. Each turn may include multiple tool
round trips. These limits do not guarantee a particular token count or dollar cost.
Saved chats keep estimates for prompt, history and Phoenix tool definitions using
roughly four bytes per token. Task reports show provider totals only when every
turn reported the field. Provider-internal instructions and schemas may differ.

Run now starts an unchanged interrupted goal in a fresh chat with its previous
summary, recent tool outcomes and findings as untrusted context. Review the old
chat first. A process exit can interrupt a write or an external action. Recovery
does not replay approvals or guarantee that an action happened exactly once.

For recognized English job searches, Phoenix checks that an actionable finding
cites a URL and an excerpt in the same successful read result. The final report
must cite that URL. Eligibility remains model-assessed. The check can miss
paraphrases, image-only evidence and non-English instructions. An explicit
exhaustive search report can conclude without a match. Exhaustion and blockers
are separate task statuses. The saved chat retains up to 20 findings and 32
recent tool outcomes. Avoid including private details in findings.

Goal runs keep the task's existing tool scope. Job searches omit task management
tools. Connected tools and browser or desktop actions outside recognized reads
require approval through the Phoenix tool path. Tool names guide retry and
observation checks. A successful observation does not prove the UI changed as
intended. Native provider capabilities outside Phoenix are outside these checks.

Run `go test ./cmd/phoenix -run Goal` for synthetic continuation, budget,
checkpoint, observation and local HTTP tool tests. These do not exercise a
signed-in browser or a live provider.
