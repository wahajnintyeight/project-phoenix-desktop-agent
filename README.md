# Phoenix

[![Stars](https://img.shields.io/github/stars/wahajnintyeight/project-phoenix-desktop-agent?style=flat)](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/stargazers)
[![Last commit](https://img.shields.io/github/last-commit/wahajnintyeight/project-phoenix-desktop-agent?style=flat)](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/commits/main)
![Windows](https://img.shields.io/badge/platform-Windows-0078D4?logo=windows&logoColor=white)
![Go](https://img.shields.io/badge/Go-1.27.3-00ADD8?logo=go&logoColor=white)
![Wails v3](https://img.shields.io/badge/Wails-v3-DF5C4C?logo=wails&logoColor=white)

**A Windows desktop workspace where an AI agent works in your browser and apps, with safety built into the app, not just the prompt.**

> **Status:** early development. Latest release: [v0.2.8](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/releases/latest) · [Changelog](CHANGELOG.md) · [Demo: not recorded yet]

---

## Why it's interesting

| | |
|---|---|
| 🛑 **Checkpoint** | Stops before clicks that look like submit, send, pay or delete, and shows what it's about to do. |
| ✅ **Verified outcomes** | A job application counts as applied only when a confirmation is captured. |
| 🛡️ **Untrusted content** | Page text, tool output and clipboard are treated as data, not instructions. |
| 🔌 **Four ways to act** | CLI providers, API providers, MCP servers, and Windows UI Automation with vision fallback. |
| ⚠️ **Honest limits** | Documented up front, see [Safety](#safety). |

---

## Quick start

```powershell
git clone https://github.com/wahajnintyeight/project-phoenix-desktop-agent.git
cd project-phoenix-desktop-agent
wails3 build
```

Or download the installer from the [latest release](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/releases/latest).

**You need:** Windows 10/11 · WebView2 Runtime · Go 1.27.3+ · Node.js. Full steps in the [development guide](docs/development.md).

---

## Providers

| Provider | How it connects | Setup |
|---|---|---|
| Claude | Claude Code CLI sign-in | Default |
| Codex | Codex CLI sign-in | Default |
| Gemini, OpenRouter, Mistral, Z.ai, Grok, DeepSeek | API key | Settings → AI providers |
| MCP servers | Your own installed tool servers | Settings → MCP |

API keys are encrypted with Windows DPAPI for your Windows account. See [provider setup](docs/development.md#provider-setup).

---

## What the agent can do

| Area | Capabilities |
|---|---|
| 🌐 **Browser** | Read pages, click by label, fill forms, attach files from your library, scroll, wait, and use your existing sign-ins |
| 🖥️ **Desktop** *(off by default)* | Find and open Windows apps, inspect controls, click, type, and use screenshots when controls are missing |
| 📄 **Files** | Library with export, plus reading XLSX spreadsheets |
| 🧠 **Memory** | Save facts and answers; lessons from past work need your approval before reuse |
| 📋 **Tasks** | Scheduled tasks, activity timeline, notifications |
| 💬 **Chat** | Streaming replies, retry, voice input and spoken summaries (Cartesia, English) |

Full list: [docs/features.md](docs/features.md).

---

## Safety

Phoenix acts in your signed-in browser and on your desktop. Know these limits before you use it on anything important.

| Protection | What it does | Limit |
|---|---|---|
| Submit checkpoint | Asks before submit, send, pay or delete clicks; per-site "Always approve" | Matches button names and form structure, so unusual controls can slip through |
| Never-touch list | Blocks password managers and banks it recognises | Matches by name, not complete |
| Password fields | Refuses typing into them | Browser and desktop both |
| Stop key | **Ctrl+Alt+Esc** (or Ctrl+Alt+Backspace) stops the agent anywhere | Doesn't undo what's already done |
| Job tracking | "Applied" only with a captured confirmation | English wording only |

**Please note:**

- Most browser actions and all desktop actions run **without asking**.
- Scheduled-task "done" is the model's own statement.
- Page text can still try to instruct the agent; Phoenix treats it as untrusted, but that's not a guarantee.
- **LinkedIn forbids automation**, including applying. Phoenix does not block it, and your account could be restricted.
- The installer is **not code-signed**, so Windows SmartScreen may warn you.

Details: [threat model](ARCHITECTURE.md#10a-threat-model) · [full limits](docs/features.md#safety-and-its-limits).

---

## Documentation

| Doc | For |
|---|---|
| [Features](docs/features.md) | Full feature list and safety detail |
| [Development guide](docs/development.md) | Build, run, local data, tests |
| [Architecture](ARCHITECTURE.md) | How it's built, including the threat model |
| [Product](PRODUCT.md) · [Design](DESIGN.md) | Direction and visual rules |
| [Agent evaluations](docs/agent-evaluations.md) | Synthetic scenario checks |

---

## About

Created by [Wahaj](https://github.com/wahajnintyeight). Phoenix explores a desktop workspace where browsing, AI help and your control live in one place.

Bugs and ideas welcome in [Issues](https://github.com/wahajnintyeight/project-phoenix-desktop-agent/issues). Released under the [MIT License](LICENSE).
