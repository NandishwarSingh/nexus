import { Button, Dialog, EmptyState, IconButton, Input, Skeleton, useToast } from "hosanna-ui";
import { Reorder, useDragControls } from "motion/react";
import { useEffect, useState, useSyncExternalStore } from "react";
import { api, read } from "./api";
import { type Item, byId, guest, learn } from "./data";
import * as I from "./icons";
import { Tune } from "./Post";
import { go } from "./route";
import { get, playAll, set, useStore } from "./store";

/* Playlists the owner made, and mixes the hub puts together each day. */

export interface List { id: string; name: string; about?: string; n: number; len: number; pics: string[]; has?: boolean; songs?: Item[] }
interface Known { lists: List[]; mixes: List[]; at: number }
let known: Known = { lists: [], mixes: [], at: 0 };
const subs = new Set<() => void>();
const put = (p: Partial<Known>) => { known = { ...known, ...p }; subs.forEach((f) => f()); };
const isMix = (id: string) => id.startsWith("mix-");
const long = (sec: number) => { const m = Math.round(sec / 60); return m < 60 ? `${m} min` : `${Math.floor(m / 60)} h ${m % 60} min`; };
const facts = (l: List) => [`${l.n} ${l.n === 1 ? "song" : "songs"}`, l.len > 0 && long(l.len)].filter(Boolean).join(", ");

async function fetchLists() {
  put({ at: Date.now() });
  const [a, b] = await Promise.allSettled([guest || !get().vault.open ? Promise.resolve({ playlists: [] }) : read<{ playlists: List[] }>("playlists"), read<{ mixes: List[] }>("mixes")]);
  if (b.status === "fulfilled") b.value.mixes.forEach((m) => learn(m.songs));
  put({ ...(a.status === "fulfilled" && { lists: a.value.playlists }), ...(b.status === "fulfilled" && { mixes: b.value.mixes }) });
}
/** The lists, asked for again when something changed or half an hour went by. */
export function useLists() {
  const k = useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => known);
  const open = useStore((s) => s.vault.open), ready = useStore((s) => s.phase === "ready" && !s.away);
  useEffect(() => { if (ready && Date.now() - known.at > 30 * 60e3) void fetchLists(); }, [ready]);
  useEffect(() => { if (ready) void fetchLists(); }, [open]);
  return k;
}

/** Four covers make the cover. */
export function Cover({ list, big }: { list: List; big?: boolean }) {
  return <span className="nx-quilt" data-n={Math.min(list.pics.length, 4)} data-big={big || undefined}>{list.pics.length ? list.pics.slice(0, list.pics.length < 4 ? 1 : 4).map((p) => <img key={p} src={p} alt="" loading="lazy" />) : <I.Note size={30} />}</span>;
}

const start = async (l: List, shuffled = false) => {
  const songs = l.songs ?? (await read<List>(`playlists/${l.id}`)).songs ?? [];
  const ids = learn(songs);
  if (shuffled) for (let i = ids.length - 1; i > 0; i--) { const j = Math.floor(Math.random() * (i + 1)); [ids[i], ids[j]] = [ids[j], ids[i]]; }
  if (ids.length) playAll(ids);
};

/** A mix or a playlist between two posts of the feed. */
export function ListCard({ at }: { at: number }) {
  const { lists, mixes } = useLists();
  const { toast } = useToast();
  // A mix, then one of the owner's own, and so on down the feed.
  const all: List[] = [];
  for (let k = 0; k < Math.max(lists.length, mixes.length); k++) { if (mixes[k]) all.push(mixes[k]); if (lists[k]?.n) all.push(lists[k]); }
  const l = all[at];
  if (!l) return null;
  const songs = l.songs?.map((s) => byId[s.id]) ?? [];
  const keep = async () => {
    try { const p = await api<List>("POST", "playlists", { Name: l.name, Items: l.songs?.map((s) => s.id) }); void fetchLists(); toast({ title: "Saved as a playlist", description: l.name, action: { label: "Open", onClick: () => go(`/list/${p.id}`) } }); }
    catch (e) { toast({ title: "It wasn't saved", description: (e as Error).message }); }
  };
  return (
    <article className="nx-mix" aria-label={l.name}>
      <header>
        <a href={`#/list/${l.id}`} aria-label={`Open ${l.name}`}><Cover list={l} /></a>
        <div><small>{isMix(l.id) ? "Mix for today" : "Your playlist"}</small><h3><a href={`#/list/${l.id}`}>{l.name}</a></h3><p>{facts(l)}</p>
          <span><Button size="sm" variant="primary" startIcon={<I.Play size={15} filled />} onClick={() => void start(l)}>Play</Button>
            {isMix(l.id) && !guest ? <Button size="sm" variant="ghost" onClick={() => void keep()}>Keep it</Button> : <Button size="sm" variant="ghost" onClick={() => void start(l, true)}>Shuffle</Button>}</span></div>
      </header>
      {songs.length > 0 && <div className="nx-mix__songs">{songs.slice(0, 4).map((s, k) => <Tune key={s.id} item={s} onPlay={() => playAll(songs.slice(k).map((x) => x.id))} />)}</div>}
    </article>
  );
}

