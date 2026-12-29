import { Button, Dialog, EmptyState, Input, Skeleton, Switch, Tab, TabList, Tabs, Textarea, useTheme, useToast } from "hosanna-ui";
import { useEffect, useMemo, useRef, useState } from "react";
import { api, read } from "./api";
import { Elsewhere } from "./Elsewhere";
import { type Answer, ask, lookFor } from "./ask";
import { open } from "./bits";
import { type Item, ago, byId, guest, day, learn, learnLabels, size, topicOf } from "./data";
import * as I from "./icons";
import { Row } from "./Item";
import { Locked, Snip } from "./Library";
import { useEnd, useList } from "./list";
import type { Link, Node } from "./Map";
import { go } from "./route";
import { tasks, start } from "./send";
import { get, set, toggle, useStore } from "./store";
import { StudyRow } from "./study/Cards";
import { find, useStudy } from "./study/data";
import { LookFor, Path } from "./Thread";

/* ---------------------------------------------------------------- search -- */

interface Found {
  items: Item[] | null; near?: Item[] | null; own?: Item[] | null; nodes?: Node[]; locked?: boolean;
  files?: { doc: string; title: string; kind: string; n: number; label: string; snip: string }[] | null;
  path?: { from: string; to: string; nodes?: Node[]; links?: Link[]; say?: string; items?: Item[] | null };
}

