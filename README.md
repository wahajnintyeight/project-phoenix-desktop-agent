# Phoenix

[![GitHub stars](https://img.shields.io/github/stars/wahajnintyeight/project-phoenix-desktop-agent?style=flat)](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/stargazers)
[![GitHub forks](https://img.shields.io/github/forks/wahajnintyeight/project-phoenix-desktop-agent?style=flat)](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/network/members)
[![GitHub issues](https://img.shields.io/github/issues/wahajnintyeight/project-phoenix-desktop-agent?style=flat)](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/issues)
[![Last commit](https://img.shields.io/github/last-commit/wahajnintyeight/project-phoenix-desktop-agent?style=flat)](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/commits/main)
![Windows](https://img.shields.io/badge/platform-Windows-0078D4?logo=windows&logoColor=white)
![Go 1.27.3](https://img.shields.io/badge/Go-1.27.3-00ADD8?logo=go&logoColor=white)
![Wails v3](https://img.shields.io/badge/Wails-v3-DF5C4C?logo=wails&logoColor=white)

> **Why this project is interesting:** an agent that acts inside a signed-in browser and on the Windows desktop, with safety built into the app rather than the prompt.
>
> - **Checkpoint before irreversible clicks** (submit, send, pay, delete), with Approve, Skip and per-site approval.
> - **Verified outcomes:** a job application counts as applied only when a confirmation is captured; otherwise it is marked unverified.
> - **Untrusted-content handling:** page text, tool output and clipboard are treated as data, covered by a synthetic prompt-injection evaluation (`cmd/agenteval`).
> - **Four ways to act:** CLI providers, API providers, MCP servers and Windows UI Automation with vision fallback.
> - **Honest limits:** see [Safety, and its limits](#safety-and-its-limits) and the [threat model](ARCHITECTURE.md#10a-threat-model).
>
> Demo video: not recorded yet.

**A Windows desktop workspace for browsing and getting help from AI models, with an agent designed to work alongside you.**

Phoenix brings a multi-tab browser and AI provider controls into one native desktop app. The agent does the work in front of you, and Phoenix stops it before browser steps that look like they would submit, send, pay or delete.

> **Latest release:** [Phoenix v0.2.8](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/releases/latest) for Windows. See the [changelog](CHANGELOG.md) for this release's changes.

Phoenix is in early development. The browser, provider setup, and model chat are implemented. Claude, Codex, and OpenAI-compatible API providers can inspect and operate Phoenix browser tabs through built-in browser tools. Native computer use can inspect and operate Windows apps without an external desktop agent. Browser file transfers are still in progress.

## Safety, and its limits

Phoenix is early software acting in your signed-in browser and on your desktop. Read this before using it on anything that matters.

- Most browser and all desktop actions run **without asking**.
- The checkpoint only covers Phoenix's browser tools. It judges by button names and form structure, so it can miss a step, and you can switch it off.
- The never-touch list matches names. It does not recognise every bank or password manager, and it can block harmless pages.
- A scheduled task's "Reported done" is the model's own statement. Only job applications are checked against a captured confirmation.
- Web pages can try to instruct the agent. Phoenix treats page text as untrusted, but that is not a guarantee.
- Automating some sites is against their terms and can get your account restricted. Check before you point Phoenix at one. LinkedIn is one: its user agreement forbids automated activity, including applying. Phoenix does not block it. The checkpoint card shows a warning there, but reading, filling and most clicks happen before any card.
- The installer is not code-signed, so Windows SmartScreen may warn you.

## What works today

- Wails v3 desktop app (system tray, single instance, installer) with a redesigned dark interface (warm mauve-shadow neutrals, one mauve accent) and a multi-tab browser powered by WebView2.
- Recently visited sites show their website favicons and can be removed individually or cleared from history. Settings → General includes an application restart control.
- Address bar for URLs and web searches, with a configurable HTTPS search provider.
- A quick-action bar under the page offers one-click requests for the current page. With **Share page** enabled, Phoenix can send bounded page metadata to the selected provider to suggest page-specific actions; job pages also offer an application action.
- Provider setup, model selection, connection checks, and a quick model picker.
- Streaming chat with the selected model, with an optional **Share page** control to include the active page's readable text in your message. Retry a failed reply from the chat.
- Search for tasks, MCP servers, and files or folders from the Files library by typing `@` anywhere in a message.
- Collapse the agent drawer into a compact, usable chat bar. It shows live processing status and the current reply while the agent works.
- Replies can offer two lightweight follow-up actions above the message composer. Phoenix avoids generating a second menu when the reply already contains choices.
- **Voice mode:** dictate messages and answers to agent questions in English with Cartesia, and hear short spoken summaries after replies. The Speak control shows microphone activity and recording controls; transcripts are inserted when recording stops. Voice mode is off until enabled in Settings → General.
- **Keyboard shortcuts:** open the application menu's Keyboard shortcuts page to see built-in shortcuts and configure multiple single-character Alt bindings for common actions. Hold Alt to show temporary key tips on visible buttons.
- Resize the assistant panel by dragging its left edge; the width is remembered. The divider also supports arrow keys, Shift for larger steps, and double-click to reset.
- **Hardware acceleration:** Settings → General controls GPU rendering for Phoenix and its web pages. It is enabled by default; changes apply after restarting Phoenix.
- Saved chats and an activity timeline survive restarts. Phoenix restores the latest chat on launch; older conversations are available from the Chats menu. Activity records contain only tool labels, permission decisions and run outcomes.
- **Notifications:** review recent task outcomes, agent responses and approval requests in the Notifications panel. Choose which categories alert you; Windows notifications open the related task or chat when Phoenix is in the background. Notification text omits conversation and page content.
- **Built-in browser tools:** Claude, Codex, and OpenAI-compatible API providers can list tabs, read a bounded accessibility snapshot, extract paged text and links from whole pages, capture a reduced-size screenshot, navigate, click a control by its visible label or snapshot reference, drag between elements, copy or paste, type into ordinary text fields, fill forms in batches, validate required fields, attach files from Phoenix's library, press supported keys, scroll, wait for page elements and use native select controls. Phoenix uses the same WebView2 profile as the visible browser, so user sign-ins carry over. Browser reads and most actions run automatically, apart from the checkpoint described below; no browser extension, external desktop agent, or remote-debugging port is required.
- **Computer use** (off by default in new installations; turn it on in Settings): Phoenix controls apps in your current Windows session. Native tools find and open apps registered with Windows, list and restore windows, and inspect accessible controls before clicking, scrolling, dragging, typing, copying, or pasting. Vision-capable models can inspect a window screenshot and click using window-relative coordinates when accessibility controls are missing. Supported providers can use these tools automatically while working on your request. Desktop actions are **not** paused for approval. They are visible in Activity and can be stopped; apps already opened remain open.
- Replies are formatted: headings, lists, tables, code blocks with a Copy button.
- **Spreadsheets:** the agent can read rows and hyperlink targets from XLSX workbooks saved in the Files library, with bounded results. Live Google Sheets require browser and desktop tools.
- **Export files and folders:** in Files, select one or more items and choose **Export…** from the toolbar or right-click menu. A native picker starts at your Windows Desktop and lets you choose where to save. Folder exports include every subfolder and file. Folder and multiple-item exports use numbered copies for existing names; exporting a single file asks before replacing it. Exporting keeps the originals in Phoenix.
- **MCP servers:** install as many as you like (paste the JSON from a server's install instructions, or enter a program or web address), review the exact command before it is saved, test the connection and list its tools, then choose which servers the agent may use. OAuth-protected web servers open sign-in in the browser and keep refreshable tokens in the encrypted vault. Claude, Codex, and OpenAI-compatible API providers can use enabled servers; Phoenix asks before running a server's tool unless you have chosen to always allow it.
- **Checkpoint:** before a browser click or key press that looks like it would submit, send, pay or delete, Phoenix shows the site, the button and the filled-in values and waits for **Approve** or **Skip**. It is on by default (Settings → General). **Always approve on <site>** on the card remembers that site; payments and deletions still ask. It works from names and form structure, so an unusual control can get past it.
- **Guards:** desktop input is refused on password fields, and the agent is kept away from password managers and banking sites it recognises by name. This list is not complete. A system-wide stop key (**Ctrl+Alt+Esc**, or **Ctrl+Alt+Backspace** if that is taken; Settings shows which) stops the agent from any application.
- **Application tracking:** an application is recorded as applied only when Phoenix sees a confirmation message after a submit and saves a copy to Files; otherwise it is unverified (English confirmation wording only). The agent can also check and record other form submissions, and save user supplied answers in profile notes for future forms. Application records and remembered notes stay in Phoenix's local file library.
- **Memory and learning:** Phoenix remembers facts, answers, preferences, and choices you save. In Settings → Memory, opt in to lesson suggestions from completed work; approve, edit, scope, pin, replace, or forget lessons before they are reused. Retrieval is local and bounded.
- Claude and OpenAI Codex through their command-line clients, plus API-key connections for Gemini, OpenRouter, Mistral, Z.ai, Grok, and DeepSeek. DeepSeek models are discovered from its API; add a key in Settings → AI providers.
- API keys stored in a Windows DPAPI-encrypted vault; Phoenix does not put vault-backed keys in `config.yaml` or show them again in the UI.

Page sharing remains opt-in. It includes the active page's readable text directly with your message; browser tools let supported providers inspect and operate tabs automatically. Passwords, payment details, and authentication codes are not entered by the browser agent. Browser uploads can attach files selected from Phoenix's library; downloading files from pages is not available yet. Tabs opened by the agent are cleaned up after it finishes unless you keep one active.

## Build and run

### Requirements

- Windows 10 or 11.
- The Microsoft Edge WebView2 Runtime. Install the [Evergreen Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) if it is not already present.
- Go 1.27.3 or later and Node.js with npm.
- Claude Code and/or Codex CLI installed and signed in if you want to use those providers. API providers instead need their own API key.

### Build from source

Phoenix is a [Wails v3](https://v3.wails.io) application. Install the Wails CLI once:

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
```

Then:

```powershell
git clone https://github.com/wahajnintyeight/project-phoenix-desktop-agent.git
cd project-phoenix-desktop-agent
wails3 dev        # run in development mode: rebuilds and restarts when a file changes
wails3 build      # build bin/phoenix.exe
wails3 package    # build the Windows installer (needs NSIS)
```

`wails3 build` type-checks the UI, compiles its Tailwind CSS, bundles everything into one HTML page, then builds `bin/phoenix.exe`. The first build runs `npm ci --ignore-scripts` if `node_modules` is missing, which installs the development tools (TypeScript and the Tailwind CSS CLI). Nothing from npm ships inside the app: Tailwind is only a build-time compiler. `pwsh ./scripts/build.ps1 [-Run]` does the same and installs the CLI if it is missing.

## Provider setup

Open **Settings → AI providers** in Phoenix. Claude and Codex use their respective CLI sign-ins by default. The other providers use API keys. Select a provider and model in Settings or use the quick picker beneath the agent panel.

For provider development, see [the AI provider skill](.agents/skills/phoenix-ai-providers/SKILL.md). It is stored in the repository so contributors can use it after cloning.

Provider API keys are encrypted with Windows DPAPI for the current Windows user. DPAPI protects the stored vault data from being read as plain text, but it is tied to that Windows account and machine; copying the vault to another PC will not make it portable.

Phoenix stores its configuration at `%APPDATA%\Phoenix\config.yaml` and the encrypted key vault under `%LOCALAPPDATA%\Phoenix\vault`.

### Local data and memory

Visited-site history, saved chat transcripts and agent activity summaries are stored locally under `%APPDATA%\Phoenix`. Phoenix keeps up to 100 visited sites, 40 chats (up to 64 messages and 120,000 bytes of transcript text per chat), and 500 activity entries; the Activity tab shows the latest 100. Chat and activity files are each capped at 32 MiB. The Activity tab has a **Clear saved chats & activity** control. Browser history can be cleared separately from the History view.

Transcript storage includes the messages you send and the assistant's replies. Text shared from a page is sent for that turn but is not saved as a transcript message; page details repeated in an assistant reply remain part of that reply. Activity summaries never save tool arguments, tool results, page contents, or approval descriptions. These files are local JSON, not encrypted; the folder is protected by the current Windows account's normal file permissions.

Phoenix also stores files, application records, captured application confirmations (page text and, when possible, a screenshot, under `applications/proof/` in Files), and Memory entries in its local library database. Memory is editable in Settings and can be deleted at any time.

Notification settings and up to 200 recent notifications are stored locally. Scheduled tasks run while Phoenix is open or running in the system tray; quitting Phoenix stops the scheduler until it is started again.

## Development checks

```powershell
npm run typecheck
npm run build:css
go test ./cmd/phoenix ./internal/...
npx impeccable detect internal/ui/dist/index.html
```

The last command checks the built page against Impeccable's design rules and should report no findings. The full build command also type-checks the UI before bundling it and compiling the Windows app.

The desktop integration checks are optional because they open real Windows applications, can move focus, and some use a signed-in Codex account. They create a temporary Notepad file and leave opened applications available. Run each check separately so tests do not compete for focus:

```powershell
$env:PHOENIX_TEST_DESKTOP_APPS = '1'
go test ./internal/desktop -run '^TestNativeInstalledApps$' -count=1
Remove-Item Env:PHOENIX_TEST_DESKTOP_APPS

$env:PHOENIX_TEST_DESKTOP_LAUNCH = '1'
go test ./internal/desktop -run '^TestNativeLaunchNotepad$' -count=1
Remove-Item Env:PHOENIX_TEST_DESKTOP_LAUNCH

$env:PHOENIX_TEST_DESKTOP_EDIT = '1'
go test ./internal/desktop -run '^TestLiveNotepadEditAndSave$' -count=1
Remove-Item Env:PHOENIX_TEST_DESKTOP_EDIT

$env:PHOENIX_TEST_DESKTOP_CALCULATOR = '1'
go test ./internal/desktop -run '^TestLiveCalculator$' -count=1
Remove-Item Env:PHOENIX_TEST_DESKTOP_CALCULATOR

$env:PHOENIX_LIVE_DESKTOP_AGENT_TEST = '1'
go test ./internal/providerhub -run '^TestLiveCodexLaunchesDesktopApp$' -count=1
Remove-Item Env:PHOENIX_LIVE_DESKTOP_AGENT_TEST

$env:PHOENIX_LIVE_DESKTOP_ACCESSIBILITY_TEST = '1'
go test ./internal/providerhub -run '^TestLiveCodexAccessibilityControl$' -count=1
Remove-Item Env:PHOENIX_LIVE_DESKTOP_ACCESSIBILITY_TEST

$env:PHOENIX_LIVE_DESKTOP_VISION_TEST = '1'
go test ./internal/providerhub -run '^TestLiveCodexScreenshotControl$' -count=1
Remove-Item Env:PHOENIX_LIVE_DESKTOP_VISION_TEST

$env:PHOENIX_LIVE_CHAT_DESKTOP_TEST = '1'
go test ./cmd/phoenix -run '^TestLiveChatDesktopServer$' -count=1
Remove-Item Env:PHOENIX_LIVE_CHAT_DESKTOP_TEST
```

## Interface

The interface is vanilla TypeScript custom elements styled with Tailwind CSS v4, compiled to plain CSS at build time and inlined into a single HTML page, so the app makes no network request for its own UI. [DESIGN.md](DESIGN.md) records the colour, type and component rules.

## About the creator

Phoenix is created and maintained by [Wahaj](https://github.com/wahajnintyeight). The project explores a desktop workspace where browsing, AI assistance, and user control live in the same place: models can work with open pages and apps while their actions stay visible in the interface.

## Project notes

- [PRODUCT.md](PRODUCT.md) describes the product direction and current scope.
- [DESIGN.md](DESIGN.md) describes the visual design system.
- [ARCHITECTURE.md](ARCHITECTURE.md) records implementation decisions and open questions.
- Contributions and bug reports are welcome through [GitHub Issues](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/issues).

Phoenix is released under the [MIT License](LICENSE).
