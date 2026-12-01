# Release plan

Goal: only claim what Phoenix can prove. No new features until step 6 is done.

| # | Step | Done when | Status |
|---|---|---|---|
| 1 | Honest task results | A run is "done" only on an explicit report; anything else is "unverified" | Done |
| 2 | Honest agent instructions | The prompt no longer says Phoenix asks before risky actions | Done (the cited text was never sent; removed) |
| 3 | Checkpoint in code | Final submit, send, pay and delete wait for the user, showing what will happen | Done for browser tools |
| 4 | Desktop guard | Desktop typing refuses password fields; a "never touch" list covers banks and password managers; a global stop key | Done |
| 5 | Evidence of success | An application is "done" only with a captured confirmation page | Done |
| 6 | Measure | 20 real applications on sites that allow it: completed, failed, false successes, time, cost. Bar: 15 completed, 0 false successes | To do |
| 7 | Ship basics | License, tests in the release workflow, signed installer, README matches the code, demo clip, provider terms checked | License, tests in release, README: done. Signing, demo clip: open. Provider terms: read, one question open (below) |
| 8 | Narrow the product | Job applications first; other features behind "Advanced"; computer use off by default | Decided: only computer use off by default (done); nothing moved behind "Advanced" |
| 9 | LinkedIn | Stop at "form filled, you press submit", or accept and state the account risk | Decided: accept; risk stated in README and checkpoint card |

"Applied" needs a captured confirmation (step 5). A task's "Reported done" is still the model's own word.

## Provider terms (read 2026-11-30, not legal advice)

- Anthropic ([legal and compliance](https://code.claude.com/docs/en/legal-and-compliance)): third-party developers may not offer Claude.ai login or route requests through users' plan credentials, but this does not stop a user signing in to the unmodified Claude Code binary with their own subscription. Phoenix runs the installed CLI and never reads credentials, which appears to fit. Apps that run Claude Code in a product are also pointed at Anthropic's Commercial Terms; ask Anthropic whether that includes Phoenix.
- OpenAI ([Codex auth](https://learn.chatgpt.com/docs/auth)): the pages read do not address an app that runs the user's Codex CLI with its existing sign-in. Open; ask OpenAI.
