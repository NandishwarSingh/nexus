/** Talks to the hub. Every refusal arrives as a Refused with a sentence that can be shown as it is. */
export class Refused extends Error {
  code: number;
  constructor(code: number, text: string) { super(text); this.code = code; }
  /** The vault is locked. */
  get locked() { return this.code === 423; }
}
export const AWAY = 0;

export async function api<T = unknown>(method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE", path: string, body?: unknown, wait = 30000): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api/${path}`, { method, headers: body === undefined ? undefined : { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body), signal: AbortSignal.timeout(wait) });
  } catch { throw new Refused(AWAY, document.documentElement.hasAttribute("data-guest") ? "It can't be reached right now. Try again in a minute." : "The home lab can't be reached. Check that Tailscale is on."); }
  const type = res.headers.get("Content-Type") ?? "";
  if (!type.includes("json")) throw new Refused(res.status === 200 ? AWAY : res.status, res.status === 403 ? "The hub doesn't know this device." : "The home lab didn't answer properly.");
  const b = await res.json();
  if (!res.ok) throw new Refused(res.status, (b.error as string).replace(/^./, (c) => c.toUpperCase()).replace(/[^.?!]$/, "$&."));
  return b as T;
}
export const read = <T,>(path: string) => api<T>("GET", path);
