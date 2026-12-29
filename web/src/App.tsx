import { Button, EmptyState, IconButton, useTheme, useToast } from "hosanna-ui";
import { AnimatePresence } from "motion/react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { guest, topics } from "./data";
import { Ghosts, HomePage } from "./Home";
import * as I from "./icons";
import { ItemPage } from "./Item";
import { FilePage, LibraryPage, WorkPage } from "./Library";
import { LockPage } from "./Lock";
import { MapPage } from "./Map";
import { AddDialog, ClaudePage, DoorPage, SearchPage, StatusPage, TalkPage, YouPage } from "./Pages";
import { go, useRoute } from "./route";
import { ScrollPage, warm } from "./Scroll";
import { TastePage } from "./Taste";
import { Stage } from "./Stage";
import { ListDialog, ListPage } from "./Playlists";
import { BookmarksPage, HowPage, SavePage } from "./Bookmarks";
import { back, load, onSay, prepare, useStore } from "./store";
import { SubjectMark } from "./study/Cards";
import { openStudy, subject, useStudy } from "./study/data";
import { ModeSwitch, SubjectPage, VideoPage } from "./study/Pages";
import { Sheet } from "./study/Sheet";
import { TopicPage } from "./Topic";
import { UploadChip, UploadPage } from "./Upload";

const MAIN = [["home", "/", "Home", I.Home], ["scroll", "/scroll", "Scroll", I.Scroll], ["map", "/map", "Map", I.MapIcon], ["library", "/library", "Library", I.Library], ["talk", "/talk", "Talk", I.Talk]] as const;
const VISIT = [MAIN[0], MAIN[1], MAIN[2]], OPEN = ["home", "scroll", "item", "t", "map", "search", "list"];
const YOURS = [["you/history", "/you/history", "History", I.Clock], ["you/saved", "/you/saved", "Saved", I.Bookmark], ["bookmarks", "/bookmarks", "Bookmarks", I.Globe], ["taste", "/taste", "Your taste", I.Aim], ["claude", "/claude", "Claude", I.User], ["status", "/status", "Home lab", I.Pulse]] as const;

const places = new Map<string, number>();

