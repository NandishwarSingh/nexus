import { Button, useToast } from "hosanna-ui";
import { useEffect, useMemo, useState } from "react";
import { api, read } from "./api";
import { type Item, ago, byId, learn, short, topicOf } from "./data";
import * as I from "./icons";
import { go } from "./route";
import { play, set, useStore } from "./store";

/* The same search, asked of other places right now. Each place answers in its own time,
 * and one tap brings a result into Nexus. */

interface Hit extends Item { here?: boolean; show?: boolean }
interface Place { id: string; name: string }
interface Answer { ids: string[]; problem: string }
const asked = new Map<string, Answer>();
let places: Place[] = [];
const PLAYS = ["video", "song"];

export function Elsewhere({ q }: { q: string }) {
  const [list, setList] = useState(places);
  const [only, setOnly] = useState("all");
  const [, turn] = useState(0);
  useEffect(() => { if (!places.length) read<{ places: Place[] }>("find").then((r) => { places = r.places; setList(places); }, () => {}); }, []);
  useEffect(() => {
    let on = true; setOnly("all");
    for (const p of list) {
      const key = `${p.id} ${q}`;
      if (asked.has(key)) continue;
      read<{ items: Hit[] | null }>(`find?place=${p.id}&q=${encodeURIComponent(q)}`)
        .then((r) => asked.set(key, { ids: learn(r.items), problem: "" }), (e: Error) => asked.set(key, { ids: [], problem: e.message }))
        .then(() => { if (asked.size > 200) asked.delete(asked.keys().next().value!); if (on) turn((n) => n + 1); });
    }
    return () => { on = false; };
  }, [q, list]);
  const of = (p: Place) => asked.get(`${p.id} ${q}`);
  // Places that answered with something come first, in the order they are listed in.
  const shown = useMemo(() => list.filter((p) => only === "all" || p.id === only), [list, only]);
  const waiting = list.some((p) => !of(p));
  const none = list.length > 0 && !waiting && list.every((p) => !of(p)!.ids.length);
  const failed = list.filter((p) => of(p)?.problem);
  return (
    <section className="nx-web" aria-labelledby="web-h" aria-busy={waiting}>
      <header><h2 id="web-h">Everywhere else</h2><p className="nx-quiet">{waiting ? "Asking them now" : "One tap brings it into your feed"}</p></header>
      <nav className="nx-web__places" aria-label="Places">
        <button type="button" aria-pressed={only === "all"} onClick={() => setOnly("all")}>All</button>
        {list.map((p) => { const a = of(p); return <button key={p.id} type="button" aria-pressed={only === p.id} disabled={!!a && !a.ids.length} onClick={() => setOnly(p.id)}>{p.name}<small>{a ? (a.problem ? "off" : a.ids.length) : <i />}</small></button>; })}
      </nav>
      {shown.map((p) => {
        const a = of(p);
        if (!a?.ids.length) return null;
        const ids = only === "all" ? a.ids.slice(0, 3) : a.ids;
        return (
          <div key={p.id} className="nx-web__place">
            {only === "all" && <h3>{p.name}{a.ids.length > 3 && <button type="button" onClick={() => { setOnly(p.id); }}>All {a.ids.length}</button>}</h3>}
            {ids.map((id) => <Result key={id} hit={byId[id] as Hit} />)}
          </div>
        );
      })}
      {none && <p className="nx-quiet">Nobody else knows "{q}" either.</p>}
      {!waiting && failed.length > 0 && <p className="nx-quiet">Didn't answer: {failed.map((p) => p.name).join(", ")}.</p>}
    </section>
  );
}

function Result({ hit }: { hit: Hit }) {
  const [state, setState] = useState<"" | "busy" | "in" | "follows">(hit.here ? "in" : "");
  const now = useStore((s) => s.now === hit.id), playing = useStore((s) => s.playing);
  const { toast } = useToast();
  const plays = PLAYS.includes(hit.kind) && !!hit.yt;
  const look = () => { if (state === "in") go(`/item/${hit.id}`); else if (plays) { if (now) set({ playing: !playing }); else play(hit.id); } else window.open(hit.url, "_blank", "noopener"); };
  const out = async () => { try { await api("DELETE", `find/${hit.id}`); setState(""); } catch (e) { toast({ title: "It's still in", description: (e as Error).message }); } };
  const add = async () => {
    setState("busy");
    try {
      const r = await api<{ item?: Item; said?: string }>("POST", `find/${hit.id}`, {});
      if (r.item) learn([r.item]);
      setState(r.item ? "in" : "follows");
      toast(r.item ? { title: "It's in Nexus", description: `Under ${topicOf(r.item.topic).name}.`, action: { label: "Undo", onClick: () => void out() } } : { title: "Following it", description: `New episodes of ${hit.title} come in by themselves when they're good.` });
    } catch (e) { setState(""); toast({ title: "It didn't go in", description: (e as Error).message }); }
  };
  const facts = [hit.by !== hit.site && hit.by, hit.len, hit.views ? `${short(hit.views)} ${hit.kind === "song" ? "plays" : "views"}` : "", hit.date && hit.kind !== "song" && ago(hit.date), !plays && hit.site].filter(Boolean);
  return (
    <article className="nx-hit" data-square={["song", "podcast"].includes(hit.kind) || hit.show || undefined}>
      <button type="button" className="nx-hit__pic" onClick={look} aria-label={plays ? `${now && playing ? "Pause" : "Play"} ${hit.title}` : `Open ${hit.title}`}>
        {hit.img ? <img src={hit.img} alt="" loading="lazy" onError={(e) => { e.currentTarget.style.visibility = "hidden"; }} /> : <I.File size={22} />}
        {plays && <span>{now && playing ? <I.Pause size={20} /> : <I.Play size={20} filled />}</span>}
      </button>
      <div><h4><button type="button" onClick={look}>{hit.title}</button></h4><p className="nx-meta">{facts.map((f, k) => <span key={k}>{f}</span>)}</p>{hit.lede && !plays && <p className="nx-hit__lede">{hit.lede}</p>}</div>
      {state === "in" ? <Button size="sm" variant="ghost" startIcon={<I.Check size={17} />} onClick={() => go(`/item/${hit.id}`)}><span className="nx-hit__say">In Nexus</span></Button>
        : state === "follows" ? <Button size="sm" variant="ghost" disabled startIcon={<I.Check size={17} />}><span className="nx-hit__say">Following</span></Button>
        : <Button size="sm" variant="secondary" loading={state === "busy"} startIcon={<I.Plus size={17} />} onClick={() => void add()}><span className="nx-hit__say">{hit.show ? "Follow" : "Add"}</span></Button>}
    </article>
  );
}