export function SearchPage({ q }: { q: string }) {
  const [text, setText] = useState(q);
  const [r, setR] = useState<Found | null>(null);
  const [problem, setProblem] = useState("");
  const [wide, setWide] = useState(() => !guest && localStorage.getItem("nexus-search") !== "here");
  const feed = useStore((s) => s.feed.ids), claude = useStore((s) => s.claude);
  useEffect(() => setText(q), [q]);
  useEffect(() => {
    if (!q) return; let on = true; setR(null); setProblem("");
    read<Found>(`search?q=${encodeURIComponent(q)}`).then((f) => {
      learn(f.items); learn(f.near); learn(f.own); learn(f.path?.items);
      learnLabels(Object.fromEntries([...(f.nodes ?? []), ...(f.path?.nodes ?? [])].map((n) => [n.id, n.label])));
      if (on) setR(f);
    }, (e: Error) => { if (on) setProblem(e.message); });
    return () => { on = false; };
  }, [q]);
  const names = useMemo(() => [...new Set(feed.map((i) => byId[i]).filter((i) => i && !i.lib).map((i) => topicOf(i.topic).name))].slice(0, 5), [feed]);
  const posts = useStudy((s) => s.posts), learning = useMemo(() => find(q).slice(0, 6), [q, posts]);
  const none = r && !learning.length && !r.items?.length && !r.own?.length && !r.files?.length && !r.nodes?.length && !r.path?.nodes;
  const list = (title: string, l?: Item[] | null) => !!l?.length && <section className="nx-list"><h2>{title}</h2>{l.map((i) => <Row key={i.id} item={byId[i.id]} />)}</section>;
  return (
    <main className="nx-page">
      <form className="nx-find" role="search" onSubmit={(e) => { e.preventDefault(); (document.activeElement as HTMLElement)?.blur(); if (text.trim()) go(`/search?q=${encodeURIComponent(text.trim())}`); }}>
        <Input size="lg" type="search" enterKeyHint="search" autoFocus={!q} value={text} onChange={(e) => setText(e.target.value)} placeholder="Search everything" aria-label="Search everything" startSlot={<I.Search size={20} />} />
      </form>
      {q && !guest && <div className="nx-share nx-where" role="group" aria-label="Where to look">{([[true, "Everywhere"], [false, "Only here"]] as const).map(([v, name]) => <button key={name} type="button" aria-pressed={wide === v} onClick={() => { setWide(v); localStorage.setItem("nexus-search", v ? "wide" : "here"); }}>{name}</button>)}<span>{wide ? "Other sites see these words, not who asks" : "Nothing leaves the home lab"}</span></div>}
      {!q && <section className="nx-try"><h2>{guest ? "It looks through the feed and the map" : "It looks through your feed, your map, your library and inside your files"}</h2><p className="nx-quiet">Name two things and it finds how they hang together.</p>{names.map((t) => <a key={t} href={`#/search?q=${encodeURIComponent(t)}`}>{t}</a>)}</section>}
      {q && !r && (problem ? <EmptyState title="The search didn't work" description={problem} /> : <div role="status" aria-label="Searching">{[1, 2, 3].map((k) => <div key={k} className="nx-row"><Skeleton variant="rect" height={94} /><Skeleton variant="text" lines={2} /></div>)}</div>)}
      {r?.path && (
        <section className="nx-found"><h2>By following the map</h2>
          {r.path.nodes?.length ? <>{r.path.say && <p>{r.path.say}</p>}<Path ids={r.path.nodes.map((n) => n.id)} />{r.path.items?.map((i) => <Row key={i.id} item={byId[i.id]} />)}</> : <p>Nothing joins {r.path.from} and {r.path.to} yet.</p>}
        </section>
      )}
      {!!r?.nodes?.length && !r.path && <section className="nx-spots"><h2>{guest ? "On the map" : "On your map"}</h2><div className="nx-map__do">{r.nodes.map((n) => <Button key={n.id} size="sm" variant="secondary" onClick={() => go(`/map/${encodeURIComponent(n.id)}`)}>{n.label}</Button>)}</div></section>}
      {learning.length > 0 && <section className="nx-list"><h2>To study</h2>{learning.map((p) => <StudyRow key={p.id} post={p} ids={learning.map((x) => x.id)} />)}</section>}
      {list("In your library", r?.own)}
      {!!r?.files?.length && <section className="nx-list"><h2>In your files and chats</h2><ul className="nx-hits">{r.files.map((h) => <li key={h.doc + h.n}><button type="button" onClick={() => go(`/file/${h.doc}?at=${h.n}`)}><small>{h.title}, {h.label}</small><p><Snip text={h.snip} /></p></button></li>)}</ul></section>}
      {r?.locked && <p className="nx-quiet nx-pad"><a className="nx-under" href="#/lock">Unlock</a> to search inside your files and chats too.</p>}
      {list("By words", r?.items)}
      {list("Close to it on the map", r?.near)}
      {none && <EmptyState title="Not here" description={`Nothing in Nexus matches "${q}" yet.`} />}
      {r && q.length <= 120 && <div className="nx-after"><LookFor key={q} about={q} />{claude && <Button size="sm" variant="ghost" onClick={() => go(`/talk?q=${encodeURIComponent(q)}`)}>Ask about it instead</Button>}</div>}
      {q && wide && <Elsewhere key={q} q={q} />}
    </main>
  );
}

/* ------------------------------------------------------------------ talk -- */

interface Goal { id: string; what: string; done: number; of: number; limit: string; by: string; topic?: string }
interface Msg { who: "you" | "nexus"; text?: string; items?: string[]; path?: string[]; waiting?: boolean; look?: string }
const SAY = ["What did you do last night?", "What's new for me today?", "What should I watch tonight?", "Surprise me"];

