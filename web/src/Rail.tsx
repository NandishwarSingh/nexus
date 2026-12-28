import { Button, IconButton } from "hosanna-ui";
import { type ReactNode, useLayoutEffect, useRef, useState } from "react";
import { type Item, ago, byId, guest, headlines, mix, stations, topics } from "./data";
import * as I from "./icons";
import { link } from "./Post";
import { decide, play, set, useStore } from "./store";

/** The space beside the feed. It scrolls along until its end is in view, then stays. */
export function Rail({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLElement>(null);
  const [top, setTop] = useState<number>();
  useLayoutEffect(() => {
    const el = ref.current!;
    const place = () => {
      const corner = document.querySelector<HTMLElement>('.nx-stage[data-mode="mini"]');
      setTop(Math.min(parseFloat(getComputedStyle(el).scrollMarginTop), innerHeight - el.offsetHeight - 20 - (corner ? corner.offsetHeight + 14 : 0)));
    };
    place();
    // Make room when the player moves to the corner.
    const mo = new MutationObserver(place); mo.observe(document.documentElement, { attributeFilter: ["data-mini"] });
    const ro = new ResizeObserver(place); ro.observe(el); addEventListener("resize", place);
    return () => { mo.disconnect(); ro.disconnect(); removeEventListener("resize", place); };
  }, []);
  return <aside className="nx-rail" ref={ref} style={{ top }}>{children}</aside>;
}

/** The day's news, the same for everybody. */
export function News() {
  useStore((s) => s.rev);
  const [top, ...rest] = headlines.map((id) => byId[id]);
  if (!top) return null;
  return (
    <section className="nx-box nx-news" aria-labelledby="news-h">
      <header><h2 id="news-h">News today</h2><a className="nx-link" href="#/t/news">All</a></header>
      <a className="nx-news__top" {...link(top)}>{top.img && <img src={top.img} alt="" />}<b>{top.title}</b><span>{top.site}</span></a>
      {rest.map((i) => (
        <a key={i.id} className="nx-news__row" {...link(i)}><span><b>{i.title}</b><small>{i.site}{i.date && `, ${ago(i.date)}`}</small></span>{i.img && <img src={i.img} alt="" loading="lazy" />}</a>
      ))}
    </section>
  );
}

function Tune({ item }: { item: Item }) {
  const now = useStore((s) => s.now === item.id);
  const playing = useStore((s) => s.playing);
  const on = now && playing;
  return (
    <button type="button" className="nx-tune" data-now={now || undefined} onClick={() => (now ? set({ playing: !playing }) : play(item.id))} aria-label={`${on ? "Pause" : "Play"} ${item.title} by ${item.by}`}>
      {item.img ? <img src={item.img} alt="" loading="lazy" /> : <i className="nx-tune__none"><I.Pulse size={20} /></i>}
      <span><b>{item.title}</b><small>{item.by}</small></span>
      {on ? <I.Pause size={20} /> : <I.Play size={20} filled />}
    </button>
  );
}

export function Songs() {
  useStore((s) => s.rev);
  if (!mix.length) return null;
  return (
    <section className="nx-box" aria-labelledby="songs-h">
      <header><h2 id="songs-h">Songs</h2><Button size="sm" variant="secondary" startIcon={<I.Play size={15} filled />} onClick={() => play(mix[0])}>Play a mix</Button></header>
      {mix.slice(0, 6).map((id) => <Tune key={id} item={byId[id]} />)}
    </section>
  );
}

export function Live() {
  useStore((s) => s.rev);
  if (!stations.length) return null;
  return (
    <section className="nx-box" aria-labelledby="live-h">
      <header><h2 id="live-h">On air</h2><i className="nx-live" /></header>
      {stations.map((id) => <Tune key={id} item={byId[id]} />)}
    </section>
  );
}

export function Trials() {
  useStore((s) => s.rev);
  const kept = useStore((s) => s.kept);
  const trials = topics.filter((t) => t.trial);
  if (!trials.length) return null;
  return (
    <section className="nx-box nx-trials" aria-labelledby="trials-h">
      <header><h2 id="trials-h">New topics to try</h2></header>
      {trials.map((t) => (
        <div key={t.id}>
          <a href={`#/t/${t.id}`}>{t.img && <img src={t.img} alt="" loading="lazy" />}<span><b>{t.name}</b><small>{kept[t.id] === "keep" ? "Kept for a week." : kept[t.id] === "later" ? "Resting for 30 days." : t.trial}</small></span></a>
          {!guest && <p>{kept[t.id] ? <Button size="sm" variant="ghost" onClick={() => decide(t.id, undefined)}>Undo</Button>
            : <><Button size="sm" variant="secondary" onClick={() => decide(t.id, "keep")}>Keep</Button><Button size="sm" variant="ghost" onClick={() => decide(t.id, "later")}>Not now</Button></>}</p>}
        </div>
      ))}
    </section>
  );
}

/** Songs as a row of covers, for screens with no space beside the feed. */
export function Shelf() {
  const row = useRef<HTMLDivElement>(null);
  const now = useStore((s) => s.now);
  useStore((s) => s.rev);
  const by = (d: number) => row.current?.scrollBy({ left: d * row.current.clientWidth * 0.8, behavior: "smooth" });
  if (!mix.length) return null;
  return (
    <section className="nx-shelf" aria-labelledby="shelf-h">
      <header>
        <h2 id="shelf-h">Songs</h2>
        <Button size="sm" variant="secondary" startIcon={<I.Play size={16} filled />} onClick={() => play(mix[0])}>Play a mix</Button>
        <span className="nx-shelf__nav">
          <IconButton size="sm" variant="ghost" label="Back" tooltip={false} icon={<I.Left size={20} />} onClick={() => by(-1)} />
          <IconButton size="sm" variant="ghost" label="Forward" tooltip={false} icon={<I.Right size={20} />} onClick={() => by(1)} />
        </span>
      </header>
      <div className="nx-shelf__row" ref={row}>
        {mix.map((id) => {
          const s = byId[id];
          return (
            <article key={id} className="nx-song" data-now={now === id || undefined}>
              <button type="button" onClick={() => play(id)} aria-label={`Play ${s.title} by ${s.by}`}>
                <img src={s.img} alt="" loading="lazy" /><span><I.Play size={26} filled /></span>
              </button>
              <h3><a href={`#/item/${id}`}>{s.title}</a></h3>
              <p>{s.slot !== "like" && <i data-slot={s.slot} />}{s.by}</p>
            </article>
          );
        })}
      </div>
    </section>
  );
}
