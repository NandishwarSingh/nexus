import { Button, IconButton } from "hosanna-ui";
import { AnimatePresence, motion } from "motion/react";
import { useEffect, useMemo, useRef, useState } from "react";
import * as I from "../icons";
import { canKeep, useStore } from "../store";
import { Drawing, ShortDrawing, SubjectMark, dayName } from "./Cards";
import { type Big, type Lesson, type Question, type Short, answer, done, step as stepOf, subject, useStudy } from "./data";
import { closePost, nextPost } from "./nav";
import { returns } from "./rules";

const still = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
type Paged = Exclude<Big, { kind: "video" }>;
interface Go { next?: () => void; label: string; back: string }

/** An open post: the card grows into it and shrinks back to the same spot. */
export function Sheet({ post, back }: { post: Paged | Short; back: string }) {
  const box = useRef<HTMLDivElement>(null);
  const at = stepOf(post.id);
  useEffect(() => {
    const was = document.activeElement as HTMLElement | null, page = document.querySelector<HTMLElement>(".nx")!;
    page.inert = true; document.body.style.overflow = "hidden"; box.current?.focus({ preventScroll: true });
    return () => { page.inert = false; document.body.style.overflow = ""; was?.focus({ preventScroll: true }); };
  }, []);
  useEffect(() => { box.current?.scrollTo({ top: 0 }); }, [post.id]);
  useEffect(() => {
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") closePost(); };
    addEventListener("keydown", key); return () => removeEventListener("keydown", key);
  }, []);
  const next = at.next || at.due ? () => nextPost(post.id) : undefined;
  if (post.kind === "short") return <Story post={post} box={box} next={() => nextPost(post.id)} last={!at.next} />;
  const s = subject(post.sub), label = at.due && !at.next ? "Finish" : "Next";
  return (
    <motion.div className="nx-over" exit={{ opacity: 0, transition: { duration: 0.18, delay: 0.06 } }}>
      <motion.div className="nx-over__dim" initial={{ opacity: 0 }} animate={{ opacity: 1 }} />
      <div className="nx-over__scroll" ref={box} tabIndex={-1} role="dialog" aria-modal="true" aria-label={post.title} onClick={(e) => { if (e.target === e.currentTarget) closePost(); }}>
        <div className="nx-sheet">
          <motion.div className="nx-sheet__ground" initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.16 }} />
          <IconButton className="nx-sheet__close" label="Close" tooltip={false} variant="secondary" icon={<I.Close />} onClick={closePost} />
          <Body key={post.id} post={post} tint={s?.tint} grow={at.due ? "pic-due" : `pic-${post.id}`} count={at.due && `Due today, ${at.due.at} of ${at.due.of}`} next={next} label={label} back={back} />
        </div>
      </div>
    </motion.div>
  );
}

function Body({ post, tint, grow, count, ...go }: { post: Paged; tint?: string; grow: string; count?: string } & Go) {
  const [step, setStep] = useState(0);
  return (
    <>
      <motion.div className="nx-pic nx-paper" data-tint={tint} layoutId={grow} style={{ borderRadius: 8 }}><Drawing post={post} step={step} open /></motion.div>
      <motion.div className="nx-sheet__body" initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: 0.08, duration: 0.24 }}>
        {"ask" in post ? <Ask post={post} count={count} onAnswer={() => setStep(1)} {...go} /> : <Learn post={post} step={step} setStep={setStep} {...go} />}
      </motion.div>
    </>
  );
}

/** What it's based on. */
const Based = ({ post }: { post: Paged }) => post.from ? (
  <p className="nx-based">Same topic as <a href={post.from.url} target="_blank" rel="noreferrer">{post.from.name}{"\u00a0"}<I.Out size={16} /></a>{post.from.instead && <span>{post.from.instead}</span>}</p>
) : null;