export function TalkPage({ q }: { q: string }) {
  const [log, setLog] = useState<Msg[] | null>(null);
  const [text, setText] = useState(q);
  const [goals, setGoals] = useState<Goal[]>([]);
  const [problem, setProblem] = useState("");
  const claude = useStore((s) => s.claude), openV = useStore((s) => s.vault.open);
  const { toast } = useToast();
  const end = useRef<HTMLDivElement>(null);
  const busy = !!log?.length && !!log[log.length - 1].waiting;
  const look = () => read<{ log: (Omit<Msg, "items"> & { items?: Item[] | null })[]; goals: Goal[] | null; nodes: Record<string, string>; claude: boolean }>("talk").then((r) => {
    learnLabels(r.nodes); setGoals(r.goals ?? []); set({ claude: r.claude });
    return r.log.map((m) => ({ ...m, items: learn(m.items) }));
  });
  useEffect(() => { look().then(setLog, (e: Error) => { setProblem(e.message); setLog([]); }); }, [openV]);
  useEffect(() => { if (log && log.length > 1) end.current?.scrollIntoView({ block: "end", behavior: "smooth" }); }, [log]);
  const send = async (t: string) => {
    if (busy || !t) return;
    setLog((l) => [...(l ?? []), { who: "you", text: t }, { who: "nexus", waiting: true }]); setText("");
    try {
      const { answer: a }: { answer: Answer } = await ask(t);
      setLog((l) => [...l!.slice(0, -1), { who: "nexus", text: a.text, path: a.path, items: a.items?.map((i) => i.id), look: a.look }]);
    } catch (e) { setLog((l) => l!.slice(0, -2)); setText(t); toast({ title: "That didn't work", description: (e as Error).message }); }
  };
  const stop = async (g: Goal) => {
    const b = goals; setGoals(goals.filter((x) => x !== g));
    try {
      if (g.topic) await api("PATCH", `topics/${g.topic}`, { Kept: "later" }); else await api("DELETE", `goals/${g.id}`);
      toast({ title: "Stopped", description: g.what, action: { label: "Undo", onClick: () => { setGoals(b); void (g.topic ? api("PATCH", `topics/${g.topic}`, { Kept: "" }) : api("POST", `goals/${g.id}/restore`)); } } });
    } catch (e) { setGoals(b); toast({ title: "That didn't work", description: (e as Error).message }); }
  };
  return (
    <main className="nx-talk">
      <section aria-label="Talk to Nexus">
        <h1>Talk</h1>
        {!claude && <p className="nx-quiet">Without Claude it answers from your map and your feed only. <a className="nx-under" href="#/claude">Sign in Claude Code</a> on the home lab for free questions.</p>}
        <div className="nx-talk__log">
          {!log && <article className="nx-msg"><Skeleton variant="text" lines={2} width="min(380px, 70vw)" /></article>}
          {log && !log.length && <article className="nx-msg" data-who="nexus"><p>{problem || "Ask me what I found, how two things hang together, or tell me what you want more of."}</p></article>}
          {log?.map((m, k) => (
            <article key={k} className="nx-msg" data-who={m.who}>
              {m.waiting ? <div role="status" aria-label="Thinking"><Skeleton variant="text" lines={2} width="min(380px, 70vw)" /></div> : <>{m.text && <p className="nx-lines">{m.text}</p>}{!!m.path?.length && <Path ids={m.path} />}{m.items?.filter((i) => byId[i]).map((i) => <Row key={i} item={byId[i]} />)}{m.look && <LookFor about={m.look} />}</>}
            </article>
          ))}
          <div ref={end} />
        </div>
        <div className="nx-asks">{SAY.map((s) => <button key={s} type="button" disabled={busy} onClick={() => void send(s)}>{s}</button>)}</div>
        <form className="nx-write" onSubmit={(e) => { e.preventDefault(); void send(text.trim()); }}>
          <Textarea autoResize rows={1} value={text} onChange={(e) => setText(e.target.value)} placeholder="Ask, or tell it what you want more of" aria-label="Message"
            onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); void send(text.trim()); } }} />
          {text.trim() && <div><Button size="sm" variant="primary" type="submit" loading={busy}>Send</Button></div>}
        </form>
      </section>
      <aside aria-label="What it is working on">
        <h2>Working on</h2>
        <p className="nx-quiet">What it set out to do by itself or what you asked for. You can stop any of it.</p>
        {goals.map((g) => (
          <article key={g.id || g.topic} className="nx-goal">
            <h3>{g.topic ? <a className="nx-link" href={`#/t/${g.topic}`}>{g.what}</a> : g.what}</h3><progress value={g.done} max={g.of} aria-label={`${g.done} of ${g.of}`} />
            <p className="nx-meta"><span>{g.done} of {g.of}</span><span>{g.limit}</span></p>
            <Button size="sm" variant="ghost" onClick={() => void stop(g)}>Stop</Button>
          </article>
        ))}
        {goals.length === 0 && <p>{openV ? "Nothing running. It will think of something tonight." : "Locked. Open your vault to see it."}</p>}
      </aside>
    </main>
  );
}

