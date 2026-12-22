# Changelog

Notable Phoenix changes are listed here. Versions use the `vMAJOR.MINOR.PATCH` release tags.

## [Unreleased]

## [0.3.0] - 2026-12-22

### Added

- **Live control:** Phoenix watches a display or window and operates it while you steer. It has a Guide mode, an on-screen pointer and annotations, takeover when you use the mouse or keyboard, Esc twice to stop, and approval before consequential steps. See [docs/live.md](docs/live.md).
- **Run progress** pinned above the conversation: the current step, step count and elapsed time, every step when opened, and a Review button while the agent waits for your approval.
- **Start page** built around one task box, with a choice of browser and files, your computer, or a web search, and your last three chats to continue.
- Live control in the left rail, in Settings and as a shortcut you can set.
- Activity entries for tools now record whether the call succeeded or failed and how long it took. Only the outcome and duration are saved, never arguments or results.
- Message history in the agent panel: press the up arrow at the start of the message box to recall earlier messages, and the down arrow to come back to what you were typing. The last 100 are kept between restarts.

### Changed

- Steps are described in plain words instead of tool names.
- Suggested next steps are small chips instead of a card that covered the answer.
- The left rail has labels, tabs are wider, and Quick actions show only beside a web page.
- Live control no longer preselects your whole screen; you choose what to share.

### Fixed

- Opening or navigating a page now waits up to 8 seconds for it to load, so the agent's first read is no longer of a blank page.
- The typing caret no longer stays behind on text above a finished step.
- The checkpoint now checks the step again after you approve it. If the page changed the button or its filled-in values while you were deciding, the click is refused, so an approval only covers what the card showed.

## [0.2.8] - 2026-12-01

### Added

- **Always approve on this site** on the checkpoint card, saved in your settings and removable
  under Settings → General. Payments and deletions still ask.
- Attach files in the agent panel: pick, drop or paste them. They are saved to Files under `attachments`.
- An MIT license.
- A LinkedIn account-risk warning on the checkpoint card and in the README.

### Changed

- Computer use is off by default for new installs. Existing installs keep their setting.

### Fixed

- Web tool servers no longer drop between messages: Phoenix stops keeping a background stream
  open to them, redials a dropped one at once, retries a busy one, replaces an expired session,
  and waits up to 15 seconds (not 4) for a server that has worked before.
- Turning computer use off now survives a restart.

## [0.2.7] - 2026-11-30

A safety and honesty release. Please update: two of the agent's browser tools did not work in 0.2.6.

### Added

- A checkpoint before browser clicks and key presses that look like they would submit, send, pay or delete. It shows the site, the button and the filled-in values, with Approve and Skip. On by default; Settings > General turns it off.
- Desktop guards: no typing, pasting or key presses into password fields, and a never-touch list for password managers and banking.
- A system-wide stop key: Ctrl+Alt+Esc, or Ctrl+Alt+Backspace if that is taken. Settings shows which.
- Applications count as applied only when Phoenix sees a confirmation after a submit and saves a copy to Files.

### Changed

- A scheduled task without an explicit report is shown as Unverified, and "Done" now reads "Reported done".
- Replies are shorter and easier to scan.

### Fixed

- The click-by-text and whole-page extract browser tools were rejected before they could run.

### Good to know

- Desktop actions are still not paused for approval, and the checkpoint can miss unusual controls.
- The never-touch list includes PayPal, Wise and Revolut, so the agent can no longer help on those sites.
- Confirmation detection reads English wording only.

## [0.2.6] - 2026-11-26

### Added

- Page-specific quick action suggestions when Share page is enabled, with a job application action on job pages.
- Read rows and hyperlink targets from XLSX workbooks in the Files library.
- Retry failed chat replies.

### Changed

- Improved the voice settings layout and credit usage display.
- Added guidance for reading live Google Sheets with browser and desktop tools.

### Fixed

