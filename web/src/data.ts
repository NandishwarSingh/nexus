import { read } from "./api";

export type Kind = "video" | "song" | "film" | "article" | "post" | "picture" | "radio" | "podcast" | "comic" | "program" | "episode" | "short";
/** like: 4 in 10. surprise: 4 in 10, one step from something liked. new: 2 in 10. */
export type Slot = "like" | "surprise" | "new";

export interface Item {
  id: string; kind: Kind; title: string; by: string; site: string; topic: string; slot: Slot;
  /** For new things: is it a new topic, a new kind of thing, or somebody new under a topic you know? */
  fresh?: "topic" | "kind" | "maker";
  /** Finishes the sentence after "Because you like" or "New topic". */
  because: string;
  /** What Nexus says at the top of the thread. */
  why: string;
  /** The way through the map, as node ids. */
  path: string[];
  len?: string; views?: number; likes?: number; date?: string; yt?: string; img?: string; src?: string; text?: string; url: string; credit?: string;
  lede?: string; news?: boolean; note?: string;
  /** Posts: the network, who wrote it, their handle and face. */
  net?: string; who?: string; at?: string; av?: string;
  /** How many comments came with it. */
  talk?: number;
  /** The owner's own copy: which work in the library, and which file of it. */
  lib?: { work: string; part: string };
  w?: number; h?: number;
  /** This one stands for several of the same maker, such as the songs of one album. */
  bundle?: { name?: string; n: number; with?: number };
  /** A video among the study posts. The hub has no item for it. */
  study?: true;
  /** The goal it helps with, and how. */
  aim?: { id: number; what: string; help?: string };
}
export interface Topic { id: string; name: string; about: string; img: string; node: string; slot: string; because: string; trial?: string; sources: string[]; count: number }
export interface Comment { who: string; text: string; up?: number }
export interface Marks { votes: Record<string, "up" | "down" | undefined>; saved: string[]; seen: string[]; muted: string[]; followed: string[]; kept: Record<string, "keep" | "later" | undefined> }
export interface Vault { open: boolean; password: boolean; board: boolean; here?: boolean }
export interface Boot {
  topics: Topic[]; headlines: Item[]; mix: Item[]; stations: Item[]; feed: { name: string; items: Item[] };
  marks: Marks; vault: Vault; claude: boolean; study: boolean; map: { nodes: number; links: number }; at: string;
}
/** What the phone keeps to open with. It's put on screen before the hub has said anything. */
interface Kept extends Omit<Boot, "marks" | "map"> {
  /** It was on screen before, so the next opening should bring something else. */
  used: boolean;
  reel: Reel;
}
export interface Reel { name: string; items: Item[] }

/** Somebody else is looking. The hub gives them only the feed and the map, so the app leaves the rest out. */
export const guest = typeof document !== "undefined" && document.documentElement.hasAttribute("data-guest");

/** Every item the app has seen since it opened, by name. */
export const byId: Record<string, Item> = {};
export function learn(l: Item[] | undefined | null): string[] {
  return (l ?? []).map((i) => { byId[i.id] = { ...byId[i.id], ...i }; return i.id; });
}
export let topics: Topic[] = [];
export let headlines: string[] = [];
export let mix: string[] = [];
export let stations: string[] = [];
export let labels: Record<string, string> = {};
export const learnLabels = (m?: Record<string, string>) => { if (m) labels = { ...labels, ...m }; };

export const LIBRARY: Topic = { id: "library", name: "My library", about: "Films, series and songs you uploaded.", img: "/icons/blank.svg", node: "", slot: "like", because: "", sources: [], count: 0 };
/** Its own page. */
export const pageOf = (i: Item) => `/${i.study ? "learn" : "item"}/${i.id}`;
export const topicOf = (id: string) => topics.find((t) => t.id === id) ?? LIBRARY;

function put(b: Pick<Boot, "topics" | "headlines" | "mix" | "stations">) {
  topics = b.topics;
  headlines = learn(b.headlines); mix = learn(b.mix); stations = learn(b.stations);
}

/* A feed stays on the phone, without likes, history or anything else that's personal. The app opens
 * with it at once, and it's there to read when the home lab is out of reach. */
