# Phoenix features in detail

The short version is in the [README](../README.md). This page has the full list.

## What works today

- Wails v3 desktop app (system tray, single instance, installer) with a redesigned dark interface (warm mauve-shadow neutrals, one mauve accent) and a multi-tab browser powered by WebView2.
- A start page with one task box: work in the browser and your files, hand a task to Live control for your computer, or search the web. Your last three chats are there to continue.
- Run progress above the conversation: the current step, step count and elapsed time, every step when opened, and a Review button when the agent waits for your approval.
- Recently visited sites show their website favicons and can be removed individually or cleared from history. Settings → General includes an application restart control.
- Address bar for URLs and web searches, with a configurable HTTPS search provider.
- A quick-action bar under a web page offers one-click requests for the current page. With **Share page** enabled, Phoenix can send bounded page metadata to the selected provider to suggest page-specific actions; job pages also offer an application action.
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
- **Live control:** Phoenix watches one display or window and operates it while you steer, with an on-screen pointer, annotations, a Guide mode that only shows you, takeover when you touch the mouse or keyboard, and approval before consequential steps. It is not video for most providers and has no voice. See [Phoenix Live](live.md).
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


## Safety, and its limits

Phoenix is early software acting in your signed-in browser and on your desktop. Read this before using it on anything that matters.

- Most browser actions and all desktop actions in chat run **without asking**. [Live control](live.md) asks before steps that look consequential.
- The checkpoint only covers Phoenix's browser tools. It judges by button names and form structure, so it can miss a step, and you can switch it off.
- The never-touch list matches names. It does not recognise every bank or password manager, and it can block harmless pages.
- A scheduled task's "Reported done" is the model's own statement. Only job applications are checked against a captured confirmation.
- Web pages can try to instruct the agent. Phoenix treats page text as untrusted, but that is not a guarantee.
- Automating some sites is against their terms and can get your account restricted. Check before you point Phoenix at one. LinkedIn is one: its user agreement forbids automated activity, including applying. Phoenix does not block it. The checkpoint card shows a warning there, but reading, filling and most clicks happen before any card.
- The installer is not code-signed, so Windows SmartScreen may warn you.