function Learn({ post, step, setStep, next, label, back }: { post: Lesson; step: number; setStep: (n: number) => void } & Go) {
  const s = post.steps[step], last = step === post.steps.length - 1;
  useEffect(() => { if (last) done(post.id); }, [last, post.id]);
  return (
    <>
      <div className="nx-steps-bar">{post.steps.map((_, i) => <button type="button" key={i} aria-label={`Step ${i + 1}`} aria-current={i === step || undefined} data-past={i <= step || undefined} onClick={() => setStep(i)} />)}</div>
      <p className="nx-small">{post.title}{post.marks ? ` \u00b7 ${post.marks}` : ""}</p>
      {s.row && <div className="nx-example" data-yes={s.row.yes || undefined}><b>{s.row.name}</b>{s.row.cells.map((c, i) => <span key={i}>{c}</span>)}<em>{s.row.yes ? "Positive" : "Negative"}</em></div>}
      <AnimatePresence mode="wait" initial={false}>
        <motion.div key={step} className="nx-tell" initial={{ opacity: 0, x: 12 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0, x: -8, transition: { duration: 0.08 } }} transition={{ duration: 0.2 }}>
          <p className="nx-tell__big">{s.text}</p>
          {s.note && <div className="nx-reply"><SubjectMark sub={post.sub} /><div><b>{subject(post.sub)?.name}</b><p>{s.note}</p></div></div>}
          {last && <Based post={post} />}
        </motion.div>
      </AnimatePresence>
      <div className="nx-foot">
        {step > 0 ? <Button variant="ghost" onClick={() => setStep(step - 1)}>Back</Button> : <Button variant="ghost" onClick={closePost}>{back}</Button>}
        {last ? <Button variant="primary" onClick={next ?? closePost}>{next ? label : "Done"}</Button> : <Button variant="primary" onClick={() => setStep(step + 1)}>{s.next ?? "Next"}</Button>}
      </div>
    </>
  );
}

function Tick({ state }: { state: "idle" | "right" | "wrong" }) {
  return (
    <svg className="nx-tick" data-state={state} viewBox="0 0 24 24" width="24" height="24" fill="none" strokeWidth="2.25" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <motion.circle cx="12" cy="12" r="9" initial={false} animate={{ scale: state === "right" ? [1, 1.18, 1] : 1 }} />
      <motion.path initial={false} animate={{ d: state === "wrong" ? "M8.500 8.500 12 12 15.500 15.500" : "M7.500 12.400 10.700 15.500 16.500 9", pathLength: state === "idle" ? 0 : 1, opacity: state === "idle" ? 0 : 1 }} transition={{ duration: 0.28 }} />
      {state === "wrong" && <motion.path d="M15.500 8.500 8.500 15.500" initial={{ pathLength: 0 }} animate={{ pathLength: 1 }} transition={{ duration: 0.2, delay: 0.12 }} />}
    </svg>
  );
}