export function ListGrid() {
  const { lists, mixes } = useLists();
  const [making, setMaking] = useState(false);
  const tile = (l: List) => <a key={l.id} className="nx-tile" href={`#/list/${l.id}`}><Cover list={l} /><b>{l.name}</b><small>{facts(l)}</small></a>;
  return (
    <>
      {lists.length ? <div className="nx-grid" data-kind="songs">{lists.map(tile)}</div> : <EmptyState title="No playlists yet" description="Make one here, or tap the list button on any song." />}
      <p className="nx-lib__make"><Button variant="secondary" startIcon={<I.Plus size={18} />} onClick={() => setMaking(true)}>New playlist</Button></p>
      {mixes.length > 0 && <><h2 className="nx-lib__sub">Made for today</h2><div className="nx-grid" data-kind="songs">{mixes.map(tile)}</div></>}
      <Name open={making} close={() => setMaking(false)} title="New playlist" done={async (name) => { const p = await api<List>("POST", "playlists", { Name: name, Items: [] }); void fetchLists(); go(`/list/${p.id}`); }} />
    </>
  );
}

function Name({ open, close, title, was = "", done }: { open: boolean; close: () => void; title: string; was?: string; done: (name: string) => Promise<void> }) {
  const [text, setText] = useState(was), [busy, setBusy] = useState(false), [problem, setProblem] = useState("");
  useEffect(() => { if (open) { setText(was); setProblem(""); } }, [open, was]);
  const save = async () => { setBusy(true); try { await done(text.trim()); close(); } catch (e) { setProblem((e as Error).message); } setBusy(false); };
  return (
    <Dialog open={open} onOpenChange={(o) => { if (!o) close(); }} title={title} footer={<><Button variant="ghost" onClick={close}>Cancel</Button><Button variant="primary" loading={busy} disabled={!text.trim()} onClick={() => void save()}>Save</Button></>}>
      <form onSubmit={(e) => { e.preventDefault(); if (text.trim() && !busy) void save(); }}><Input autoFocus value={text} maxLength={80} onChange={(e) => setText(e.target.value)} placeholder="Name" aria-label="Name" />{problem && <p className="nx-problem" role="alert">{problem}</p>}</form>
    </Dialog>
  );
}

/** Which playlists a song goes in. It opens from any song. */
export function ListDialog() {
  const id = useStore((s) => s.listing), open = useStore((s) => s.vault.open);
  const [l, setL] = useState<List[] | null>(null);
  const [name, setName] = useState(""), [problem, setProblem] = useState("");
  useEffect(() => { setL(null); setName(""); setProblem(""); if (id && open) read<{ playlists: List[] }>(`playlists?item=${id}`).then((r) => setL(r.playlists), (e: Error) => setProblem(e.message)); }, [id, open]);
  const close = () => set({ listing: null });
  if (!id) return null;
  const flip = async (x: List) => {
    const turn = (has: boolean) => setL((o) => o && o.map((y) => (y.id === x.id ? { ...y, has, n: y.n + (has ? 1 : -1) } : y)));
    turn(!x.has); setProblem("");
    try { if (x.has) await api("DELETE", `playlists/${x.id}/songs/${id}`); else await api("POST", `playlists/${x.id}/songs`, { Items: [id] }); void fetchLists(); }
    catch (e) { turn(!!x.has); setProblem((e as Error).message); }
  };
  const make = async () => {
    try { const p = await api<List>("POST", "playlists", { Name: name.trim(), Items: [id] }); setL((o) => [{ ...p, has: true }, ...(o ?? [])]); setName(""); setProblem(""); void fetchLists(); }
    catch (e) { setProblem((e as Error).message); }
  };
  return (
    <Dialog open onOpenChange={(o) => { if (!o) close(); }} title="Add to a playlist" description={byId[id]?.title} footer={<Button variant="primary" onClick={close}>Done</Button>}>
      {!open ? <p>Playlists open with the lock. <a className="nx-under" href="#/lock" onClick={close}>Unlock</a></p> : (
        <div className="nx-pick">
          {l?.map((x) => <button key={x.id} type="button" role="checkbox" aria-checked={!!x.has} onClick={() => void flip(x)}><Cover list={x} /><span><b>{x.name}</b><small>{facts(x)}</small></span><i>{x.has && <I.Check size={18} />}</i></button>)}
          <form onSubmit={(e) => { e.preventDefault(); if (name.trim()) void make(); }}><Input value={name} maxLength={80} onChange={(e) => setName(e.target.value)} placeholder="New playlist" aria-label="Name of a new playlist" /><Button type="submit" variant="secondary" disabled={!name.trim()}>Make</Button></form>
          {problem && <p className="nx-problem" role="alert">{problem}</p>}
        </div>
      )}
    </Dialog>
  );
}

