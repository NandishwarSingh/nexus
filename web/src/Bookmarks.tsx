import { Button, EmptyState, IconButton, Input, Menu, MenuItem, MenuSeparator, Skeleton, Textarea, useToast } from "hosanna-ui";
import { useEffect, useRef, useState } from "react";
import { api, read } from "./api";
import { ago } from "./data";
import * as I from "./icons";
import { Locked } from "./Library";
import { go } from "./route";
import { useStore } from "./store";

/* Pages from anywhere on the web, kept with their text so they can be searched later. */

interface Mark { id: string; url: string; title: string; site: string; folder: string; note: string; img: string; at: string; state: string; words: number; snip?: string }
interface Folder { name: string; n: number }
const MORE = 40;

export function BookmarksPage() {
  const open = useStore((s) => s.vault.open);
  const [q, setQ] = useState(""), [folder, setFolder] = useState(""), [gone, setGone] = useState(false);
  const [l, setL] = useState<Mark[] | null>(null), [folders, setFolders] = useState<Folder[]>([]), [total, setTotal] = useState(0);
  const [problem, setProblem] = useState(""), [url, setUrl] = useState(""), [busy, setBusy] = useState(false);
  const file = useRef<HTMLInputElement>(null);
  const { toast } = useToast();
  const wrong = (e: unknown) => toast({ title: "That didn't work", description: (e as Error).message });
  const fetchThem = (at = 0) => read<{ items: Mark[] | null; folders: Folder[] | null; total: number }>(`bookmarks?n=${MORE}&at=${at}&q=${encodeURIComponent(q.trim())}&folder=${encodeURIComponent(folder)}${gone ? "&removed=1" : ""}`)
    .then((r) => { setL((o) => (at && o ? [...o, ...(r.items ?? [])] : r.items ?? [])); setFolders(r.folders ?? []); setTotal(r.total); setProblem(""); }, (e: Error) => setProblem(e.message));
  useEffect(() => { if (!open) return; const t = setTimeout(() => void fetchThem(), q ? 220 : 0); return () => clearTimeout(t); }, [open, q, folder, gone]);
  // A page that was just saved gets its title and picture a moment later.
  const waits = !!l?.some((b) => b.state === "new" && Date.now() - Date.parse(b.at) < 6e5);
  useEffect(() => { if (!waits) return; const t = setInterval(() => void fetchThem(), 5000); return () => clearInterval(t); }, [waits, q, folder, gone]);
  if (!open) return <main className="nx-page"><h1>Bookmarks</h1><Locked what="Bookmarks" /></main>;
  const save = async () => {
    const it = /^[a-z]+:\/\//i.test(url.trim()) ? url.trim() : `https://${url.trim()}`;
    setBusy(true);
    try { const r = await api<{ item: Mark; new: boolean }>("POST", "bookmarks", { URL: it, Folder: folder }); setUrl(""); void fetchThem(); if (!r.new) toast({ title: "You had this one already", description: r.item.title }); }
    catch (e) { wrong(e); }
    setBusy(false);
  };
  const remove = async (b: Mark) => {
    try { await api("DELETE", `bookmarks/${b.id}`); setL((o) => o && o.filter((x) => x.id !== b.id)); setTotal((n) => n - 1); toast({ title: "Removed", description: b.title, action: { label: "Undo", onClick: () => void back(b) } }); } catch (e) { wrong(e); }
  };
  const back = async (b: Mark) => { try { await api("POST", `bookmarks/${b.id}/restore`); void fetchThem(); } catch (e) { wrong(e); } };
  const bringIn = async (f: File) => {
    setBusy(true);
    try {
      const r = await fetch("/api/bookmarks/import", { method: "POST", body: f, headers: { "Content-Type": "application/octet-stream" } });
      const d = (await r.json()) as { added?: number; found?: number; error?: string };
      if (!r.ok) throw new Error(d.error || "That file can't be read.");
      toast({ title: `${d.added} bookmarks came in`, description: d.found! > d.added! ? `${d.found! - d.added!} were here already.` : "Their pages are read one by one." }); void fetchThem();
    } catch (e) { wrong(e); }
    setBusy(false);
  };
  return (
    <main className="nx-page nx-marks">
      <header className="nx-marks__head"><h1>Bookmarks</h1>
        <Menu label="More" align="end" trigger={<IconButton size="sm" variant="ghost" label="More" tooltip={false} icon={<I.More size={20} />} />}>
          <MenuItem icon={<I.Upload size={18} />} onSelect={() => file.current?.click()}>Bring in a browser's bookmarks</MenuItem>
          <MenuItem icon={<I.Plus size={18} />} onSelect={() => go("/bookmarks/how")}>Save from other places</MenuItem>
          <MenuSeparator />
          <MenuItem icon={<I.Clock size={18} />} onSelect={() => setGone(!gone)}>{gone ? "Show what's kept" : "Show what was removed"}</MenuItem>
        </Menu></header>
      <input ref={file} type="file" hidden accept=".html,.htm,.json,text/html,application/json" onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) void bringIn(f); }} />
      <form className="nx-marks__add" onSubmit={(e) => { e.preventDefault(); if (url.trim() && !busy) void save(); }}>
        <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="Paste an address to keep it" aria-label="Address of a page" inputMode="url" autoCapitalize="off" spellCheck={false} /><Button type="submit" variant="primary" loading={busy} disabled={!url.trim()}>Save</Button>
      </form>
      {(total > 8 || q || folder) && <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search titles, notes and the pages themselves" aria-label="Search bookmarks" startSlot={<I.Search size={18} />} />}
      {folders.length > 0 && !gone && (
        <nav className="nx-web__places" aria-label="Folders"><button type="button" aria-pressed={!folder} onClick={() => setFolder("")}>All</button>
          {folders.map((f) => <button key={f.name} type="button" aria-pressed={folder === f.name} onClick={() => setFolder(folder === f.name ? "" : f.name)}>{f.name.split("/").pop()}<small>{f.n}</small></button>)}</nav>
      )}
      {!l ? (problem ? <EmptyState title="They didn't load" description={problem} action={{ label: "Try again", onClick: () => void fetchThem() }} /> : <Skeleton variant="text" lines={6} />)
        : l.length ? <><ul>{l.map((b) => <Line key={b.id} b={b} gone={gone} folders={folders} onRemove={() => void remove(b)} onBack={() => void back(b)} onChange={(n) => setL(l.map((x) => (x.id === n.id ? n : x)))} wrong={wrong} />)}</ul>
            {l.length < total && <p className="nx-more"><Button variant="secondary" onClick={() => void fetchThem(l.length)}>Show more</Button></p>}</>
        : <EmptyState title={q ? "Nothing about that" : gone ? "Nothing removed" : "No bookmarks yet"} description={q ? "It looks in the titles, your notes and the text of every page." : gone ? undefined : "Save pages from Chrome or your phone's share button, or bring in the ones your browser has."} action={q || gone ? undefined : { label: "Save from other places", onClick: () => go("/bookmarks/how") }} />}
    </main>
  );
}

