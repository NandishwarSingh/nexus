import { motion } from "motion/react";
import type { ReactNode } from "react";
import { Frame, Picture } from "../Card";
import { byId } from "../data";
import * as I from "../icons";
import { type Big, type Post, type Short, keep, study, subject, useStudy } from "./data";
import { Safe, useDrawings } from "./drawings";
import { openPost } from "./nav";
import { due, returns } from "./rules";

/** Whose post it is: the subject's own mark on its own paper. */
export function SubjectMark({ sub, size = 36 }: { sub: string; size?: number }) {
  const s = subject(sub), d = useDrawings();
  return (
    <span className="nx-paper nx-sign" data-tint={s?.tint} style={{ width: size, height: size }}>
      {d?.marks[sub] ? <svg viewBox="0 0 40 40" width={size} height={size} fill="none" stroke="currentColor" strokeWidth="2.25" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{d.marks[sub]}</svg> : <b style={{ fontSize: size * 0.45 }}>{s?.name[0]}</b>}
    </span>
  );
}

export function Drawing({ post, step = 0, cover, open }: { post: Exclude<Big, { kind: "video" }>; step?: number; cover?: boolean; open?: boolean }) {
  const d = useDrawings();
  return d && <Safe><d.Art name={post.art} step={"step" in post && post.step ? post.step : step} cover={cover} open={open} /></Safe>;
}
export function ShortDrawing({ post, beat }: { post: Short; beat: number }) {
  const d = useDrawings();
  return d && <Safe><d.ShortArt id={post.id} beat={beat} /></Safe>;
}

export const dayName = (when: number) => new Date(when).toLocaleDateString("en-IN", { weekday: "long" });
const kind = (p: Post) => (p.kind === "short" ? "Short" : p.kind === "video" ? p.len : p.kind === "lesson" ? `${p.steps.length} steps` : p.kind === "solved" ? "Solved" : p.kind === "lie" ? "Spot the lie" : "Question");
const place = (p: Post) => [p.note ?? `Module ${p.module}`, subject(p.sub)?.modules[p.module - 1]].filter(Boolean).join(" \u00b7 ");

/** The quiet line under a post's name: how it went, or where it belongs. */
function Standing({ post }: { post: Post }) {
  const m = useStudy((s) => s.marks[post.id]);
  if (m?.state) {
    const back = m.at ? returns(m.at) : 0;
    return <><i className="nx-dot" data-state={m.state} />{m.state === "right" ? "You got it" : m.state === "read" ? "Done" : back > Date.now() ? `Back on ${dayName(back)}` : "Due today"}</>;
  }
  if (post.kind === "video") return <>{post.views} views {"\u00b7"} {post.age}</>;
  if (post.kind === "lie" && post.about) return <>About {subject(post.about)?.name}</>;
  return <>{post.kind === "solved" && post.marks ? post.marks : place(post)}</>;
}

export function KeepButton({ id, text }: { id: string; text?: boolean }) {
  const on = useStudy((s) => !!s.marks[id]?.saved);
  return <button type="button" className="nx-act" aria-pressed={on} aria-label={on ? "Saved" : "Save"} onClick={() => keep(id)}><motion.span key={String(on)} initial={on ? { scale: 0.7 } : false} animate={{ scale: 1 }}><I.Bookmark size={18} filled={on} /></motion.span>{text && <span>{on ? "Saved" : "Save"}</span>}</button>;
}

/** A study post in the grid. ids are the posts around it, which come next once it's open. */
export function StudyCard({ post, ids }: { post: Big; ids: string[] }) {
  const s = subject(post.sub), open = () => openPost(post.id, ids);
  const ask = post.kind === "question" || post.kind === "lie";
  const href = `#/learn/${encodeURIComponent(post.id)}`;
  const tap = (e: React.MouseEvent) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); open(); };
  return (
    <article className="nx-card" data-kind={post.kind} data-id={post.id}>
      <Frame mark={<a href={`#/subject/${post.sub}`} aria-label={s?.name}><SubjectMark sub={post.sub} /></a>}
        picture={post.kind === "video" ? <Picture item={byId[post.id]} /> : (
          <motion.div className="nx-pic nx-paper" data-tint={s?.tint} layoutId={`pic-${post.id}`} style={{ borderRadius: 8 }}>
            <Drawing post={post} cover={!ask} /><span className="nx-len">{kind(post)}</span>
            <a className="nx-pic__tap" href={href} onClick={tap} tabIndex={-1} aria-hidden="true" />
          </motion.div>
        )}
        title={<a href={href} onClick={tap}>{post.title}</a>}
        lines={[post.kind === "video" ? post.by : s?.name, <Standing key="s" post={post} />]}
        more={<KeepButton id={post.id} />} />
    </article>
  );
}

