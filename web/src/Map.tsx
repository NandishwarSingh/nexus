import { Button, EmptyState, Skeleton } from "hosanna-ui";
import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { read } from "./api";
import { type Item, byId, guest, learn, learnLabels, topicOf, topics } from "./data";
import * as I from "./icons";
import { Row } from "./Item";
import { type P, layout } from "./layout";
import { go } from "./route";
import { useStore } from "./store";
import { LookFor } from "./Thread";

export interface Node { id: string; label: string; kind: string; about?: string; img?: string; topic?: string; links: number; slot?: string; item?: string }
export interface Link { a: string; b: string; how: string; source: string }
export interface MapPart { nodes: Node[]; links: Link[]; more?: number; items?: Item[] | null }

/* What has been drawn so far. It grows as you walk, and stays while the app is open. */
interface World { nodes: Node[]; links: Link[]; at: Record<string, P>; about: Record<string, { items: string[]; more: number }> }
let world: World = { nodes: [], links: [], at: {}, about: {} };
const subs = new Set<() => void>();
const size = (n: Node) => ({ id: n.id, w: Math.min(n.label.length, 40) * 7.7 + (n.img ? 62 : 26) + (n.slot ? 16 : 0), h: n.img ? 46 : 36 });
const key = (l: Link) => (l.a < l.b ? l.a + l.b : l.b + l.a) + l.how;
function add(m: MapPart, about?: string) {
  const have = new Set(world.nodes.map((n) => n.id)), had = new Set(world.links.map(key));
  const nodes = [...world.nodes, ...m.nodes.filter((n) => !have.has(n.id))], links = [...world.links, ...(m.links ?? []).filter((l) => !had.has(key(l)))];
  learnLabels(Object.fromEntries(m.nodes.map((n) => [n.id, n.label])));
  world = {
    nodes, links, at: nodes.length === world.nodes.length ? world.at : layout(nodes.map(size), links, world.at),
    about: about ? { ...world.about, [about]: { items: learn(m.items), more: m.more ?? 0 } } : world.about,
  };
  subs.forEach((f) => f());
}

