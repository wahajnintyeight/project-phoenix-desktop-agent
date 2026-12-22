// The empty conversation. Beside a web page it offers things to do with that page; anywhere
// else those would have nothing to act on, so it says what the panel is for instead. CSS picks
// one from the current view.
import { el } from "./dom";
import { icon, type IconName } from "./icons";

const IDEAS: readonly [string, IconName][] = [
  ["Summarise this page", "page"],
  ["What are the key points here?", "list"],
  ["Draft a short reply to this", "pen"],
];

export function fillEmptyChat(box: HTMLElement, pick: (text: string) => void): void {
  const page = el("div", "chat-empty-page");
  const ideas = el("div", "chat-ideas");
  for (const [text, glyph] of IDEAS) {
    const b = el("button", "chat-idea");
    b.type = "button";
    const mark = el("span", "chat-idea-mark");
    mark.append(icon(glyph, 16));
    b.append(mark, el("span", "chat-idea-text", text), icon("chevronRight", 14));
    b.addEventListener("click", () => pick(text), { passive: true });
    ideas.append(b);
  }
  page.append(
    el("h2", undefined, "Work on this page"),
    el("p", undefined, "Ask about what you are reading, or have Phoenix click and type for you."),
    ideas,
  );
  const idle = el("div", "chat-empty-idle");
  idle.append(
    el("h2", undefined, "Nothing running"),
    el("p", undefined, "Give Phoenix a task and each step shows here. You can add instructions or stop it at any time."),
  );
  box.append(document.createElement("ph-setup-card"), page, idle); // the card replaces the rest until a model is connected
}
