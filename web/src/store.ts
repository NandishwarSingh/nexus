import { useSyncExternalStore } from "react";
import { Refused, api, read } from "./api";
import { type Boot, type Marks, type Vault, boot, byId, guest, learn, mix, topicOf } from "./data";

export interface State extends Marks {
  /** What the app is doing about its data. */
  phase: "loading" | "ready" | "failed";
  problem: string;
  /** The home lab is out of reach and this is the phone's own copy. */
  away: boolean;
  at: string;
  vault: Vault;
  claude: boolean;
  feed: { name: string; ids: string[]; more: boolean; loading: boolean };
  now: string | null;
  playing: boolean;
  /** Asked to play, no sound yet. Podcasts and stations can take a few seconds. */
  starting: boolean;
  queue: string[];
  /** It played to its end, and the next one waits a moment. */
  ended: boolean;
  /** The video fills the screen. */
  full: boolean;
  /** The song somebody is choosing a playlist for. */
  listing: string | null;
  /** Changes when the hub's lists do, so pages that show them look again. */
  rev: number;
  /** What the line at the top of the feed needs. */
  top: { vault: Vault; away: boolean; at: string; stale: boolean };
}
let state: State = {
  phase: "loading", problem: "", away: false, at: "", votes: {}, saved: [], seen: [], muted: [], followed: [], kept: {}, vault: { open: false, password: false, board: false }, claude: false,
  feed: { name: "", ids: [], more: true, loading: false }, now: null, playing: false, starting: false, queue: [], ended: false, full: false, listing: null, rev: 0, top: { vault: { open: true, password: true, board: false }, away: false, at: "", stale: false },
};
const subs = new Set<() => void>();
export const get = () => state;
export function set(p: Partial<State>) {
  state = { ...state, ...p };
  if (p.vault || p.away !== undefined || p.at !== undefined) state.top = { vault: state.vault, away: state.away, at: state.at, stale: false };
  subs.forEach((f) => f());
}
export function useStore<T>(pick: (s: State) => T): T {
  return useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => pick(state));
}

/* Something the owner should know that no page asked for, such as a like that couldn't be kept. */
let say: (text: string) => void = () => {};
export const onSay = (f: (text: string) => void) => { say = f; };
const fail = (e: unknown) => {
  const x = e as Refused;
  if (x.locked) { set({ vault: { ...state.vault, open: false } }); say("Your vault is locked, so that wasn't kept. Unlock it first."); } else say(x.message);
};

/* -------------------------------------------------------------------- feed -- */

function take(b: Boot, away: boolean) {
  set({ phase: "ready", problem: "", away, at: b.at, ...b.marks, vault: b.vault, claude: b.claude, feed: { name: b.feed.name, ids: learn(b.feed.items), more: !away && b.feed.items.length > 0, loading: false }, rev: state.rev + 1 });
}
export async function load() {
  try { const { boot: b, away } = await boot(); take(b, away); }
  catch (e) { if (state.phase === "ready") fail(e); else set({ phase: "failed", problem: (e as Error).message }); }
}

/* After half an hour away there is something new. At the top of a quiet feed it just
 * appears, further down it waits to be asked. */
export function back() {
  if (state.phase !== "ready") return;
  const old = Date.now() - Date.parse(state.at) > 30 * 60e3;
  if (state.away || (old && scrollY < 200 && !state.now)) void load();
  else if (old && !state.top.stale) set({ top: { ...state.top, stale: true } } as Partial<State>);
}

export async function more() {
  const f = state.feed;
  if (f.loading || !f.more) return;
  set({ feed: { ...f, loading: true } });
  try {
    const r = await api<{ name: string; items: Boot["feed"]["items"] }>("GET", `feed?name=${f.name}&at=${f.ids.length}&n=20`);
    // The hub forgets old feeds. A new name means it started over, so only what's new counts.
    const got = learn(r.items).filter((i) => !state.feed.ids.includes(i));
    set({ feed: { name: r.name, ids: [...state.feed.ids, ...got], more: r.items.length > 0 && got.length > 0, loading: false } });
  } catch (e) { set({ feed: { ...state.feed, loading: false, more: false } }); fail(e); }
}

/* What was on screen goes back in small groups, so tomorrow's feed doesn't repeat it. */
const shown = new Map<string, string>(), told = new Set<string>();
let timer = 0;
export function show(id: string) {
  if (told.has(id) || guest || !state.vault.open || state.away) return;
  told.add(id); shown.set(id, byId[id]?.slot ?? "");
  clearTimeout(timer);
  timer = window.setTimeout(() => {
    const l = [...shown].map(([ID, Slot]) => ({ ID, Slot })); shown.clear();
    if (l.length) api("POST", "shown", l).catch(() => {});
  }, 2500);
}

