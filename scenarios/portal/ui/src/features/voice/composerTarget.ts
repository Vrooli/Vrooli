export type ComposerAction = "focus" | "insert" | "undo" | "send" | "release";

export type ComposerRequest = { action: ComposerAction; text?: string };

export function composerRequest(raw: string, focused: boolean, speech: boolean): ComposerRequest | null {
  const value = raw.trim();
  const command = value.toLowerCase().replace(/[.!?]$/, "").replace(/\s+/g, " ");
  // Streaming recognition can split a compound noun across tokens. Only
  // normalize the editor name for focus, never the submission command.
  const field = /^focus (?:the )?(.+)$/.exec(command)?.[1]?.replace(/\s+/g, "");
  if (field === "messageinput" || field === "textinput") return { action: "focus" };
  if (focused && command === "undo dictation") return { action: "undo" };
  if (command === "send message") return { action: "send" };
  if (command === "return to portal" || command === "stop dictation") return { action: "release" };
  if (!focused || !value) return null;
  const literal = /^(?:literal|dictate)[,:]?\s+(.+)$/is.exec(value);
  if (literal?.[1]) return { action: "insert", text: literal[1] };
  return speech ? { action: "insert", text: value } : null;
}

// A WindowProxy survives navigation. The viewer disposes this binding on
// every load, including reloads to the same origin. A late ACK has no effect.
export class ComposerTarget {
  private session = "";
  private pending?: (ok: boolean) => void;
  private disposed = false;

  constructor(private child: Window, private origin: string) {}

  private live() { return !this.disposed; }

  get focused() { return !!this.session; }

  dispose() {
    this.disposed = true;
    this.pending?.(false);
    this.session = "";
  }

  async perform(request: ComposerRequest, input: "typed" | "speech" = "speech"): Promise<boolean> {
    const { action, text } = request;
    if (this.disposed || this.pending || document.hidden || (action !== "focus" && !this.session)) return false;
    const session = action === "focus" ? crypto.randomUUID() : this.session;
    const id = crypto.randomUUID();
    const ok = await new Promise<boolean>(resolve => {
      const finish = (confirmed: boolean) => {
        clearTimeout(timer);
        clearTimeout(receipt);
        window.removeEventListener("message", receive);
        this.pending = undefined;
        resolve(confirmed);
      };
      const receive = (event: MessageEvent) => {
        if (event.source !== this.child || event.origin !== this.origin) return;
        const payload: unknown = event.data;
        if (!payload || typeof payload !== "object") return;
        const data = payload as Record<string, unknown>;
        if (data.channel !== "vrooli.composer.result.v1" || data.id !== id || data.session !== session) return;
        finish(data.ok === true);
      };
      // Reconcile a missing insertion ACK with a read-only lookup. Never
      // retransmit the draft, and never retry a command or a send.
      const receipt = action === "insert" ? window.setTimeout(() => {
        if (!this.live() || document.hidden) { finish(false); return; }
        try {
          this.child.postMessage({ channel: "vrooli.composer.v1", id, session, action: "receipt" }, this.origin);
        } catch { finish(false); }
      }, 1500) : undefined;
      const timer = window.setTimeout(() => finish(false), 6500);
      this.pending = finish;
      window.addEventListener("message", receive);
      try {
        this.child.postMessage({ channel: "vrooli.composer.v1", id, session, action, input,
          ...(action === "insert" ? { text } : {}) }, this.origin);
      } catch { finish(false); }
    });
    this.session = ok && this.live() && action !== "release" ? session : "";
    return ok && this.live();
  }
}
