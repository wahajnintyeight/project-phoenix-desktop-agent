# App Audit Summary

- **App understanding:** Phoenix is a Windows desktop agent. It has its own browser, file library, tasks and chat, and "Live control", which operates other Windows apps while the user watches.
- **Overall readiness score:** 7/10 (5/10 before this round)
- **UX score:** 7/10 (5/10 before)
- **UI polish score:** 7/10 (6/10 before)
- **Trust/readiness score:** 6/10 (5/10 before)
- **Main recommendation:** Launch with fixes
- **Executive summary:** Phoenix could already do the work, but it looked like a browser with a chat attached. The start page led with web search, the strongest feature sat in a menu, and a running agent showed tool ids. Those are now fixed. Two High issues remain. Ordinary desktop actions run without asking, although the browser asks before submitting, and the installer is unsigned, so Windows may warn people on first contact.

**Evidence.** Screenshots and real runs of an isolated copy on 2026-12-22, at 1280×800 and 900×640, dark and light, before and after the changes. Web pages are drawn by a second WebView2 that these captures cannot see, so web content itself was not judged. Items marked **Fixed** were changed in this round. Items marked **Docs** come from the project's own documentation, not the screen.

**Compared with.** [Claude Cowork](https://claude.com/docs/cowork/overview), the [Codex app](https://developers.openai.com/codex/app/features), and [guidance on agent UX](https://smashingmagazine.com/2026/02/designing-agentic-ai-practical-ux-patterns/). This comparison used search summaries, not hands-on use of those products.

| Pattern in current agents | Phoenix before | Phoenix now |
|---|---|---|
| Opens on a task box | Web search first | Yes |
| Progress stays visible | "Used 3 tools" in the chat | Pinned panel: step, count, time, full list |
| Waiting for you is unmistakable | Card in the scroll | Panel state and Review button |
| Steps in plain words | `phoenix-tools › browser_tabs` | "Checking open tabs" |
| Resume earlier work | Chats menu | Last three on the start page |
| User picks what is shared | Whole monitor preselected | Nothing preselected |
| Plan preview before acting | No | No |
| Results panel (files made, sources used) | No | No |
| Several agent runs at once | Not seen | Not seen |

---

# Top Critical Issues

## Issue: Ordinary desktop actions run without approval
- **Severity:** High
- **Evidence:** Docs: `docs/features.md` says of Computer use, "Desktop actions are **not** paused for approval." The browser and Live control both ask before consequential steps.
- **Why it matters:** The same agent asks before a web form but not before a Send button in a desktop app. Users will assume the browser rule applies everywhere.
- **Suggested fix:** Run the Live control risk check on the `desktop_*` tools too, and show the same approval card.
- **Fix priority:** Before launch

## Issue: The installer is not code-signed
- **Severity:** High
- **Evidence:** Docs: `README.md` says SmartScreen may warn; signing is open in `docs/release-plan.md`.
- **Why it matters:** An app that controls the computer meets new users with a security warning.
- **Suggested fix:** Sign the installer and `phoenix.exe` in the release workflow.
- **Fix priority:** Before launch

## Issue: The start page did not present an agent
- **Severity:** High. **Fixed**
- **Evidence:** Home led with web search and had two competing headings. Page ideas were offered with no page open.
- **Why it matters:** New users could not tell what the product was for.
- **Suggested fix:** Done: one task box with three places to work, starters and recent chats.
- **Fix priority:** Done

## Issue: A running agent did not say what it was doing
- **Severity:** High. **Fixed**
- **Evidence:** During a run the chat showed "Used 3 tools", raw tool ids and blank space, with no elapsed time.
- **Why it matters:** People stop or distrust an agent they cannot follow.
- **Suggested fix:** Done: pinned progress panel with plain wording and a Review button.
- **Fix priority:** Done

## Issue: Live control shared the whole screen by default
- **Severity:** High. **Fixed**
- **Evidence:** The panel opened with "Monitor 1 (1920×1080)" selected, one press from sending screenshots to a provider.
- **Why it matters:** Other windows on that screen would have been sent without a deliberate choice.
- **Suggested fix:** Done: starts at "Choose a window or screen", and Start is refused until one is picked.
- **Fix priority:** Done

## Issue: The agent read pages before they loaded
- **Severity:** Medium. **Fixed**
- **Evidence:** In the first test runs the first read came back empty: "The snapshot came back empty, so I'll wait for the page to load."
- **Why it matters:** It cost extra steps and tokens and made the agent look unsure.
- **Suggested fix:** Done: opening a page waits for it to load, for up to 8 seconds. The next run had no empty read.
- **Fix priority:** Done

## Issue: No plan before a long task
- **Severity:** Medium
- **Evidence:** Tasks started from Home began acting at once.
- **Why it matters:** A misunderstood request is found only after the agent has acted on it.
- **Suggested fix:** For multi-step tasks, show a short editable plan with Start and Change.
- **Fix priority:** Soon after launch

## Issue: Results have no place of their own
- **Severity:** Medium
- **Evidence:** After a run, the answer is a chat message. Files made and pages used are not collected anywhere in view.
- **Why it matters:** Users must reread the chat to find what they got.
- **Suggested fix:** Add "Results" to the progress panel: files saved and pages used.
- **Fix priority:** Soon after launch

---

# Detailed Findings by Category

## 1. First Impression & Clarity
### Finding: "Update available" competes with the task
- **Observed:** A bold title-bar pill, stronger than "Agent idle", on every screen.
- **Problem:** It is the most prominent item in the bar and never relates to the user's task.
- **Recommendation:** Use a quiet dot on Settings, and the pill only for urgent updates.

## 2. Navigation & Information Architecture
### Finding: Live control was hidden (Fixed)
- **Observed:** It was only in the "…" menu, and the rail had icons without labels.
- **Problem:** The most distinctive feature could not be discovered.
- **Recommendation:** Done: labelled rail with Live, a Settings link and a shortcut.

### Finding: "Live" and "Computer use" overlap
- **Observed:** Two ways to control apps, in two places, with different approval rules.
- **Problem:** Users cannot tell which one to turn on.
- **Recommendation:** Present one feature, "Control my computer", with a background and a watched mode.

## 3. Core User Flows
### Flow: Give the agent a browser task
- **User goal:** Fill in and submit a form.
- **Friction observed:** With the step list open, the approval card is cut off below the fold. Review brings it into view.
- **Over-complication:** None. The test took 8 steps and 13 seconds, including approval.
- **Missing guidance/feedback:** No plan beforehand.
- **Recommendation:** Close the step list automatically when approval is needed.

### Flow: Hand a task to Live control
- **User goal:** Work in another app.
- **Friction observed:** The task carries over and the user picks a window. Capable users still meet Engine and Mode choices each time.
- **Over-complication:** Engine is a setup decision shown on every use.
- **Missing guidance/feedback:** Windows' own "Please select an item" bubble covers the Mode control.
- **Recommendation:** Move Engine under More options once one has worked, and use an inline message.

## 4. UI Design & Visual Quality
### Finding: The follow-up card covered the answer (Fixed)
- **Observed:** Two suggestions took a large card with its own input and send button.
- **Problem:** It hid the reply and duplicated the message box.
- **Recommendation:** Done: two small chips.

### Finding: Files toolbar
- **Observed:** Many disabled buttons with nothing selected, and a cut-off search placeholder.
- **Problem:** The usable actions are hard to find.
- **Recommendation:** Show selection actions only when something is selected.

## 5. Usability Heuristics
### Heuristic Violated: Match between system and real-world language
- **What is wrong:** Fixed for steps and Live. "CLI default" remains as a model name.
- **Where it appears:** The model pill in a new profile.
- **Why it matters:** It means nothing to non-developers.
- **How to improve:** Show "Claude · Default model".

### Heuristic Violated: Consistency and standards
- **What is wrong:** Approval rules differ between browser, Live control and desktop tools.
- **Where it appears:** See the first critical issue.
- **Why it matters:** Users cannot predict when they will be asked.
- **How to improve:** One risk rule for all three.

### Heuristic Violated: Minimalist design
- **What is wrong:** Token and cache counts appear under every reply, cut off at the default width ("126.8k ca…").
- **Where it appears:** Chat, side panel.
- **Why it matters:** Technical detail competes with the answer.
- **How to improve:** Show the duration; keep the rest in the tooltip or Details.

## 6. Accessibility & Inclusivity
### Finding: Focus is shown by fill, not outline
- **Observed:** A documented decision in `DESIGN.md`.
- **Problem:** Windows high contrast mode replaces fills, so focus may disappear.
- **Recommendation:** Add a `forced-colors: active` outline. The normal look stays the same.

### Finding: Progress was silent to screen readers (Fixed)
- **Observed:** The new panel's fixed label hid its changing text.
- **Problem:** The current step was not exposed.
- **Recommendation:** Done: label removed. Not tested with a screen reader.

## 7. Feedback, States & System Behavior
### Finding: "Off" looked like success (Fixed)
- **Observed:** "Native computer use is off." was shown in green.
- **Problem:** Green reads as ready.
- **Recommendation:** Done: neutral text and clearer wording.

### Finding: Typing caret stayed on finished text (Fixed)
- **Observed:** A blinking caret under an earlier message after "Finished".
- **Problem:** The agent seemed still to be writing.
- **Recommendation:** Done.

## 8. Mobile & Responsiveness
### Finding: Narrow windows
- **Observed:** At 900×640 the title bar, progress and chips fit. An open step list and two chips leave little room for the reply. This is a desktop app, so phone layouts do not apply.
- **Problem:** The answer gets a few lines.
- **Recommendation:** Limit the open step list to a third of the panel in short windows.

## 9. Trust, Credibility & Launch Readiness
### Finding: The approval card is a strength
- **Observed:** It named the button, the site and the value ("Name: Ada") and waited. After approval, the form was submitted once.
- **Problem:** Docs: it works from names and form structure, so an unusual control can get past it.
- **Recommendation:** Say so in Settings next to the switch, not only in the docs.

## 10. Product & Business Risk
### Finding: The user must already have a provider
- **Observed:** The test machine had Claude Code installed, so tasks worked at once.
- **Problem:** People without a CLI or key meet setup first. That path was not seen.
- **Recommendation:** Test it with someone new and measure the time to a first finished task.

## 11. QA-Style Launch Blockers
### Blocker: Desktop actions without approval
- **Observed:** See the first critical issue.
- **Risk:** A message sent or item deleted in a desktop app without a prompt.
- **Fix:** Apply the shared risk check before launch.

---

# Gaps & Improvement Scope

- **Missing UX elements:** plan preview, results panel, parallel runs
- **Missing UI polish:** Files toolbar, reply metadata, inline validation in Live
- **Missing trust signals:** signed installer, one approval rule
- **Missing state handling:** step list closing when approval is needed
- **Missing onboarding/help:** first run without a provider is unproven
- **Missing pre-launch validations:** keyboard only, screen reader, high contrast, display scaling, Windows 11

---

# What Must Be Fixed Before Going Live

## 🔴 Must Fix Now
- [ ] Ask before consequential desktop actions
- [ ] Sign the installer and the app
- [x] Start page built around a task
- [x] Visible progress in plain words
- [x] Live control shares nothing by default

## 🟡 Should Fix Soon
- [ ] Plan preview for multi-step tasks
- [ ] Results: files saved and pages used
- [ ] High contrast focus outline
- [ ] Merge "Live" and "Computer use" into one idea
- [x] Wait for pages to load before reading

## 🟢 Can Improve Later
- [ ] Parallel runs
- [ ] Quieter "Update available"
- [ ] Simpler Files toolbar
- [ ] Shorter line under replies

---

# Unknowns / Needs Validation

- First run with no provider installed. Phoenix found Claude Code on this machine even in an empty profile.
- Page content beside the panels, which the captures cannot show.
- Screen reader, keyboard-only use, high contrast, 125 to 200% scaling, Windows 11.
- The six themes other than Mauve with the new components.
- Long runs of 50 or more steps, and failed or stopped runs, in the real app. The step log is unit-tested only.
- Approvals for payments and deletions. Only a form submission was tested.

---

# Final Verdict

- **Launch recommendation:** Launch with fixes
- **Biggest risk if launched as-is:** the agent sends or deletes something in a desktop app without asking.
- **Top 3 highest-impact improvements (fastest wins):**
  1. Use Live control's risk check for all desktop tools.
  2. Sign the installer.
  3. Show a short plan before multi-step tasks.
