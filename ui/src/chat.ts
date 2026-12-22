// <ph-chat>: the conversation with the agent. Go owns the conversation; this element only
// draws what Go reports (`events`) and sends what the user types ("g send", "g stop",
// "g new"). Every message is placed with textContent: model output is untrusted text.
import { Msg } from "./chat-message";
import { StepGroup, prettyToolText, stepTitle } from "./chat-steps";
import { ChatChoiceVault } from "./chat-choice-vault";
import type { ChoiceAnswer } from "./choices";
import { el } from "./dom";
import { icon } from "./icons";
import { fillEmptyChat } from "./chat-empty";
import { InputHistory } from "./input-history";
import type { PhMcp } from "./mcp-settings";
import "./setup-card";
import { send } from "./protocol";
import { resolveSlashCommand, searchSlashCommands, type SlashCommandDefinition } from "./slash-commands";
import "./mentions";
import { PhAttachments } from "./attachments";
import { withAttachments } from "./attachment-text";
import type { MentionPicker } from "./mentions";
import { CompactReply } from "./compact-reply";
import { when } from "./chat-time";
import { createVoiceButton, finishVoiceRequest, insertVoiceTranscript, isVoiceModeEnabled, playVoiceAudio, prepareVoicePlayback, showVoiceStatus } from "./voice";

export interface ChatEvent {
  k: "user" | "note" | "processing" | "tool" | "tool-result" | "approve" | "approved" | "start" | "delta" | "done" | "error" | "stopped" | "reset" | "restore" | "queue" | "interrupted" | "suggestions" | "voice-transcript" | "voice-error" | "voice-audio";
  suggestions?: string[];
  summary?: string;
  memoryBytes?: number;
  inKnown?: boolean; outKnown?: boolean; cachedKnown?: boolean; costKnown?: boolean;
  resume?: boolean | undefined;
  text?: string;
  at?: number;
  queue?: { id: number; text: string }[];
  ctx?: number;
  provider?: string;
  model?: string;
  ms?: number;
  in?: number;
  cached?: number;
  out?: number;
  cost?: number;
  id?: string;
  cls?: "look" | "act" | "connected" | "submit";
  decision?: "allow" | "all" | "always" | "site" | "deny";
  toolId?: string;
  server?: string;
  toolName?: string;
  input?: string;
  output?: string;
  toolError?: boolean;
  messages?: ChatTranscriptMessage[];
}

interface ChatTranscriptMessage {
  role: "user" | "assistant";
  content: string;
  at?: number;
  provider?: string;
  model?: string;
  suggestions?: string[];
  choicesDismissed?: boolean;
}

export interface SavedChatSummary {
  id: string;
  title: string;
  updatedAt: string;
  messages?: number;
}

interface SavedChatList {
  current: string;
  items: SavedChatSummary[];
}

interface ToolCardState {
  group: StepGroup;
  card: HTMLDetailsElement;
  status: HTMLElement;
  output: HTMLPreElement;
  outputSection: HTMLElement;
}

