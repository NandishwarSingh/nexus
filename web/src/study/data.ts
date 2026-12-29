import { useSyncExternalStore } from "react";
import { type Refused, api, read } from "../api";
import { type Item, byId, guest } from "../data";
import { canKeep, fail, onAfter, onLearnt } from "../store";
import { drawings } from "./drawings";
import { type Marks, arrange } from "./rules";

/* Study mode: posts and questions about what the owner is studying, next to the feed. The posts come
 * from the owner's own folder on the hub (deploy/study.example.json shows the shape), and what was
 * answered is in the vault. */

export type Mode = "study" | "mixed" | "fun";
export type Tint = "sky" | "sand" | "sea" | "violet" | "leaf" | "clay" | "rose";
export interface Subject { id: string; name: string; chip?: string; line: string; tint: Tint; modules: string[] }
/** Where a post comes from. "instead" says why it isn't the obvious place. */
export interface From { name: string; url: string; instead?: string }
interface Base {
  id: string; sub: string; about?: string; title: string; from?: From;
  /** Which module of the subject it belongs to, from 1. */
  module: number;
  /** Takes the place of the module on the card. */
  note?: string;
}
export interface Video extends Base { kind: "video"; yt: string; img: string; by: string; views: string; age: string; len: string; why: string }
export interface Step { text: string; note?: string; next?: string; row?: { name: string; cells: string[]; yes: boolean } }
export interface Lesson extends Base { kind: "lesson" | "solved"; art: string; steps: Step[]; marks?: string }
export interface Question extends Base { kind: "question" | "lie"; art: string; step?: number; ask: string; options: { text: string; roast?: string }[]; right: number; yes: string; explain: string }
export interface Short extends Base { kind: "short"; beats: string[]; beat?: number }
export type Post = Video | Lesson | Question | Short;
export type Big = Exclude<Post, Short>;
interface Book {
  subjects: Subject[]; posts: Post[];
  /** The posts home shows, best first. The others are only on their subject's page. */
  order: string[];
  /** The name of the filter for posts that say where they come from. */
  from?: string;
  /** What is said to a second, third and later wrong answer, and the language of it. */
  again: string[]; voice?: string;
}
interface Study extends Book { by: Record<string, Post>; marks: Marks; mode: Mode; ready: boolean }

const modes: Mode[] = ["study", "mixed", "fun"];
const saved = () => { try { return modes.find((m) => m === localStorage.getItem("nexus-mode")); } catch { return; } };
let state: Study = { subjects: [], posts: [], order: [], again: [], by: {}, marks: {}, mode: saved() ?? "mixed", ready: false };
const subs = new Set<() => void>();
function set(p: Partial<Study>) { state = { ...state, ...p }; subs.forEach((f) => f()); }
export const study = () => state;
export const useStudy = <T,>(pick: (s: Study) => T): T => useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => pick(state));

export const subject = (id: string) => state.subjects.find((s) => s.id === id);
export function choose(mode: Mode) { try { localStorage.setItem("nexus-mode", mode); } catch { /* it lasts until the app closes */ } set({ mode }); }

/* ------------------------------------------------------------------ loading -- */

/** The study videos play in the app's own player, so it has to know them. */
function introduce(posts: Post[]) {
  for (const p of posts) if (p.kind === "video") {
    byId[p.id] = { id: p.id, kind: "video", study: true, title: p.title, by: p.by, site: "YouTube", topic: "", slot: "like", because: "", why: p.why, path: [], len: p.len, yt: p.yt, img: p.img, url: `https://www.youtube.com/watch?v=${p.yt}` } satisfies Item;
  }
}
function put(book: Book, p: Partial<Study> = {}) {
  introduce(book.posts);
  set({ ...book, by: Object.fromEntries(book.posts.map((x) => [x.id, x])), ready: true, ...p });
}

/* The posts stay on the phone like the feed does, so home stands at once. What was answered doesn't. */
const KEPT = "/last-study";
const shelf = async () => ("caches" in window ? caches.open("feed-1") : undefined);
async function kept(): Promise<{ book: Book; drawings: string } | undefined> {
  try { const r = await (await shelf())?.match(KEPT); return r && (await r.json()); } catch { return; }
}

