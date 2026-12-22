// The start page: one box for giving Phoenix work. The same box can hand the task to computer
// control or search the web, so there is a single place to begin.
import type { PhChat, SavedChatSummary } from "./chat";
import { when } from "./chat-time";
import { el } from "./dom";
import { icon, type IconName } from "./icons";
import { send } from "./protocol";

type Where = "agent" | "computer" | "web";

interface Starter { label: string; text: string; icon: IconName }

const MODES: Record<Where, { placeholder: string; hint: string; button: string; starters: Starter[] }> = {
  agent: {
    placeholder: "Describe a task. Phoenix works in the browser and your files.",
    hint: "Asks before it submits, sends, pays or deletes in the browser.",
    button: "Start task",
    starters: [
      { label: "Research a topic", icon: "search", text: "Research this topic, compare several sources and save a short brief to Files: " },
      { label: "Compare options", icon: "chart", text: "Compare these options in a table with prices and links: " },
      { label: "Find matching jobs", icon: "briefcase", text: "Find recent job listings that fit my profile and list the best five with links. Role and location: " },
      { label: "Fill in a form", icon: "pen", text: "Fill in the form at this address with my saved details, and stop before submitting: " },
    ],
  },
  computer: {
    placeholder: "Describe what to do in an app. You choose what to share next.",
    hint: "Opens Live control. Nothing is shared until you press Start there.",
    button: "Set up",
    starters: [
      { label: "Work in one app", icon: "monitor", text: "In the shared window, " },
      { label: "Show me how", icon: "bulb", text: "Guide me, without clicking anything, through how to " },
    ],
  },
  web: { placeholder: "Search the web or enter an address", hint: "Opens in this tab.", button: "Go", starters: [] },
};

/** Saved titles are cut at this length (chatStoreTitleRunes in chat_store_windows.go). */
const SAVED_TITLE_LIMIT = 96;

export function initHome(): void {
  const form = document.querySelector<HTMLFormElement>("#home-form");
  const input = document.querySelector<HTMLTextAreaElement>("#home-search");
  const starters = document.querySelector<HTMLElement>("#home-starters");
  const hint = document.querySelector<HTMLElement>("#home-hint");
  const go = document.querySelector<HTMLButtonElement>("#home-go");
  const recent = document.querySelector<HTMLElement>("#home-recent");
  const app = document.querySelector<HTMLElement>("#app");
  if (!form || !input || !starters || !hint || !go || !recent || !app) return;
  const tabs = Array.from(form.querySelectorAll<HTMLButtonElement>("[data-where]"));
  let where: Where = "agent";

  const resize = (): void => { input.style.height = "auto"; input.style.height = `${input.scrollHeight}px`; };
  const sync = (): void => { go.disabled = input.value.trim() === ""; resize(); };

  const choose = (next: Where): void => {
    where = next;
    const mode = MODES[where];
    for (const tab of tabs) {
      const on = tab.dataset["where"] === where;
      tab.setAttribute("aria-checked", String(on));
      tab.tabIndex = on ? 0 : -1;
    }
    input.placeholder = mode.placeholder;
    hint.textContent = mode.hint;
    go.textContent = mode.button;
    starters.replaceChildren(...mode.starters.map((s) => {
      const b = el("button", "home-starter");
      b.type = "button";
      b.append(icon(s.icon, 14), el("span", undefined, s.label));
      b.addEventListener("click", () => {
        input.value = s.text;
        sync();
        input.focus();
        input.setSelectionRange(s.text.length, s.text.length);
      }, { passive: true });
      return b;
    }));
    sync();
  };

  const submit = (): void => {
    const text = input.value.trim();
    if (!text) return;
    if (where === "web") send("n", text);
    else if (where === "computer") send("c", "menu.live", text);
    else document.querySelector<PhChat>("#chat")?.ask(text);
    input.value = "";
    sync();
  };

  form.addEventListener("submit", (e) => { e.preventDefault(); submit(); });
  input.addEventListener("input", sync, { passive: true });
  input.addEventListener("keydown", (e) => {
    if (e.key !== "Enter" || e.shiftKey || e.isComposing) return;
    e.preventDefault();
    submit();
  });
  form.addEventListener("click", (e) => {
    const next = (e.target as Element | null)?.closest<HTMLElement>("[data-where]")?.dataset["where"];
    if (next) { choose(next as Where); input.focus(); }
  });
  form.addEventListener("keydown", (e) => {
    const at = tabs.indexOf(e.target as HTMLButtonElement);
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (at < 0 || !step) return;
    e.preventDefault();
    const tab = tabs[(at + step + tabs.length) % tabs.length]!;
    choose(tab.dataset["where"] as Where);
    tab.focus();
  });

  // The last few conversations, to carry on with.
  document.addEventListener("chatlist", (e) => {
    const items = (e as CustomEvent<SavedChatSummary[]>).detail.slice(0, 3);
    recent.hidden = items.length === 0;
    recent.querySelector(".home-recent-list")?.replaceChildren(...items.map((chat) => {
      const b = el("button", "home-recent-item");
      b.type = "button";
      b.append(icon("chat", 14), el("span", "home-recent-title", [...chat.title].length >= SAVED_TITLE_LIMIT ? `${chat.title}…` : chat.title), el("span", "home-recent-when", when(chat.updatedAt)));
      b.addEventListener("click", () => document.querySelector<PhChat>("#chat")?.open(chat.id), { passive: true });
      return b;
    }));
  });

  // Measured only while visible, so size the box again whenever the page is shown.
  new MutationObserver(() => { if (app.dataset["view"] === "home") resize(); }).observe(app, { attributes: true, attributeFilter: ["data-view"] });
  choose("agent");
}