function Line({ item, onPlay, onRemove }: { item: Item; onPlay: () => void; onRemove: () => void }) {
  const drag = useDragControls();
  return (
    <Reorder.Item value={item.id} dragListener={false} dragControls={drag} className="nx-line" whileDrag={{ scale: 1.01, zIndex: 2 }}>
      <button type="button" className="nx-line__grip" aria-label={`Move ${item.title}`} onPointerDown={(e) => drag.start(e)}><I.Grip size={18} /></button>
      <Tune item={item} onPlay={onPlay} />
      <IconButton size="sm" variant="ghost" label={`Take out ${item.title}`} icon={<I.Close size={18} />} onClick={onRemove} />
    </Reorder.Item>
  );
}

export function ListPage({ id }: { id: string }) {
  const mix = isMix(id);
  const { mixes } = useLists();
  const [l, setL] = useState<List | null>(null), [ids, setIds] = useState<string[]>([]);
  const [problem, setProblem] = useState(""), [naming, setNaming] = useState(false);
  const { toast } = useToast();
  const found = mix ? mixes.find((m) => m.id === id) : undefined;
  const look = () => read<List>(`playlists/${id}`).then((p) => { setIds(learn(p.songs)); setL(p); }, (e: Error) => setProblem(e.message));
  useEffect(() => { if (!mix) void look(); }, [id]);
  useEffect(() => { if (found) { setL(found); setIds(found.songs?.map((s) => s.id) ?? []); } }, [found]);
  if (!l) return <main className="nx-page">{problem ? <EmptyState title="That playlist isn't here" description="It may have been removed." action={{ label: "All playlists", onClick: () => go("/library/lists") }} /> : <><Skeleton variant="rect" height={150} width={150} /><Skeleton variant="text" lines={4} /></>}</main>;
  const fail = (e: unknown) => { toast({ title: "That didn't work", description: (e as Error).message }); void look(); };
  const order = () => { void api("PUT", `playlists/${id}/songs`, { Items: ids }).then(() => fetchLists(), fail); };
  const out = async (s: string) => {
    const before = ids; setIds(ids.filter((x) => x !== s));
    try { await api("DELETE", `playlists/${id}/songs/${s}`); void look(); void fetchLists(); toast({ title: "Taken out", description: byId[s].title, action: { label: "Undo", onClick: () => void api("POST", `playlists/${id}/songs`, { Items: [s] }).then(() => api("PUT", `playlists/${id}/songs`, { Items: before })).then(look, fail) } }); }
    catch (e) { setIds(before); fail(e); }
  };
  const remove = async () => {
    try { await api("DELETE", `playlists/${id}`); void fetchLists(); go("/library/lists"); toast({ title: "Playlist removed", description: l.name, action: { label: "Undo", onClick: () => void api("POST", `playlists/${id}/back`).then(() => { void fetchLists(); go(`/list/${id}`); }, fail) } }); } catch (e) { fail(e); }
  };
  const keep = async () => { try { const p = await api<List>("POST", "playlists", { Name: l.name, Items: ids }); void fetchLists(); go(`/list/${p.id}`); toast({ title: "Saved as a playlist", description: l.name }); } catch (e) { fail(e); } };
  const from = (k: number) => () => playAll(ids.slice(k));
  return (
    <main className="nx-page nx-listpage">
      <header><Cover list={l} big /><div><small>{mix ? "Mix for today" : "Your playlist"}</small><h1>{l.name}</h1><p>{facts(l)}</p>
        <span><Button variant="primary" disabled={!ids.length} startIcon={<I.Play size={17} filled />} onClick={from(0)}>Play</Button><Button variant="secondary" disabled={!ids.length} onClick={() => void start({ ...l, songs: ids.map((i) => byId[i]) }, true)}>Shuffle</Button>
          {mix ? !guest && <Button variant="ghost" onClick={() => void keep()}>Keep it</Button> : <><Button variant="ghost" onClick={() => setNaming(true)}>Rename</Button><Button variant="ghost" onClick={() => void remove()}>Remove</Button></>}</span></div></header>
      {ids.length === 0 && <p className="nx-quiet">Nothing in it yet. Tap the list button on any song to put it here.</p>}
      {mix ? <div>{ids.map((s, k) => <Tune key={s} item={byId[s]} onPlay={from(k)} />)}</div>
        : <Reorder.Group axis="y" values={ids} onReorder={setIds} className="nx-lines-list" onPointerUp={() => { if (l.songs && ids.join() !== l.songs.map((s) => s.id).join()) order(); }}>{ids.map((s, k) => <Line key={s} item={byId[s]} onPlay={from(k)} onRemove={() => void out(s)} />)}</Reorder.Group>}
      <Name open={naming} close={() => setNaming(false)} title="Rename" was={l.name} done={async (name) => { await api("PATCH", `playlists/${id}`, { Name: name }); setL({ ...l, name }); void fetchLists(); }} />
    </main>
  );
}