let asked = false;
/** Shows what the phone has, then asks the hub. The order on screen stays as it is until the next opening. */
export async function openStudy() {
  if (guest || asked) return;
  asked = true;
  if (!state.ready) { const k = await kept(); if (k?.book?.posts?.length && !state.ready) { put(k.book); void drawings(k.drawings); } }
  try {
    const r = await read<{ posts: Book; drawings: string; marks: Marks }>("study");
    const best = arrange(r.posts.order, r.marks), was = state.order.filter((id) => best.includes(id));
    put(r.posts, { marks: r.marks, order: state.ready && was.length ? [...was, ...best.filter((id) => !was.includes(id))] : best });
    void drawings(r.drawings);
    await (await shelf())?.put(KEPT, new Response(JSON.stringify({ book: { ...r.posts, order: best }, drawings: r.drawings }), { headers: { "Content-Type": "application/json" } }));
  } catch (e) {
    if ((e as Refused).code === 404) { set({ ready: false }); await (await shelf())?.delete(KEPT); } else if ((e as Refused).code) fail(e);
  } finally { asked = false; }
}

/* A question may have come due while the app was put away. */
if (typeof document !== "undefined") document.addEventListener("visibilitychange", () => { if (!document.hidden && state.ready) set({ marks: { ...state.marks } }); });

/* ------------------------------------------------------------------ answers -- */

/** Changes the screen at once and the vault after it. If it can't be kept, the screen goes back and says so. */
function note(id: string, now: Marks[string], body: { state: string } | { saved: boolean }) {
  const before = state.marks[id];
  set({ marks: { ...state.marks, [id]: { ...before, ...now } } });
  api("PUT", `study/${encodeURIComponent(id)}`, body).catch((e) => {
    const { [id]: _, ...rest } = state.marks;
    set({ marks: before ? { ...rest, [id]: before } : rest });
    fail(e);
  });
}
export function answer(id: string, right: boolean) {
  const misses = (state.marks[id]?.misses ?? 0) + (right ? 0 : 1);
  note(id, { state: right ? "right" : "wrong", misses, at: new Date().toISOString() }, { state: right ? "right" : "wrong" });
}
/** Having read something is only noted when it can be, without asking for the password. */
export function done(id: string) { if (canKeep() && state.marks[id]?.state !== "read") note(id, { state: "read", at: new Date().toISOString() }, { state: "read" }); }
export function keep(id: string) { const saved = !state.marks[id]?.saved; note(id, { saved }, { saved }); return saved; }

/** The posts with all of these words in them, the ones with them in the name first. */
export function find(q: string): Post[] {
  const words = q.toLowerCase().split(/\s+/).filter((w) => w.length > 1);
  if (!words.length) return [];
  const has = (text: string) => words.every((w) => text.includes(w));
  const hits = state.posts.flatMap((p) => {
    const name = p.title.toLowerCase(), about = `${subject(p.sub)?.name} ${subject(p.sub)?.modules[p.module - 1]}`.toLowerCase();
    const body = p.kind === "video" ? p.why : p.kind === "short" ? p.beats.join(" ") : "ask" in p ? `${p.ask} ${p.options.map((o) => o.text).join(" ")} ${p.explain}` : p.steps.map((s) => s.text).join(" ");
    const rank = has(name) ? 0 : has(`${name} ${about}`) ? 1 : has(`${name} ${about} ${body.toLowerCase()}`) ? 2 : -1;
    return rank < 0 ? [] : [{ p, rank }];
  });
  return hits.sort((a, b) => a.rank - b.rank).map((h) => h.p);
}

/* ------------------------------------------------------------- what's next -- */

/** Where somebody is in a list of posts: the ones they came from, or the questions due today. */
let line: { ids: string[]; due: boolean } = { ids: [], due: false };
export const walk = (ids: string[], due = false) => { line = { ids, due }; };
export function step(id: string) {
  const at = line.ids.indexOf(id);
  const ids = at < 0 ? state.order : line.ids, i = ids.indexOf(id);
  return { next: i < 0 ? undefined : ids[i + 1], due: at >= 0 && line.due ? { at: at + 1, of: line.ids.length } : undefined };
}

onLearnt(done);
/** After a study video come the others of its subject, then the rest. Never what YouTube would pick. */
onAfter((id) => {
  const p = state.by[id];
  if (p?.kind !== "video") return null;
  const others = state.posts.filter((o) => o.kind === "video" && o.id !== id);
  return [...others.filter((o) => o.sub === p.sub), ...others.filter((o) => o.sub !== p.sub)].map((o) => o.id);
});
