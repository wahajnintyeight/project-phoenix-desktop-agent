// <ph-trusted-sites>: sites where the user chose "Always approve" at the checkpoint.
import { el } from "./dom";
import { send } from "./protocol";

export class PhTrustedSites extends HTMLElement {
  set data(sites: string[]) {
    this.hidden = sites.length === 0;
    const list = el("ul", "flex flex-col gap-1");
    for (const site of sites) {
      const item = el("li", "flex items-center justify-between gap-3 text-sm");
      const remove = el("button", "btn btn-quiet btn-sm", "Ask again");
      remove.type = "button";
      remove.setAttribute("aria-label", `Ask again before submitting on ${site}`);
      remove.addEventListener("click", () => send("v", "revokesite", site), { passive: true });
      item.append(el("span", undefined, site), remove);
      list.append(item);
    }
    this.replaceChildren(el("p", "text-sm font-medium", "Always approved (payments and deletions still ask)"), list);
  }
}

customElements.define("ph-trusted-sites", PhTrustedSites);