export class PhChat extends HTMLElement {
  readonly #logWrap = el("div", "chat-log-wrap");
  readonly #log = el("div", "chat-log");
  readonly #scrollLatest = el("button", "chat-scroll-latest");
  readonly #empty = el("div", "chat-empty");
  readonly #processing = el("div", "chat-processing");
  readonly #processingText = el("span");
  readonly #compactStatus = el("div", "chat-compact-status");
  readonly #compactStatusText = el("span", "chat-compact-status-text");
  readonly #choiceVault = new ChatChoiceVault((message) => {
    if (message.at) send("g", "dismiss-choices", String(message.at));
    else this.#dismissedChoices = message;
  });
  readonly #compactReply = new CompactReply();
  readonly #input = el("textarea", "chat-input");
  readonly #commandMenu = el("div", "slash-menu");
  readonly #send = el("button", "send-btn");
  readonly #files = new PhAttachments();
  readonly #voice = createVoiceButton();
  readonly #queue = el("div", "chat-queue"); // messages waiting for the agent, with Steer and remove
  readonly #share = el("button", "share-chip");
  readonly #newChat = el("button", "chat-new");
  readonly #title = el("span", "chat-title", "New chat");
  readonly #chatHistory = el("details", "chat-history");
  #chatItems: SavedChatSummary[] = [];
  #currentChat = "";
  readonly #closeHistory = (e: Event): void => {
    if (!this.#chatHistory.open) return;
    if (e instanceof KeyboardEvent) {
      if (e.key !== "Escape") return;
      this.#chatHistory.open = false;
      this.#chatHistory.querySelector<HTMLElement>("summary")?.focus();
    } else if (!this.#chatHistory.contains(e.target as Node | null)) {
      this.#chatHistory.open = false;
    }
  };
  readonly #chatHistoryList = el("div", "chat-history-list");
  readonly #sent = new InputHistory();
  #shareOn = false;
  #running = false;
  #commands: SlashCommandDefinition[] = [];
  readonly #toolCalls = new Map<string, ToolCardState>();
  #titled = false; // the bar's title has been taken from the first message
  #steps: StepGroup | null = null; // the folded run of tool calls currently being added to
  #activeCommand = 0;
  #current: Msg | null = null;
  #pendingChoices: Msg | null = null;
  #suggestionTarget: Msg | null = null;
  #dismissedChoices: Msg | null = null;
  #scrollFrame = 0;
  #scrollDirty = false;
  readonly #syncScrollLatest = (): void => {
    const remaining = this.#log.scrollHeight - this.#log.scrollTop - this.#log.clientHeight;
    const threshold = Math.max(120, Math.min(200, this.#log.clientHeight * 0.25));
    this.#scrollLatest.hidden = remaining < threshold;
  };
  #inputWidth = 0;
  readonly #inputObserver = new ResizeObserver((entries) => {
    const width = entries[0]?.contentRect.width ?? 0;
    if (width > 0 && width !== this.#inputWidth) {
      this.#inputWidth = width;
      this.#resizeInput();
    }
  });
  #lastUser: HTMLElement | null = null; // where a "page shared" note goes
  #who = "Agent"; // the label for the agent's messages this turn: provider and model

  connectedCallback(): void {
    if (this.childElementCount > 0) {
      this.#mountHistory();
      this.#inputObserver.observe(this.#input);
      document.addEventListener("pointerdown", this.#closeHistory, { passive: true });
      document.addEventListener("keydown", this.#closeHistory);
      return;
    }

    this.#log.setAttribute("role", "log");
    this.#log.setAttribute("aria-label", "Conversation");
    // The log would announce every streamed word; the status pill and the finished reply do
    // that job instead.
    this.#log.setAttribute("aria-live", "off");
    this.#log.addEventListener("scroll", this.#syncScrollLatest, { passive: true });
    this.#log.addEventListener("phoenix-answers", (event) => {
      const answers = (event as CustomEvent<ChoiceAnswer[]>).detail;
      if (this.#running || !answers.length) return;
      const text = answers.length === 1 ? answers[0]!.answer : answers.map((answer) => `${answer.question}\n${answer.answer}`).join("\n\n");
      const facts = answers.filter((answer) => answer.kind === "question").map(({ question, answer }) => ({ question, answer }));
      this.#setRunning(true);
      if (facts.length) send("g", "send", text, this.#shareOn ? "1" : "0", "q" + JSON.stringify(facts));
      else send("g", "send", text, this.#shareOn ? "1" : "0");
    });
    this.#scrollLatest.type = "button";
    this.#scrollLatest.hidden = true;
    this.#scrollLatest.setAttribute("aria-label", "Scroll to latest message");
    this.#scrollLatest.title = "Scroll to latest message";
    this.#scrollLatest.append(icon("chevronDown", 14), el("span", undefined, "Latest"));
    this.#scrollLatest.addEventListener("click", () => this.scrollToLatest(), { passive: true });
    this.#processing.setAttribute("role", "status");
    this.#processing.setAttribute("aria-live", "polite");
    this.#processing.hidden = true;
    this.#processing.append(el("span", "chat-spinner"), this.#processingText);
    this.#compactStatus.setAttribute("role", "status");
    this.#compactStatus.setAttribute("aria-live", "polite");
    this.#compactStatus.hidden = true;
    const wave = el("span", "chat-compact-wave");
    wave.setAttribute("aria-hidden", "true");
    wave.append(el("i"), el("i"), el("i"));
    this.#compactStatus.append(wave, this.#compactStatusText);

    // The empty state teaches the one non-obvious feature: sharing the open tab.
    fillEmptyChat(this.#empty, (text) => {
      this.#setShare(true);
      this.#input.value = text;
      this.#resizeInput();
      this.#syncSend();
      this.#input.focus();
    });
    this.#log.append(this.#empty);

    this.#input.rows = 1;
    this.#input.maxLength = 20000;
    this.#input.placeholder = "Message Phoenix · / for commands";
    this.#input.setAttribute("aria-label", "Message");
    this.#input.setAttribute("aria-description", "Enter sends. Shift and Enter add a new line. Up arrow recalls earlier messages. Type / to browse commands.");
    this.#commandMenu.id = "slash-commands";
    this.#commandMenu.setAttribute("role", "listbox");
    this.#commandMenu.setAttribute("aria-label", "Slash commands");
    this.#commandMenu.hidden = true;
    this.#input.setAttribute("aria-autocomplete", "list");
    this.#input.setAttribute("aria-controls", this.#commandMenu.id);
    this.#input.setAttribute("aria-haspopup", "listbox");
    this.#input.setAttribute("aria-expanded", "false");
    this.#input.spellcheck = true;

    // Sharing is the user's choice, kept between sessions: the page's text goes to the model.
    this.#share.type = "button";
    this.#share.title = "Share this tab with the agent and generate page-specific quick actions";
    this.#share.setAttribute("aria-label", "Share this page with the agent");
    this.#share.append(icon("page", 14), el("span", undefined, "Share page"));
    try { this.#shareOn = localStorage.getItem("phoenix.sharePage") === "1"; } catch { /* storage unavailable */ }
    this.#setShare(this.#shareOn);

    const picker = document.createElement("ph-quick-model");
    picker.id = "quick-model"; // Go addresses the picker by this id

    this.#send.type = "button";
    this.#syncSend();

    const bar = el("div", "composer-bar");
    bar.append(this.#files.button, this.#share, picker, this.#voice, this.#send);
    const composer = el("div", "composer");
    this.#files.id = "chat-attachments"; // Go addresses it by this id
    this.#files.addEventListener("change", () => this.#syncSend());
    this.#bindFileInput();
    composer.append(this.#compactStatus, this.#compactReply.element, this.#files, this.#input, bar);
    const wrap = el("div", "chat-composer");
    this.#queue.hidden = true;
    this.#queue.setAttribute("role", "list");
    this.#queue.setAttribute("aria-label", "Queued messages");
    const mentions = document.createElement("ph-mentions") as MentionPicker;
    wrap.append(this.#commandMenu, mentions, this.#queue, this.#choiceVault.element, composer);

    this.#newChat.type = "button";
    this.#newChat.disabled = true; // nothing to leave until the first message
    this.#newChat.title = "New chat";
    this.#newChat.setAttribute("aria-label", "New chat");
    this.#newChat.append(icon("compose", 16), el("span", undefined, "New chat"));
    const trigger = el("summary", "chat-history-trigger");
    trigger.title = "Switch chat";
    const mark = el("span", "chat-history-icon");
    mark.append(icon("chat", 16));
    const chevron = icon("chevronDown", 14);
    chevron.classList.add("chat-history-chevron");
    trigger.append(mark, this.#title, chevron);
    const pop = el("div", "chat-history-pop");
    pop.append(
      this.#newChat,
      el("p", "chat-history-note", "Stop the current reply to switch sessions."),
      this.#chatHistoryList,
    );
    this.#chatHistory.append(trigger, pop);
    if (!this.#mountHistory()) {
      const head = el("div", "chat-head");
      head.append(this.#chatHistory);
      this.append(head);
    }
    this.#logWrap.append(this.#log, this.#scrollLatest);
    this.append(this.#logWrap, wrap);
    this.#inputObserver.observe(this.#input);

    this.#input.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        this.#submitInput();
      } else if (e.key === "ArrowDown" && !this.#commandMenu.hidden && this.#commands.length) {
        e.preventDefault();
        this.#setActiveCommand(this.#activeCommand + 1);
      } else if (e.key === "ArrowUp" && !this.#commandMenu.hidden && this.#commands.length) {
        e.preventDefault();
        this.#setActiveCommand(this.#activeCommand - 1);
      } else if (e.key === "Escape" && !this.#commandMenu.hidden) {
        e.preventDefault();
        this.#hideCommandMenu();
      } else if ((e.key === "ArrowUp" || e.key === "ArrowDown") && this.#commandMenu.hidden && !e.shiftKey && !e.ctrlKey && !e.altKey && !e.metaKey && !e.isComposing) {
        this.#recall(e, e.key);
      }
    });
    this.#input.addEventListener("input", () => {
      this.#resizeInput();
      this.#renderCommandMenu();
      this.#syncSend();
    }, { passive: true });
    this.#commandMenu.addEventListener("click", (e) => {
      const option = (e.target as Element | null)?.closest<HTMLButtonElement>("button[data-command-index]");
      const command = this.#commands[Number(option?.dataset["commandIndex"])];
      if (command) this.#runCommand(command);
    }, { passive: true });
    mentions.attach(this.#input);
    // While the agent works the button is Stop; with text in the box it queues that message.
    this.#send.addEventListener("click", () => (this.#send.dataset["mode"] === "stop" ? send("g", "stop") : this.#submitInput()), { passive: true });
    this.#share.addEventListener("click", () => this.#setShare(!this.#shareOn), { passive: true });
    this.#newChat.addEventListener("click", () => { this.#chatHistory.open = false; send("g", "new"); }, { passive: true });
    document.addEventListener("pointerdown", this.#closeHistory, { passive: true });
    document.addEventListener("keydown", this.#closeHistory);
  }

  disconnectedCallback(): void {
    if (this.#chatHistory.parentElement?.id === "agent-session-slot") {
      this.#chatHistory.remove();
      delete document.querySelector<HTMLElement>("#agent-panel")?.dataset["sessionMounted"];
    }
    document.removeEventListener("pointerdown", this.#closeHistory);
    document.removeEventListener("keydown", this.#closeHistory);
    this.#inputObserver.disconnect();
    this.#inputWidth = 0;
  }

  #mountHistory(): boolean {
    const slot = document.querySelector<HTMLElement>("#agent-session-slot");
    if (!slot) return false;
    slot.append(this.#chatHistory);
    const panel = document.querySelector<HTMLElement>("#agent-panel");
    if (panel) panel.dataset["sessionMounted"] = "true";
    return true;
  }

  set events(list: ChatEvent[]) {
    const follow = !this.#log.clientHeight || this.#log.scrollHeight - this.#log.scrollTop - this.#log.clientHeight < 120 || list.some((ev) => ev.k === "restore" || ev.k === "user");
    for (const ev of list) this.#apply(ev);
    document.dispatchEvent(new CustomEvent("chatevents", { detail: list })); // the run's progress
    if (list.length && follow) this.scrollToLatest();
  }

  /** Starts a task from outside the panel, in a conversation of its own. If the agent is busy
   *  the task joins the queue instead. */
  ask(text: string): void {
    this.#reveal();
    if (!this.#running) {
      if (this.#empty.hidden) send("g", "new");
      this.#setRunning(true);
    }
    send("g", "send", text, "0");
    this.#sent.add(text);
  }

  /** Shows a saved conversation. */
  open(id: string): void {
    this.#reveal();
    if (!this.#running && id !== this.#currentChat) send("g", "restore", id);
  }

  #reveal(): void {
    document.querySelector<HTMLElement>('[data-pane-btn="chat"]')?.click();
    if (document.querySelector<HTMLElement>("#workspace")?.dataset["drawerCollapsed"] === "true") document.querySelector<HTMLElement>("#agent-collapse")?.click();
  }

  scrollToLatest(): void {
    this.#scrollDirty = true;
    if (this.#scrollFrame) return;

    // Follow layout changes that happen after the first frame.
    const follow = (): void => {
      this.#scrollFrame = 0;
      if (!this.#log.clientHeight) return;
      if (this.#scrollDirty) {
        this.#current?.flush();
        this.#scrollDirty = false;
      }
      this.#log.scrollTop = this.#log.scrollHeight;
      this.#syncScrollLatest();
      this.#scrollFrame = requestAnimationFrame(() => {
        this.#scrollFrame = 0;
        if (this.#log.clientHeight && (this.#scrollDirty || this.#log.scrollHeight - this.#log.scrollTop - this.#log.clientHeight > 1)) {
          this.#scrollFrame = requestAnimationFrame(follow);
        }
      });
    };

    this.#scrollFrame = requestAnimationFrame(follow);
  }

  set chats(value: SavedChatList | SavedChatSummary[]) {
    const list = Array.isArray(value) ? value : value.items;
    this.#currentChat = Array.isArray(value) ? "" : value.current;
    this.#chatItems = list;
    document.dispatchEvent(new CustomEvent("chatlist", { detail: list })); // the start page offers the latest
    this.#chatHistoryList.replaceChildren();
    if (!list.length) {
      this.#chatHistoryList.append(el("p", "chat-history-empty", "Sessions you start will be saved here, so you can come back to them."));
      return;
    }
    for (const chat of list) {
      const current = chat.id === this.#currentChat;
      const button = el("button", "chat-history-item");
      button.type = "button";
      if (current) button.setAttribute("aria-current", "true");
      const main = el("span", "chat-history-main");
      const parts = [when(chat.updatedAt), chat.messages ? `${chat.messages} ${chat.messages === 1 ? "message" : "messages"}` : ""].filter(Boolean);
      main.append(el("span", "chat-history-title", chat.title), el("span", "chat-history-meta", parts.join(" · ")));
      button.append(main);
      if (current) button.append(el("span", "chat-history-now", "Current"));
      button.disabled = this.#running;
      button.addEventListener("click", () => {
        if (this.#running) return;
        this.#chatHistory.open = false;
        if (!current) send("g", "restore", chat.id);
      }, { passive: true });
      this.#chatHistoryList.append(button);
    }
  }

  #setShare(on: boolean): void {
    this.#shareOn = on;
    this.#share.setAttribute("aria-pressed", String(on));
    send("g", "quick-share", on ? "1" : "0");
    try { localStorage.setItem("phoenix.sharePage", on ? "1" : "0"); } catch { /* ignore */ }
  }

  /** Files can also be dropped anywhere on the panel or pasted into the message box. */
  #bindFileInput(): void {
    const hasFiles = (e: DragEvent): boolean => !!e.dataTransfer?.types.includes("Files");
    let depth = 0;
    const end = (): void => { depth = 0; delete this.dataset["dropping"]; };
    this.addEventListener("dragenter", (e) => { if (hasFiles(e)) { depth++; this.dataset["dropping"] = ""; } });
    this.addEventListener("dragleave", (e) => { if (hasFiles(e) && --depth <= 0) end(); });
    this.addEventListener("dragover", (e) => { if (hasFiles(e)) e.preventDefault(); });
    this.addEventListener("drop", (e) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      end();
      this.#files.add(Array.from(e.dataTransfer?.files ?? []));
    });
    this.#input.addEventListener("paste", (e) => {
      const files = Array.from(e.clipboardData?.files ?? []);
      // Copied text sometimes carries a picture of itself; the text is what was meant.
      if (!files.length || e.clipboardData?.getData("text/plain")) return;
      e.preventDefault();
      this.#files.add(files);
    });
  }

  #resizeInput(): void {
    this.#input.style.height = "auto";
    this.#input.style.height = `${this.#input.scrollHeight}px`;
  }

  /** Send is Stop while a reply is on its way, and disabled while there is nothing to send. */
  #syncSend(): void {
    const empty = this.#input.value.trim() === "" && this.#files.paths.length === 0;
    const stop = this.#running && empty;
    this.#send.replaceChildren(icon(stop ? "stop" : "arrowUp", 16));
    this.#send.dataset["mode"] = stop ? "stop" : "send";
    this.#send.setAttribute("aria-label", stop ? "Stop" : this.#running ? "Add to queue" : "Send message");
    this.#send.title = this.#running && !empty ? "Add to queue" : "";
    this.#send.disabled = !stop && (empty || this.#files.busy);
  }

  /** Waiting messages sit above the composer; Steer interrupts the agent with one now. */
  #renderQueue(items: { id: number; text: string }[], note?: string): void {
    this.#queue.replaceChildren();
    this.#queue.hidden = items.length === 0 && !note;
    if (note) this.#queue.append(el("p", "chat-queue-note", note));
    for (const item of items) {
      const row = el("div", "chat-queue-item");
      row.setAttribute("role", "listitem");
      const steer = el("button", "btn btn-sm", "Steer");
      steer.type = "button";
      steer.title = "Interrupt the agent and send this now";
      steer.addEventListener("click", () => send("g", "steer", String(item.id)), { passive: true });
      const remove = el("button", "btn btn-quiet btn-sm chat-queue-remove");
      remove.type = "button";
      remove.setAttribute("aria-label", `Remove queued message: ${item.text}`);
      remove.append(icon("close", 12));
      remove.addEventListener("click", () => send("g", "unqueue", String(item.id)), { passive: true });
      row.append(el("span", "chat-queue-text", item.text), steer, remove);
      this.#queue.append(row);
    }
  }

  #recall(e: KeyboardEvent, key: "ArrowUp" | "ArrowDown"): void {
    const text = this.#sent.step(key, this.#input.value, this.#input.selectionStart, this.#input.selectionEnd);
    if (text === null) return;
    e.preventDefault();
    this.#input.value = text; // no input event: a recalled "@" or "/" must not open a menu
    this.#input.setSelectionRange(text.length, text.length);
    this.#resizeInput();
    this.#syncSend();
  }

  #submit(): void {
    const typed = this.#input.value.trim();
    const paths = this.#files.paths;
    if (this.#files.busy || (!typed && !paths.length)) return; // wait until every file is saved
    const text = withAttachments(typed, paths);
    prepareVoicePlayback();
    // While the agent is busy Go queues the message; it is shown when it starts.
    if (!this.#running) this.#setRunning(true);
    send("g", "send", text, this.#shareOn ? "1" : "0");
    this.#files.sent();
    this.#sent.add(typed);
    this.#input.value = "";
    this.#resizeInput();
    this.#syncSend();
  }

  #submitInput(): void {
    if (!this.#input.value.startsWith("/")) {
      this.#submit();
      return;
    }
    const command = resolveSlashCommand(this.#input.value) ?? (!this.#commandMenu.hidden ? this.#commands[this.#activeCommand] : undefined);
    if (command) this.#runCommand(command);
    else this.#renderCommandMenu();
  }

  #renderCommandMenu(): void {
    if (!this.#input.value.startsWith("/")) {
      this.#hideCommandMenu();
      return;
    }
    const matches = searchSlashCommands(this.#input.value);
    this.#commands = this.#running ? matches.filter((command) => command.action.type !== "quick-action") : matches;
    this.#activeCommand = 0;
    this.#commandMenu.replaceChildren(...this.#commands.map((command, index) => {
      const option = el("button", "slash-option");
      option.type = "button";
      option.tabIndex = -1;
      option.id = `slash-option-${command.id}`;
      option.dataset["commandIndex"] = String(index);
      option.setAttribute("role", "option");
      option.setAttribute("aria-selected", String(index === 0));
      option.append(el("span", "slash-name", `/${command.id}`), el("span", "slash-description", command.description));
      return option;
    }));
    if (!this.#commands.length) {
      const text = matches.length && this.#running
        ? "Prompt commands are available when the current reply finishes."
        : "No matching command. Type / to browse commands.";
      const empty = el("p", "slash-empty", text);
      empty.setAttribute("role", "status");
      this.#commandMenu.append(empty);
    }
    this.#commandMenu.hidden = false;
    this.#input.setAttribute("aria-expanded", "true");
    if (this.#commands.length) this.#input.setAttribute("aria-activedescendant", `slash-option-${this.#commands[0]?.id}`);
    else this.#input.removeAttribute("aria-activedescendant");
    this.#commandMenu.scrollTop = 0;
  }

  #setActiveCommand(index: number): void {
    const length = this.#commands.length;
    this.#activeCommand = (index + length) % length;
    this.#commandMenu.querySelectorAll<HTMLButtonElement>("[data-command-index]").forEach((option, i) => {
      const active = i === this.#activeCommand;
      option.setAttribute("aria-selected", String(active));
      if (active) {
        this.#input.setAttribute("aria-activedescendant", option.id);
        option.scrollIntoView({ block: "nearest" });
      }
    });
  }

  #hideCommandMenu(): void {
    this.#commands = [];
    this.#commandMenu.hidden = true;
    this.#input.setAttribute("aria-expanded", "false");
    this.#input.removeAttribute("aria-activedescendant");
  }

  #runCommand(command: SlashCommandDefinition): void {
    if (this.#running && command.action.type === "quick-action") return;
    this.#hideCommandMenu();
    if (command.action.type === "help") {
      this.#input.value = "/";
      this.#resizeInput();
      this.#renderCommandMenu();
      this.#input.focus();
      return;
    }

    this.#input.value = "";
    this.#resizeInput();
    this.#syncSend();
    switch (command.action.type) {
      case "clear": send("g", "new"); break;
      case "stop": send("g", "stop"); break;
      case "share": this.#setShare(!this.#shareOn); break;
      case "settings": send("c", "menu.settings"); break;
      case "model": document.querySelector<HTMLButtonElement>("#quick-model button")?.click(); break;
      case "list-mcps": this.#listWorkingMCPs(); break;
      case "quick-action": send("g", "act", command.action.id); break;
    }
    if (command.action.type !== "settings" && command.action.type !== "model") this.#input.focus();
  }

  #listWorkingMCPs(): void {
    const servers = document.querySelector<PhMcp>("#mcp-servers")?.workingServers ?? [];
    const text = servers.length
      ? `Enabled MCP servers that passed their latest test this session:\n${servers.map((server) => `• ${server.name} — ${server.toolCount} ${server.toolCount === 1 ? "tool" : "tools"}`).join("\n")}`
      : "No enabled MCP servers have passed a connection test this session. Open Settings → Tools (MCP) and test a server first.";
    const message = this.#message("Phoenix", "chat-local");
    message.set(text);
    this.scrollToLatest();
  }

  #setCompactStatus(text: string): void {
    this.#compactStatusText.textContent = text;
    this.#compactStatus.hidden = !text;
  }

  #setRunning(on: boolean): void {
    const wasRunning = this.#running;
    if (on && !this.#running) {
      this.#suggestionTarget?.setSuggestionMode("inactive");
      this.#suggestionTarget = null;
      this.#pendingChoices?.setChoiceMode("inactive");
      this.#pendingChoices = null;
    }
    this.#running = on;
    this.#compactReply.setStreaming(on);
    this.dataset["running"] = String(on);
    this.#log.querySelectorAll<HTMLButtonElement>(".chat-retry").forEach((button) => { button.disabled = on; });
    if (!on) this.#setCompactStatus("");
    else if (!wasRunning) this.#setCompactStatus("Starting…");
    this.#newChat.disabled = on || !this.#empty.hidden;
    this.#log.setAttribute("aria-busy", String(on));
    this.#chatHistory.dataset["running"] = String(on);
    this.#chatHistoryList.querySelectorAll<HTMLButtonElement>(".chat-history-item").forEach((button) => { button.disabled = on; });
    this.#syncSend();
    if (!this.#commandMenu.hidden) this.#renderCommandMenu();
  }

  /** The bar names the chat after what the user first asked. */
  #setTitle(text: string): void {
    const t = text.replace(/\s+/g, " ").trim();
    this.#title.textContent = t ? (t.length > 60 ? `${t.slice(0, 59)}…` : t) : "New chat";
  }

  #message(who: string, cls: string, markdown = false, at = Date.now()): Msg {
    this.#empty.hidden = true;
    this.#newChat.disabled = this.#running;
    const m = new Msg(who, cls, markdown, at);
    this.#log.append(m.box);
    return m;
  }

  /** The agent asks before it looks at or acts on the desktop. The wording comes from Phoenix. */
  #approval(ev: ChatEvent): void {
    this.#empty.hidden = true;
    if (this.#current?.empty) this.#current.box.remove();
    else this.#current?.flush();
    this.#current?.setChoiceMode("inactive");
    this.#current = null; // the reply continues in a new message below the card
    this.#endSteps();
    const card = el("div", "chat-approval");
    card.dataset["id"] = ev.id ?? "";
    card.setAttribute("role", "group");
    card.setAttribute("aria-label", "The agent is asking for permission");
    const act = ev.cls === "act" || ev.cls === "connected";
    const submit = ev.cls === "submit";
    card.append(el("p", "chat-approval-label", submit ? "Check before it happens" : act ? "Needs your OK" : "Wants to look"), el("p", "chat-approval-what", ev.text ?? ""));
    const actions = el("div", "chat-approval-actions");
    const button = (label: string, decision: string, cls: string): HTMLButtonElement => {
      const b = el("button", cls, label);
      b.type = "button";
      b.addEventListener("click", () => {
        actions.querySelectorAll("button").forEach((x) => { x.disabled = true; });
        send("g", "approve", ev.id ?? "", decision);
      }, { passive: true });
      return b;
    };
    actions.append(button(submit ? "Approve" : "Allow", "allow", "btn btn-primary btn-sm"));
    if (act) actions.append(button("Allow this tool for this message", "all", "btn btn-sm"));
    if (ev.cls === "connected") actions.append(button("Always allow this tool", "always", "btn btn-sm"));
    if (submit && ev.server) actions.append(button(`Always approve on ${ev.server}`, "always", "btn btn-sm"));
    actions.append(button(submit ? "Skip" : "Decline", "deny", "btn btn-quiet btn-sm"));
    card.append(actions);
    this.#log.append(card);
    // The question is the most important thing on screen: bring it into view and to the
    // keyboard without stealing focus from what the user is typing.
    card.scrollIntoView({ block: "nearest" });
  }

  #answer(card: HTMLElement, text: string): void {
    card.dataset["answered"] = "";
    card.querySelector(".chat-approval-actions")?.replaceWith(el("p", "chat-approval-result", text));
  }

  /** A turn that ends leaves any unanswered card behind; Go has already refused it. */
  #expireCards(): void {
    this.#log.querySelectorAll<HTMLElement>(".chat-approval:not([data-answered])").forEach((card) => this.#answer(card, "No answer, so it was declined"));
  }

  #apply(ev: ChatEvent): void {
    switch (ev.k) {
      case "reset":
        this.#choiceVault.show();
        this.#dismissedChoices = null;
        this.#suggestionTarget = null;
        this.#compactReply.clear();
        this.#pendingChoices = null;
        this.#log.replaceChildren(this.#empty);
        this.#processing.hidden = true;
        this.#toolCalls.clear();
        this.#endSteps();
        this.#empty.hidden = false;
        this.#newChat.disabled = true;
        this.#current = null;
        this.#lastUser = null;
        this.#titled = false;
        this.#setTitle("");
        this.#setRunning(false);
        break;
      case "restore": {
        this.#choiceVault.show();
        this.#dismissedChoices = null;
        this.#suggestionTarget = null;
        this.#compactReply.clear();
        this.#pendingChoices = null;
        this.#log.replaceChildren(this.#empty);
        this.#processing.hidden = true;
        this.#toolCalls.clear();
        this.#endSteps();
        this.#empty.hidden = false;
        this.#newChat.disabled = true;
        this.#current = null;
        this.#lastUser = null;
        this.#who = "Agent";
        this.#titled = false;
        this.#setTitle("");
        const restored = ev.messages ?? [];
        // A first run has no history yet: start it from the chat being shown.
        if (this.#sent.empty) for (const message of restored) if (message.role === "user") this.#sent.add(message.content);
        for (const [at, message] of restored.entries()) {
          if (message.role === "user") {
            if (!this.#titled) {
              this.#titled = true;
              this.#setTitle(message.content);
            }
            const m = this.#message("You", "chat-user", false, message.at ?? 0);
            m.set(message.content);
            this.#lastUser = m.meta;
          } else if (message.role === "assistant") {
            const who = [message.provider, message.model].filter(Boolean).join(" · ") || "Agent";
            const m = this.#message(who, "chat-ai", true, message.at ?? 0);
            if (message.choicesDismissed) m.dismissChoices();
            m.append(message.content);
            m.flush();
            m.meta.title = who;
            if (!message.choicesDismissed && message.suggestions?.length === 2) m.setSuggestions(message.suggestions, at === restored.length - 1 ? "ready" : "inactive");
            if (at === restored.length - 1 && !message.choicesDismissed) { this.#suggestionTarget = m; this.#choiceVault.show(m); }
            if (at === restored.length - 1 && !message.choicesDismissed && m.getChoices().length) this.#pendingChoices = m;
          }
        }
        this.#setRunning(false);
        this.#pendingChoices?.setChoiceMode("ready");
        break;
      }
      case "user": {
        this.#log.querySelectorAll(".chat-retry").forEach((button) => button.remove());
        this.#choiceVault.show();
        this.#dismissedChoices = null;
        this.#compactReply.clear();
        this.#processing.hidden = true;
        this.#toolCalls.clear();
        this.#endSteps();
        if (!this.#titled) {
          this.#titled = true;
          this.#setTitle(ev.text ?? "");
        }
        const m = this.#message("You", "chat-user", false, ev.at ?? Date.now());
        m.set(ev.text ?? "");
        this.#lastUser = m.meta;
        this.#current = null;
        this.#setRunning(true);
        break;
      }
      case "interrupted": {
        this.#setCompactStatus("Paused · restore chat");
        this.#empty.hidden = true;
        const card = el("div", "chat-approval");
        card.append(el("p", "chat-approval-label", "Interrupted run"), el("p", "chat-approval-what", ev.text ?? ""));
        if (ev.resume) {
          const resume = el("button", "btn btn-primary btn-sm", "Continue safely") as HTMLButtonElement;
          resume.type = "button";
          resume.addEventListener("click", () => { resume.disabled = true; send("g", "resume"); }, { passive: true });
          card.append(resume);
        }
        this.#log.append(card);
        break;
      }
      case "queue":
        this.#renderQueue(ev.queue ?? [], ev.text);
        break;
      case "processing": {
        if (!ev.text) {
          this.#processing.hidden = true;
          this.#setCompactStatus(this.#running ? "Thinking…" : "");
          break;
        }
        if (!this.#running) this.#setRunning(true); // a queued message or a summary step started it
        this.#setCompactStatus(ev.text);
        this.#processingText.textContent = ev.text;
        this.#processing.hidden = false;
        this.#log.append(this.#processing);
        break;
      }
      case "tool": {
        this.#setCompactStatus(stepTitle(ev));
        this.#processing.hidden = true;
        this.#empty.hidden = true;
        // A reply box that is still empty (the agent went straight to a tool) is dropped; the
        // text that follows gets a fresh one below the tool line.
        if (this.#current?.empty) this.#current.box.remove();
        else this.#current?.flush();
        if (this.#current) delete this.#current.box.dataset["streaming"]; // text above a step is finished
        this.#current?.setChoiceMode("inactive");
        this.#current = null;
        if (!ev.toolId) {
          const t = el("p", "chat-tool");
          t.append(icon("bolt", 12), document.createTextNode(ev.text ?? ""));
          const group = this.#stepGroup();
          group.start(ev.text ?? "Working…");
          group.finish(false);
          group.body.append(t);
          break;
        }
        const card = el("details", "chat-tool-card") as HTMLDetailsElement;
        const summary = document.createElement("summary");
        const status = el("span", "chat-tool-status", "Running");
        const chevron = icon("chevronRight", 14);
        chevron.classList.add("chat-tool-chevron");
        summary.append(icon("bolt", 13), el("span", "chat-tool-title", stepTitle(ev)), status, chevron);
        card.append(summary);
        const body = el("div", "chat-tool-body");
        if (ev.server || ev.toolName) {
          const target = el("p", "chat-tool-target");
          if (ev.server) target.append(el("span", "chat-tool-label", "MCP"), el("code", undefined, ev.server));
          if (ev.toolName) target.append(el("span", "chat-tool-label", "Tool"), el("code", undefined, ev.toolName));
          body.append(target);
        }
        if (ev.input) {
          const section = el("section", "chat-tool-section");
          section.append(el("h4", "chat-tool-section-title", "Input"), el("pre", "chat-tool-code", prettyToolText(ev.input)));
          body.append(section);
        }
        const outputSection = el("section", "chat-tool-section");
        outputSection.hidden = true;
        const output = el("pre", "chat-tool-code") as HTMLPreElement;
        outputSection.append(el("h4", "chat-tool-section-title", "Result"), output);
        body.append(outputSection);
        card.append(body);
        const group = this.#stepGroup();
        group.start(stepTitle(ev));
        group.body.append(card);
        this.#toolCalls.set(ev.toolId, { group, card, status, output, outputSection });
        break;
      }
      case "tool-result": {
        this.#setCompactStatus("Thinking…");
        const call = ev.toolId ? this.#toolCalls.get(ev.toolId) : undefined;
        if (call) {
          call.group.finish(!!ev.toolError);
          call.status.textContent = ev.toolError ? "Error" : "Done";
          call.card.dataset["state"] = ev.toolError ? "error" : "done";
          call.output.textContent = prettyToolText(ev.output || "No text result returned.");
          call.outputSection.hidden = false;
          this.#toolCalls.delete(ev.toolId!);
        }
        break;
      }
      case "approve":
        this.#setCompactStatus("Waiting for approval");
        this.#approval(ev);
        break;
      case "approved": {
        this.#setCompactStatus(ev.decision === "deny" ? "Tool declined" : "Thinking…");
        const card = this.#log.querySelector<HTMLElement>(`.chat-approval[data-id="${CSS.escape(ev.id ?? "")}"]`);
        if (card) this.#answer(card, ev.decision === "deny" ? "Declined" : ev.decision === "site" ? "Always approved on this site · manage in Settings → General" : ev.decision === "always" ? "Always allowed this tool · manage in Computer Use settings" : ev.decision === "all" ? "Allowed this tool for this message" : "Allowed");
        break;
      }
      case "note":
        if (this.#lastUser) this.#lastUser.textContent = ev.text ?? "";
        break;
      case "start": {
        this.#setCompactStatus("Thinking…");
        this.#who = [ev.provider, ev.model].filter(Boolean).join(" · ") || "Agent";
        this.#current?.flush();
        this.#current?.setChoiceMode("inactive");
        this.#current = null;
        break;
      }
      case "delta": {
        this.#setCompactStatus("Writing reply…");
        this.#compactStatus.hidden = true;
        this.#compactReply.append(ev.text ?? "");
        this.#processing.hidden = true;
        // A reply that begins without a start event (or after a reset) still needs a box.
        if (!this.#current) {
          this.#endSteps(); // tools after this text start a new folded run
          this.#current = this.#message(this.#who, "chat-ai", true, 0);
          this.#current.meta.title = this.#who;
        }
        this.#current.box.dataset["streaming"] = "true";
        this.#current.setChoiceMode("streaming");
        this.#current.append(ev.text ?? "");
        break;
      }
      case "done": {
        this.#processing.hidden = true;
        this.#finishToolCalls("No result");
        this.#expireCards();
        const c = this.#current;
        if (c) {
          c.flush();
          if (ev.at) c.setTime(ev.at);
          if (this.#dismissedChoices === c) {
            if (ev.at) send("g", "dismiss-choices", String(ev.at));
            this.#dismissedChoices = null;
          }
          delete c.box.dataset["streaming"];
          // One short line; the model name and exact token counts are in the tooltip.
          const tokens = (ev.in ?? 0) + (ev.out ?? 0);
          const bits = [ev.ms ? `${(ev.ms / 1000).toFixed(1)} s` : "", ev.inKnown && ev.outKnown && tokens ? `${tokens >= 1000 ? `${(tokens / 1000).toFixed(1)}k` : tokens} tokens` : "", ev.cachedKnown && ev.cached ? `${ev.cached >= 1000 ? `${(ev.cached / 1000).toFixed(1)}k` : ev.cached} cached` : "", ev.costKnown && ev.cost ? `$${ev.cost.toFixed(3)}` : ""]; // the context window has its own meter at the top of the panel
          c.meta.textContent = bits.filter(Boolean).join(" · ");
          c.meta.title = [c.who, ev.inKnown ? `${ev.in ?? 0} input tokens` : "Input tokens not reported", ev.outKnown ? `${ev.out ?? 0} output tokens` : "Output tokens not reported", ev.cachedKnown ? `${ev.cached ?? 0} cached tokens` : "Cached tokens not reported", ev.costKnown ? `$${(ev.cost ?? 0).toFixed(4)} reported cost` : "Cost not reported", ev.memoryBytes ? `${ev.memoryBytes} bytes of retrieved memory (not a token count)` : ""].filter(Boolean).join(" · ");
        }
        this.#choiceVault.show(c && !c.choicesDismissed ? c : undefined);
        this.#pendingChoices = c && !c.choicesDismissed && c.getChoices().length ? c : null;
        this.#suggestionTarget = c && !c.choicesDismissed ? c : null;
        this.#current = null;
        this.#setRunning(false);
        this.#pendingChoices?.setChoiceMode("ready");
        if (c && ev.at && ev.id && (isVoiceModeEnabled() || !this.#pendingChoices)) {
          send("g", "suggest", String(ev.at), ev.id, isVoiceModeEnabled() ? "1" : "0");
        }
        break;
      }
      case "suggestions":
        if (ev.summary && isVoiceModeEnabled()) send("w", "speak", ev.summary);
        if (!this.#running && this.#suggestionTarget && !this.#pendingChoices && ev.suggestions?.length === 2) {
          this.#suggestionTarget.setSuggestions(ev.suggestions);
          if (ev.in || ev.out || ev.cost) this.#suggestionTarget.meta.title += `\nSuggestions: ${ev.in ?? 0} in, ${ev.out ?? 0} out${ev.cost ? ` · $${ev.cost.toFixed(3)}` : ""}`;
        }
        break;
      case "voice-transcript": {
        const text = ev.text?.trim();
        const insertedInAnswer = text ? insertVoiceTranscript(text) : false;
        finishVoiceRequest();
        if (text && !insertedInAnswer) {
          this.#input.value = `${this.#input.value}${this.#input.value ? " " : ""}${text}`;
          this.#resizeInput();
          this.#syncSend();
          this.#input.focus();
          showVoiceStatus("Transcription added to the message box.");
        } else if (!text) {
          showVoiceStatus("Cartesia did not recognize any speech.");
        }
        break;
      }
      case "voice-error":
        finishVoiceRequest();
        showVoiceStatus(ev.text ?? "Voice request failed.");
        break;
      case "voice-audio":
        if (ev.text) playVoiceAudio(ev.text);
        break;
      case "stopped": {
        this.#processing.hidden = true;
        this.#finishToolCalls("Stopped");
        this.#expireCards();
        if (this.#current) {
          this.#current.flush();
          this.#current.setChoiceMode("inactive");
          if (ev.at) this.#current.setTime(ev.at);
          delete this.#current.box.dataset["streaming"];
          this.#current.meta.textContent = `${this.#current.who} · Stopped`;
        }
        this.#current = null;
        this.#setRunning(false);
        break;
      }
      case "error": {
        this.#processing.hidden = true;
        this.#finishToolCalls("Interrupted");
        this.#expireCards();
        if (this.#current) {
          this.#current.flush();
          this.#current.setChoiceMode("inactive");
          delete this.#current.box.dataset["streaming"];
        }
        const m = this.#message("Something went wrong", "chat-error");
        m.set(ev.text ?? "");
        const retry = el("button", "btn btn-sm chat-retry", "Retry");
        retry.type = "button";
        retry.addEventListener("click", () => {
          if (this.#running) return;
          this.#setRunning(true);
          send("g", "send", "retry", this.#shareOn ? "1" : "0");
        });
        m.box.append(retry);
        this.#current = null;
        this.#setRunning(false);
        break;
      }
    }
  }

  /** Closes the current folded run (its row stops saying "working") so the next tool call starts a new one. */
  #endSteps(): void {
    this.#steps?.settle();
    this.#steps = null;
  }

  /** The folded run tool calls are added to; a new one starts after any message or card. */
  #stepGroup(): StepGroup {
    if (!this.#steps) {
      this.#steps = new StepGroup();
      this.#log.append(this.#steps.box);
    }
    return this.#steps;
  }

  #finishToolCalls(label: string): void {
    this.#steps?.settle();
    this.#endSteps();
    for (const [id, call] of this.#toolCalls) {
      call.status.textContent = label;
      call.card.dataset["state"] = "incomplete";
      call.output.textContent = label;
      call.outputSection.hidden = false;
      this.#toolCalls.delete(id);
    }
  }
}

customElements.define("ph-chat", PhChat);