function Ask({ post, count, onAnswer, next, label, back }: { post: Question; count?: string; onAnswer: () => void } & Go) {
  const [pick, setPick] = useState<number>();
  const now = useStudy((s) => s.marks[post.id]?.misses ?? 0), before = useMemo(() => now, []); // how often it went wrong until this time
  const again = useStudy((s) => s.again), voice = useStudy((s) => s.voice), kept = useStore(canKeep);
  const ok = pick === post.right, end = useRef<HTMLDivElement>(null);
  const choose = (i: number) => {
    if (pick !== undefined) return;
    setPick(i); answer(post.id, i === post.right); onAnswer();
    window.setTimeout(() => end.current?.scrollIntoView({ block: "end", behavior: still() ? "auto" : "smooth" }), 260);
  };
  useEffect(() => {
    const key = (e: KeyboardEvent) => { const n = Number(e.key) - 1; if (n >= 0 && n < post.options.length) choose(n); };
    addEventListener("keydown", key); return () => removeEventListener("keydown", key);
  });
  const said = pick === undefined ? "" : ok ? post.yes : before > 0 && again.length ? again[Math.min(before, again.length) - 1] : post.options[pick].roast;
  return (
    <>
      {count && <p className="nx-small">{count}</p>}
      <h2 className="nx-ask">{post.ask}</h2>
      <div className="nx-options">
        {post.options.map((o, i) => {
          const state = pick === undefined ? "idle" : i === post.right ? "right" : i === pick ? "wrong" : "idle";
          return (
            <motion.button type="button" key={i} className="nx-option" data-state={state} data-over={pick !== undefined || undefined} aria-disabled={pick !== undefined} onClick={() => choose(i)}
              whileTap={pick === undefined ? { scale: 0.985 } : undefined} animate={state === "wrong" ? { x: [0, -7, 6, -4, 2, 0] } : { x: 0 }} transition={state === "wrong" ? { duration: 0.34 } : undefined}>
              <Tick state={state} /><span>{o.text}</span>{state === "wrong" && <small>Your answer</small>}{state === "right" && !ok && <small>This one</small>}
            </motion.button>
          );
        })}
      </div>
      <div aria-live="polite">
        {pick !== undefined && (
          <motion.div className="nx-reply" initial={{ opacity: 0, y: 16 }} animate={{ opacity: 1, y: 0 }} transition={{ type: "spring", duration: 0.45, bounce: 0.28, delay: ok ? 0.12 : 0.26 }}>
            <SubjectMark sub={post.sub} />
            <div><p className="nx-small">{subject(post.sub)?.name} replied</p><p className="nx-reply__say" lang={voice}>{said}</p><p>{post.explain}</p><Based post={post} />
              {!ok && kept && <p className="nx-small">This one comes back on {dayName(returns(Date.now()))}.</p>}</div>
          </motion.div>
        )}
      </div>
      <div className="nx-foot" ref={end}>
        <Button variant="ghost" onClick={closePost}>{back}</Button>
        {next && <Button variant={pick === undefined ? "secondary" : "primary"} onClick={next}>{pick === undefined ? "Skip" : label}</Button>}
      </div>
    </>
  );
}

/** A Short: one line at a time over its drawing, and on to the next by itself. */
function Story({ post, box, next, last: end }: { post: Short; box: React.RefObject<HTMLDivElement | null>; next: () => void; last: boolean }) {
  const [at, setAt] = useState(0), last = at === post.beats.length - 1, s = subject(post.sub);
  useEffect(() => setAt(0), [post.id]);
  const on = () => { if (last) { done(post.id); next(); } else setAt(at + 1); };
  useEffect(() => {
    const key = (e: KeyboardEvent) => { if (e.key === "ArrowRight" || e.key === " ") { e.preventDefault(); on(); } if (e.key === "ArrowLeft") setAt(Math.max(0, at - 1)); };
    addEventListener("keydown", key); return () => removeEventListener("keydown", key);
  });
  return (
    <motion.div className="nx-over" exit={{ opacity: 0, transition: { duration: 0.14 } }}>
      <motion.div className="nx-over__dim" initial={{ opacity: 0 }} animate={{ opacity: 1 }} onClick={closePost} />
      <div className="nx-story nx-paper" data-tint={s?.tint} ref={box} tabIndex={-1} role="dialog" aria-modal="true" aria-label={post.title}>
        <div className="nx-story__bars">{post.beats.map((_, i) => <span key={post.id + i}><motion.i key={i < at ? "full" : "live"} initial={{ scaleX: i < at ? 1 : 0 }} animate={{ scaleX: i <= at ? 1 : 0 }} transition={i === at ? { duration: 4.5, ease: "linear" } : { duration: 0 }} onAnimationComplete={() => { if (i === at && !last && !still()) on(); }} /></span>)}</div>
        <div className="nx-story__who"><SubjectMark sub={post.sub} /><b>{s?.name}</b><button type="button" aria-label="Close" onClick={closePost}><I.Close /></button></div>
        <button type="button" className="nx-story__tap" aria-label={!last ? "Next line" : end ? "Finish" : "Next short"} onClick={on}>
          <AnimatePresence mode="wait"><motion.span key={post.id + at} initial={{ opacity: 0, y: 24 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -14, transition: { duration: 0.1 } }}>{post.beats[at]}</motion.span></AnimatePresence>
        </button>
        <ShortDrawing key={post.id} post={post} beat={at} />
      </div>
    </motion.div>
  );
}