/* ------------------------------------------------------------------- you -- */

const LISTS = [["history", "History", "What you open shows up here."], ["saved", "Saved", "Save something and it stays until you remove it."], ["liked", "Liked", "Tap the up arrow on anything."]] as const;

export function YouPage({ tab }: { tab: string }) {
  const { resolvedTheme, setTheme } = useTheme();
  const at = LISTS.find(([k]) => k === tab) ?? LISTS[0];
  const vault = useStore((s) => s.vault), muted = useStore((s) => s.muted), away = useStore((s) => s.away);
  const l = useList(vault.open && !away ? `lists/${at[0]}` : null, true);
  const end = useEnd(l.load);
  const more: [string, (p: I.IconProps) => React.ReactNode, string, string][] = [
    ["/taste", I.Aim, "Your taste and goals", "Goal mode, and what it learned from your likes"], ["/bookmarks", I.Globe, "Bookmarks", "Pages you kept from anywhere on the web"], ["/talk", I.Talk, "Talk", "Ask it things, or tell it what you want more of"], ["/library", I.Library, "Library", "Your films, series, songs, files and chats"], ["/map", I.MapIcon, "Map", "How everything hangs together"], ["/lock", vault.open ? I.Unlock : I.Lock, vault.password ? (vault.open ? "Open" : "Locked") : "No master password yet", vault.password ? "Lock it, or change the password" : "Choose one, so everything personal is locked"],
    ["/claude", I.Talk, "Claude", "Signing in, and what it may read"], ["/status", I.Pulse, "How the home lab is doing", "Sources, space, last night and blocked ads"],
  ];
  return (
    <main className="nx-page">
      <h1>You</h1>
      <Tabs value={at[0]} onValueChange={(v) => go(`/you/${v}`)}><TabList aria-label="Your lists">{LISTS.map(([k, n]) => <Tab key={k} value={k}>{n}</Tab>)}</TabList></Tabs>
      {!vault.open ? <Locked what="Your lists" /> : (
        <div className="nx-list">{l.ids.map((i) => <Row key={i} item={byId[i]} />)}
          {l.loading && !l.ids.length && [1, 2, 3].map((k) => <div key={k} className="nx-row"><Skeleton variant="rect" height={94} /><Skeleton variant="text" lines={2} /></div>)}
          {!l.loading && !l.ids.length && <p className="nx-quiet">{l.problem || at[2]}</p>}{l.more && l.ids.length > 0 && <div ref={end} />}</div>
      )}
      <nav className="nx-more" aria-label="More">{more.map(([to, Icon, name, about]) => <a key={to} className="nx-mine-link" href={`#${to}`}><Icon size={20} /><span><b>{name}</b><small>{about}</small></span><I.Right size={18} /></a>)}</nav>
      <section className="nx-set">
        <h2>Settings</h2>
        <p>Every ten cards: four you like, four close surprises, two new.</p>
        {muted.length > 0 && <p>Muted: {muted.map((m) => <Button key={m} size="sm" variant="secondary" onClick={() => toggle("muted", m)}>{topicOf(m).name}, turn back on</Button>)}</p>}
        <Switch label="Light theme" checked={resolvedTheme === "light"} onChange={(e) => setTheme(e.target.checked ? "light" : "dark")} />
        <Install />
      </section>
    </main>
  );
}

