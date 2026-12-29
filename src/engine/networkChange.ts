import { tr } from "../i18n/index.ts";
import { keepPageFor } from "./pageUpdate.ts";
import { httpRaw } from "../lib/http.ts";
type Pending = { id: string; name: "dhcp" | "sqm" | "nikki"; remaining: number; ready?: boolean };
export type NetworkChangeDecision = "undo" | "confirm" | "expired";
type Decision = NetworkChangeDecision;
type ChangeName = keyof typeof names;
const names = { dhcp: tr("DHCP 绑定"), sqm: tr("SQM 队列"), nikki: tr("代理规则") };
// Mirrors safeops.Window; used for the brief interval before the 202 arrives.
const WINDOW_SECONDS = 30;

type Prompt = {
  choice: Promise<Decision>;
  decided(): Decision | null;
  setPending(p: Pending): void;
  dismiss(): void;
};

// The router accepts one staged change at a time, so mutations are applied in
// click order. A follow-up change (e.g. toggling the switch again right after
// confirming) still opens its dialog immediately; only the router write waits
// for the change already in flight to settle.
let changeQueue: Promise<void> = Promise.resolve();

// Mirrors the response of a manual rollback, for changes undone before they
// were ever sent to the router.
function undoneResponse(): Response {
  return new Response(JSON.stringify({ ok: false, rolledBack: true, error: tr("已还原") }), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

// The dialog opens before the request, so the confirmation is visible right
// after a click; the countdown resyncs to the server's remaining window once
// the staged change is acknowledged.
function openPrompt(name: ChangeName, onDecision?: (decision: NetworkChangeDecision) => void): Prompt {
  let deadline = Date.now() + WINDOW_SECONDS * 1000;
  let ready = false;
  let closed = false;
  let decided: Decision | null = null;
  let timer = 0;
  let resolveChoice!: (decision: Decision) => void;
  const choice = new Promise<Decision>((resolve) => {
    resolveChoice = resolve;
  });

  const dialog = document.createElement("dialog");
  dialog.className = "network-change";
  dialog.setAttribute("aria-labelledby", "network-change-title");
  const title = document.createElement("h2");
  title.id = "network-change-title";
  title.textContent = tr("保留{0}更改？", names[name]);
  const status = document.createElement("p");
  const undo = document.createElement("button");
  undo.textContent = tr("立即还原");
  undo.autofocus = true;
  const confirm = document.createElement("button");
  confirm.textContent = tr("保留更改");

  function cleanup() {
    if (closed) return;
    closed = true;
    clearInterval(timer);
    if (dialog.open) dialog.close();
    dialog.remove();
  }
  function finish(decision: Decision) {
    if (closed) return;
    decided = decision;
    cleanup();
    onDecision?.(decision);
    resolveChoice(decision);
  }
  function tick() {
    // Always trust the server deadline once it is known; background timers may throttle.
    const left = Math.ceil((deadline - Date.now()) / 1000);
    if (left <= 0) return finish("expired");
    status.textContent = ready
      ? tr("线路检查通过，{0} 秒后自动还原", left)
      : tr("正在应用更改，{0} 秒后自动还原", left);
  }
  undo.onclick = () => finish("undo");
  confirm.onclick = () => finish(Date.now() >= deadline ? "expired" : "confirm");
  dialog.oncancel = e => {
    e.preventDefault();
    finish("undo");
  };
  dialog.append(title, status, undo, confirm);
  document.body.append(dialog);
  dialog.showModal();
  timer = window.setInterval(tick, 500);
  tick();

  return {
    choice,
    decided: () => decided,
    setPending(p: Pending) {
      if (closed) return;
      deadline = Date.now() + (p.remaining - 1) * 1000;
      ready = true;
      tick();
    },
    dismiss: cleanup,
  };
}

function earlyName(url: string): ChangeName | null {
  if (url.startsWith("/api/v1/dhcp/")) return "dhcp";
  if (url.startsWith("/api/v1/nikki/")) return "nikki";
  if (url.startsWith("/api/v1/system/sqm")) return "sqm";
  return null;
}

export function networkChange(
  url: string,
  init: RequestInit,
  opts?: { onDecision?: (decision: NetworkChangeDecision) => void }
): Promise<Response> {
  return keepPageFor(runChange(url, init, opts?.onDecision));
}

async function runChange(
  url: string,
  init: RequestInit,
  onDecision?: (decision: NetworkChangeDecision) => void
): Promise<Response> {
  const name = earlyName(url);
  const prompt = name ? openPrompt(name, onDecision) : null;
  // Reserve this change's place in the queue before waiting for the previous one.
  let release!: () => void;
  const turn = new Promise<void>((resolve) => {
    release = resolve;
  });
  const previous = changeQueue;
  changeQueue = previous.then(() => turn);
  try {
    await previous;
    // Undone (or expired) before it ever reached the router: nothing to apply.
    const early = prompt?.decided() ?? null;
    if (early === "undo" || early === "expired") {
      prompt?.dismiss();
      return undoneResponse();
    }
    let response: Response;
    try {
      response = await httpRaw(url, {
        method: init.method,
        headers: init.headers as Record<string, string> | undefined,
        body: init.body,
        timeoutMs: 40_000,
      });
    } catch (err) {
      prompt?.dismiss();
      throw err;
    }
    if (response.status !== 202) {
      prompt?.dismiss();
      return response;
    }
    const { pending } = (await response.json()) as { pending: Pending };
    if (!pending || !/^[a-f0-9]{32}$/.test(pending.id) || !Object.hasOwn(names, pending.name) ||
        !Number.isInteger(pending.remaining) || pending.remaining < 2 || pending.remaining > 30) {
      prompt?.dismiss();
      throw new Error(tr("无法校验变更，请等待自动还原"));
    }
    const live = prompt ?? openPrompt(pending.name as ChangeName, onDecision);
    live.setPending(pending);
    const action = await live.choice;
    if (action === "expired") throw new Error(tr("未确认更改，请等待自动还原"));
    return await httpRaw("/api/v1/recovery", {
      method: "POST",
      body: { action, id: pending.id },
      timeoutMs: 26_000,
    });
  } finally {
    release();
  }
}
