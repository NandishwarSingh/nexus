import { Button, EmptyState, Skeleton, useToast } from "hosanna-ui";
import { useEffect, useRef, useState } from "react";
import { By } from "./Card";
import { Len, ListButton, Meta, MoreMenu, SaveButton, Tag, Votes, isSaid, isSound, open, playable } from "./bits";
import { type Whole, whole } from "./ask";
import { type Item, byId, guest, pageOf, topicOf } from "./data";
import * as I from "./icons";
import { PlayerSlot } from "./Stage";
import { decide, get, play, see, set, skipSong, toggle, useStore, vote } from "./store";
import { Thread } from "./Thread";

export function Row({ item, onOpen, children }: { item: Item; onOpen?: () => void; children?: React.ReactNode }) {
  const go = onOpen ?? (() => open(item));
  return (
    <article className="nx-row">
      <button type="button" className="nx-row__pic" onClick={go} aria-label={`Open ${item.title}`}>
        {item.img ? <img src={item.img} alt="" loading="lazy" /> : item.kind === "song" ? <I.Note size={26} /> : <span className="nx-words nx-words--s"><span>{(item.lede ?? item.text ?? item.title).slice(0, 90)}</span></span>}
        <Len item={item} />
      </button>
      <div><h3><a href={`#/item/${item.id}`} onClick={(e) => { e.preventDefault(); go(); }}>{item.title}</a></h3><Meta item={item} /><Tag item={item} />{children}</div>
    </article>
  );
}

function Queue({ item }: { item: Item }) {
  const queue = useStore((s) => s.queue);
  const { toast } = useToast();
  return (
    <aside className="nx-next" aria-label="Next songs">
      <header><h2>Next</h2>
        <Button size="sm" variant="secondary" startIcon={<I.Next size={16} />} onClick={() => {
          const before = { queue: get().queue, now: get().now };
          skipSong(item.id);
          toast({ title: `Skipped ${item.title}`, description: "It won't come back, and songs like it play less.", action: { label: "Undo", onClick: () => { vote(item.id, undefined); set(before); } } });
        }}>Skip this one</Button>
      </header>
      {queue.length === 0 && <p className="nx-quiet">Looking for songs that go with this one.</p>}
      {queue.map((id) => <Row key={id} item={byId[id]} onOpen={() => { set({ queue: [id, ...get().queue.filter((x) => x !== id)] }); open(byId[id]); }} />)}
    </aside>
  );
}

function UpNext({ item, near }: { item: Item; near: Item[] }) {
  const feed = useStore((s) => s.feed.ids);
  const queue = useStore((s) => s.queue);
  const active = useStore((s) => s.now === item.id);
  // While it plays, this is the very line that follows.
  const line = active && queue.length > 0;
  const same = line ? queue.slice(0, 12).map((id) => byId[id]) : near.slice(0, 4);
  const rest = line ? [] : feed.map((id) => byId[id]).filter((i) => i && i.id !== item.id && !same.some((x) => x.id === i.id)).slice(0, 10 - same.length);
  return <aside className="nx-next" aria-label="Next"><header><h2>Next</h2></header>{[...same, ...rest].map((i) => <Row key={i.id} item={i} onOpen={line ? () => { set({ queue: [i.id, ...get().queue.filter((x) => x !== i.id)] }); open(i); } : undefined} />)}</aside>;
}

