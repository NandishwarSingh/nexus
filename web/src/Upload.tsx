import { Button, Checkbox, EmptyState, Input, Spinner } from "hosanna-ui";
import { useRef, useState, useSyncExternalStore } from "react";
import { size } from "./data";
import * as I from "./icons";
import { go } from "./route";
import { useStore } from "./store";
import { type Doc, type Picked, type Sorted, type Work, base, clear, fromDrop, fromInput, lasts, pause, resume, sortFiles, start, tasks, uploadNow, watchUpload } from "./send";

export const useUpload = () => useSyncExternalStore(watchUpload, uploadNow);
const canFolder = "webkitdirectory" in HTMLInputElement.prototype;
const LINK = 10e6 / 8; // bytes a second, what the line to the home lab managed on 28 December 2026

const kinds: Record<Work["kind"], string> = { film: "Films", series: "Series", album: "Songs and albums" };
const docKinds: Record<Doc["kind"], string> = { document: "Documents", chat: "Chats", media: "Photos, videos and recordings" };

function count(w: Work) {
  if (w.kind === "film") return [w.year || null, w.quality, w.langs?.join(", ")].filter(Boolean).join(", ");
  const s = new Set(w.parts.map((p) => p.season ?? 0)).size;
  return w.kind === "series" ? `${w.parts.length} ${w.parts.length === 1 ? "episode" : "episodes"}${s > 1 ? `, ${s} seasons` : ""}` : `${w.parts.length} ${w.parts.length === 1 ? "song" : "songs"}${w.by ? ` by ${w.by}` : ""}`;
}

/** One line of the list to check. The name can be changed before anything is sent. */
function Line({ on, name, note, bytes, flip, rename }: { on: boolean; name: string; note: string; bytes: number; flip: () => void; rename: (s: string) => void }) {
  return (
    <li className="nx-up__line" data-off={!on || undefined}>
      <Checkbox checked={on} onChange={flip} aria-label={`Upload ${name}`} />
      <div><Input size="sm" value={name} onChange={(e) => rename(e.target.value)} aria-label="Name" disabled={!on} /><small>{note}</small></div>
      <span>{size(bytes)}</span>
    </li>
  );
}

export function UploadBar({ onAgain }: { onAgain?: () => void }) {
  const p = useUpload();
  if (p.phase === "idle") return null;
  const left = p.speed > 0 ? lasts((p.total - p.sent) / p.speed) : "";
  const done = p.phase === "done";
  return (
    <section className="nx-up__now" aria-label="Upload" data-phase={p.phase}>
      <header><h2>{done ? (p.failed.length ? "Finished, with some left out" : "All of it is on the home lab") : p.phase === "paused" ? "Paused" : p.phase === "waiting" ? "Waiting for the home lab" : "Uploading"}</h2>
        <span>{done ? <><Button size="sm" variant="secondary" onClick={() => { clear(); go("/library"); }}>See the library</Button>{onAgain && <Button size="sm" variant="ghost" onClick={() => { clear(); onAgain(); }}>Upload more</Button>}</>
          : p.phase === "paused" ? <Button size="sm" variant="primary" onClick={resume}>Carry on</Button> : <Button size="sm" variant="secondary" onClick={pause}>Pause</Button>}</span></header>
      <progress value={p.total ? p.sent / p.total : 1} max={1} aria-label="Sent" />
      <p className="nx-meta"><span>{size(p.sent)} of {size(p.total)}</span><span>{p.finished} of {p.files} files</span>{!done && p.speed > 0 && p.phase === "sending" && <span>{(p.speed * 8 / 1e6).toFixed(p.speed > 1.25e6 ? 0 : 1)} Mbit/s</span>}{!done && left && p.phase === "sending" && <span>{left} left</span>}</p>
      {!done && <p className="nx-quiet nx-cut">{p.reason || p.name}</p>}
      {done && p.failed.length === 0 && <p className="nx-quiet">Films are made ready for the phone in the background. Chats and documents can be searched in a minute or two.</p>}
      {p.failed.length > 0 && <ul className="nx-up__bad">{p.failed.map((f, k) => <li key={k}><b>{f.name}</b><span>{f.why}</span></li>)}</ul>}
    </section>
  );
}

