import { Button, EmptyState, IconButton, Input, Menu, MenuItem, MenuSeparator, Skeleton, Switch, Tab, TabList, Tabs, useToast } from "hosanna-ui";
import { Fragment, useEffect, useMemo, useRef, useState } from "react";
import { Refused, api, read } from "./api";
import { open as openItem } from "./bits";
import { byId, day, size } from "./data";
import * as I from "./icons";
import { type Doc, type Library, type Work, loadLibrary, partName, quiet, shelf } from "./lib";
import { useEnd } from "./list";
import { ListGrid } from "./Playlists";
import { go } from "./route";
import { get, play, set, useStore } from "./store";
import { UploadBar } from "./Upload";

export const mins = (s: number) => (s >= 3600 ? `${Math.floor(s / 3600)} h ${Math.round((s % 3600) / 60)} min` : s >= 90 ? `${Math.round(s / 60)} min` : `${Math.round(s)} s`);
const when = (t: number) => day(new Date(t * 1000).toISOString());

export function Locked({ what }: { what: string }) {
  return <div className="nx-shut"><I.Lock size={26} /><div><b>{what} are locked</b><p>They're kept encrypted. Your master password or your board opens them.</p></div><Button variant="primary" onClick={() => go("/lock")}>Unlock</Button></div>;
}

export function useLibrary(removed = false) {
  const [l, setL] = useState<Library | null>(removed ? null : shelf);
  const [problem, setProblem] = useState("");
  const rev = useStore((s) => s.rev);
  const open = useStore((s) => s.vault.open);
  const again = () => loadLibrary(removed).then((x) => { setL(x); setProblem(""); }, (e: Error) => setProblem(e.message));
  useEffect(() => { void again(); }, [rev, open, removed]);
  // While something is still being made ready, look again now and then.
  const busy = !!l && (l.works.some((w) => w.parts.some((p) => p.state === "new")) || l.docs.some((d) => d.state === "new"));
  useEffect(() => { if (!busy) return; const t = setInterval(() => void again(), 6000); return () => clearInterval(t); }, [busy, removed]);
  return { l, problem, again };
}

function Cover({ work }: { work: Work }) {
  const img = work.cover || work.parts.find((p) => p.img)?.img;
  return <span className="nx-cover" data-kind={work.kind}>{img ? <img src={`/art/${img}`} alt="" loading="lazy" /> : work.kind === "album" ? <I.Note size={30} /> : <I.Film size={30} />}</span>;
}

const TABS = [["films", "Films"], ["series", "Series"], ["songs", "Songs"], ["lists", "Playlists"], ["files", "Files"], ["chats", "Chats"], ["removed", "Removed"]] as const;