/** A picture you can zoom with the wheel or two fingers, and drag. */
function Zoomable({ item }: { item: Item }) {
  const box = useRef<HTMLDivElement>(null);
  const [v, setV] = useState({ x: 0, y: 0, z: 1 });
  const pts = useRef(new Map<number, { x: number; y: number }>());
  const clamp = (n: { x: number; y: number; z: number }) => {
    const b = box.current!, z = Math.min(6, Math.max(1, n.z));
    const mx = (b.clientWidth * (z - 1)) / 2, my = (b.clientHeight * (z - 1)) / 2;
    return { z, x: Math.max(-mx, Math.min(mx, n.x)), y: Math.max(-my, Math.min(my, n.y)) };
  };
  useEffect(() => {
    const b = box.current!;
    const wheel = (e: WheelEvent) => { e.preventDefault(); setV((p) => clamp({ ...p, z: p.z * Math.exp(-e.deltaY / 300) })); };
    b.addEventListener("wheel", wheel, { passive: false });
    return () => b.removeEventListener("wheel", wheel);
  }, []);
  const move = (e: React.PointerEvent) => {
    const was = pts.current.get(e.pointerId); if (!was) return;
    const all = [...pts.current.values()], other = all.find((p) => p !== was);
    const now = { x: e.clientX, y: e.clientY };
    if (other) {
      const d = (a: typeof now, b: typeof now) => Math.hypot(a.x - b.x, a.y - b.y);
      const k = d(now, other) / Math.max(1, d(was, other)); setV((p) => clamp({ ...p, z: p.z * k }));
    } else setV((p) => clamp({ ...p, x: p.x + now.x - was.x, y: p.y + now.y - was.y }));
    pts.current.set(e.pointerId, now);
  };
  const up = (e: React.PointerEvent) => pts.current.delete(e.pointerId);
  return (
    <div className="nx-zoom" ref={box} onPointerDown={(e) => { e.currentTarget.setPointerCapture(e.pointerId); pts.current.set(e.pointerId, { x: e.clientX, y: e.clientY }); }} onPointerMove={move} onPointerUp={up} onPointerCancel={up}
      onDoubleClick={() => setV((p) => clamp({ ...p, z: p.z > 1.5 ? 1 : 3 }))}>
      <img src={item.img} alt={item.title} draggable={false} style={{ transform: `translate(${v.x}px, ${v.y}px) scale(${v.z})` }} />
    </div>
  );
}

function Trial({ item }: { item: Item }) {
  const t = topicOf(item.topic);
  const kept = useStore((s) => s.kept[t.id]);
  if (guest || item.slot !== "new" || item.fresh !== "topic") return null;
  return (
    <div className="nx-trial">
      <p>{kept === "keep" ? `${t.name} stays in your feed for a week, then it's up to what you open.` : kept === "later" ? `${t.name} rests for 30 days.` : `${t.name} is new here. Keep it?`}</p>
      {kept ? <Button size="sm" variant="ghost" onClick={() => decide(t.id, undefined)}>Undo</Button>
        : <><Button size="sm" variant="primary" onClick={() => decide(t.id, "keep")}>Keep</Button><Button size="sm" variant="secondary" onClick={() => decide(t.id, "later")}>Not now</Button></>}
    </div>
  );
}

/** An old program, run by the Internet Archive inside the page. Nothing loads until it's asked for. */
function Program({ item }: { item: Item }) {
  const [on, setOn] = useState(false);
  if (on) return <iframe className="nx-slot nx-slot--program" src={item.src} title={item.title} allow="autoplay; fullscreen" allowFullScreen />;
  return <button type="button" className="nx-slot nx-slot--idle nx-slot--program" onClick={() => setOn(true)} aria-label={`Run ${item.title}`}><img src={item.img} alt="" /><span><I.Play size={34} filled /></span></button>;
}