- Preserve Codex failure messages in the final response.
- Discard outdated page probes and quick action suggestions after navigation.

### Notes

- Page-specific suggestions send bounded page metadata to the selected provider when Share page is enabled. Fixed suggestions remain available otherwise.
- XLSX reading is limited to files in the Phoenix library; live Google Sheets require browser and desktop tools.

## [0.2.5] - 2026-11-18

### Added

- Voice mode with Cartesia dictation, spoken reply summaries, microphone activity feedback, and voice input for chat and agent question fields.
- A recording bar with a live waveform and cancel and stop controls.
- A Keyboard shortcuts page, configurable single-character Alt bindings, and hold-Alt key tips on visible buttons.

### Changed

- Place dictated transcripts in the answer field that started the recording.
- Keep recording controls in the composer until the user stops or cancels dictation.

### Notes

- Dictation is transcribed after the user stops recording; live transcript streaming is not included.
- Alt bindings are stored in browser local storage for the current Phoenix profile.
- Voice mode is off by default and uses the Cartesia key stored in the Windows encrypted vault.

## [0.2.4] - 2026-11-16

### Added

- **Learning mode:** opt-in, user-reviewed lessons for reusable preferences and workflows. Lessons stay local, are scoped to tasks or shared sites, support correction and replacement, and have bounded recall plus an on-demand search tool.
- A configurable shared memory-context limit, short pinned guidance, and clearer provider-reported usage details.
- GPU acceleration controls in Settings → General.

### Changed

- Keep the collapsed agent chat usable while it runs and show its current reply in the compact bar.
- Keep reply actions in the input area above the composer and close them when they are no longer needed.
- Place stable browser guidance and pinned preferences before task-specific instructions to reduce changes to the prompt prefix.

### Fixed

- Resume partially applied library schema migrations without trying to add columns that already exist, preserving saved memory and files.
- Report Claude total input tokens only when uncached input, cache reads, and cache writes are all available.
- Avoid carrying unrelated remembered lessons into simple greetings.

### Notes

- Learning suggestions are off by default. Existing approved lessons remain available when new suggestions are paused.
- Memory limits are measured in bytes, not tokens. Learning uses lexical matching and may miss paraphrases.
- Provider cache savings and general learning quality are not guaranteed.

## [0.2.3] - 2026-11-13

### Added

- Mention tasks, MCP servers, and Files library items from anywhere in a chat draft with `@`.
- Keep using the collapsed agent drawer as a compact chat input with live processing and reply previews.
- Show two lightweight follow-up actions above the composer after a reply.

### Changed

- Generate one follow-up menu per assistant response and skip it when the response already contains choices.
- Place active reply choices in the input vault above the composer, including after restoring a chat.
- Use compact icons for the collapsed drawer controls.

## [0.2.2] - 2026-11-12

### Added

- Resizable floating agent drawer that overlays the browser, with saved sizing and drag controls.
- Contextual response menus that let users answer agent questions or choose a next step directly from a reply.

### Changed

- Simplified the agent header by moving secondary details into an on-demand panel.
- Agent response choices are recorded only when they answer a user question; action selections are sent as instructions.
- Browser content remains scrollable outside the floating agent drawer.

## [0.2.1] - 2026-11-12

### Added

- A Software Updates section in settings with controls to check, download, install, and restart for updates.
- Self-updates through the Wails updater, using signed manifests verified against Phoenix's embedded public key.
- A tag-triggered Windows release workflow that publishes the per-user installer, updater executable, and signed manifest.

### Changed

- Windows installers now default to per-user installation so Phoenix can replace its executable during an update without administrator access.

### Fixed

- The release workflow now supplies Phoenix's project name when generating Wails build assets, producing a correctly named installer.

### Upgrade notes

- Phoenix v0.1.0 predates the updater. Install v0.2.1 manually once to enable self-updates.
- Existing machine-wide installs must be reinstalled with the per-user installer before self-updates can replace the executable.