export function UploadPage() {
  const [over, setOver] = useState(false);
  const [busy, setBusy] = useState("");
  const [problem, setProblem] = useState("");
  const [picked, setPicked] = useState<Picked | null>(null);
  const [plan, setPlan] = useState<{ sorted: Sorted; free: number; locked: boolean } | null>(null);
  const [works, setWorks] = useState<Work[]>([]);
  const [docs, setDocs] = useState<Doc[]>([]);
  const [off, setOff] = useState<Set<unknown>>(new Set());
  const [showLeft, setShowLeft] = useState(false);
  const folder = useRef<HTMLInputElement>(null), files = useRef<HTMLInputElement>(null);
  const up = useUpload();
  const vault = useStore((s) => s.vault);

  const take = async (get: () => Picked | Promise<Picked>) => {
    setBusy("Looking through it"); setProblem("");
    try {
      const p = await get();
      if (!p.entries.length) { setProblem("There are no files in there."); setBusy(""); return; }
      const r = await sortFiles(p.entries);
      setPicked(p); setPlan(r); setWorks(r.sorted.works ?? []); setDocs(r.sorted.docs ?? []); setOff(new Set());
    } catch (e) { setProblem((e as Error).message || "That couldn't be read."); }
    setBusy("");
  };
  const flip = (x: number | string) => setOff((s) => { const n = new Set(s); n.has(x) ? n.delete(x) : n.add(x); return n; });
  const reset = () => { setPlan(null); setPicked(null); if (folder.current) folder.current.value = ""; if (files.current) files.current.value = ""; };

  const onW = works.filter((_, k) => !off.has(`w${k}`)), onD = docs.filter((_, k) => !off.has(`d${k}`));
  const total = [...onW, ...onD].reduce((s, x) => s + x.size, 0);
  const full = plan ? total > plan.free : false;
  const left = plan?.sorted.left ?? [];
  const locked = !vault.open && onD.length > 0;
  const go2 = () => { start(tasks(onW, onD, picked!.files)); reset(); scrollTo({ top: 0 }); };

  return (
    <main className="nx-page nx-up">
      <h1>Upload</h1>
      <UploadBar />
      {!plan && (
        <>
          <div className="nx-drop" data-over={over || undefined} onDragOver={(e) => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)} onDrop={(e) => { e.preventDefault(); setOver(false); const d = e.dataTransfer; void take(() => fromDrop(d)); }}>
            {busy ? <><Spinner /><p>{busy}</p></> : (
              <>
                <I.Folder size={34} />
                <p><b>{canFolder ? "Drop a folder here, or choose one" : "Choose your files"}</b><span>Films, series, songs, PDFs, documents, photos and exported WhatsApp chats. It sorts them, and you check before anything is sent.</span></p>
                <div>{canFolder && <Button variant="primary" onClick={() => folder.current!.click()}>Choose a folder</Button>}<Button variant={canFolder ? "secondary" : "primary"} onClick={() => files.current!.click()}>Choose files</Button></div>
              </>
            )}
            <input ref={folder} type="file" multiple hidden {...{ webkitdirectory: "" }} onChange={(e) => { const l = [...e.target.files!]; if (l.length) void take(() => fromInput(l)); }} />
            <input ref={files} type="file" multiple hidden onChange={(e) => { const l = [...e.target.files!]; if (l.length) void take(() => fromInput(l)); }} />
          </div>
          {problem && <p className="nx-wrong" role="alert"><i />{problem}</p>}
          <section className="nx-help">
            <h2>A WhatsApp chat</h2>
            <p>Open the chat on your phone, tap its name, then Export chat. Save the zip to Files and choose it here. Exporting the same chat again later only adds what's new.</p>
            <h2>A big folder</h2>
            <p>The line to the home lab managed about 10 Mbit/s last time, so 10 GB takes about two and a half hours. You can also copy films to a USB drive and plug it into the laptop: put them in the folder called <code>nexus-drop</code> in its home folder, and they show up here by themselves.</p>
          </section>
        </>
      )}
      {plan && (
        <>
          <p className="nx-quiet">Check the names. Untick anything that shouldn't go.</p>
          {(["film", "series", "album"] as const).map((k) => works.some((w) => w.kind === k) && (
            <section key={k} className="nx-up__group"><h2>{kinds[k]}</h2><ul>{works.map((w, n) => w.kind === k && (
              <Line key={n} on={!off.has(`w${n}`)} name={w.title} note={count(w)} bytes={w.size} flip={() => flip(`w${n}`)} rename={(s) => setWorks(works.map((x, j) => (j === n ? { ...x, title: s } : x)))} />))}</ul></section>
          ))}
          {(["document", "chat", "media"] as const).map((k) => docs.some((d) => d.kind === k) && (
            <section key={k} className="nx-up__group"><h2>{docKinds[k]}<small><I.Lock size={14} />kept locked</small></h2><ul>{docs.map((d, n) => d.kind === k && (
              <Line key={n} on={!off.has(`d${n}`)} name={d.title} note={d.files?.length ? `${d.files.length} photos and voice notes with it` : base(d.file.path)} bytes={d.size} flip={() => flip(`d${n}`)} rename={(s) => setDocs(docs.map((x, j) => (j === n ? { ...x, title: s } : x)))} />))}</ul></section>
          ))}
          {!works.length && !docs.length && <EmptyState title="Nothing new to upload" description={left.some((l) => l.why === "Already here") ? "Everything in there is on the home lab already." : "Nothing in there is a film, a song, a document or a chat."} />}
          {left.length > 0 && (
            <section className="nx-up__left"><button type="button" className="nx-act" aria-expanded={showLeft} onClick={() => setShowLeft(!showLeft)}>{showLeft ? "Hide" : "Show"} {left.length} left out</button>
              {showLeft && <ul>{left.slice(0, 300).map((l, k) => <li key={k}><span>{base(l.file.path)}</span><small>{l.why}</small></li>)}</ul>}</section>
          )}
          <footer className="nx-up__go">
            <p><b>{size(total)}</b><span>{full ? `Too much: ${size(plan.free)} is free` : `${size(plan.free)} free there. It takes ${total / LINK > 60 ? "about " : ""}${lasts(total / LINK)} at 10 Mbit/s`}</span></p>
            <Button variant="ghost" onClick={reset}>Cancel</Button>
            {locked ? <Button variant="primary" onClick={() => go("/lock")}>Unlock first</Button>
              : <Button variant="primary" disabled={full || total === 0 || [...onW, ...onD].some((x) => !x.title.trim())} onClick={go2}>{up.phase === "sending" ? "Add to the upload" : "Upload"}</Button>}
          </footer>
        </>
      )}
    </main>
  );
}

/** Shows in the header on every page while something is being sent. */
export function UploadChip() {
  const p = useUpload();
  if (p.phase === "idle" || p.phase === "done") return null;
  const n = p.total ? Math.floor((p.sent / p.total) * 100) : 0;
  return <a className="nx-chip" href="#/upload" data-phase={p.phase}><I.Upload size={17} />{p.phase === "paused" ? "Paused" : `${n}%`}</a>;
}
