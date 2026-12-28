import { Refused, api } from "./api";
import { set as setStore, get as getStore } from "./store";

/* Sends files to the home lab in pieces. Each piece carries its checksum, and the hub knows
 * how far every file got, so a lost connection or a closed app only costs the last piece. */

export interface Entry { path: string; size: number }
export interface Part { title: string; by?: string; season?: number; episode?: number; track?: number; file: Entry; subs?: Entry[] | null }
export interface Work { kind: "film" | "series" | "album"; title: string; by?: string; year?: number; quality?: string; langs?: string[] | null; parts: Part[]; cover?: Entry | null; size: number }
export interface Doc { kind: "document" | "chat" | "media"; title: string; file: Entry; files?: Entry[] | null; size: number }
export interface Sorted { works: Work[] | null; docs: Doc[] | null; left: { file: Entry; why: string }[] | null }

export const PIECE = 4 << 20;

export interface Task { name: string; file: File; path: string; personal: boolean; done: (key: string, ids: Record<string, string>) => Promise<void> }
/** Turns what the owner agreed to into files to send, in the order they depend on each other. */
export function tasks(works: Work[], docs: Doc[], files: Map<string, File>): Task[] {
  const out: Task[] = [];
  const put = (e: Entry | null | undefined, name: string, personal: boolean, done: Task["done"]) => { const f = e && files.get(e.path); if (f) out.push({ name, file: f, path: e.path, personal, done }); };
  const finish = (key: string, body: unknown) => api<{ id: string }>("POST", `uploads/${key}/finish`, body, 600000);
  for (const w of works) {
    const bare = { ...w, parts: [], cover: null };
    w.parts.forEach((p, k) => {
      put(p.file, w.kind === "film" ? w.title : `${w.title}: ${p.title}`, false, async (key, ids) => { ids[p.file.path] = (await finish(key, { As: "part", Work: bare, Part: { ...p, subs: null } })).id; });
      for (const s of p.subs ?? []) put(s, `Subtitles for ${p.title || w.title}`, false, async (key, ids) => { if (ids[p.file.path]) await finish(key, { As: "beside", To: ids[p.file.path], Kind: "subs", Name: s.path }); });
      if (k === 0) put(w.cover, `Cover of ${w.title}`, false, async (key, ids) => { if (ids[p.file.path]) await finish(key, { As: "beside", To: ids[p.file.path], Kind: "cover", Name: w.cover!.path }); });
    });
  }
  for (const d of docs) {
    put(d.file, d.title, true, async (key) => { await finish(key, { As: "doc", Doc: { ...d, files: null } }); });
    for (const f of d.files ?? []) put(f, `${d.title}: ${base(f.path)}`, true, async (key) => { await finish(key, { As: "side", Chat: d.title, Name: base(f.path) }); });
  }
  return out;
}
export const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);

const hex = (b: ArrayBuffer) => [...new Uint8Array(b)].map((x) => x.toString(16).padStart(2, "0")).join("");
export async function keyOf(path: string, size: number, changed: number) {
  return hex(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(`${path}\0${size}\0${changed}`))).slice(0, 32);
}

export interface Progress { phase: "idle" | "sending" | "paused" | "waiting" | "done"; total: number; sent: number; files: number; finished: number; name: string; speed: number; failed: { name: string; why: string }[]; reason: string }
const IDLE: Progress = { phase: "idle", total: 0, sent: 0, files: 0, finished: 0, name: "", speed: 0, failed: [], reason: "" };
let progress = IDLE;
const subs = new Set<() => void>();
export const watchUpload = (f: () => void) => { subs.add(f); return () => { subs.delete(f); }; };
export const uploadNow = () => progress;
const say = (p: Partial<Progress>) => { progress = { ...progress, ...p }; subs.forEach((f) => f()); };

let queue: Task[] = [];
let running = false;
let lock: { release(): Promise<void> } | null = null;
const marks: [number, number][] = [];
function moved(n: number) {
  const now = performance.now();
  const sent = progress.sent + n;
  marks.push([now, sent]);
  while (marks.length > 2 && now - marks[0][0] > 20000) marks.shift();
  const [t0, s0] = marks[0];
  say({ sent, speed: now - t0 > 1500 ? Math.max(0, (sent - s0) / ((now - t0) / 1000)) : progress.speed });
}
async function awake(on: boolean) {
  try {
    if (on && !lock && "wakeLock" in navigator && !document.hidden) lock = await navigator.wakeLock.request("screen");
    if (!on) { await lock?.release(); lock = null; }
  } catch { /* the screen may go off, and it carries on when it's back */ }
}
const wait = (ms: number) => new Promise<void>((r) => { const t = setTimeout(end, ms); function end() { clearTimeout(t); removeEventListener("online", end); r(); } addEventListener("online", end); });
const guard = (e: BeforeUnloadEvent) => e.preventDefault();

