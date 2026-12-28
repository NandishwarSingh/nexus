import { Button, IconButton, Skeleton, Textarea, useToast } from "hosanna-ui";
import { Fragment, useEffect, useState } from "react";
import { Refused, api } from "./api";
import { type Note, type Whole, ask, lookFor, whole } from "./ask";
import { type Item, ago, guest, labels, short } from "./data";
import * as I from "./icons";
import { get, useStore } from "./store";

/** The way through the map, as words you can tap. */
export function Path({ ids }: { ids: string[] }) {
  return (
    <p className="nx-path">
      {ids.filter((id) => labels[id]).map((id, k) => <Fragment key={id}>{k > 0 && <I.Right size={14} />}<a href={`#/map/${id}`}>{labels[id]}</a></Fragment>)}
    </p>
  );
}

const ASK = ["What else is like it?", "Where does this lead?", "Less of this"];

export function Thread({ item, all }: { item: Item; all: Whole | null }) {
  const [notes, setNotes] = useState<Note[]>([]);
  const [asking, setAsking] = useState("");
  const [look, setLook] = useState("");
  const [text, setText] = useState("");
  const open = useStore((s) => s.vault.open);
  const { toast } = useToast();
  useEffect(() => { if (all) setNotes(all.notes ?? []); }, [all]);
  const said = all?.comments ?? [];
  const path = item.path;
  const wrong = (e: unknown) => toast({ title: (e as Refused).locked ? "Your vault is locked" : "That didn't work", description: (e as Refused).locked ? "Open it and notes are kept again." : (e as Error).message });

  const send = async (q: string) => {
    if (asking) return;
    setAsking(q); setText(""); setLook("");
    try {
      const r = await ask(q, item.id);
      setNotes(r.notes?.length ? r.notes : [...notes, { id: -1, who: "you", text: q, at: "" }, { id: -2, who: "nexus", text: r.answer.text, at: "" }]);
      if (r.answer.look) setLook(r.answer.look);
    } catch (e) { setText(q); wrong(e); }
    setAsking("");
  };
  const note = async () => {
    const t = text.trim(); if (!t) return;
    setText("");
    try { setNotes((await api<{ notes: Note[] }>("POST", `items/${item.id}/notes`, { Text: t })).notes); void whole(item.id, true); } catch (e) { setText(t); wrong(e); }
  };
  const drop = async (n: Note) => {
    const before = notes; setNotes(notes.filter((x) => x !== n));
    try {
      await api("DELETE", `notes/${n.id}`); void whole(item.id, true);
      toast({ title: "Removed", action: { label: "Undo", onClick: () => { void api("POST", `notes/${n.id}/restore`).then(() => setNotes(before), wrong); } } });
    } catch (e) { setNotes(before); wrong(e); }
  };

  return (
    <section className="nx-thread" aria-label="Thread">
      <h2>Thread <span>{said.length + notes.length + 1}</span></h2>
      <article className="nx-say nx-say--nexus">
        <span className="nx-face nx-face--n" aria-hidden="true">N</span>
        <div>
          <p className="nx-say__who"><b>Nexus</b> why this is here</p>
          <p>{item.why}</p>
          {path.length > 0 && <Path ids={path} />}
          {!guest && <div className="nx-asks">{ASK.map((q) => <button key={q} type="button" disabled={!!asking || get().away} onClick={() => void send(q)}>{q}</button>)}</div>}
        </div>
      </article>
      {notes.map((r) => (
        <article key={r.id} className="nx-say nx-say--in">
          <span className={`nx-face ${r.who === "nexus" ? "nx-face--n" : ""}`} aria-hidden="true">{r.who === "nexus" ? "N" : "You"}</span>
          <div>
            <p className="nx-say__who"><b>{r.who === "nexus" ? "Nexus" : "You"}</b> {r.at ? ago(r.at) : "just now"}
              {r.id > 0 && <IconButton size="sm" variant="ghost" label="Remove" tooltip={false} icon={<I.Close size={15} />} onClick={() => void drop(r)} />}</p>
            <p className="nx-lines">{r.text}</p>
          </div>
        </article>
      ))}
      {asking && (
        <>
          <article className="nx-say nx-say--in"><span className="nx-face" aria-hidden="true">You</span><div><p className="nx-say__who"><b>You</b> just now</p><p>{asking}</p></div></article>
          <article className="nx-say nx-say--in" role="status" aria-label="Thinking"><span className="nx-face nx-face--n" aria-hidden="true">N</span><div><p className="nx-say__who"><b>Nexus</b></p><Skeleton variant="text" lines={2} width="min(420px, 60vw)" /></div></article>
        </>
      )}
      {look && <LookFor about={look} />}
      {!guest && <form className="nx-write" onSubmit={(e) => { e.preventDefault(); void note(); }}>
        <Textarea autoResize rows={1} value={text} onChange={(e) => setText(e.target.value)} placeholder="Write a note, or ask Nexus" aria-label="Write a note, or ask Nexus" />
        {text.trim() && <div><Button size="sm" variant="secondary" type="submit" disabled={!open}>Keep as a note</Button><Button size="sm" variant="primary" type="button" loading={!!asking} onClick={() => void send(text.trim())}>Ask Nexus</Button></div>}
      </form>}
      {said.length > 0 && <h3 className="nx-thread__from">Saved from {item.site}</h3>}
      {said.map((c, k) => (
        <article key={k} className="nx-say">
          <span className="nx-face" aria-hidden="true">{c.who.charAt(0).toUpperCase()}</span>
          <div><p className="nx-say__who"><b>{c.who}</b>{c.up ? <> {short(c.up)} likes</> : null}</p><p className="nx-lines">{c.text}</p></div>
        </article>
      ))}
    </section>
  );
}

/** Sends the hub looking for something tonight. */
export function LookFor({ about }: { about: string }) {
  const [state, setState] = useState<"" | "busy" | "done">("");
  const { toast } = useToast();
  if (guest) return null;
  if (state === "done") return <p className="nx-look"><I.Check size={18} />It looks for {about} tonight. You can stop it under Talk.</p>;
  return (
    <p className="nx-look"><Button size="sm" variant="secondary" loading={state === "busy"} startIcon={<I.Search size={16} />} onClick={() => {
      setState("busy");
      lookFor(about).then(() => setState("done"), (e: Error) => { setState(""); toast({ title: "That didn't work", description: e.message }); });
    }}>Look for {about} tonight</Button></p>
  );
}