/** How to put it on the phone's home screen. iPhones have no button for it, so it says where to tap. */
function Install() {
  const there = matchMedia("(display-mode: standalone)").matches || (navigator as { standalone?: boolean }).standalone;
  if (there) return null;
  const ios = /iPhone|iPad/.test(navigator.userAgent);
  return <div className="nx-install"><h2>On your home screen</h2><p>{ios ? "In Safari tap Share, then Add to Home Screen. It opens full screen like any other app." : "On your iPhone open this address in Safari, tap Share, then Add to Home Screen. On this computer use Install in the address bar."}</p></div>;
}

/* ---------------------------------------------------------------- claude -- */

export function ClaudePage() {
  const [r, setR] = useState<{ reads: { at: string; client: string; tool: string; about: string; doc: string }[] | null; open: boolean; own: boolean; change: boolean; locked: boolean; signin: string } | null>(null);
  const [done, setDone] = useState<{ id: number; at: string; who: string; what: string; undone?: boolean }[] | null>(null);
  const claude = useStore((s) => s.claude), vault = useStore((s) => s.vault.open);
  const { toast } = useToast();
  useEffect(() => { read<NonNullable<typeof r>>("reads").then(setR, () => {}); if (vault) read<{ changes: typeof done }>("changes?n=60").then((x) => setDone(x.changes ?? []), () => {}); }, [vault]);
  const flip = (key: "mcp" | "mcp-own" | "mcp-change", field: "open" | "own" | "change") => (e: React.ChangeEvent<HTMLInputElement>) => {
    if (!r) return;
    const on = e.target.checked; setR({ ...r, [field]: on });
    api("PUT", `prefs/${key}`, { Value: on ? "" : "off" }).catch((x: Error) => { setR({ ...r, [field]: !on }); toast({ title: "That didn't work", description: x.message }); });
  };
  const undo = async (id: number) => { try { await api("POST", `changes/${id}/undo`); setDone((o) => o && o.map((x) => (x.id === id ? { ...x, undone: true } : x))); } catch (e) { toast({ title: "It couldn't be undone", description: (e as Error).message }); } };
  const add = `claude mcp add --transport http nexus ${location.origin}/mcp`;
  const word: Record<string, string> = { list_files: "Looked at the list of files", search_files: "Searched your files for", read_file: "Read" };
  return (
    <main className="nx-page nx-claude">
      <h1>Claude</h1>
      <section><h2>Asking from Nexus</h2>
        <p className="nx-state"><i data-on={claude || undefined} />{claude ? "Signed in on the home lab. Free questions work under Talk and in every thread." : "Not signed in yet."}</p>
        {!claude && r?.signin && <><p>Run this on your Mac and follow the link it prints. The sign-in stays on the home lab.</p><Copy text={r.signin} /></>}
        <p className="nx-quiet">It uses your own subscription, at most 60 questions a day, and it only gets Nexus, no shell and no files of the laptop.</p></section>
      <section><h2>Asking from Claude Code</h2><p>This gives Claude Code on your Mac everything in Nexus: the feed, the map, your library, your files and chats. It can also add things, follow new sources, grow the map and make playlists. It can't delete a file, open the lock or see your password.</p><Copy text={add} /></section>
      <section><h2>What assistants may do</h2>
        {!r ? <Skeleton variant="text" lines={3} /> : r.locked ? <Locked what="These settings" /> : (
          <>
            <Switch label="Read your files and chats" description="Whatever an assistant reads is sent to the company that runs it, and chats hold other people's words too. You can also close a single file." checked={r.open} onChange={flip("mcp", "open")} />
            <Switch label="See your likes, history and goals" description="So it can say what you'd enjoy, and why something is in your feed." checked={r.own} onChange={flip("mcp-own", "own")} />
            <Switch label="Change things" description="Every change is written down below and can be taken back." checked={r.change} onChange={flip("mcp-change", "change")} />
            <h3>What was changed</h3>
            {done?.length ? <ul className="nx-reads nx-did">{done.map((x) => <li key={x.id} data-undone={x.undone || undefined}><span>{x.what}</span><small>{x.who}, {ago(x.at)}</small>{x.undone ? <small>Undone</small> : <Button size="sm" variant="ghost" onClick={() => void undo(x.id)}>Undo</Button>}</li>)}</ul> : <p className="nx-quiet">Nothing yet.</p>}
            <h3>What was read</h3>
            {r.reads?.length ? <ul className="nx-reads">{r.reads.map((x, k) => <li key={k}><span>{word[x.tool] ?? x.tool} {x.tool !== "list_files" && (x.doc && x.tool === "read_file" ? <a className="nx-under" href={`#/file/${x.doc}`}>{x.about}</a> : <b>{x.about}</b>)}</span><small>{x.client}, {ago(x.at)}</small></li>)}</ul> : <p className="nx-quiet">Nothing yet. Every look is written down here.</p>}
          </>
        )}</section>
    </main>
  );
}
function Copy({ text }: { text: string }) {
  const [ok, setOk] = useState(false);
  return <p className="nx-copy"><code>{text}</code><Button size="sm" variant="secondary" onClick={() => void navigator.clipboard.writeText(text).then(() => { setOk(true); setTimeout(() => setOk(false), 2000); })}>{ok ? "Copied" : "Copy"}</Button></p>;
}

