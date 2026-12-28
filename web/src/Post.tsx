import { type MouseEvent, useEffect, useRef, useState } from "react";
import { Len, ListButton, Mark, MoreMenu, SaveButton, Tag, Votes, isSaid, isSound, open, openly } from "./bits";
import { type Item, byId, kindName, learn, since, topicOf } from "./data";
import * as I from "./icons";
import { PlayerSlot } from "./Stage";
import { play, set, show, useStore, vote } from "./store";
import { read } from "./api";

const still = matchMedia("(prefers-reduced-motion: reduce)").matches;

/* The video in the middle of the screen plays without sound, one at a time,
 * and none while something else is playing. */
let current: ((on: boolean) => void) | null = null;
function claim(fn: (on: boolean) => void) { if (current && current !== fn) current(false); current = fn; }

function usePreview() {
  const ref = useRef<HTMLDivElement>(null);
  const [on, setOn] = useState(false);
  const can = useStore((s) => !s.now) && !still;
  useEffect(() => {
    const el = ref.current;
    if (!el || !can) { setOn(false); return; }
    let t = 0;
    const end = () => { clearTimeout(t); setOn(false); if (current === setOn) current = null; };
    const io = new IntersectionObserver(([e]) => {
      if (!e.isIntersecting) return end();
      t = window.setTimeout(() => { claim(setOn); setOn(true); }, 700);
    }, { rootMargin: "-42% 0px -42% 0px" });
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

/* ------------------------------------------------------------------ parts -- */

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

export const link = (item: Item) => ({ href: `#/item/${item.id}`, onClick: (e: MouseEvent) => { e.preventDefault(); open(item); } });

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

function Head({ item, inTopic }: { item: Item; inTopic?: boolean }) {
  const listen = item.kind === "song" || isSound(item);
  const maker = item.kind === "article" ? item.site : item.by;
  const name = item.who ?? (inTopic ? maker : topicOf(item.topic).name);
  const to = item.lib ? `#/work/${item.lib.work}` : `#/t/${item.topic}`;
  const from = item.who ? <><span className="nx-head__at">{item.at} on </span>{item.net}</> : listen ? kindName[item.kind] : inTopic ? null : maker;
  const when = item.kind === "program" || item.lib ? undefined : item.date && since(item.date);
  return (
    <header className="nx-head">
      <Face item={item} />
      <div>
        <p><a href={to}>{name}</a>{from && <span>{from}</span>}{when && <time>{when}</time>}</p>
        <Tag item={item} />
      </div>
      <MoreMenu item={item} />
    </header>
  );
}

function Acts({ item }: { item: Item }) {
  const n = (item.talk ?? 0) + 1;
  return (
    <div className="nx-acts">
      <Votes item={item} />
      <a className="nx-act" {...link(item)} aria-label={`${n} in the thread`}><I.Talk size={19} /><span>{n}</span></a>
      <SaveButton item={item} text /><ListButton item={item} />
    </div>
  );
}

/* --------------------------------------------------------- what's inside -- */

/** A video plays here in the feed. The player itself is laid over the slot. */
function Watch({ item, first }: { item: Item; first?: boolean }) {
  const { ref, on } = usePreview();
  const here = useStore((s) => s.now === item.id);
  if (here) return <PlayerSlot id={item.id} feed />;
  return (
    <div className="nx-media" ref={ref}>
      {item.img && <img src={item.img} alt="" {...soon(first)} />}
      {on ? <Preview item={item} /> : <Len item={item} />}
      <button type="button" aria-label={`Play ${item.title}`} onClick={() => play(item.id)} />
    </div>
  );
}

/** The first pictures go ahead of the rest: away from home they all share one slow line. */
const soon = (first?: boolean) => (first ? { fetchPriority: "high" as const } : { loading: "lazy" as const, fetchPriority: "low" as const });

function Shot({ item, first }: { item: Item; first?: boolean }) {
  return (
    <a className="nx-shot" {...link(item)} style={{ aspectRatio: `${item.w ?? 16} / ${item.h ?? 9}` }} tabIndex={-1} aria-hidden="true">
      <img src={item.img} alt="" {...soon(first)} />
      {item.kind === "program" && <span className="nx-len"><I.Play size={13} filled />Runs here</span>}
    </a>
  );
}

/** Songs, podcasts and radio: the cover, and one button that plays it. */
function Listen({ item }: { item: Item }) {
  const now = useStore((s) => s.now === item.id);
  const playing = useStore((s) => s.playing);
  return (
    <div className="nx-listen" data-now={now || undefined}>
      <button type="button" onClick={() => (now ? set({ playing: !playing }) : play(item.id))} aria-label={`${now && playing ? "Pause" : "Play"} ${item.title}`}>
        {item.img && <img src={item.img} alt="" loading="lazy" />}<span>{now && playing ? <I.Pause size={24} /> : <I.Play size={24} filled />}</span>
      </button>
      <div>
        <h3><a {...link(item)}>{item.title}</a></h3>
        <p>{item.by}</p>
        <p>{item.kind === "radio" ? <><i className="nx-live" />On air now</> : item.len}</p>
      </div>
    </div>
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

/** The rest of an album or a long project, behind the one card that stands for it. */
function Pack({ item }: { item: Item }) {
  const [on, setOn] = useState(false), [ids, setIds] = useState<string[] | null>(null), [problem, setProblem] = useState("");
  const b = item.bundle!, what = item.kind === "song" ? "songs" : "videos";
  const flip = () => {
    setOn(!on);
    if (!ids) read<{ items: Item[] | null }>(`bundles/${item.id}`).then((r) => setIds(learn(r.items).filter((i) => i !== item.id)), (e: Error) => setProblem(e.message));
  };
  return (
    <div className="nx-pack" data-open={on || undefined}>
      <button type="button" className="nx-pack__top" aria-expanded={on} onClick={flip}><I.Stack size={19} /><span><b>{b.n} {what}{b.name ? ` from ${b.name}` : ` by ${item.by}`}</b>{!!b.with && <small>with {b.with} {b.with === 1 ? "guest" : "guests"}</small>}</span><I.Chevron size={18} /></button>
      {on && <div>{ids?.map((i) => <Tune key={i} item={byId[i]} />) ?? <p className="nx-quiet">{problem || "Opening"}</p>}</div>}
    </div>
  );
}

/** One thing in the feed. The same frame for every kind, so the eye only has to learn it once. */
export function Post({ item, inTopic, count, first }: { item: Item; inTopic?: boolean; count?: boolean; first?: boolean }) {
  const ref = useShown(item.id, count);
  const skipped = useStore((s) => s.votes[item.id] === "down");
  if (skipped) {
    return (
      <article className="nx-post nx-post--gone" data-id={item.id}>
        <p><b>Skipped</b> {item.title}</p>
        <button type="button" className="nx-act" onClick={() => vote(item.id, undefined)}>Undo</button>
      </article>
    );
  }
  const read = item.kind === "article";
  const watch = item.kind === "video" || item.kind === "film" || item.kind === "episode" || item.kind === "short" || (item.kind === "post" && !!item.src);
  const listen = item.kind === "song" || isSound(item);
  const said = isSaid(item);
  // A post from a community that is only words has nothing else to show under its title.
  const words = item.kind === "post" && !said && !item.img;
  return (
    <article className="nx-post" ref={ref} data-kind={item.kind} data-id={item.id}>
      <Head item={item} inTopic={inTopic} />
      {listen ? <Listen item={item} /> : (
        <div className="nx-post__in">
          {said ? <p className="nx-post__say"><a {...link(item)}>{item.text}</a></p> : <h3><a {...link(item)}>{item.title}</a></h3>}
          {(read || words) && (item.lede ?? item.text) && <p className="nx-post__lede">{item.lede ?? item.text}</p>}
          {read && item.img && <a className="nx-post__thumb" {...link(item)} tabIndex={-1} aria-hidden="true"><img src={item.img} alt="" {...soon(first)} /></a>}
        </div>
      )}
      {watch ? <Watch item={item} first={first} /> : !read && !listen && item.img && <Shot item={item} first={first} />}
      {item.bundle && <Pack item={item} />}
      <Acts item={item} />
    </article>
  );
}