export function App() {
  // An open study post lies over the page it was opened from, and that page stays as it is.
  const route = useRoute(), study = useStudy((s) => s.ready), post = useStudy((s) => (route.page === "learn" ? s.by[route.id] : undefined));
  const sheet = post && post.kind !== "video" ? post : undefined;
  const below = useRef<ReturnType<typeof useRoute>>({ page: "home", id: "", query: new URLSearchParams() });
  if (route.page !== "learn") below.current = route;
  const { page: asked, id, query } = sheet ? below.current : route;
  const page = guest && !OPEN.includes(asked) ? "home" : asked;
  const here = page === "you" ? `you/${id || "history"}` : page === "work" || page === "list" || page === "file" || page === "upload" ? "library" : page === "door" ? "status" : page === "save" ? "bookmarks" : page;
  const key = `${page}/${id}?${query}`;
  const [wide, setWide] = useState(() => innerWidth >= 1240);
  const [adding, setAdding] = useState(false);
  const [q, setQ] = useState("");
  const { resolvedTheme, setTheme } = useTheme();
  const muted = useStore((s) => s.muted);
  const learning = useStore((s) => s.study), rev = useStore((s) => s.rev), subjects = useStudy((s) => s.subjects);
  const phase = useStore((s) => s.phase), problem = useStore((s) => s.problem), vault = useStore((s) => s.vault);
  const { toast } = useToast();
  useEffect(() => onSay((t) => toast({ title: t })), [toast]);
  useEffect(() => {
    void load();
    const f = () => { if (document.hidden) void prepare(); else back(); };
    document.addEventListener("visibilitychange", f); addEventListener("online", f);
    return () => { document.removeEventListener("visibilitychange", f); removeEventListener("online", f); };
  }, []);

  // Again after every answer of the hub: unlocking the vault brings back what was answered.
  useEffect(() => { if (phase === "ready" && learning) void openStudy(); }, [phase, learning, rev]);

  // Once the first page stands, the Scroll page gets ready behind it. What it has stays while the app is open.
  const [reels, setReels] = useState(false);
  useEffect(() => {
    if (phase !== "ready") return;
    const soon = window.setTimeout(() => { void warm().then(() => setReels(true)); }, 1200), later = window.setTimeout(() => void prepare(), 25000);
    return () => { clearTimeout(soon); clearTimeout(later); };
  }, [phase]);

  // Going back puts you where you were, a new page starts at the top.
  useLayoutEffect(() => {
    scrollTo(0, places.get(key) ?? 0);
    const keep = () => places.set(key, scrollY);
    addEventListener("scroll", keep, { passive: true });
    return () => removeEventListener("scroll", keep);
  }, [key]);
  useEffect(() => { setQ(query.get("q") ?? ""); }, [query.get("q")]);
  useEffect(() => { document.querySelector('meta[name="theme-color"]')?.setAttribute("content", getComputedStyle(document.body).backgroundColor); }, [resolvedTheme]);

  const link = ([k, to, name, Icon]: readonly [string, string, string, (p: I.IconProps) => React.ReactNode]) => (
    <a key={k} href={`#${to}`} aria-current={here === k ? "page" : undefined}><Icon strong={here === k} /><span>{name}</span></a>
  );
  return (
    <><div className="nx" data-menu={wide ? "wide" : "rail"} data-page={page}>
      <a className="nx-skip" href="#main" onClick={(e) => { e.preventDefault(); document.querySelector<HTMLElement>("main a, main button")?.focus(); }}>Skip to content</a>
      <header className="nx-top">
        <span className="nx-top__menu"><IconButton variant="ghost" label="Menu" tooltip={false} aria-expanded={wide} icon={<I.Menu />} onClick={() => setWide(!wide)} /></span>
        <a href="#/" className="nx-logo" onClick={() => { if (page === "home") { if (scrollY < 200) void load(); scrollTo({ top: 0, behavior: "smooth" }); } }}>Nexus</a>
        <form role="search" onSubmit={(e) => { e.preventDefault(); if (q.trim()) go(`/search?q=${encodeURIComponent(q.trim())}`); }}>
          <I.Search size={19} /><input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search everything" aria-label="Search everything" />
        </form>
        <span className="nx-top__end">
          {study && page === "home" && phase === "ready" && <ModeSwitch />}
          {!guest && <UploadChip />}
          <span className="nx-top__find"><IconButton variant="ghost" label="Search" tooltip={false} icon={<I.Search />} onClick={() => go("/search")} /></span>
          {vault.password && <IconButton variant="ghost" label={vault.open ? "Open, tap to lock" : "Locked"} tooltip={false} icon={vault.open ? <I.Unlock /> : <I.Lock />} onClick={() => go("/lock")} />}
          {!guest && <span className="nx-top__add"><IconButton variant="ghost" label="Add something" icon={<I.Plus />} onClick={() => setAdding(true)} /></span>}
          <span className="nx-top__theme"><IconButton variant="ghost" label={resolvedTheme === "dark" ? "Light theme" : "Dark theme"} tooltip={false} icon={resolvedTheme === "dark" ? <I.Sun /> : <I.Moon />} onClick={() => setTheme(resolvedTheme === "dark" ? "light" : "dark")} /></span>
        </span>
      </header>
      <nav className="nx-side" aria-label="Main">
        <div>{(guest ? VISIT : MAIN).map(link)}</div>
        {!guest && <div>{YOURS.map(link)}</div>}
        {study && <div className="nx-side__topics"><h2>Subjects</h2>
          {subjects.map((s) => <a key={s.id} href={`#/subject/${s.id}`} aria-current={page === "subject" && id === s.id ? "page" : undefined}><SubjectMark sub={s.id} size={24} /><span>{s.name}</span></a>)}</div>}
        <div className="nx-side__topics"><h2>Topics</h2>
          {topics.map((t) => <a key={t.id} href={`#/t/${t.id}`} aria-current={phase === "ready" && page === "t" && id === t.id ? "page" : undefined} data-muted={muted.includes(t.id) || undefined}><img src={t.img} alt="" /><span>{t.name}</span>{t.trial && <small>new</small>}</a>)}</div>
      </nav>
      <div className="nx-main">
        {phase === "loading" && !["lock", "status"].includes(page) && <main className="nx-home"><div className="nx-chips" /><div className="nx-wall"><div className="nx-cards"><Ghosts /></div></div></main>}
        {phase === "failed" && page !== "lock" && <main className="nx-page nx-locked"><I.Pulse size={34} /><h1>{guest ? "It isn't answering" : "The home lab isn't answering"}</h1><p>{problem}</p><Button variant="primary" onClick={() => void load()}>Try again</Button></main>}
        {phase === "ready" && page === "home" && <HomePage />}
        {phase === "ready" && (reels || page === "scroll") && <ScrollPage on={page === "scroll"} />}
        {phase === "ready" && page === "item" && <ItemPage key={id} id={id} />}
        {phase === "ready" && page === "learn" && (post?.kind === "video" ? <VideoPage key={post.id} post={post} /> : study && <main className="nx-page"><EmptyState title="That post isn't here" description="It may have been replaced by a newer one." action={{ label: "Back to home", onClick: () => go("/") }} /></main>)}
        {phase === "ready" && page === "subject" && <SubjectPage key={id} id={id} />}
        {page === "t" && <TopicPage key={id} id={id} />}
        {phase === "ready" && page === "map" && <MapPage id={id} />}
        {phase === "ready" && page === "talk" && <TalkPage q={query.get("q") ?? ""} />}
        {phase === "ready" && page === "you" && <YouPage tab={id} />}
        {phase === "ready" && page === "library" && <LibraryPage tab={id} />}
        {phase === "ready" && page === "list" && <ListPage key={id} id={id} />}
        {phase === "ready" && page === "work" && <WorkPage key={id} id={id} />}
        {phase === "ready" && page === "file" && <FilePage key={id} id={id} at={Number(query.get("at") ?? 0)} />}
        {phase === "ready" && page === "upload" && <UploadPage />}
        {phase === "ready" && page === "claude" && <ClaudePage />}
        {phase === "ready" && page === "bookmarks" && (id === "how" ? <HowPage /> : <BookmarksPage />)}
        {phase === "ready" && page === "save" && <SavePage url={query.get("url") ?? ""} title={query.get("title") ?? ""} />}
        {phase === "ready" && page === "taste" && <TastePage />}
        {page === "status" && <StatusPage />}
        {phase === "ready" && page === "door" && <DoorPage />}
        {page === "lock" && <LockPage />}
        {phase === "ready" && page === "search" && <SearchPage q={query.get("q") ?? ""} />}
      </div>
      <Stage />
      <nav className="nx-bottom" aria-label="Main">
        {guest ? [...VISIT, ["search", "/search", "Search", I.Search] as const].map(link) : <>{MAIN.filter(([k]) => k !== "talk").map(link)}<a href="#/you/history" aria-current={["you", "talk", "taste", "claude", "status", "door", "lock"].includes(page) ? "page" : undefined}><I.User strong={page === "you"} /><span>You</span></a></>}
      </nav>
      {!guest && <ListDialog />}
      {!guest && <AddDialog open={adding} onOpenChange={setAdding} />}
    </div>
    <AnimatePresence>{sheet && <Sheet key={sheet.kind === "short" ? "short" : "post"} post={sheet} back={page === "subject" ? `Back to ${subject(id)?.name}` : "Back to Home"} />}</AnimatePresence></>
  );
}