/* ---------------------------------------------------------------- status -- */

interface Status { items: number; pictures: number; sources: number; failing: { title: string; error: string; fails: number; next: string }[]; nodes: number; links: number; free: number; library: number; night: string; copies: number; events: { at: string; what: string; text: string }[]; share?: string; guests: boolean; refused: number; vault: { open: boolean; password: boolean; board: boolean; here?: boolean }; claude: boolean; online: boolean; blocker?: { asked: number; blocked: number; lists: number } }
export function StatusPage() {
  const [s, setS] = useState<Status | null>(null);
  const [problem, setProblem] = useState("");
  useEffect(() => { const f = () => void read<Status>("status").then((x) => { setS(x); setProblem(""); }, (e: Error) => setProblem(e.message)); f(); const t = setInterval(f, 20000); return () => clearInterval(t); }, []);
  const { toast } = useToast();
  const wrong = (e: unknown) => toast({ title: "That didn't work", description: (e as Error).message });
  const copy = (text: string) => navigator.clipboard.writeText(text).then(() => toast({ title: "Copied" }), wrong);
  const letIn = async (On: boolean) => {
    setS((x) => x && { ...x, guests: On });
    try { await api("PUT", "guests", { On }); } catch (e) { setS((x) => x && { ...x, guests: !On }); wrong(e); }
  };
  if (!s) return <main className="nx-page"><h1>Home lab</h1>{problem ? <EmptyState title="It isn't answering" description={problem} /> : <Skeleton variant="text" lines={6} />}</main>;
  const n = (x: number) => x.toLocaleString("en");
  const rows: [string, boolean | null, React.ReactNode][] = [
    ["Internet", s.online, s.online ? "On" : "Off right now. It waits, and carries on by itself."],
    ["Sources", s.failing.length < s.sources / 3, `${n(s.sources - s.failing.length)} of ${n(s.sources)} answering`],
    ["Here now", null, `${n(s.items)} things, ${n(s.pictures)} with a picture`],
    ["Quality check", null, <a key="d" className="nx-under" href="#/door">{n(s.refused)} turned away</a>],
    ["Map", null, `${n(s.nodes)} names and ${n(s.links)} links`],
    ["Library", null, `${size(s.library)} used, ${size(s.free)} free`],
    ["Last night", s.night ? true : null, s.night ? `Done ${s.night}` : "It hasn't had its first night yet"],
    ["Copies", s.copies > 0 ? true : null, s.copies ? `${s.copies} nightly ${s.copies === 1 ? "copy" : "copies"} on the home lab's own disk` : "The first one is made tonight"],
    ["Lock", s.vault.password || s.vault.board, s.vault.password ? (s.vault.open ? "Open" : "Locked") : "No master password yet"],
    ["Board", s.vault.board ? !!s.vault.here : null, s.vault.board ? (s.vault.here ? "Plugged in, it opens everything" : "Not plugged in") : s.vault.here ? "Plugged in, not set up yet" : "Not set up yet"],
    ["Claude", s.claude ? true : null, s.claude ? "Signed in" : "Not signed in"],
    ["Ad blocker", s.blocker ? true : null, s.blocker ? `${n(s.blocker.blocked)} of ${n(s.blocker.asked)} lookups blocked today, ${n(s.blocker.lists)} names on the lists` : "Not answering"],
  ];
  return (
    <main className="nx-page nx-status">
      <h1>Home lab</h1>
      <dl>{rows.map(([k, ok, v]) => <div key={k}><dt><i data-on={ok === true || undefined} data-off={ok === false || undefined} />{k}</dt><dd>{v}</dd></div>)}</dl>
      {s.share && <section><h2>Link for friends</h2>
        <p className="nx-quiet">Anyone with it can read the feed and the map. Your likes, library, files and chats aren't there.</p>
        <p className="nx-share"><a className="nx-link" href={s.share} target="_blank" rel="noreferrer">{s.share.replace("https://", "")}</a><Button size="sm" variant="secondary" onClick={() => void copy(s.share!)}>Copy</Button></p>
        <Switch label="Open to visitors" checked={s.guests} onChange={(e) => void letIn(e.target.checked)} /></section>}
      {s.events.length > 0 && <section><h2>What it did</h2><ul className="nx-reads">{s.events.map((e, k) => <li key={k}><span>{e.text}</span><small>{ago(e.at)}</small></li>)}</ul></section>}
      {s.failing.length > 0 && <section><h2>Not answering</h2><p className="nx-quiet">It tries each of them again by itself, less often the longer they stay away.</p><ul className="nx-reads">{s.failing.map((f) => <li key={f.title}><span>{f.title}</span><small>{f.error}</small></li>)}</ul></section>}
    </main>
  );
}