/* ------------------------------------------------------------------- marks -- */

const without = <T,>(a: T[], x: T) => a.filter((y) => y !== x);
/** Changes the screen at once and the hub after it. If the hub says no, the screen goes back. */
function change(p: Partial<State>, back: Partial<State>, call: () => Promise<unknown>, then: () => void = () => {}) {
  set(p);
  if (guest) return; // A visitor's taps last until they leave.
  call().then(then, (e) => { set(back); fail(e); });
}
export function toggle(key: "saved" | "muted" | "followed", id: string) {
  const had = state[key].includes(id), before = state[key];
  change({ [key]: had ? without(before, id) : [id, ...before] } as Partial<State>, { [key]: before } as Partial<State>, () =>
    key === "saved" ? api(had ? "DELETE" : "PUT", `marks/${id}/save`) : api("PATCH", `topics/${id}`, { [key]: !had }));
}
export function vote(id: string, v: "up" | "down" | undefined) {
  const before = state.votes;
  change({ votes: { ...before, [id]: v } }, { votes: before }, () => (v ? api("PUT", `marks/${id}/${v}`) : api("DELETE", `marks/${id}/${before[id]}`)),
    // What you say about a song changes what plays after this one.
    () => { const now = state.now; if (now && byId[id]?.kind === "song" && byId[now].kind === "song" && !after(now)) void line(now, true); });
}
export function decide(topic: string, k: "keep" | "later" | undefined) {
  const { kept, followed } = state;
  const next = k === "keep" ? [...without(followed, topic), topic] : without(followed, topic);
  change({ kept: { ...kept, [topic]: k }, followed: next }, { kept, followed }, () => api("PATCH", `topics/${topic}`, { kept: k ?? "" }));
}
export function see(id: string) {
  if (state.seen[0] === id) return;
  set({ seen: [id, ...without(state.seen, id)] });
  if (state.vault.open && !state.away) api("PUT", `marks/${id}/seen`).catch(() => {});
}

/* ------------------------------------------------------------------ player -- */

/** Songs that could follow this one: the day's mix, starting after it, without what was skipped. */
function mixFrom(id: string) {
  const at = mix.indexOf(id);
  const turned = at < 0 ? mix : [...mix.slice(at + 1), ...mix.slice(0, at)];
  return turned.filter((x) => x !== id && state.votes[x] !== "down");
}
/** Your own albums and series play on in their own order. The library fills this in. */
let after: (id: string) => string[] | null = () => null;
export const onAfter = (f: typeof after) => { after = f; };

/** Something else follows these by itself. After a podcast or a station there is silence. */
const goesOn = (id: string) => ["song", "video", "film", "episode", "short"].includes(byId[id].kind) || (byId[id].kind === "post" && !!byId[id].src);
/** What played since the app opened, so the line doesn't walk in circles. */
const heard = new Set<string>();

/** Asks the hub what comes after this one: its own choice, never YouTube's. */
async function line(id: string, fresh = false) {
  let ids: string[] = [];
  try { ids = learn((await read<{ items: Boot["feed"]["items"] | null }>(`after/${id}?n=15`)).items); }
  catch { if (byId[id].kind === "song") ids = mixFrom(id); }
  if (state.now !== id) return;
  const had = fresh ? [] : state.queue;
  const got = ids.filter((x) => x !== id && !had.includes(x) && !heard.has(x) && state.votes[x] !== "down");
  set({ queue: [...had, ...got] });
}

export function play(id: string) {
  const it = byId[id], own = after(id);
  const queue = state.queue[0] === id ? state.queue.slice(1) : own ?? [];
  heard.add(id);
  set({ now: id, playing: true, ended: false, starting: (it.kind === "podcast" || it.kind === "radio") && state.now !== id, queue });
  see(id);
  if (!own && goesOn(id) && queue.length < 4) void line(id);
}
/** Plays these in this order. When they run out, the hub's own choice goes on. */
export function playAll(ids: string[]) { set({ queue: ids }); if (ids[0]) play(ids[0]); }
export function next() {
  const [n] = state.queue;
  if (n) play(n); else set({ playing: false, ended: true });
  return n;
}
/** A song goes straight on. After anything you watch there's a moment to say no. */
export function over() {
  const now = state.now && byId[state.now];
  if (now && (now.kind === "song" || document.hidden)) next(); else set({ playing: false, ended: true });
}
/** It won't come back, and what sounds like it plays less. */
export function skipSong(id: string) { vote(id, "down"); next(); }
export const stop = () => set({ now: null, playing: false, starting: false, ended: false, queue: [] });

export const topicName = (id: string) => topicOf(id).name;