export function MapPage({ id }: { id: string }) {
  const w = useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => world);
  const [problem, setProblem] = useState("");
  const nodeOf = useMemo(() => Object.fromEntries(w.nodes.map((n) => [n.id, n])) as Record<string, Node>, [w.nodes]);
  const linksOf = (x: string) => w.links.filter((l) => l.a === x || l.b === x).map((l) => ({ to: l.a === x ? l.b : l.a, how: l.how, from: l.source })).filter((l) => nodeOf[l.to]);
  const sel = nodeOf[id] ? id : null;
  const box = useRef<HTMLDivElement>(null);
  const [cam, setCam] = useState({ x: 0, y: 0, z: 0.7 });
  const [ease, setEase] = useState(false);
  const [from, setFrom] = useState<string | null>(null);
  const [path, setPath] = useState<{ a: string; b: string; ids: string[] | null; links: Link[] } | null>(null);
  const drag = useRef({ pts: new Map<number, { x: number; y: number }>(), moved: 0 });
  const topicSet = useStore((s) => s.rev);

  useEffect(() => { if (!world.nodes.length) read<MapPart>("map?n=70").then((m) => add(m), (e: Error) => setProblem(e.message)); }, [topicSet]);
  useEffect(() => {
    if (!id || world.about[id]) return;
    read<MapPart>(`map/${encodeURIComponent(id)}`).then((m) => add(m, id), () => { if (!world.at[id]) go("/map"); });
  }, [id, w.nodes.length > 0]);

  const fit = (ids: string[], most = 1) => {
    const b = box.current, ps = ids.map((i) => world.at[i]).filter(Boolean);
    if (!b || !ps.length) return;
    const x0 = Math.min(...ps.map((p) => p.x - p.w / 2)), x1 = Math.max(...ps.map((p) => p.x + p.w / 2));
    const y0 = Math.min(...ps.map((p) => p.y - p.h / 2)), y1 = Math.max(...ps.map((p) => p.y + p.h / 2));
    const z = Math.max(0.42, Math.min(most, (b.clientWidth - 48) / (x1 - x0), (b.clientHeight - 48) / (y1 - y0)));
    setCam({ z, x: b.clientWidth / 2 - ((x0 + x1) / 2) * z, y: b.clientHeight / 2 - ((y0 + y1) / 2) * z });
  };
  const first = useRef(true);
  const known = !!(id && w.about[id]);
  useEffect(() => {
    if (!w.nodes.length) return;
    setEase(!first.current); first.current = false;
    if (path && path.b === sel) fit(path.ids ?? [path.a, path.b]);
    else if (sel) { setPath(null); fit([sel, ...linksOf(sel).slice(0, 14).map((l) => l.to)]); }
    else fit(box.current!.clientWidth < 700 ? w.nodes.slice(0, 7).map((n) => n.id) : w.nodes.slice(0, 70).map((n) => n.id));
  }, [sel, known, w.nodes.length > 0]);
  useEffect(() => {
    const b = box.current!;
    const wheel = (e: WheelEvent) => {
      e.preventDefault(); setEase(false);
      const r = b.getBoundingClientRect(), mx = e.clientX - r.left, my = e.clientY - r.top;
      setCam((c) => { const z = Math.max(0.2, Math.min(2, c.z * Math.exp(-e.deltaY / 400))); return { z, x: mx - ((mx - c.x) * z) / c.z, y: my - ((my - c.y) * z) / c.z }; });
    };
    b.addEventListener("wheel", wheel, { passive: false });
    return () => b.removeEventListener("wheel", wheel);
  }, []);

  const down = (e: React.PointerEvent) => { drag.current.pts.set(e.pointerId, { x: e.clientX, y: e.clientY }); if (drag.current.pts.size === 1) drag.current.moved = 0; setEase(false); };
  const move = (e: React.PointerEvent) => {
    const { pts } = drag.current; const was = pts.get(e.pointerId); if (!was) return;
    const now = { x: e.clientX, y: e.clientY }; const other = [...pts].find(([k]) => k !== e.pointerId)?.[1];
    drag.current.moved += Math.hypot(now.x - was.x, now.y - was.y);
    if (drag.current.moved > 5 && !box.current!.hasPointerCapture(e.pointerId)) box.current!.setPointerCapture(e.pointerId);
    if (other) {
      const k = Math.hypot(now.x - other.x, now.y - other.y) / Math.max(1, Math.hypot(was.x - other.x, was.y - other.y));
      const r = box.current!.getBoundingClientRect(), mx = (now.x + other.x) / 2 - r.left, my = (now.y + other.y) / 2 - r.top;
      setCam((c) => { const z = Math.max(0.2, Math.min(2, c.z * k)); return { z, x: mx - ((mx - c.x) * z) / c.z, y: my - ((my - c.y) * z) / c.z }; });
    } else setCam((c) => ({ ...c, x: c.x + now.x - was.x, y: c.y + now.y - was.y }));
    pts.set(e.pointerId, now);
  };
  const up = (e: React.PointerEvent) => { drag.current.pts.delete(e.pointerId); };

  const pick = async (n: string) => {
    if (drag.current.moved > 5) return;
    if (from && from !== n) {
      const a = from; setFrom(null);
      try {
        const m = await read<MapPart>(`path?from=${encodeURIComponent(a)}&to=${encodeURIComponent(n)}`);
        add(m); setPath({ a, b: n, ids: m.nodes.length ? m.nodes.map((x) => x.id) : null, links: m.links ?? [] });
      } catch (e) { setProblem((e as Error).message); }
    } else setPath(null);
    go(`/map/${encodeURIComponent(n)}`);
  };
  const lit = useMemo(() => {
    if (path) return new Set(path.ids ?? [path.a, path.b]);
    return sel ? new Set([sel, ...linksOf(sel).map((l) => l.to)]) : null;
  }, [sel, path, w]);
  const hot = (a: string, b: string) => {
    if (path) { const p = path.ids; if (!p) return false; const i = p.indexOf(a), j = p.indexOf(b); return i >= 0 && j >= 0 && Math.abs(i - j) === 1; }
    return !!sel && (a === sel || b === sel);
  };
  const n = sel ? nodeOf[sel] : null;
  const about = sel ? w.about[sel] : undefined;

  return (
    <main className="nx-map" data-open={!!n || undefined}>
      <div className="nx-map__view" ref={box} onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up}
        onClick={(e) => { if (drag.current.moved <= 5 && !(e.target as HTMLElement).closest("button")) { setPath(null); setFrom(null); go("/map"); } }}>
        {!w.nodes.length && (problem ? <EmptyState title="The map didn't load" description={problem} /> : <div className="nx-pad" role="status" aria-label="Loading the map"><Skeleton variant="rect" width={160} height={36} /></div>)}
        <div className="nx-map__world" data-ease={ease || undefined} style={{ transform: `translate(${cam.x}px, ${cam.y}px) scale(${cam.z})` }}>
          <svg aria-hidden="true">
            {w.links.map((l) => { const a = w.at[l.a], b = w.at[l.b]; return a && b && <line key={key(l)} x1={a.x} y1={a.y} x2={b.x} y2={b.y} data-hot={hot(l.a, l.b) || undefined} data-dim={(lit && !hot(l.a, l.b)) || undefined} />; })}
          </svg>
          {w.nodes.map((m) => {
            const p = w.at[m.id];
            return p && (
              <button key={m.id} type="button" className="nx-node" style={{ left: p.x, top: p.y, height: p.h }}
                data-slot={m.slot} data-sel={sel === m.id || from === m.id || undefined} data-dim={(lit && !lit.has(m.id)) || undefined} onClick={() => void pick(m.id)}>
                {m.img && <img src={m.img} alt="" draggable={false} />}{m.slot && <i />}<span>{m.label}</span>
              </button>
            );
          })}
        </div>
        {from && <p className="nx-map__hint">Now tap the other thing. <button type="button" onClick={() => setFrom(null)}>Cancel</button></p>}
        <div className="nx-map__tools"><button type="button" onClick={() => { setEase(true); fit(w.nodes.map((x) => x.id)); }} aria-label="Show the whole map" title="Show the whole map"><I.Fit size={20} /></button></div>
      </div>
      <aside className="nx-map__side" aria-live="polite">
        {!n ? (
          <>
            <h1>Map</h1>
            <p className="nx-quiet">Everything in Nexus and how it hangs together. Tap a name to see what it touches.</p>
            <h2>{guest ? "Start from a favourite" : "Start from something you like"}</h2>
            <div className="nx-map__start">{topics.filter((t) => t.slot === "like" && t.node && t.sources.length > 0).slice(0, 8).map((t) => <Button key={t.id} size="sm" variant="secondary" onClick={() => go(`/map/${t.node}`)}>{t.name}</Button>)}</div>
            <ul className="nx-key"><li data-slot="like"><i />{guest ? "A favourite" : "You like it"}</li><li data-slot="surprise"><i />A close surprise</li><li data-slot="new"><i />{guest ? "Being tried out" : "New to you"}</li></ul>
          </>
        ) : (
          <>
            <header>{n.img && <img src={n.img} alt="" />}<div><p className="nx-meta"><span>{n.kind}</span></p><h1>{n.label}</h1></div>
              <button type="button" className="nx-act" aria-label="Close" onClick={() => { setPath(null); go("/map"); }}><I.Close size={20} /></button></header>
            {n.about && <p className="nx-map__about">{n.about}</p>}
            <div className="nx-map__do">
              {n.topic && n.topic !== "-" && topicOf(n.topic).id === n.topic && <Button size="sm" variant="secondary" onClick={() => go(`/t/${n.topic}`)}>Topic page</Button>}
              <Button size="sm" variant="secondary" onClick={() => { setPath(null); setFrom(n.id); }}>Find the way to…</Button>
            </div>
            {path && path.b === n.id ? (
              path.ids ? (
                <><h2>From {nodeOf[path.a]?.label} in {path.ids.length - 1} {path.ids.length === 2 ? "step" : "steps"}</h2>
                  <ol className="nx-steps">{path.ids.map((s, k) => {
                    const l = k > 0 ? path.links.find((x) => (x.a === s && x.b === path.ids![k - 1]) || (x.b === s && x.a === path.ids![k - 1])) : null;
                    return <li key={s}>{l && <span>{l.how}<small>{l.source}</small></span>}<b>{nodeOf[s]?.label}</b></li>;
                  })}</ol></>
              ) : <p className="nx-quiet">Nothing joins {nodeOf[path.a]?.label} and {n.label} yet.</p>
            ) : (
              <>
                {about && about.items.length > 0 && <><h2>Here about it</h2>{about.items.map((i) => <Row key={i} item={byId[i]} />)}</>}
                <h2>Touches</h2>
                {linksOf(n.id).map((l, k) => <button key={l.to + k} type="button" className="nx-lead" onClick={() => { setPath(null); go(`/map/${encodeURIComponent(l.to)}`); }}><b>{nodeOf[l.to].label}</b><span>{l.how}</span><small>{l.from}</small></button>)}
                {!!about?.more && <p className="nx-quiet">And {about.more} more.</p>}
                {about && about.items.length < 3 && <LookFor key={n.id} about={n.label} />}
              </>
            )}
          </>
        )}
      </aside>
    </main>
  );
}