/* ------------------------------------------------------------------ door -- */

interface Door { in: number; out: number; waiting: number; reasons: { why: string; n: number }[]; items: { id: string; title: string; by: string; topic: string; why: string; url: string }[] | null; reader: boolean }
/** What the hub didn't let into the feed, with the reason, and a way to overrule it. */
export function DoorPage() {
  const [d, setD] = useState<Door | null>(null);
  const [problem, setProblem] = useState("");
  const [only, setOnly] = useState("");
  const [let1, setLet] = useState<string[]>([]);
  const { toast } = useToast();
  useEffect(() => { read<Door>("door?n=1000").then(setD, (e: Error) => setProblem(e.message)); }, []);
  const letIn = async (id: string) => {
    setLet((l) => [...l, id]);
    try { await api("POST", `door/${id}`); toast({ title: "Let in", description: "It can come up in the feed now." }); }
    catch (e) { setLet((l) => l.filter((x) => x !== id)); toast({ title: "That didn't work", description: (e as Error).message }); }
  };
  if (!d) return <main className="nx-page"><h1>Turned away</h1>{problem ? <EmptyState title="It isn't answering" description={problem} /> : <Skeleton variant="text" lines={6} />}</main>;
  const n = (x: number) => x.toLocaleString("en");
  const list = (d.items ?? []).filter((i) => !only || i.why === only);
  return (
    <main className="nx-page nx-status">
      <h1>Turned away</h1>
      <p className="nx-quiet">Everything is checked before it can reach the feed. {n(d.in)} got in and {n(d.out)} didn't{d.waiting > 0 && `, and ${n(d.waiting)} ${d.waiting === 1 ? "is" : "are"} too new to tell`}.{!d.reader && " Sign in Claude and it also reads each one and says no to the dull ones."}</p>
      <div className="nx-map__do" role="group" aria-label="Reasons">{d.reasons.map((r) => <Button key={r.why} size="sm" variant={only === r.why ? "primary" : "secondary"} aria-pressed={only === r.why} onClick={() => setOnly(only === r.why ? "" : r.why)}>{r.why} <span className="nx-door__n">{n(r.n)}</span></Button>)}</div>
      {list.length === 0 && <p className="nx-quiet nx-pad">Nothing was turned away.</p>}
      <ul className="nx-reads">{list.slice(0, 200).map((i) => (
        <li key={i.id} className="nx-door"><span><a className="nx-link" href={i.url} target="_blank" rel="noreferrer">{i.title}</a></span><small>{i.why}. {i.by && `${i.by}, `}{i.topic}</small>
          <Button size="sm" variant="ghost" disabled={let1.includes(i.id)} onClick={() => void letIn(i.id)}>{let1.includes(i.id) ? "Let in" : "Let it in"}</Button></li>
      ))}</ul>
    </main>
  );
}