export function LibraryPage({ tab }: { tab: string }) {
  const at = tab || "films";
  const { l, problem, again } = useLibrary(at === "removed");
  const { toast } = useToast();
  const open = useStore((s) => s.vault.open);
  const [q, setQ] = useState("");
  const works = l?.works ?? [], docs = l?.docs ?? [];
  const n: Record<string, number> = at === "removed" ? {} : { films: works.filter((w) => w.kind === "film").length, series: works.filter((w) => w.kind === "series").length, songs: works.filter((w) => w.kind === "album").reduce((s, w) => s + w.parts.length, 0), files: docs.filter((d) => d.kind !== "chat").length, chats: docs.filter((d) => d.kind === "chat").length };
  const match = (s: string) => s.toLowerCase().includes(q.trim().toLowerCase());
  const grid = works.filter((w) => w.kind === (at === "films" ? "film" : at === "series" ? "series" : "album")).filter((w) => match(`${w.title} ${w.by}`));
  const list = docs.filter((d) => (at === "chats") === (d.kind === "chat")).filter((d) => match(d.title));
  const restore = (path: string, name: string) => api("POST", path).then(() => { void again(); toast({ title: "Back in the library", description: name }); }, (e: Error) => toast({ title: "That didn't work", description: e.message }));
  return (
    <main className="nx-lib">
      <header className="nx-lib__head"><h1>Library</h1><Button variant="primary" startIcon={<I.Upload size={18} />} onClick={() => go("/upload")}>Upload</Button></header>
      <UploadBar />
      <Tabs value={at} onValueChange={(v) => { setQ(""); go(`/library/${v}`); }}><TabList aria-label="Kinds">{TABS.map(([k, name]) => <Tab key={k} value={k} badge={n[k] || undefined}>{name}</Tab>)}</TabList></Tabs>
      {(grid.length > 12 || list.length > 12 || q) && at !== "removed" && <div className="nx-lib__find"><Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find by name" aria-label="Find by name" startSlot={<I.Search size={18} />} /></div>}
      {!l && (problem ? <EmptyState title="The library didn't load" description={problem} action={{ label: "Try again", onClick: () => void again() }} /> : <div className="nx-grid" role="status" aria-label="Loading">{[1, 2, 3, 4].map((k) => <Skeleton key={k} variant="rect" height={170} />)}</div>)}
      {at === "lists" && (l && !open ? <Locked what="Playlists" /> : <ListGrid />)}
      {l && (at === "films" || at === "series" || at === "songs") && (grid.length ? (
        <div className="nx-grid" data-kind={at}>
          {grid.map((w) => {
            const first = w.parts[0], bad = w.parts.find((p) => p.state === "broken"), busy = w.parts.filter((p) => p.state === "new").length;
            return (
              <a key={w.id} className="nx-tile" href={w.kind === "film" && w.parts.length === 1 && first.state === "ready" ? `#/item/${partName(first.id)}` : `#/work/${w.id}`}>
                <Cover work={w} />
                <b>{w.title}</b>
                <small>{busy ? `Getting ready${w.parts.length > 1 ? `, ${busy} to go` : ""}` : bad ? "Can't be played" : w.kind === "film" ? [w.year || null, first?.len ? mins(first.len) : null].filter(Boolean).join(", ") : w.kind === "series" ? `${w.parts.length} ${w.parts.length === 1 ? "episode" : "episodes"}` : w.by || `${w.parts.length} songs`}</small>
              </a>
            );
          })}
        </div>
      ) : <EmptyState title={q ? "Nothing with that name" : at === "films" ? "No films yet" : at === "series" ? "No series yet" : "No songs yet"} description={q ? undefined : "Upload a folder and it sorts films, series and songs by itself. They show up in your feed too."} action={q ? undefined : { label: "Upload a folder", onClick: () => go("/upload") }} />)}
      {l && (at === "files" || at === "chats") && (l.locked ? <Locked what={at === "files" ? "Files" : "Chats"} /> : list.length ? <ul className="nx-docs">{list.map((d) => <DocLine key={d.id} d={d} again={again} />)}</ul>
        : <EmptyState title={q ? "Nothing with that name" : at === "files" ? "No files yet" : "No chats yet"} description={q ? undefined : at === "files" ? "PDFs, documents, photos and recordings. Everything inside them can be searched." : "On your phone open a WhatsApp chat, tap its name, then Export chat, and upload the zip here."} action={q ? undefined : { label: "Upload", onClick: () => go("/upload") }} />)}
      {l && at === "removed" && (works.length + docs.length ? (
        <><p className="nx-quiet nx-pad">Removed things stay here for 30 days, then they're gone for good.</p>
          <ul className="nx-docs">
            {works.map((w) => <li key={w.id}><span className="nx-docs__pic"><Cover work={w} /></span><div><b>{w.title}</b><small>Removed {when(w.gone)}, {size(w.size)}</small></div><Button size="sm" variant="secondary" onClick={() => void restore(`works/${w.id}/restore`, w.title)}>Bring back</Button></li>)}
            {docs.map((d) => <li key={d.id}><span className="nx-docs__pic"><I.File size={22} /></span><div><b>{d.title}</b><small>Removed {when(d.gone)}, {size(d.size)}</small></div><Button size="sm" variant="secondary" onClick={() => void restore(`docs/${d.id}/restore`, d.title)}>Bring back</Button></li>)}
          </ul></>
      ) : <EmptyState title="Nothing removed" description="What you remove stays here for 30 days first." />)}
      {l && at !== "removed" && <p className="nx-quiet nx-lib__free">{size(l.free)} free on the home lab.</p>}
    </main>
  );
}

function useRemove(again?: () => void) {
  const { toast } = useToast();
  const look = () => { again?.(); set({ rev: get().rev + 1 }); };
  return (path: string, name: string) => api("DELETE", path).then(() => {
    look();
    toast({ title: "Removed", description: `${name} stays under Removed for 30 days.`, duration: 10000, action: { label: "Undo", onClick: () => void api("POST", `${path}/restore`).then(look) } });
  }, (e: Error) => toast({ title: "That didn't work", description: e.message }));
}

const docWord = (d: Doc) => (d.kind === "chat" ? `${d.sections.toLocaleString("en")} messages` : d.kind === "media" ? { jpg: "Photo", jpeg: "Photo", png: "Picture", webp: "Picture", heic: "Photo", gif: "Picture" }[d.ext] ?? "Recording" : `${d.ext.toUpperCase()}${d.sections > 1 ? `, ${d.sections} pages` : ""}`);

function DocLine({ d, again }: { d: Doc; again: () => void }) {
  const { toast } = useToast();
  const remove = () => api("POST", `docs/${d.id}/remove`).then(() => { again(); toast({ title: "Removed", description: `${d.title} stays under Removed for 30 days.`, duration: 10000, action: { label: "Undo", onClick: () => void api("POST", `docs/${d.id}/restore`).then(again) } }); }, (e: Error) => toast({ title: "That didn't work", description: e.message }));
  const photo = /^(jpe?g|png|webp|gif)$/.test(d.ext);
  return (
    <li>
      <a className="nx-docs__pic" href={`#/file/${d.id}`} tabIndex={-1} aria-hidden="true">{photo ? <img src={`/file/${d.id}`} alt="" loading="lazy" /> : d.kind === "chat" ? <I.Talk size={22} /> : <I.File size={22} />}</a>
      <a className="nx-docs__name" href={`#/file/${d.id}`}><b>{d.title}</b><small>{d.state === "new" ? "Being read" : d.state === "failed" ? d.note || "Couldn't be read" : docWord(d)}, {size(d.size)}, added {when(d.added)}{d.closed && ", closed to assistants"}</small></a>
      <Menu label="More" align="end" trigger={<IconButton size="sm" variant="ghost" label="More" tooltip={false} icon={<I.More size={20} />} />}>
        <MenuItem icon={<I.Lock size={18} />} onSelect={() => void api("POST", `docs/${d.id}/${d.closed ? "open" : "close"}`).then(again)}>{d.closed ? "Let assistants read it" : "Close it to assistants"}</MenuItem>
        <MenuSeparator />
        <MenuItem icon={<I.Close size={18} />} onSelect={() => void remove()}>Remove</MenuItem>
      </Menu>
    </li>
  );
}

/* ---------------------------------------------- a film, a series, an album -- */

export function WorkPage({ id }: { id: string }) {
  const { l, problem, again } = useLibrary();
  const now = useStore((s) => s.now), playing = useStore((s) => s.playing);
  const { toast } = useToast();
  const remove = useRemove();
  const w = l?.works.find((x) => x.id === id);
  const [season, setSeason] = useState<number | null>(null);
  if (!l) return <main className="nx-page">{problem ? <EmptyState title="That didn't load" description={problem} /> : <Skeleton variant="rect" height={200} />}</main>;
  if (!w) return <main className="nx-page"><EmptyState title="That isn't here" description="It may have been removed. Look under Removed." action={{ label: "Library", onClick: () => go("/library") }} /></main>;
  const seasons = [...new Set(w.parts.map((p) => p.season))];
  const s = season ?? seasons[0];
  const list = w.kind === "series" && seasons.length > 1 ? w.parts.filter((p) => p.season === s) : w.parts;
  const ready = w.parts.filter((p) => p.state === "ready");
  const start = ready.find((p) => partName(p.id) === now) ?? ready[0];
  const run = (part: string) => (w.kind === "album" ? (now === partName(part) ? set({ playing: !playing }) : play(partName(part))) : openItem(byId[partName(part)]));
  return (
    <main className="nx-page nx-work">
      <header className="nx-work__head">
        <Cover work={w} />
        <div>
          <h1>{w.title}</h1>
          <p className="nx-quiet">{[w.by, w.year || null, w.quality, w.langs, w.kind === "album" ? `${w.parts.length} songs` : w.kind === "series" ? `${w.parts.length} episodes` : null, size(w.size)].filter(Boolean).join(", ")}</p>
          <div className="nx-work__acts">
            {start && <Button variant="primary" startIcon={<I.Play size={17} filled />} onClick={() => (w.kind === "album" ? play(partName(start.id)) : openItem(byId[partName(start.id)]))}>Play</Button>}
            <Button variant="ghost" onClick={() => void remove(`works/${w.id}`, w.title).then(() => go("/library"))}>Remove</Button>
          </div>
          <Switch label="Show it in the feed" checked={!w.quiet} onChange={(e) => void quiet(w.id, !e.target.checked).then(again, (x: Error) => toast({ title: "That didn't work", description: x.message }))} />
        </div>
      </header>
      {w.kind === "series" && seasons.length > 1 && <Tabs value={String(s)} onValueChange={(v) => setSeason(Number(v))}><TabList aria-label="Seasons">{seasons.map((x) => <Tab key={x} value={String(x)}>{x ? `Season ${x}` : "Extras"}</Tab>)}</TabList></Tabs>}
      <ol className="nx-parts" data-kind={w.kind}>
        {list.map((p, k) => {
          const on = partName(p.id) === now;
          return (
            <li key={p.id} data-now={on || undefined}>
              <button type="button" disabled={p.state !== "ready"} onClick={() => run(p.id)} aria-label={`Play ${p.title}`}>
                {w.kind === "album" ? <span className="nx-parts__n">{on && playing ? <I.Pause size={18} /> : p.track || k + 1}</span> : <span className="nx-parts__pic">{p.img ? <img src={`/art/${p.img}`} alt="" loading="lazy" /> : <I.Film size={22} />}</span>}
                <span><b>{w.kind === "series" && p.episode ? `${p.episode}. ` : ""}{p.title}</b><small>{p.state === "new" ? p.note || "Getting ready" : p.state === "broken" ? p.note || "Can't be played" : w.kind === "album" ? p.by || w.by : mins(p.len)}</small></span>
                {w.kind === "album" && p.len > 0 && <span className="nx-parts__len">{Math.floor(p.len / 60)}:{String(Math.round(p.len % 60)).padStart(2, "0")}</span>}
              </button>
            </li>
          );
        })}
      </ol>
    </main>
  );
}

/* ------------------------------------------------------ a document, a chat -- */

interface Section { n: number; label: string; who?: string; at?: number; file?: string; text: string }
interface Hit { doc: string; title: string; kind: string; n: number; label: string; snip: string }
/** Words that were found are marked by the hub with two control characters. */
export function Snip({ text }: { text: string }) {
  return <>{text.split(/([\x01][^\x02]*[\x02])/).map((t, k) => (t.startsWith("\x01") ? <mark key={k}>{t.slice(1, -1)}</mark> : <Fragment key={k}>{t}</Fragment>))}</>;
}

export function FilePage({ id, at }: { id: string; at: number }) {
  const [doc, setDoc] = useState<Doc | null>(null);
  const [list, setList] = useState<Section[]>([]);
  const [q, setQ] = useState("");
  const [hits, setHits] = useState<Hit[] | null>(null);
  const [problem, setProblem] = useState<Refused | null>(null);
  const [busy, setBusy] = useState(false);
  const open = useStore((s) => s.vault.open);
  const mark = useRef<HTMLElement>(null);
  const { toast } = useToast();
  const chat = doc?.kind === "chat";
  const step = chat ? 120 : 20;

  useEffect(() => {
    let on = true; setProblem(null); setList([]);
    read<{ doc: Doc; sections: Section[] }>(`docs/${id}?from=${Math.max(0, at - 4)}`).then((r) => { if (on) { setDoc(r.doc); setList(r.sections); } }, (e: Refused) => { if (on) setProblem(e); });
    return () => { on = false; };
  }, [id, at, open]);
  useEffect(() => { if (at && list.length) mark.current?.scrollIntoView({ block: "center" }); }, [at, list.length > 0]);
  useEffect(() => {
    if (!q.trim()) { setHits(null); return; }
    const t = setTimeout(() => { read<{ hits: Hit[] }>(`docs/${id}/find?q=${encodeURIComponent(q)}`).then((r) => setHits(r.hits), () => setHits([])); }, 250);
    return () => clearTimeout(t);
  }, [q, id]);
  const load = async (from: number, front: boolean) => {
    if (busy) return; setBusy(true);
    const tall = document.documentElement.scrollHeight;
    try {
      const n = front ? Math.min(step, list[0].n) : step;
      const r = await read<{ sections: Section[] }>(`docs/${id}?from=${Math.max(0, from)}&n=${n}`);
      setList((l) => (front ? [...r.sections, ...l] : [...l, ...r.sections]));
      if (front) requestAnimationFrame(() => scrollBy(0, document.documentElement.scrollHeight - tall));
    } catch (e) { toast({ title: "That didn't load", description: (e as Error).message }); }
    setBusy(false);
  };
  const last = list[list.length - 1]?.n ?? -1, more = !!doc && last + 1 < doc.sections;
  const end = useEnd(() => { if (more && list.length) void load(last + 1, false); });
  const [me, setMe] = useState(() => localStorage.getItem("nexus-me") ?? "");

  if (problem) return <main className="nx-page">{problem.locked ? <Locked what="Files and chats" /> : <EmptyState title="That isn't here" description="It may have been removed. Look under Removed in the library." action={{ label: "Library", onClick: () => go("/library/files") }} />}</main>;
  if (!doc) return <main className="nx-page" role="status" aria-label="Loading"><Skeleton variant="text" width={280} /><Skeleton variant="rect" height={300} style={{ marginTop: 20 }} /></main>;
  const photo = /^(jpe?g|png|webp|gif)$/.test(doc.ext), sound = /^(mp3|m4a|ogg|opus|wav)$/.test(doc.ext), film = /^(mp4|mov|webm)$/.test(doc.ext);
  return (
    <main className="nx-page nx-file" data-kind={doc.kind}>
      <header>
        <h1>{doc.title}</h1>
        <p className="nx-quiet">{docWord(doc)}, {size(doc.size)}, added {when(doc.added)}</p>
        <div className="nx-file__acts">
          {doc.ext === "pdf" && <Button size="sm" variant="secondary" onClick={() => window.open(`/file/${id}.pdf`, "_blank")}>Open the PDF</Button>}
          {!chat && <a className="nx-act nx-act--b" href={`/file/${id}?save=1`} download>Download</a>}
          <Switch size="sm" label="Assistants may read it" checked={!doc.closed} onChange={(e) => { const c = !e.target.checked; setDoc({ ...doc, closed: c }); api("POST", `docs/${id}/${c ? "close" : "open"}`).catch((x: Error) => { setDoc({ ...doc, closed: !c }); toast({ title: "That didn't work", description: x.message }); }); }} />
        </div>
        {doc.sections > 0 && <div className="nx-file__find"><Input value={q} onChange={(e) => setQ(e.target.value)} placeholder={chat ? "Search in this chat" : "Search in this file"} aria-label="Search in here" startSlot={<I.Search size={18} />} /></div>}
      </header>
      {hits ? (
        <ul className="nx-hits">{hits.map((h) => <li key={h.n}><button type="button" onClick={() => { setQ(""); go(`/file/${id}?at=${h.n}`); }}><small>{h.label}</small><p><Snip text={h.snip} /></p></button></li>)}{!hits.length && <p className="nx-quiet">Nothing in here says that.</p>}</ul>
      ) : (
        <>
          {photo && <img className="nx-file__pic" src={`/file/${id}`} alt={doc.title} />}
          {sound && <audio className="nx-file__sound" controls src={`/file/${id}`} />}
          {film && <video className="nx-file__pic" controls playsInline src={`/file/${id}`} />}
          {doc.state === "new" && <p className="nx-quiet">It's being read. The text shows up here in a moment.</p>}
          {doc.state === "failed" && <p className="nx-wrong"><i />{doc.note || "The text in it couldn't be read, but the file is safe."}</p>}
          {doc.state !== "new" && doc.note && doc.state !== "failed" && <p className="nx-quiet">{doc.note}</p>}
          {list.length > 0 && list[0].n > 0 && <div className="nx-end"><Button size="sm" variant="secondary" loading={busy} onClick={() => void load(list[0].n - step, true)}>{chat ? "Earlier messages" : "Earlier pages"}</Button></div>}
          {chat ? <Chat list={list} me={me} at={at} mark={mark} /> : list.map((s) => (
            <section key={s.n} className="nx-sec" ref={s.n === at ? mark : undefined} data-at={(at > 0 && s.n === at) || undefined}>{doc.sections > 1 && <h2>{s.label}</h2>}<div>{s.text}</div></section>
          ))}
          {chat && (doc.people?.length ?? 0) > 1 && <p className="nx-who">You are {doc.people!.slice(0, 6).map((p) => <button key={p.name} type="button" aria-pressed={me === p.name} onClick={() => { const n = me === p.name ? "" : p.name; setMe(n); localStorage.setItem("nexus-me", n); }}>{p.name}</button>)}</p>}
          {more && <div ref={end} className="nx-end">{busy && <Skeleton variant="text" width={180} />}</div>}
        </>
      )}
    </main>
  );
}

/* An export has the wall clock of the phone and no time zone, so it is shown as it was written. */
const clock = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", timeZone: "UTC" });
const date = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });

