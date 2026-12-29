import { Button, EmptyState, Skeleton } from "hosanna-ui";
import { Fragment, type ReactNode, useEffect, useMemo, useState } from "react";
import { Beside, Live, News, Shelf, Trials } from "./Boxes";
import { Card } from "./Card";
import { ago, byId, guest, topics } from "./data";
import * as I from "./icons";
import { useEnd, useList } from "./list";
import { ListCard } from "./Playlists";
import { go } from "./route";
import { fresh, load, more, useStore } from "./store";
import { DueCard, Shorts, StudyCard } from "./study/Cards";
import { type Big, study, useStudy } from "./study/data";
import { StudyHome } from "./study/Pages";
import { blend, undone } from "./study/rules";

const FILTERS = [["all", "All"], ["news", "News"], ["read", "Articles"], ["posts", "Posts"], ["songs", "Songs"], ["videos", "Videos"], ["listen", "Podcasts and radio"], ["look", "Pictures and comics"], ["new", "Something new"]];

/** What stands between the cards, after this many of them. The boxes keep to the last column. */
const NEWS = <Beside><News /></Beside>, REST = <Beside><Live /><Trials /></Beside>;
const PLAIN: Record<number, ReactNode> = { 2: NEWS, 4: <Shelf />, 13: REST }, MIXED: Record<number, ReactNode> = { 2: NEWS, 4: <Shorts />, 13: REST, 19: <Shelf /> };

export function Ghosts({ n = 6 }: { n?: number }) {
  return <>{Array.from({ length: n }, (_, k) => (
    <div className="nx-card" key={k} role={k ? undefined : "status"} aria-label={k ? undefined : "Loading"}><Skeleton className="nx-pic" variant="rect" /><div className="nx-card__text"><Skeleton variant="rect" width={36} height={36} /><Skeleton variant="text" lines={3} /></div></div>
  ))}</>;
}

/** One line at the top, only when there is something to do about it. */
function Notice() {
  const { vault, away, at, stale } = useStore((s) => s.top);
  if (guest) return <Welcome />;
  if (away) return <div className="nx-notice"><i /><p>The home lab is out of reach. This is from {ago(at)}, and nothing you tap is kept.</p><Button size="sm" variant="secondary" onClick={() => void load()}>Try again</Button></div>;
  if (!vault.password && !vault.board) return <div className="nx-notice"><I.Lock size={19} /><p>Choose your master password, so your likes and files are locked.</p><Button size="sm" variant="primary" onClick={() => go("/lock")}>Choose it</Button></div>;
  if (!vault.open) return <div className="nx-notice"><I.Lock size={19} /><p>Locked. Likes, answers, history and files come back when you open it.</p><Button size="sm" variant="primary" onClick={() => go("/lock")}>Unlock</Button></div>;
  if (stale) return <div className="nx-notice"><i data-slot="new" /><p>New things came in.</p><Button size="sm" variant="secondary" onClick={fresh}>Show them</Button></div>;
  return null;
}

/** What a visitor sees first, until they close it. */
function Welcome() {
  const [on, setOn] = useState(() => localStorage.getItem("nexus-welcome") !== "seen");
  if (!on) return null;
  return <div className="nx-notice"><I.Home size={19} /><p>This is one person's own feed: everything here is something they like, or might. Look around, it all opens right here.</p><Button size="sm" variant="secondary" onClick={() => { localStorage.setItem("nexus-welcome", "seen"); setOn(false); }}>Got it</Button></div>;
}

export function HomePage() {
  const mode = useStudy((s) => (s.ready ? s.mode : "fun"));
  return (
    <main className="nx-home">
      <Notice />
      {mode === "study" ? <StudyHome /> : <Feed mixed={mode === "mixed"} />}
    </main>
  );
}

let last = "all";
function Feed({ mixed }: { mixed: boolean }) {
  const [f, setF] = useState(last);
  useEffect(() => { last = f; }, [f]);
  const feed = useStore((s) => s.feed);
  const muted = useStore((s) => s.muted);
  const group = FILTERS.some(([k]) => k === f);
  const other = useList(f === "all" ? null : group ? `items?group=${f}&sort=${f === "news" ? "new" : "best"}` : `items?topic=${f}&sort=best`);
  const all = f === "all";
  const list = useMemo(() => (all ? feed.ids : other.ids).map((id) => byId[id]).filter((i) => i && (f === i.topic || !muted.includes(i.topic))), [all, feed.ids, other.ids, f, muted]);
  const busy = all ? feed.loading : other.loading, on = all ? feed.more : other.more;
  const end = useEnd(() => { if (all) void more(); else other.load(); });
  // What was still open to do when home was opened. Answering one doesn't take it away from under your thumb.
  const order = useStudy((s) => s.order);
  const open = useMemo(() => (mixed ? undone(order, study().marks) : []), [mixed, order]);
  const cells = useMemo(() => blend(all ? open : [], list.map((i) => i.id), on), [all, open, list, on]);
  const between = mixed ? MIXED : PLAIN;
  return (
    <>
      <nav className="nx-chips" aria-label="Show">
        {FILTERS.map(([k, name]) => <button key={k} type="button" aria-pressed={f === k} onClick={() => { setF(k); scrollTo({ top: 0 }); }}>{name}</button>)}
        <span className="nx-chips__topics">{topics.filter((t) => t.slot !== "news").map((t) => <button key={t.id} type="button" aria-pressed={f === t.id} onClick={() => { setF(t.id); scrollTo({ top: 0 }); }}>{t.name}</button>)}</span>
      </nav>
      <div className="nx-wall"><div className="nx-cards">
        {all && mixed && <DueCard />}
        {cells.map(({ id, study: own }, n) => <Fragment key={id}>{own ? <StudyCard post={study().by[id] as Big} ids={open} /> : <Card item={byId[id]} count={all} first={n < 4} />}{all && between[n + 1]}{all && (n + 1) % 11 === 7 && <ListCard at={(n - 6) / 11} />}</Fragment>)}
        {busy && <Ghosts n={list.length ? 3 : 6} />}
      </div>
      {!busy && list.length === 0 && (other.problem && !all ? <EmptyState title="That didn't load" description={other.problem} action={{ label: "Try again", onClick: other.again }} />
        : <EmptyState title="Nothing here right now" description="New things come in through the day." action={all ? undefined : { label: "Show everything", onClick: () => setF("all") }} />)}
      {on ? <div ref={end} /> : list.length > 0 && !busy && (
        <footer className="nx-end"><p>That's everything for now. New things come in through the day.</p><Button size="sm" variant="secondary" onClick={() => go("/map")}>Wander on the map</Button></footer>
      )}
      </div>
    </>
  );
}