/* ------------------------------------------------------------------- add -- */

export function AddDialog({ open: on, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [text, setText] = useState(""); const [busy, setBusy] = useState(false); const [problem, setProblem] = useState("");
  const { toast } = useToast();
  const t = text.trim(), link = /^https?:\/\/\S+$/.test(t);
  const close = () => { onOpenChange(false); setText(""); setProblem(""); };
  const doing = async (f: () => Promise<void>) => { setBusy(true); setProblem(""); try { await f(); close(); } catch (e) { setProblem((e as Error).message); } setBusy(false); };
  const add = () => doing(async () => {
    const r = await api<{ item: Item }>("POST", "links", { URL: t, Topic: "" }, 60000);
    learn([r.item]); toast({ title: "Added", description: `It's under ${topicOf(r.item.topic).name}.`, action: { label: "Open", onClick: () => open(byId[r.item.id]) } });
  });
  const note = () => doing(async () => {
    if (!get().vault.open) throw new Error("Your vault is locked. Open it first.");
    const title = `Note, ${day(new Date().toISOString())}, ${new Date().toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" })}`;
    const f = new File([t], `${title.replace(":", ".")}.txt`, { type: "text/plain", lastModified: Date.now() });
    start(tasks([], [{ kind: "document", title, file: { path: f.name, size: f.size }, size: f.size }], new Map([[f.name, f]])));
    toast({ title: "Kept", description: "It's with your files.", action: { label: "Open files", onClick: () => go("/library/files") } });
  });
  const search = () => doing(async () => { await lookFor(t); toast({ title: "It looks for that tonight", description: t }); });
  return (
    <Dialog open={on} onOpenChange={(o) => (o ? onOpenChange(true) : close())} title="Add something" description="Paste a link, write a note, or say what it should look for."
      footer={<><Button variant="ghost" onClick={close}>Cancel</Button>{link ? <Button variant="primary" loading={busy} onClick={() => void add()}>Add the link</Button> : <><Button variant="secondary" disabled={!t || t.length > 120 || busy} onClick={() => void search()}>Look for it</Button><Button variant="primary" disabled={!t} loading={busy} onClick={() => void note()}>Keep as a note</Button></>}</>}>
      <div className="nx-add">
        <Textarea autoResize rows={3} value={text} onChange={(e) => setText(e.target.value)} placeholder="Link, note, or a name" aria-label="Link, note or name" />
        {problem && <p className="nx-wrong" role="alert"><i />{problem}</p>}
        <a className="nx-mine-link" href="#/upload" onClick={close}><I.Upload size={20} /><span><b>Upload films, songs or files</b><small>A whole folder works too</small></span><I.Right size={18} /></a>
      </div>
    </Dialog>
  );
}
