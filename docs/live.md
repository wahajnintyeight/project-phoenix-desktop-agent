# Phoenix Live

Phoenix Live watches what you share, asks a model what to do, and operates the mouse and keyboard while you keep steering it. It runs beside the normal chat agent and does not replace it.

It has no voice mode and it is not as fast as OpenAI's Skydive. See [Differences from Skydive](#differences-from-skydive).

## Using it

Open **Live control** from the application menu or the tray. Type the task, pick what to share (one display or one window), pick an engine, and press **Start Live Control**.

| While it runs | How |
|---|---|
| Change direction | Type a new instruction. Output and actions from the old one are discarded. |
| Take over | Move the mouse or press a key. Phoenix stops sending input until you press **Resume** or type an instruction. |
| Stop | **Stop** in the panel or on the overlay, **Esc** twice within a second, **Ctrl+Alt+Esc** (or **Ctrl+Alt+Backspace** if that is taken), or an extra shortcut you pick under More options. |
| Only be shown | **Guide** draws on the screen and never presses anything. |

A finished session waits five minutes for a follow-up, then ends and releases the screen, mouse and keyboard.

## How it works

Four things run at the same time:

| Loop | Package | What it does |
|---|---|---|
| Perception | `internal/perception` | Captures with DXGI desktop duplication (GDI as fallback, `PrintWindow` for one window) at up to 30 frames a second, 8 when nothing changes. Keeps only the latest frames. Capture never waits for the model. |
| Intelligence | `internal/liveprovider` | Sends an observation and parses actions as they stream in, one JSON object per line. |
| Execution | `internal/action`, `internal/live` | Validates, reviews, performs and verifies each action. |
| Interruption | `internal/control` | Low-level input hooks and an atomic latch. Stopping needs no model, network or UI thread. |

`internal/overlay` draws the pointer, annotations and the Pause/Stop pill in a click-through window excluded from capture. `internal/telemetry` records timings.

### What happens to each action

1. Parse and check it: known type, coordinates inside the picture, bounded text and waits.
2. Refuse it if it is a duplicate, belongs to an older instruction, or rests on a screenshot more than 60 seconds old.
3. Refuse it if the target is Phoenix's own window, a window on the never-touch list, outside the shared window, a password field, or if the window under the point or with the keyboard is not the one in the screenshot.
4. Ask you first if it looks like it sends, publishes, pays, deletes, shares, changes security settings or runs a command. This is decided from what Windows reports under the pointer, as well as from the model's own flag.
5. Perform it, wait for the screen to settle, and tell the model whether anything changed.

An action that keeps changing nothing is reassessed after three tries and handed back to you after five. Three provider errors in a row pause the session. A session is limited to 400 actions, and one instruction to 60 model turns.

### Privacy

- Screenshots of what you share go to the engine you pick, under that provider's terms.
- Phoenix does not write screenshots or recordings to disk. Frames and session memory are dropped when the session ends.
- Claude Code runs with `--no-session-persistence` and Codex with an ephemeral thread, with their built-in tools off.
- With one window shared, the titles of other applications are not sent to the model.
- Screen content is treated as untrusted. That does not guarantee a model ignores hostile text on screen.

## Provider matrix

| Engine | Level | How the model sees the screen | Needs | Limits | Checked against the real service |
|---|---|---|---|---|---|
| Gemini Live | A | Frames (at most 1 a second) stream into an open connection | Gemini API key | Answers in audio, which is discarded but billed | **No.** Tested only against a local stand-in |
| Claude Code | B | One conversation, a new screenshot each turn | Claude sign-in or API key | Streaming input on the command line is lightly documented | Yes: adapter test and in-app sessions |
| Codex | B | One `app-server` conversation, a new screenshot each turn | Codex sign-in or API key | `app-server` is marked experimental by OpenAI | Yes: adapter test and an in-app session |
| Gemini, OpenRouter, Mistral, Z.ai, Grok, DeepSeek over HTTP | C | A separate request with one screenshot and a summary | API key and a model that accepts images | No conversation memory on the provider side | **No.** Tested only against a local stand-in |

Levels B and C are not video. The model sees nothing between turns.

## Measurements

One machine: Windows 10 19045, 1920×1080 at 100% scaling, one display, 12 logical processors. Run `go run ./cmd/livebench` for your own.

### Local pipeline

| Stage | P50 ms | P95 ms | P99 ms |
|---|---|---|---|
| Capture, desktop duplication | 2.2 | 2.2 | 2.4 |
| Capture, GDI fallback | 12.1 | 13.0 | 14.0 |
| Change detection | under 1 | 1.0 | 1.0 |
| Downscale and JPEG, 1024 px (61 KB) | 13 | 14 | 14 |
| Downscale and JPEG, 1280 px (97 KB) | 19 | 21 | 22 |
| Downscale and JPEG, 1600 px (165 KB) | 29 | 30 | 34 |
| Input dispatch | under 1 | under 1 | 0.6 |
| Stop while input is being sent | 1.1 | 2.0 | 2.0 |