function Line({ b, gone, folders, onRemove, onBack, onChange, wrong }: { b: Mark; gone: boolean; folders: Folder[]; onRemove: () => void; onBack: () => void; onChange: (b: Mark) => void; wrong: (e: unknown) => void }) {
  const [edit, setEdit] = useState(false), [title, setTitle] = useState(b.title), [note, setNote] = useState(b.note), [folder, setFolder] = useState(b.folder);
  const keep = async () => { try { await api("PATCH", `bookmarks/${b.id}`, { Title: title.trim() || b.title, Note: note.trim(), Folder: folder.trim() }); onChange({ ...b, title: title.trim() || b.title, note: note.trim(), folder: folder.trim() }); setEdit(false); } catch (e) { wrong(e); } };
  const facts = [b.site, ago(b.at), b.folder && b.folder.split("/").pop(), b.state === "new" ? "reading the page" : b.words > 60 ? `${Math.max(1, Math.round(b.words / 220))} min read` : ""].filter(Boolean);
  return (
    <li className="nx-keep">
      <a href={b.url} target="_blank" rel="noreferrer" tabIndex={-1} aria-hidden="true" className="nx-keep__pic">{b.img ? <img src={`/api/bookmarks/${b.id}/picture`} alt="" loading="lazy" onError={(e) => { e.currentTarget.style.visibility = "hidden"; }} /> : <span>{(b.site || b.title).slice(0, 1).toUpperCase()}</span>}</a>
      <div>
        {edit ? (
          <form className="nx-keep__edit" onSubmit={(e) => { e.preventDefault(); void keep(); }}>
            <Input value={title} onChange={(e) => setTitle(e.target.value)} aria-label="Title" /><Textarea value={note} onChange={(e) => setNote(e.target.value)} rows={2} placeholder="A note for later" aria-label="Note" />
            <Input value={folder} onChange={(e) => setFolder(e.target.value)} placeholder="Folder" aria-label="Folder" list="folders" /><datalist id="folders">{folders.map((f) => <option key={f.name} value={f.name} />)}</datalist>
            <span><Button type="submit" size="sm" variant="primary">Save</Button><Button size="sm" variant="ghost" onClick={() => setEdit(false)}>Cancel</Button></span>
          </form>
        ) : (
          <><h3><a href={b.url} target="_blank" rel="noreferrer">{b.title}</a></h3><p className="nx-meta">{facts.map((f) => <span key={f as string}>{f}</span>)}</p>
            {b.snip && <p className="nx-hit__lede">{b.snip}</p>}{b.note && <p className="nx-keep__note">{b.note}</p>}</>
        )}
      </div>
      {gone ? <Button size="sm" variant="secondary" onClick={onBack}>Bring back</Button> : !edit && (
        <Menu label="More" align="end" trigger={<IconButton size="sm" variant="ghost" label={`More about ${b.title}`} tooltip={false} icon={<I.More size={20} />} />}>
          <MenuItem icon={<I.File size={18} />} onSelect={() => setEdit(true)}>Edit</MenuItem>
          <MenuItem icon={<I.Close size={18} />} onSelect={onRemove}>Remove</MenuItem>
        </Menu>
      )}
    </li>
  );
}