function Chat({ list, me, at, mark }: { list: Section[]; me: string; at: number; mark: React.RefObject<HTMLElement | null> }) {
  const rows = useMemo(() => list.map((m, k) => {
    const p = list[k - 1], d = m.at ? new Date(m.at * 1000) : null, pd = p?.at ? new Date(p.at * 1000) : null;
    return { m, d, newDay: !!d && (!pd || date.format(d) !== date.format(pd)), name: !!m.who && m.who !== p?.who };
  }), [list]);
  return (
    <div className="nx-chat">
      {rows.map(({ m, d, newDay, name }) => (
        <Fragment key={m.n}>
          {newDay && <p className="nx-chat__day">{date.format(d!)}</p>}
          {!m.who ? <p className="nx-chat__sys">{m.text}</p> : (
            <article ref={m.n === at ? mark : undefined} data-me={m.who === me || undefined} data-at={(at > 0 && m.n === at) || undefined}>
              {name && m.who !== me && <b>{m.who}</b>}
              {m.file && (/\.(jpe?g|png|webp|gif)$/.test(m.file) ? <a href={`/file/${m.file}`} target="_blank" rel="noreferrer"><img src={`/file/${m.file}`} alt="" loading="lazy" /></a> : /\.(opus|ogg|mp3|m4a|wav)$/.test(m.file) ? <audio controls preload="none" src={`/file/${m.file}`} /> : /\.(mp4|mov|webm)$/.test(m.file) ? <video controls preload="none" playsInline src={`/file/${m.file}`} /> : <a className="nx-act nx-act--b" href={`/file/${m.file}?save=1`}><I.File size={18} />{m.file.split(".").pop()!.toUpperCase()}</a>)}
              {m.text && <p>{m.text}</p>}
              {d && <time>{clock.format(d)}</time>}
            </article>
          )}
        </Fragment>
      ))}
    </div>
  );
}