async function send(t: Task, ids: Record<string, string>) {
  const { file } = t, key = await keyOf(t.path, file.size, file.lastModified);
  const q = `size=${file.size}${t.personal ? "&personal=1" : ""}`;
  let at = (await api<{ at: number }>("GET", `uploads/${key}?${q}`)).at;
  let counted = at; moved(at);
  while (at < file.size || file.size === 0) {
    if (progress.phase === "paused") { moved(-counted); throw new Paused(); }
    const piece = await file.slice(at, at + PIECE).arrayBuffer().catch(() => { throw new Refused(400, "The file can't be read. It may have been moved."); });
    const sum = hex(await crypto.subtle.digest("SHA-256", piece));
    let res: Response;
    try { res = await fetch(`/api/uploads/${key}?${q}&at=${at}`, { method: "PUT", headers: { "Content-Type": "application/octet-stream", "X-Piece-Sha256": sum }, body: piece, signal: AbortSignal.timeout(180000) }); }
    catch { moved(-counted); throw new Refused(0, "The home lab can't be reached."); }
    if (res.status === 409) { const x = Number(res.headers.get("X-At")); moved(x - at); counted += x - at; at = x; continue; }
    if (!res.ok) {
      moved(-counted);
      const b = await res.json().catch(() => ({ error: "" }));
      throw new Refused(res.status, b.error || "The home lab refused it.");
    }
    at = ((await res.json()) as { at: number }).at; moved(at - counted); counted = at;
    if (file.size === 0) break;
  }
  await t.done(key, ids);
}
class Paused extends Error {}

const ids: Record<string, string> = {};
async function run() {
  if (running) return;
  running = true; document.documentElement.dataset.busy = "1"; addEventListener("beforeunload", guard); void awake(true); marks.length = 0;
  let tries = 0;
  while (queue.length && (progress.phase as string) !== "paused") {
    const t = queue[0];
    say({ phase: "sending", name: t.name, reason: "" });
    try { await send(t, ids); queue.shift(); tries = 0; say({ finished: progress.finished + 1 }); }
    catch (e) {
      if (e instanceof Paused) break;
      const r = e as Refused;
      if (r.code === 0 || r.code === 502 || r.code === 503 || r.code === 504) {
        // Away for a moment. It tries again by itself, a little later each time.
        say({ phase: "waiting", reason: "The home lab is out of reach. It carries on by itself." });
        await wait(Math.min(60000, 2000 * 2 ** tries++));
        if ((progress.phase as string) === "paused") break;
        continue;
      }
      if (r.code === 423 || r.code === 507) { say({ phase: "paused", reason: r.code === 423 ? "Your vault is locked. Open it and carry on." : "The home lab is full." }); break; }
      queue.shift(); say({ failed: [...progress.failed, { name: t.name, why: r.message }], total: progress.total - t.file.size });
    }
  }
  running = false; delete document.documentElement.dataset.busy; void awake(false); removeEventListener("beforeunload", guard);
  if (!queue.length) { say({ phase: "done", speed: 0, name: "" }); setStore({ rev: getStore().rev + 1 }); }
}
export function start(list: Task[]) {
  const on = progress.phase !== "idle" && progress.phase !== "done";
  if (!on) progress = IDLE;
  queue.push(...list);
  say({ phase: "sending", total: progress.total + list.reduce((s, t) => s + t.file.size, 0), files: progress.files + list.length });
  void run();
}
export const pause = () => say({ phase: "paused", reason: "" });
export const resume = () => { say({ phase: "sending", reason: "" }); void run(); };
export const clear = () => { queue = []; progress = IDLE; subs.forEach((f) => f()); };
document.addEventListener("visibilitychange", () => { if (!document.hidden && running) void awake(true); });

/* ----------------------------------------------------------- picking files -- */

export interface Picked { files: Map<string, File>; entries: Entry[] }
export function fromInput(list: FileList | File[]): Picked {
  const files = new Map<string, File>();
  for (const f of list) files.set(f.webkitRelativePath || f.name, f);
  return { files, entries: [...files].map(([path, f]) => ({ path, size: f.size })) };
}
export async function fromDrop(d: DataTransfer): Promise<Picked> {
  const roots = [...d.items].map((i) => i.webkitGetAsEntry?.()).filter((x): x is FileSystemEntry => !!x);
  if (!roots.length) return fromInput(d.files);
  const files = new Map<string, File>();
  const walk = async (e: FileSystemEntry): Promise<void> => {
    if (e.isFile) { files.set(e.fullPath.replace(/^\//, ""), await new Promise<File>((ok, no) => (e as FileSystemFileEntry).file(ok, no))); return; }
    const r = (e as FileSystemDirectoryEntry).createReader();
    for (;;) {
      const some = await new Promise<FileSystemEntry[]>((ok, no) => r.readEntries(ok, no));
      if (!some.length) return;
      for (const x of some) await walk(x);
    }
  };
  for (const r of roots) await walk(r);
  return { files, entries: [...files].map(([path, f]) => ({ path, size: f.size })) };
}
export const sortFiles = (entries: Entry[]) => api<{ sorted: Sorted; free: number; locked: boolean }>("POST", "uploads/sort", entries, 60000);
export function lasts(sec: number) {
  if (!isFinite(sec)) return "";
  if (sec < 60) return "under a minute";
  if (sec < 5400) return `${Math.round(sec / 60)} min`;
  const h = sec / 3600;
  return h < 48 ? `${h < 10 ? h.toFixed(1).replace(".0", "") : Math.round(h)} hours` : `${Math.round(h / 24)} days`;
}