/** Opened by the button in the browser's bar and by a phone's share sheet: it saves and says so. */
export function SavePage({ url, title }: { url: string; title: string }) {
  const open = useStore((s) => s.vault.open);
  const [r, setR] = useState<{ item: Mark; new: boolean } | null>(null), [problem, setProblem] = useState("");
  const [note, setNote] = useState("");
  const sent = useRef(false);
  useEffect(() => {
    if (!open || !url || sent.current) return;
    sent.current = true;
    api<{ item: Mark; new: boolean }>("POST", "bookmarks", { URL: url, Title: title }).then((x) => { setR(x); setNote(x.item.note); }, (e: Error) => setProblem(e.message));
  }, [open, url]);
  const done = async () => {
    try { if (r && note.trim() !== r.item.note) await api("PATCH", `bookmarks/${r.item.id}`, { Note: note.trim() }); } catch (e) { return setProblem((e as Error).message); }
    window.close(); go("/bookmarks");
  };
  return (
    <main className="nx-page nx-save">
      {!url ? <EmptyState title="Nothing to save" description="This page is opened by the Save button in your browser." /> : !open ? <><h1>Save a page</h1><p>{title || url}</p><Locked what="Bookmarks" /></> : (
        <><h1>{problem ? "It wasn't saved" : !r ? "Saving" : r.new ? "Saved" : "You had this one"}</h1><p className="nx-save__what">{r?.item.title || title || url}</p>{problem && <p className="nx-problem" role="alert">{problem}</p>}
          {r && <form onSubmit={(e) => { e.preventDefault(); void done(); }}><Textarea value={note} onChange={(e) => setNote(e.target.value)} rows={3} placeholder="A note for later, if you like" aria-label="Note" autoFocus /><span><Button type="submit" variant="primary">Done</Button><Button variant="ghost" onClick={() => go("/bookmarks")}>All bookmarks</Button></span></form>}</>
      )}
    </main>
  );
}

export function HowPage() {
  const code = `javascript:(()=>{window.open('${location.origin}/#/save?url='+encodeURIComponent(location.href)+'&title='+encodeURIComponent(document.title),'nexus','width=460,height=420')})()`;
  const link = useRef<HTMLAnchorElement>(null);
  const [ok, setOk] = useState("");
  // React refuses such an address in a link, and rightly so for anything it's given. This one is our own.
  useEffect(() => { link.current?.setAttribute("href", code); }, [code]);
  const copy = (what: string, text: string) => void navigator.clipboard.writeText(text).then(() => { setOk(what); setTimeout(() => setOk(""), 2000); });
  const to = `${location.origin}/api/bookmarks`;
  return (
    <main className="nx-page nx-how">
      <h1>Save from other places</h1>
      <section><h2>From Chrome on your Mac</h2><p>Drag this button to the bookmarks bar. Click it on any page and it's kept here.</p><p><a ref={link} className="nx-how__drag" onClick={(e) => e.preventDefault()} draggable>Save to Nexus</a></p>
        <p className="nx-quiet">If the bar is hidden, Command Shift B shows it.</p></section>
      <section><h2>From the iPhone's share button</h2>
        <ol><li>Open the Shortcuts app and tap the plus.</li><li>Tap the name at the top, then Details, and turn on "Show in Share Sheet". Let it take URLs and Safari web pages.</li><li>Add the action "Get URLs from Input".</li>
          <li>Add the action "Get Contents of URL" with this address, method POST, request body JSON, and one text field called URL holding the URLs from the step before.</li><li>Add "Show Notification" saying Saved, and name the shortcut Save to Nexus.</li></ol>
        <p className="nx-copy"><code>{to}</code><Button size="sm" variant="secondary" onClick={() => copy("to", to)}>{ok === "to" ? "Copied" : "Copy"}</Button></p>
        <p className="nx-quiet">It works wherever Tailscale is on, and while Nexus is unlocked.</p></section>
      <section><h2>The ones you have already</h2><p>In Chrome open the bookmark manager, choose Export bookmarks, and pick that file under Bring in a browser's bookmarks. They stay in the locked part and don't change what's in your feed.</p></section>
      <Button variant="secondary" onClick={() => go("/bookmarks")}>Back to bookmarks</Button>
    </main>
  );
}