/** Wrong answers whose day has come. It's there as soon as anything was answered. */
export function DueCard() {
  const marks = useStudy((s) => s.marks), by = useStudy((s) => s.by);
  const d = due(marks), ids = d.ids.filter((id) => by[id]), n = ids.length;
  if (!Object.values(marks).some((m) => m.state === "right" || m.state === "wrong")) return null;
  const rest = d.later ? (n ? `${d.later} more from ${dayName(d.next!)}` : d.later === 1 ? `One comes back on ${dayName(d.next!)}` : `${d.later} come back from ${dayName(d.next!)}`) : n ? `About ${n} minute${n > 1 ? "s" : ""}` : "Wrong answers land here";
  return (
    <article className="nx-card nx-card--due">
      <Frame mark={null}
        picture={<motion.div className="nx-pic nx-due" layoutId="pic-due" style={{ borderRadius: 8 }} data-clear={!n || undefined}>
          <span data-tint="sand" className="nx-paper" /><span data-tint="sky" className="nx-paper" /><motion.strong key={n} initial={{ y: 18, opacity: 0 }} animate={{ y: 0, opacity: 1 }}>{n}</motion.strong>
          {n > 0 && <button type="button" className="nx-pic__tap" aria-label="Open the questions due today" onClick={() => openPost(ids[0], ids, true)} />}
        </motion.div>}
        title={n === 0 ? "Nothing due. Go outside." : n === 1 ? "One wrong answer is back" : `${n} wrong answers are back`} lines={["Due today", rest]} />
    </article>
  );
}

/** The Shorts, as a row across the grid. */
export function Shorts({ sub }: { sub?: string }) {
  const all = useStudy((s) => s.posts).filter((p): p is Short => p.kind === "short" && (!sub || p.sub === sub));
  if (!all.length) return null;
  const ids = all.map((p) => p.id);
  return (
    <section className="nx-shelf" aria-labelledby="shorts-h">
      <header><h2 id="shorts-h">Study Shorts</h2></header>
      <div className="nx-shorts">{all.map((p) => <button type="button" key={p.id} className="nx-short nx-paper" data-tint={subject(p.sub)?.tint} onClick={() => openPost(p.id, ids)}><strong>{p.title}</strong><ShortDrawing post={p} beat={p.beat ?? 0} /></button>)}</div>
    </section>
  );
}

/** A post on one line, for lists beside something bigger. */
export function StudyRow({ post, ids }: { post: Post; ids: string[] }) {
  const s = subject(post.sub), href = `#/learn/${encodeURIComponent(post.id)}`;
  const tap = (e: React.MouseEvent) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); openPost(post.id, ids); };
  let pic: ReactNode;
  if (post.kind === "video") pic = <img src={post.img} alt="" loading="lazy" />; else if (post.kind === "short") pic = <ShortDrawing post={post} beat={post.beat ?? 0} />; else pic = <Drawing post={post} cover={post.kind !== "question" && post.kind !== "lie"} />;
  return (
    <article className="nx-row">
      <a className="nx-row__pic nx-paper" data-tint={s?.tint} href={href} onClick={tap} tabIndex={-1} aria-hidden="true">{pic}<span className="nx-len">{kind(post)}</span></a>
      <div><h3><a href={href} onClick={tap}>{post.title}</a></h3><p className="nx-meta">{post.kind === "video" ? post.by : s?.name}</p><p className="nx-meta"><span><Standing post={post} /></span></p></div>
    </article>
  );
}
export const bigs = (ids: string[]) => ids.map((id) => study().by[id]).filter((p): p is Big => !!p && p.kind !== "short");
