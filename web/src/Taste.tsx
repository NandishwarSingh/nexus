import { Button, IconButton, Input, Switch, useToast } from "hosanna-ui";
import { useEffect, useState } from "react";
import { api, read } from "./api";
import { ago } from "./data";
import * as I from "./icons";
import { Locked } from "./Library";
import { load, useStore } from "./store";

/* What the choosing goes by: the goals, what Claude reads out of the likes, and what it went looking for. */

interface Aim { id: number; what: string; off?: boolean; n: number }
interface Hunt { place: string; q: string; why: string; aim?: number; seen: number; found: number; done: boolean }
interface Brain { on: boolean; ready: boolean; signin: string; goals: boolean; share: string; aims: Aim[]; portrait: string; at: string; votes: number; marked: number; good: number; searches: Hunt[]; now: string; problem: string }
const SHARES = [["little", "3 in ten"], ["half", "5 in ten"], ["most", "8 in ten"]] as const;
const PLACE: Record<string, string> = { youtube: "YouTube", podcasts: "Podcasts", hackernews: "Hacker News", github: "GitHub", wikipedia: "Wikipedia", papers: "Papers", archive: "Internet Archive" };

export function TastePage() {
  const open = useStore((s) => s.vault.open);
  const [b, setB] = useState<Brain | null>(null);
  const [text, setText] = useState(""), [busy, setBusy] = useState(false), [problem, setProblem] = useState(""), [leaving, setLeaving] = useState(false);
  const { toast } = useToast();
  const look = () => read<Brain>("brain").then((r) => { setB(r); setProblem(""); }, (e: Error) => setProblem(e.message));
  useEffect(() => { if (open) void look(); }, [open]);
  // While it thinks, the page follows along.
  const now = b?.now;
  useEffect(() => { if (!open) return; const t = window.setInterval(() => { if (!document.hidden) void look(); }, now ? 5000 : 30000); return () => clearInterval(t); }, [open, now]);
  const tell = async (f: () => Promise<unknown>, to?: Partial<Brain>) => {
    const before = b; if (b && to) setB({ ...b, ...to });
    try { await f(); await look(); void load(); return true; }
    catch (e) { setB(before); toast({ title: "That didn't work", description: (e as Error).message }); return false; }
  };
  if (!open) return <main className="nx-page"><h1>Your taste</h1><Locked what="Your goals and what it learned about you" /></main>;
  if (!b) return <main className="nx-page"><h1>Your taste</h1><p className="nx-quiet">{problem || "Opening"}</p></main>;
  const add = async () => { setBusy(true); if (await tell(() => api("POST", "aims", { What: text.trim() }))) { setText(""); if (!b.goals) await tell(() => api("PUT", "brain", { Goals: true }), { goals: true }); } setBusy(false); };
  const remove = (a: Aim) => tell(() => api("PATCH", `aims/${a.id}`, { Gone: true }), { aims: b.aims.filter((x) => x !== a) }).then((ok) => { if (ok) toast({ title: "Goal removed", description: a.what, action: { label: "Undo", onClick: () => void tell(() => api("PATCH", `aims/${a.id}`, { Gone: false })) } }); });
  const over = async () => {
    setLeaving(true);
    try {
      const { change } = (await api("POST", "taste/forget")) as { change: number };
      await look(); void load();
      toast({ title: "It starts from zero", description: "It learns again from what you like and skip.", action: { label: "Undo", onClick: () => void tell(() => api("POST", `changes/${change}/undo`)) } });
    } catch (e) { toast({ title: "That didn't work", description: (e as Error).message }); }
    setLeaving(false);
  };
  return (
    <main className="nx-page nx-taste">
      <h1>Your taste</h1>
      <section aria-labelledby="goals-h">
        <header><div><h2 id="goals-h">Goal mode</h2><p>Part of your feed helps with what you want to get done, sideways: through films, stories and people you'd enjoy anyway.</p></div>
          <Switch aria-label="Goal mode" checked={b.goals} onChange={(e) => void tell(() => api("PUT", "brain", { Goals: e.target.checked }), { goals: e.target.checked })} /></header>
        {b.goals && <div className="nx-share" role="group" aria-label="How much of the feed">{SHARES.map(([k, name]) => <button key={k} type="button" aria-pressed={b.share === k} onClick={() => void tell(() => api("PUT", "brain", { Share: k }), { share: k })}>{name}</button>)}<span>cards help with a goal</span></div>}
        <ul className="nx-aims">{b.aims.map((a) => (
          <li key={a.id} data-off={!b.goals || a.off || undefined}>
            <span><b>{a.what}</b><small>{a.off ? "Resting" : !b.goals ? "Waiting for goal mode" : a.n ? `${a.n} ${a.n === 1 ? "thing" : "things"} in your feed help with it` : "Looking for things that help"}</small></span>
            <Button size="sm" variant="ghost" onClick={() => void tell(() => api("PATCH", `aims/${a.id}`, { Off: !a.off }))}>{a.off ? "Wake it" : "Rest"}</Button>
            <IconButton size="sm" variant="ghost" label={`Remove ${a.what}`} icon={<I.Close size={18} />} onClick={() => void remove(a)} />
          </li>))}</ul>
        <form className="nx-aims__add" onSubmit={(e) => { e.preventDefault(); if (text.trim().length > 2 && !busy) void add(); }}>
          <Input value={text} maxLength={300} onChange={(e) => setText(e.target.value)} placeholder={b.aims.length ? "Another goal" : "What do you want to get done?"} aria-label="A goal in your own words" />
          <Button type="submit" variant="primary" loading={busy} disabled={text.trim().length < 3}>Add</Button>
        </form>
      </section>
      <section aria-labelledby="read-h">
        <header><div><h2 id="read-h">What it reads in your likes</h2><p>{b.now ? `${b.now}.` : b.problem || (b.at ? `Written ${ago(b.at)} from ${b.votes} likes, saves and skips. It writes a new one as you go on.` : b.votes ? "It writes this soon." : "Like and skip a few things first.")}</p></div></header>
        {b.portrait && <p className="nx-taste__text">{b.portrait}</p>}
        {b.marked > 0 && <p className="nx-quiet">{b.marked} things in your feed have its mark, {b.good} of them a high one.</p>}
      </section>
      {b.searches.length > 0 && <section aria-labelledby="hunt-h">
        <header><div><h2 id="hunt-h">What it went looking for</h2></div></header>
        <ul className="nx-hunts">{b.searches.map((s, k) => <li key={k}><span><b>{s.q}</b><small>{PLACE[s.place] ?? s.place}{s.why && `, ${s.why.replace(/^./, (c) => c.toLowerCase())}`}</small></span><em>{!s.done ? "soon" : s.found ? `${s.found} came in` : "nothing good"}</em></li>)}</ul>
      </section>}
      <section aria-labelledby="over-h">
        <header><div><h2 id="over-h">Start over</h2><p>Forgets what you liked, skipped and opened, and learns from zero. What you saved, your playlists, files, goals and study answers stay.</p></div>
          <Button variant="secondary" loading={leaving} onClick={() => void over()}>Start over</Button></header>
      </section>
      <section aria-labelledby="who-h">
        <header><div><h2 id="who-h">Let Claude choose with it</h2><p>{b.ready || !b.on ? "Your own Claude, on the home lab, gets the titles of what you liked, saved, opened and skipped, your topics and your goals. It never gets your files, chats, notes or bookmarks. Off, the feed goes by your likes alone." : <>Claude Code isn't signed in on the home lab. Run <code>{b.signin}</code> once.</>}</p></div>
          <Switch aria-label="Let Claude choose with it" checked={b.on} onChange={(e) => void tell(() => api("PUT", "brain", { On: e.target.checked }), { on: e.target.checked })} /></header>
      </section>
    </main>
  );
}
