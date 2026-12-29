import { Dialog } from "hosanna-ui";
import { type MouseEvent, type ReactNode, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { read } from "./api";
import { Len, ListButton, Mark, MoreMenu, SaveButton, Tag, Votes, isSaid, isSound, open, openly } from "./bits";
import { type Item, byId, learn, pageOf, short, since } from "./data";
import * as I from "./icons";
import { PlayerSlot } from "./Stage";
import { play, set, show, useStore, vote } from "./store";

const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
const hover = matchMedia("(hover: hover)").matches;
/** One card across, as on a phone. There a video plays where it is. In a grid it opens on its own page. */
const single = matchMedia("(max-width: 620px)");
export const useSingle = () => useSyncExternalStore((f) => { single.addEventListener("change", f); return () => single.removeEventListener("change", f); }, () => single.matches);

/* A video plays without sound under the mouse, or in the middle of a phone's screen. One at a time,
 * and none while something else is playing. */
let current: ((on: boolean) => void) | null = null;
function claim(fn: (on: boolean) => void) { if (current && current !== fn) current(false); current = fn; }

function usePreview(video: boolean) {
  const ref = useRef<HTMLDivElement>(null);
  const [on, setOn] = useState(false);
  const can = useStore((s) => !s.now) && video && !still;
  useEffect(() => {
    const el = ref.current;
    if (!el || !can) { setOn(false); return; }
    let t = 0;
    const begin = () => { clearTimeout(t); t = window.setTimeout(() => { claim(setOn); setOn(true); }, 600); };
    const end = () => { clearTimeout(t); setOn(false); if (current === setOn) current = null; };
    if (hover) {
      const card = el.closest("article") ?? el;
      card.addEventListener("pointerenter", begin); card.addEventListener("pointerleave", end);
      return () => { end(); card.removeEventListener("pointerenter", begin); card.removeEventListener("pointerleave", end); };
    }
    const io = new IntersectionObserver(([e]) => (e.isIntersecting ? begin() : end()), { rootMargin: "-42% 0px -42% 0px" });
    io.observe(el);
    return () => { end(); io.disconnect(); };
  }, [can]);
  return { ref, on };
}

function Preview({ item }: { item: Item }) {
  const [ready, setReady] = useState(false);
  if (!item.yt) return <video className="nx-prev" data-ready={ready} src={item.src} crossOrigin={openly(item)} autoPlay muted loop playsInline onPlaying={() => setReady(true)} />;
  return (
    <iframe className="nx-prev" data-ready={ready} title="" tabIndex={-1} allow="autoplay; encrypted-media" referrerPolicy="strict-origin-when-cross-origin"
      onLoad={() => window.setTimeout(() => setReady(true), 2600)}
      src={`https://www.youtube-nocookie.com/embed/${item.yt}?autoplay=1&mute=1&controls=0&playsinline=1&rel=0&start=20`} />
  );
}

/** Tells the hub once this has really been on screen, so it isn't shown again tomorrow. */
function useShown(id: string, count?: boolean) {
  const ref = useRef<HTMLElement>(null);
  useEffect(() => {
    const el = ref.current; if (!el || !count) return;
    let t = 0;
    const io = new IntersectionObserver(([e]) => { clearTimeout(t); if (e.isIntersecting) t = window.setTimeout(() => { show(id); io.disconnect(); }, 900); }, { rootMargin: "-25% 0px -25% 0px" });
    io.observe(el);
    return () => { clearTimeout(t); io.disconnect(); };
  }, [id, count]);
  return ref;
}

/** What a click on its name does. The address is a real one, so it also opens in a new tab. */
export const link = (item: Item) => ({ href: `#${pageOf(item)}`, onClick: (e: MouseEvent) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); open(item); } });

export function Face({ item }: { item: Item }) {
  return item.av ? <img className="nx-face-img" src={item.av} alt="" loading="lazy" /> : <Mark topic={item.topic} />;
}