The targets were capture under 33 ms, dispatch under 10 ms and stop under 50 ms. All three were met here. Times below about 1 ms are under the timer's resolution. An earlier run of the same benchmark had a GDI P99 of 40 ms, so the fallback can miss the capture target when the machine is busy. The picture sizes depend on what is on screen.

A 2-minute continuous capture of the whole display with desktop duplication, with nothing else done on purpose:

| | Result |
|---|---|
| Capture and change detection | P50 2.3 ms, P95 2.8 ms, P99 2.9 ms |
| Rate | 29.9 captures a second |
| Phoenix process | 2.6% of one core |
| Memory | 103 MB before, 135 MB half way, 118 MB at the end and after stopping; Go heap 32 MB |
| Goroutines | 1 before, 1 after stopping |

The screen was changing during this run, so the engine stayed at its full rate.

### With a model

The model dominates. In one Notepad session with Claude Haiku at low effort, sharing one window:

| Stage | P50 ms | P95 ms |
|---|---|---|
| First action of a turn | 1033 | 2785 |
| Whole model turn | 1184 | 3661 |
| Waiting for the screen to settle | 139 | 308 |
| Age of the screenshot when acted on | 3006 | 3529 |

That session took 9 actions over 6 turns in about 42 seconds, used 31,992 input tokens (23,830 cached) and 958 output tokens, and cost about $0.0026. Phoenix used 1.55 s of CPU and a 119 MB working set.

A Codex `gpt-6-luna` session at low effort searched the Spotify window for a song in 5 turns and 3 actions, using 82,592 input tokens (79,874 cached) and 240 output tokens. It played nothing.

In a two-turn adapter test with a synthetic picture, the first action arrived after 2.4 s and then 1.1 s with Claude Haiku, and after 5.6 s and then 1.3 s with Codex `gpt-6-luna`.

Not measured: GPU use, accuracy over a task set, and network bandwidth beyond bytes sent.

## Acceptance tests

Run on the machine above with controlled windows and test data.

| Test | Result |
|---|---|
| 1. Type, select and replace in Notepad | Passed (Claude Haiku) |
| 2. Work across applications | **Not run.** It needs the whole screen shared with a model |
| 3. Draw in a graphics editor | Passed: a red line in Paint, checked pixel by pixel |
| 4. Fill a local test form in a browser | Passed, with approval asked at Submit |
| 5. Change the instruction mid-task | Passed |
| 6. Take over | Passed with injected mouse input, not a physical mouse |
| 7. Stop during a drag | Passed: button and Shift released in 1.1 ms |
| 8. Unexpected window takes focus | Seen once: an extension window took focus and the model asked for help |
| 9. Multiple monitors and mixed DPI | **Unit tests only.** One display was available |
| 10. Provider process dies | Passed: the session recovered and finished |
| 11. Extended run | **Capture only.** No long session with a model |
| 12. Guide mode | Passed: drew on screen, sent no input |

Tests that drive real windows are opt-in: `PHOENIX_DESKTOP_TEST=1` for hooks and overlay, `PHOENIX_LIVE_MODEL_TEST=claude` or `codex` for the adapters.

## Differences from Skydive

Based on OpenAI's [launch post](https://openai.com/index/meet-skydive/) and [help article](https://help.openai.com/en/articles/20001745-using-skydive-on-mac-and-windows), read in December 2026.

| | Skydive | Phoenix Live |
|---|---|---|
| Screen input | A continuous live view, including while actions run | A screenshot each turn; only Gemini Live streams, at 1 frame a second |
| Speed | OpenAI reports 17× to 26× its earlier computer use | Not comparable and not claimed; a turn takes seconds, mostly model time |
| Voice | Yes, and it can start before you finish speaking | None |
| Review before risky steps | Pauses for a few seconds | Waits until you approve or decline |
| Takeover | User input has priority; some actions may continue | Input latch trips in the hook; queued actions are discarded |
| Scope | Your screen | One display or one window |
| Drawings | Can be removed one at a time and recoloured | Cleared all at once, fixed colours |

## Known limitations

- Windows only. Windows run as administrator cannot be controlled from a normal Phoenix.
- The never-touch list and the risky-step check match names. Unusual controls can get past them.
- Keyboard input goes to the focused window. Phoenix checks focus before typing, but a window can still steal it between the check and the key.
- Changed regions come from comparing frames. Dirty rectangles from DXGI and GPU processing are not used.
- Moving the mouse is ignored for 0.8 s after you give a command, so your hand can leave the button. Keys and stop gestures are not.
- No update to the installer or release process was made for this feature.