const LAST = "/last-feed";
const NOBODY: Marks = { votes: {}, saved: [], seen: [], muted: [], followed: [], kept: {} };
const open = (l: Item[]) => l.filter((i) => !i.lib).map(({ note, aim, ...i }) => i);
let had: Kept | undefined;

async function write(k: Kept) {
  had = k;
  const c = await caches.open("feed-1");
  await c.put(LAST, new Response(JSON.stringify(k), { headers: { "Content-Type": "application/json" } }));
}
async function keep(b: Boot, reel: Reel, used: boolean) {
  if (guest || !("caches" in window)) return;
  const { topics, headlines, mix, stations, feed, vault, claude, study, at } = b;
  await write({ topics, headlines, mix: open(mix), stations, feed: { name: feed.name, items: open(feed.items) }, vault: { open: vault.open, password: vault.password, board: vault.board }, claude, study, at, used, reel: { name: reel.name, items: open(reel.items) } });
}

/** What the phone has, for the moment before the hub answers. */
export async function last(): Promise<{ boot: Boot; used: boolean; reel: Reel } | undefined> {
  if (guest || !("caches" in window)) return;
  try {
    const r = await (await caches.open("feed-1")).match(LAST);
    const k = r && ((await r.json()) as Kept);
    // One that an older app left behind has no feed to go on with.
    if (!k?.feed?.items?.length || !k.vault) return;
    had = k; put(k);
    return { boot: { ...k, marks: NOBODY, map: { nodes: 0, links: 0 } }, used: k.used, reel: k.reel ?? { name: "", items: [] } };
  } catch { return; }
}
/** Its feed has been on screen now. */
export const usedUp = () => { if (had && !had.used) void write({ ...had, used: true }).catch(() => {}); };

/** Asks the hub. With the name of a feed it goes on with that one. */
export async function boot(feed = ""): Promise<Boot> {
  const b = await read<Boot>(`boot${feed && `?feed=${feed}`}`);
  put(b);
  return b;
}

/** Fetches what the app will open with next time, with its pictures, while nobody is waiting for it. */
export async function ahead() {
  if (guest || !("caches" in window)) return;
  const [b, r] = await Promise.all([read<Boot>("boot"), read<{ name: string; items: Item[] | null }>("reel?n=12")]);
  await keep(b, { name: r.name, items: r.items ?? [] }, false);
  const pics = [...b.feed.items.slice(0, 8), ...(r.items ?? []).slice(0, 4)].flatMap((i) => (i.img?.startsWith("/img/") ? [i.img] : []));
  await Promise.allSettled(pics.map((p) => fetch(p)));
}

/* ------------------------------------------------------------------- words -- */

const nf = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 });
export const short = (n: number) => nf.format(n);

export function ago(date: string, now = Date.now()) {
  const s = Math.max(0, (now - Date.parse(date)) / 1000);
  if (s < 90) return "just now";
  if (s < 3600) return `${Math.round(s / 60)} min ago`;
  if (s < 86400) return `${Math.round(s / 3600)} h ago`;
  const d = Math.round(s / 86400);
  if (d === 1) return "yesterday";
  if (d < 14) return `${d} days ago`;
  if (d < 60) return `${Math.round(d / 7)} weeks ago`;
  if (d < 700) return `${Math.round(d / 30.4)} months ago`;
  return `${Math.round(d / 365)} years ago`;
}
/** The same for a card's head, where names need the room. */
export const since = (date: string) => ago(date).replace(/(\d+) (?:(d|w|y)\w+|(mo)\w+)/, "$1$2$3");
export const day = (date: string) => new Date(date).toLocaleDateString("en-GB", { day: "numeric", month: "long", year: "numeric" });

export function size(n: number) {
  if (n < 1e3) return `${n} bytes`;
  if (n < 1e6) return `${Math.round(n / 1e3)} KB`;
  if (n < 1e9) return `${(n / 1e6).toFixed(n < 1e7 ? 1 : 0)} MB`;
  return `${(n / 1e9).toFixed(n < 1e11 ? 1 : 0)} GB`;
}

export const kindName: Record<Kind, string> = { video: "Video", song: "Song", film: "Film", article: "Article", post: "Post", picture: "Picture", radio: "Live radio", podcast: "Podcast", comic: "Comic", program: "Runs here", episode: "Episode", short: "Short" };