/** Who said it, for a post on its own page. */
export function By({ item }: { item: Item }) {
  return (
    <div className="nx-by">
      <Face item={item} />
      <p><b>{item.who}</b><span>{item.at}</span></p>
      <p className="nx-by__net"><b>{item.net}</b><span>{item.date && since(item.date)}</span></p>
    </div>
  );
}

/** The first pictures go ahead of the rest: away from home they all share one slow line. */
const soon = (first?: boolean) => (first ? { fetchPriority: "high" as const } : { loading: "lazy" as const, fetchPriority: "low" as const });

/* ------------------------------------------------------------- the picture -- */

const watched = (i: Item) => i.kind === "video" || i.kind === "film" || i.kind === "episode" || i.kind === "short" || (i.kind === "post" && !!i.src);
/** Covers and drawings that would lose something at the edges are shown whole. */
const whole = (i: Item) => i.kind === "comic" || i.kind === "short" || (i.w && i.h ? i.w / i.h < (i.kind === "picture" || i.kind === "article" || i.kind === "post" ? 0.8 : 1.3) : false);

function Still({ item, first }: { item: Item; first?: boolean }) {
  if (item.img) return <img src={item.img} alt="" data-whole={whole(item) || undefined} {...soon(first)} onError={(e) => { e.currentTarget.style.visibility = "hidden"; }} />;
  if (item.kind === "song" || isSound(item)) return <span className="nx-pic__none"><I.Note size={34} /></span>;
  // Words are the picture of something that has no other.
  return <span className="nx-words" data-short={(item.text ?? item.lede ?? item.title).length < 120 || undefined}><span>{item.text ?? item.lede ?? item.title}</span></span>;
}

export function Picture({ item, first }: { item: Item; first?: boolean }) {
  const sound = item.kind === "song" || isSound(item), video = watched(item), one = useSingle();
  const here = useStore((s) => s.now === item.id), playing = useStore((s) => s.now === item.id && s.playing);
  const { ref, on } = usePreview(video);
  if (video && here && one) return <PlayerSlot id={item.id} feed />;
  const name = sound ? `${playing ? "Pause" : "Play"} ${item.title}` : video ? `Play ${item.title}` : undefined;
  const tap = () => (sound ? (here ? set({ playing: !playing }) : play(item.id)) : play(item.id));
  return (
    <div className="nx-pic" ref={ref} data-kind={item.kind} data-now={here || undefined}>
      <Still item={item} first={first} />
      {on ? <Preview item={item} /> : <Len item={item} />}
      {sound && <span className="nx-pic__go">{playing ? <I.Pause size={22} /> : <I.Play size={22} filled />}</span>}
      {sound || (video && one) ? <button type="button" className="nx-pic__tap" aria-label={name} onClick={tap} />
        : <a className="nx-pic__tap" {...link(item)} tabIndex={-1} aria-hidden="true" />}
    </div>
  );
}

/* ---------------------------------------------------------------- the card -- */

/** The frame every card has: a picture, whose it is, its name and two quiet lines. */
export function Frame({ picture, mark, title, lines, more, acts }: { picture: ReactNode; mark: ReactNode; title: ReactNode; lines: ReactNode[]; more?: ReactNode; acts?: ReactNode }) {
  return (
    <>
      {picture}
      <div className="nx-card__text">{mark}<div><h3>{title}</h3>{lines.map((l, k) => l && <div className="nx-card__line" key={k}>{l}</div>)}</div>{more}</div>
      {acts && <div className="nx-card__acts">{acts}</div>}
    </>
  );
}

/** Who made it and where it's from, then how it did and when. */
function facts(item: Item) {
  const maker = item.kind === "article" ? item.site : item.by;
  const from = item.lib ? "Your library" : item.who ? [isSaid(item) && !item.img ? item.at : item.who, item.net].filter(Boolean).join(" on ") : maker;
  const when = item.kind === "program" || item.kind === "radio" || item.lib ? "" : item.date && since(item.date);
  return [from, [item.kind === "radio" ? "On air now" : item.views && `${short(item.views)} ${item.kind === "song" ? "plays" : "views"}`, when].filter(Boolean).join(" \u00b7 ")];
}

