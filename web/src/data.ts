import { AWAY, Refused, read } from "./api";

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
  /** The goal it helps with, and how. */
  aim?: { id: number; what: string; help?: string };
}
export interface Topic { id: string; name: string; about: string; img: string; node: string; slot: string; because: string; trial?: string; sources: string[]; count: number }
export interface Comment { who: string; text: string; up?: number }
export interface Marks { votes: Record<string, "up" | "down" | undefined>; saved: string[]; seen: string[]; muted: string[]; followed: string[]; kept: Record<string, "keep" | "later" | undefined> }
export interface Vault { open: boolean; password: boolean; board: boolean; here?: boolean }
export interface Boot {
  topics: Topic[]; headlines: Item[]; mix: Item[]; stations: Item[]; feed: { name: string; items: Item[] };
  marks: Marks; vault: Vault; claude: boolean; map: { nodes: number; links: number }; at: string;
}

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
export const topicOf = (id: string) => topics.find((t) => t.id === id) ?? LIBRARY;

function put(b: Pick<Boot, "topics" | "headlines" | "mix" | "stations">) {
  topics = b.topics;
  headlines = learn(b.headlines); mix = learn(b.mix); stations = learn(b.stations);
}

/* The last feed stays on the phone, without likes, history or anything else that's personal,
 * so there is something to read when the home lab is out of reach. */
const LAST = "/last-feed";
async function keep(b: Boot) {
  if (guest || !("caches" in window)) return;
  const { topics, headlines, mix, stations, feed, at } = b;
  const open = (l: Item[]) => l.filter((i) => !i.lib).map(({ note, aim, ...i }) => i);
  const c = await caches.open("feed-1");
  await c.put(LAST, new Response(JSON.stringify({ topics, headlines, mix: open(mix), stations, feed: { name: "", items: open(feed.items) }, at }), { headers: { "Content-Type": "application/json" } }));
}

export async function boot(): Promise<{ boot: Boot; away: boolean }> {
  try {
    const b = await read<Boot>("boot");
    put(b); void keep(b).catch(() => {});
    return { boot: b, away: false };
  } catch (e) {
    const had = (e as Refused).code === AWAY && "caches" in window ? await caches.match(LAST) : undefined;
    if (!had) throw e;
    const b = (await had.json()) as Boot;
    put(b);
    return { boot: { ...b, marks: { votes: {}, saved: [], seen: [], muted: [], followed: [], kept: {} }, vault: { open: false, password: true, board: false }, claude: false, map: { nodes: 0, links: 0 } }, away: true };
  }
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