export function ItemPage({ id }: { id: string }) {
  const [all, setAll] = useState<Whole | null>(null);
  const [gone, setGone] = useState("");
  const rev = useStore((s) => s.rev);
  useEffect(() => {
    let on = true;
    whole(id).then((w) => { if (on) setAll(w); }).catch((e: Error) => { if (on) setGone(e.message); });
    return () => { on = false; };
  }, [id, rev]);
  const item = (all?.item ?? byId[id]) as Item | undefined;
  const now = useStore((s) => s.now);
  const followed = useStore((s) => (item ? s.followed.includes(item.topic) : false));
  useEffect(() => { if (item) see(item.id); }, [item?.id]);
  // When the mix moves on while this page is open, the page moves with it.
  const last = useRef(now);
  useEffect(() => {
    if (last.current === id && now && now !== id && byId[now].kind !== "radio") location.replace(`#${pageOf(byId[now])}`);
    last.current = now;
  }, [now, id]);
  if (!item && !gone) return <main className="nx-item" aria-label="Loading"><div className="nx-item__main"><Skeleton variant="rect" height="min(56vw, 460px)" /><Skeleton variant="text" lines={3} width="70%" style={{ marginTop: 18 }} /></div></main>;
  if (!item) return <main className="nx-page"><EmptyState title="That isn't here" description={gone.startsWith("The home lab") ? gone : "It may have been replaced to make room."} action={{ label: "Back to home", onClick: () => { location.hash = "/"; } }} /></main>;
  const t = topicOf(item.topic);
  const active = now === item.id;
  return (
    <main className="nx-item" data-kind={item.kind}>
      <div className="nx-item__main">
        {playable(item) && (active ? <PlayerSlot id={item.id} /> : (
          <button type="button" className="nx-slot nx-slot--idle" data-sound={isSound(item) || undefined} onClick={() => play(item.id)} aria-label={`Play ${item.title}`}>{item.img && <img src={item.img} alt="" />}<span><I.Play size={34} filled /></span></button>
        ))}
        {item.kind === "picture" && <Zoomable item={item} />}
        {item.kind === "program" && <Program item={item} />}
        {item.kind === "article" && item.img && (item.w ?? 900) >= 500 && <img className="nx-hero" src={item.img} alt="" />}
        {item.kind === "comic" && <img className="nx-comic" src={item.img} alt={item.title} />}
        {item.who && <By item={item} />}
        <h1 className={isSaid(item) ? "nx-hidden" : undefined}>{item.title}</h1>
        {!item.who && <Meta item={item} />}
        {item.kind === "post" && item.text && <div className={isSaid(item) ? "nx-read nx-read--post" : "nx-read"}>{item.text.split("\n\n").map((p, k) => <p key={k}>{p}</p>)}</div>}
        {item.kind === "post" && item.img && !item.src && <img className="nx-comic" src={item.img} alt="" />}
        <Tag item={item} />
        <div className="nx-item__bar">
          {item.lib ? <a className="nx-src" href={`#/work/${item.lib.work}`}><span className="nx-mark nx-mark--own"><I.Library size={20} /></span><span><b>Your library</b><small>your own copy</small></span></a> : (
            <><a className="nx-src" href={`#/t/${t.id}`}><img src={t.img} alt="" /><span><b>{t.name}</b><small>topic</small></span></a>
              {!guest && <Button size="sm" variant={followed ? "secondary" : "primary"} onClick={() => toggle("followed", t.id)}>{followed ? "Following" : "Follow"}</Button>}</>
          )}
          <span className="nx-item__acts"><Votes item={item} /><SaveButton item={item} text /><ListButton item={item} /><MoreMenu item={item} /></span>
        </div>
        <Trial item={item} />
        {!item.text && item.lede && item.kind !== "post" && <div className="nx-read"><p>{item.lede}</p></div>}
        {item.text && item.kind !== "post" && <div className="nx-read" data-kind={item.kind}>{item.text.split("\n\n").map((p, k) => <p key={k}>{p}</p>)}</div>}
        {(item.kind === "article" || item.kind === "post" || item.kind === "comic") && item.url && <p className="nx-rest"><a href={item.url} target="_blank" rel="noreferrer">{item.kind === "article" ? (item.text ? "Open it on" : "Read it on") : "See it on"} {item.site}<I.Out size={16} /></a></p>}
        {(item.credit || item.kind === "picture") && <p className="nx-credit">{item.credit}{item.kind === "picture" && item.credit && ". "}{item.kind === "picture" && "Scroll or pinch to zoom, drag to look around."}</p>}
        <Thread key={item.id} item={item} all={all} />
      </div>
      {item.kind === "song" && active ? <Queue item={item} /> : <UpNext item={item} near={all?.near ?? []} />}
    </main>
  );
}
