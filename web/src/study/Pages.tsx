import { EmptyState } from "hosanna-ui";
import { motion } from "motion/react";
import { useEffect, useRef, useState } from "react";
import { byId } from "../data";
import * as I from "../icons";
import { PlayerSlot } from "../Stage";
import { play, useStore } from "../store";
import { DueCard, KeepButton, Shorts, StudyCard, StudyRow, SubjectMark, bigs } from "./Cards";
import { type Mode, type Video, choose, subject, useStudy } from "./data";

const MODES: [Mode, string][] = [["study", "Study"], ["mixed", "Mixed"], ["fun", "Fun"]];
/** What home shows: the study posts, the feed, or both. */
export function ModeSwitch() {
  const mode = useStudy((s) => s.mode);
  return (
    <div className="nx-modes" role="radiogroup" aria-label="What home shows">
      {MODES.map(([m, name]) => (
        <button type="button" key={m} role="radio" aria-checked={mode === m} onClick={() => { choose(m); scrollTo({ top: 0 }); }}>
          {mode === m && <motion.span layoutId="mode" className="nx-modes__on" transition={{ type: "spring", duration: 0.35, bounce: 0.2 }} />}<b>{name}</b>
        </button>
      ))}
    </div>
  );
}

let last = "all";
export function StudyHome() {
  const subjects = useStudy((s) => s.subjects), posts = useStudy((s) => s.posts), order = useStudy((s) => s.order), marks = useStudy((s) => s.marks), from = useStudy((s) => s.from);
  const [f, setF] = useState(last);
  useEffect(() => { last = f; }, [f]);
  const saved = posts.filter((p) => marks[p.id]?.saved && p.kind !== "short").map((p) => p.id);
  const all = f === "all" || (f === "saved" && !saved.length), sub = subject(f)?.id;
  const ids = all ? order : f === "saved" ? saved : posts.filter((p) => p.kind !== "short" && (f === "from" ? p.from : p.sub === f || p.about === f)).map((p) => p.id);
  const chips = [["all", "All"], ...(from ? [["from", from]] : []), ...subjects.map((s) => [s.id, s.chip ?? s.name]), ...(saved.length ? [["saved", "Saved"]] : [])];
  const list = bigs(ids), cut = all ? 5 : 6;
  return (
    <>
      <nav className="nx-chips" aria-label="Show">{chips.map(([k, name]) => <button key={k} type="button" aria-pressed={k === "all" ? all : f === k} onClick={() => { setF(k); scrollTo({ top: 0 }); }}>{name}</button>)}</nav>
      <div className="nx-wall"><div className="nx-cards">
        {all && <DueCard />}
        {list.slice(0, cut).map((p) => <StudyCard key={p.id} post={p} ids={ids} />)}
        {(all || sub) && <Shorts sub={sub} />}
        {list.slice(cut).map((p) => <StudyCard key={p.id} post={p} ids={ids} />)}
      </div></div>
    </>
  );
}

export function SubjectPage({ id }: { id: string }) {
  const ready = useStudy((s) => s.ready), posts = useStudy((s) => s.posts), marks = useStudy((s) => s.marks);
  const s = subject(id);
  if (!s) return ready ? <main className="nx-page"><EmptyState title="No such subject" description="It isn't among the study posts." action={{ label: "Back to home", onClick: () => { location.hash = "/"; } }} /></main> : null;
  const mine = posts.filter((p) => p.sub === id || p.about === id), ids = mine.filter((p) => p.kind !== "short").map((p) => p.id), list = bigs(ids);
  return (
    <main className="nx-subject">
      <header className="nx-channel">
        <SubjectMark sub={id} size={80} />
        <div><h1>{s.name}</h1><p>{s.line}</p></div>
        <ol>{s.modules.map((m, i) => {
          const all = mine.filter((p) => p.module === i + 1), n = all.filter((p) => marks[p.id]?.state && marks[p.id].state !== "wrong").length;
          return <li key={m} data-has={all.length > 0 || undefined}><i className="nx-paper" data-tint={s.tint}><motion.i initial={false} animate={{ scaleX: all.length ? n / all.length : 0 }} /></i><span>{i + 1}</span><b>{m}</b><small>{all.length ? `${n} of ${all.length}` : "Later"}</small></li>;
        })}</ol>
      </header>
      <div className="nx-wall"><div className="nx-cards">
        {list.slice(0, 6).map((p) => <StudyCard key={p.id} post={p} ids={ids} />)}<Shorts sub={id} />{list.slice(6).map((p) => <StudyCard key={p.id} post={p} ids={ids} />)}
      </div></div>
    </main>
  );
}

/** A study video on its own page, in the app's own player. */
export function VideoPage({ post }: { post: Video }) {
  const now = useStore((s) => s.now), queue = useStore((s) => s.queue), order = useStudy((s) => s.order), posts = useStudy((s) => s.posts);
  const active = now === post.id, item = byId[post.id], s = subject(post.sub);
  // When the next one begins while this page is open, the page moves with it.
  const was = useRef(now);
  useEffect(() => { if (was.current === post.id && now && now !== post.id && byId[now].study) location.replace(`#/learn/${encodeURIComponent(now)}`); was.current = now; }, [now, post.id]);
  const others = posts.filter((p) => p.id !== post.id && p.sub === post.sub && p.kind !== "short").map((p) => p.id);
  const next = [...new Set([...(active ? queue.slice(0, 1).filter((id) => byId[id]?.study) : []), ...others, ...order.filter((id) => id !== post.id)])].slice(0, 12);
  return (
    <main className="nx-item" data-kind="video">
      <div className="nx-item__main">
        {active ? <PlayerSlot id={post.id} /> : <button type="button" className="nx-slot nx-slot--idle" onClick={() => play(post.id)} aria-label={`Play ${post.title}`}><img src={item.img} alt="" /><span><I.Play size={34} filled /></span></button>}
        <h1>{post.title}</h1>
        <p className="nx-meta">{post.by} {"\u00b7"} {post.views} views {"\u00b7"} {post.age}</p>
        <div className="nx-item__bar">
          <a className="nx-src" href={`#/subject/${post.sub}`}><SubjectMark sub={post.sub} size={40} /><span><b>{s?.name}</b><small>Module {post.module}, {s?.modules[post.module - 1]}</small></span></a>
          <span className="nx-item__acts"><KeepButton id={post.id} text /><a className="nx-act" href={item.url} target="_blank" rel="noreferrer"><I.Out size={18} /><span>Open on YouTube</span></a></span>
        </div>
        <p className="nx-why">{post.why}</p>
      </div>
      <aside className="nx-next" aria-label="Next"><header><h2>Next</h2></header>{bigs(next).map((p) => <StudyRow key={p.id} post={p} ids={next} />)}</aside>
    </main>
  );
}
