# Phoenix development guide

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

