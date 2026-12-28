// Sample answers for the requests Aquila's components make on their own.
const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();
const WORK = [
  ["Read", "src/checkout/retry.ts"], ["Search", "requestKey, 6 matches in 3 files"], ["Read", "src/payments/client.ts"],
  ["Bash", "npm test -- payments --repeat 20"], ["Update", "src/checkout/retry.ts, 3 lines"], ["Write", "test/payments/timeout.test.ts"], ["Bash", "npm test -- payments"],
];
let tabRequest = false;
export const requestTab = () => { tabRequest = true; };

const all = ((globalThis as Record<string, unknown>).__pieceAnswers ??= {}) as Record<string, unknown>;
all.aquila = (url: string, init?: RequestInit) => {
  if (url.endsWith("/browser/hosts/access")) {
    const { action } = JSON.parse(String(init?.body ?? "{}")) as { action: string };
    const expires_at = new Date(Date.now() + 5 * 60_000).toISOString();
    if (action === "check") return tabRequest ? { request_id: "sample", expires_at } : new Response(null, { status: 204 });
    tabRequest = false;
    return { expires_at };
  }
  if (url.includes("/api/v1/auth/")) return { access_token: "sample", expires_at: new Date(Date.now() + 86_400_000).toISOString() };
  if (url.includes("/browser/hosts")) return { hosts: [{ id: "h1", label: "your computer", online: true }] };
  if (/GetRange$/.test(url)) return { events: WORK.map(([label, text], i) => ({ id: `w${i}`, sessionId: "s1", source: "claude_hook", role: "assistant", kind: "tool_call", label, text, sequence: String(i + 2), createdAt: ago(300 - i * 4), occurredAt: ago(300 - i * 4) })) };
  return {};
};
