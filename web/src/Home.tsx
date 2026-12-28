import { Button, EmptyState, Skeleton } from "hosanna-ui";
import { Fragment, type ReactNode, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { ago, byId, guest, topics } from "./data";
import * as I from "./icons";
import { useEnd, useList } from "./list";
import { ListCard } from "./Playlists";
import { Post } from "./Post";
import { Live, News, Rail, Shelf, Songs, Trials } from "./Rail";
import { go } from "./route";
import { load, more, useStore } from "./store";

const FILTERS = [["all", "All"], ["news", "News"], ["read", "Articles"], ["posts", "Posts"], ["songs", "Songs"], ["videos", "Videos"], ["listen", "Podcasts and radio"], ["look", "Pictures and comics"], ["new", "Something new"]];

const wideEnough = matchMedia("(min-width: 1121px)");
function useRail() {
  return useSyncExternalStore((f) => { wideEnough.addEventListener("change", f); return () => wideEnough.removeEventListener("change", f); }, () => wideEnough.matches);
}
/** With no space at the side, the same boxes come between posts, after this many. */
const BETWEEN: Record<number, ReactNode> = { 2: <News />, 7: <Shelf />, 13: <Live />, 19: <Trials /> };

export function Ghosts({ n = 3 }: { n?: number }) {
  return <div aria-label="Loading" role="status">{Array.from({ length: n }, (_, k) => (
    <div className="nx-post" key={k}><div className="nx-head"><Skeleton variant="rect" width={34} height={34} /><Skeleton variant="text" width={180} /></div><Skeleton variant="text" lines={2} width="86%" /><Skeleton variant="rect" height={260} style={{ marginTop: 12 }} /></div>
  ))}</div>;
}

/** One line at the top, only when there is something to do about it. */
function Notice() {
  const { vault, away, at, stale } = useStore((s) => s.top);
  if (guest) return <Welcome />;
  if (away) return <div className="nx-notice"><i /><p>The home lab is out of reach. This is from {ago(at)}, and nothing you tap is kept.</p><Button size="sm" variant="secondary" onClick={() => void load()}>Try again</Button></div>;
  if (!vault.password && !vault.board) return <div className="nx-notice"><I.Lock size={19} /><p>Choose your master password, so your likes and files are locked.</p><Button size="sm" variant="primary" onClick={() => go("/lock")}>Choose it</Button></div>;
  if (!vault.open) return <div className="nx-notice"><I.Lock size={19} /><p>Locked. Likes, history and files come back when you open it.</p><Button size="sm" variant="primary" onClick={() => go("/lock")}>Unlock</Button></div>;
  if (stale) return <div className="nx-notice"><i data-slot="new" /><p>New things came in.</p><Button size="sm" variant="secondary" onClick={() => { scrollTo({ top: 0 }); void load(); }}>Show them</Button></div>;
  return null;
}

/** What a visitor sees first, until they close it. */
function Welcome() {
  const [on, setOn] = useState(() => localStorage.getItem("nexus-welcome") !== "seen");
  if (!on) return null;
  return <div className="nx-notice"><I.Home size={19} /><p>This is one person's own feed: everything here is something they like, or might. Look around, it all opens right here.</p><Button size="sm" variant="secondary" onClick={() => { localStorage.setItem("nexus-welcome", "seen"); setOn(false); }}>Got it</Button></div>;
}

let last = "all";
export function HomePage() {
  const [f, setF] = useState(last);
  useEffect(() => { last = f; }, [f]);
  const rail = useRail();
  const feed = useStore((s) => s.feed);
  const muted = useStore((s) => s.muted);
  const group = FILTERS.some(([k]) => k === f);
  const other = useList(f === "all" ? null : group ? `items?group=${f}&sort=${f === "news" ? "new" : "best"}` : `items?topic=${f}&sort=best`);
  const all = f === "all";
  const list = useMemo(() => (all ? feed.ids : other.ids).map((id) => byId[id]).filter((i) => i && (f === i.topic || !muted.includes(i.topic))), [all, feed.ids, other.ids, f, muted]);
  const busy = all ? feed.loading : other.loading, on = all ? feed.more : other.more;
  const end = useEnd(() => { if (all) void more(); else other.load(); });
  return (
    <main className="nx-home">
      <nav className="nx-chips" aria-label="Show">
        {FILTERS.map(([k, name]) => <button key={k} type="button" aria-pressed={f === k} onClick={() => { setF(k); scrollTo({ top: 0 }); }}>{name}</button>)}
        {!rail && topics.filter((t) => t.slot !== "news").map((t) => <button key={t.id} type="button" aria-pressed={f === t.id} onClick={() => { setF(t.id); scrollTo({ top: 0 }); }}>{t.name}</button>)}
      </nav>
      <div className="nx-feed">
        <Notice />
        {list.map((item, n) => <Fragment key={item.id}><Post item={item} count={all} first={n < 2} />{!rail && all && BETWEEN[n + 1]}{all && (n + 1) % 11 === 5 && <ListCard at={(n - 4) / 11} />}</Fragment>)}
        {busy && <Ghosts n={list.length ? 1 : 3} />}
        {!busy && list.length === 0 && (other.problem && !all ? <EmptyState title="That didn't load" description={other.problem} action={{ label: "Try again", onClick: other.again }} />
          : <EmptyState title="Nothing here right now" description="New things come in through the day." action={all ? undefined : { label: "Show everything", onClick: () => setF("all") }} />)}
        {on ? <div ref={end} /> : list.length > 0 && !busy && (
          <footer className="nx-end"><p>That's everything for now. New things come in through the day.</p><Button size="sm" variant="secondary" onClick={() => go("/map")}>Wander on the map</Button></footer>
        )}
      </div>
      {rail && <Rail><News /><Songs /><Live /><Trials /></Rail>}
    </main>
  );
}