/** One thing in the feed. The same frame for every kind, so the eye only has to learn it once. */
export function Card({ item, count, first }: { item: Item; count?: boolean; first?: boolean }) {
  const ref = useShown(item.id, count);
  const skipped = useStore((s) => s.votes[item.id] === "down");
  if (skipped) return <article className="nx-card nx-card--gone" data-id={item.id}><div className="nx-pic"><p>Skipped</p><button type="button" className="nx-act" onClick={() => vote(item.id, undefined)}>Undo</button></div><p>{item.title}</p></article>;
  const [from, how] = facts(item);
  // A post that is all words has them as its picture, so its name is who said it.
  const name = isSaid(item) ? (item.img ? item.text : item.who ?? item.by) : item.title;
  const why = item.slot !== "like" || item.aim || item.note || item.fresh;
  const n = (item.talk ?? 0) + 1;
  return (
    <article className="nx-card" ref={ref} data-kind={item.kind} data-id={item.id}>
      <Frame picture={<Picture item={item} first={first} />} mark={<Face item={item} />} title={<a {...link(item)}>{name}</a>}
        lines={why ? [[from, item.kind === "radio" ? "" : item.date && since(item.date)].filter(Boolean).join(" \u00b7 "), <Tag key="t" item={item} />] : [from, how]}
        more={<MoreMenu item={item} />}
        acts={<><Votes item={item} /><a className="nx-act" {...link(item)} aria-label={`${n} in the thread`}><I.Talk size={18} />{n > 1 && <span>{n}</span>}</a><SaveButton item={item} /><ListButton item={item} />{item.bundle && <Pack item={item} />}</>} />
    </article>
  );
}

/** The rest of an album or a long project, behind the one card that stands for it. */
function Pack({ item }: { item: Item }) {
  const [on, setOn] = useState(false), [ids, setIds] = useState<string[] | null>(null), [problem, setProblem] = useState("");
  const b = item.bundle!, what = item.kind === "song" ? "songs" : "videos";
  const see = () => {
    setOn(true);
    if (!ids) read<{ items: Item[] | null }>(`bundles/${item.id}`).then((r) => setIds(learn(r.items).filter((i) => i !== item.id)), (e: Error) => setProblem(e.message));
  };
  return (
    <>
      <button type="button" className="nx-act nx-act--pack" onClick={see}><I.Stack size={18} /><span>{b.n} {what}</span></button>
      <Dialog open={on} onOpenChange={setOn} title={b.name ?? `More by ${item.by}`} description={`${b.n} ${what}${b.with ? `, ${b.with} with guests` : ""}`}>
        <div className="nx-pack">{ids?.map((i) => <Tune key={i} item={byId[i]} />) ?? <p className="nx-quiet">{problem || "Opening"}</p>}</div>
      </Dialog>
    </>
  );
}

/** One song or video on a line: a small picture, and a tap plays it. */
export function Tune({ item, children, onPlay }: { item: Item; children?: React.ReactNode; onPlay?: () => void }) {
  const now = useStore((s) => s.now === item.id), playing = useStore((s) => s.playing);
  return (
    <button type="button" className="nx-tune" data-now={now || undefined} onClick={() => (now ? set({ playing: !playing }) : onPlay ? onPlay() : play(item.id))} aria-label={`${now && playing ? "Pause" : "Play"} ${item.title} by ${item.by}`}>
      {item.img ? <img src={item.img} alt="" loading="lazy" /> : <span className="nx-tune__none"><I.Note size={20} /></span>}
      <span><b>{item.title}</b><small>{children ?? [item.by, item.len].filter(Boolean).join(", ")}</small></span>
      {now && playing ? <I.Pause size={18} /> : <I.Play size={18} filled />}
    </button>
  );
}
