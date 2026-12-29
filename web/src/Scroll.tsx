import { Button, IconButton } from "hosanna-ui";
import { animate } from "motion";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { read } from "./api";
import { MoreMenu, SaveButton, Tag, isSaid, openly, useVote } from "./bits";
import { type Item, ago, byId, guest, learn, short, topicOf } from "./data";
import * as I from "./icons";
import { Face } from "./Card";
import { go } from "./route";
import { loadApi } from "./Stage";
import { reel, show, stop, useStore } from "./store";

/* One video at a time over the whole screen, and the next ones already waiting. There are a few players
 * that take turns: one plays, the next two have loaded and stand still at their start, and the last one
 * keeps the video before. They stay in the page for as long as the app is open, because a phone only lets
 * a player make sound that was allowed to once, so a new one for every video would start silent. */

const AHEAD = 2, BEHIND = 1, PLAYERS = AHEAD + BEHIND + 1;
/** With this many left, more are asked for. */
const LEFT = 10;
/** A video that takes longer than this to load doesn't hold up the one after it. */
const SLOW = 6000;

/** What came in and where you were. Kept while the app is open, so coming back from a thread goes on from there. */
const held = { name: "", ids: [] as string[], more: true, at: 0 };
/** What YouTube wouldn't play here. */
const dead = new Set<string>();
const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
const SOUND = "nexus-scroll-sound";
/** On a phone YouTube darkens a video for four seconds and puts its own button on it, whenever one starts from
 * standing still or jumps. Changing the speed doesn't do that. So there the next one doesn't wait standing
 * still: it creeps along silently from its start, and only goes back when it has crept too far. */
const CREEPS = /iPhone|iPod|Android.+Mobile/.test(navigator.userAgent), SLOWLY = 0.25, TOO_FAR = 3.5;

async function fetchMore() {
  const r = await read<{ name: string; items: Item[] | null }>(`reel?name=${held.name}&at=${held.ids.length}&n=12`);
  const got = learn(r.items).filter((i) => !held.ids.includes(i));
  held.name = r.name; held.ids = [...held.ids, ...got]; held.more = got.length > 0;
}
/** Gets the first videos and YouTube's player before anybody opens the page. */
export async function warm() {
  if (!held.ids.length && reel.first.items.length) { held.name = reel.first.name; held.ids = learn(reel.first.items); }
  if (!held.ids.length) await fetchMore().catch(() => {});
  if (held.ids.some((i) => byId[i].yt)) await Promise.race([loadApi(), new Promise((r) => setTimeout(r, 8000))]);
}

interface Live {
  item?: Item;
  /** It's the one on screen. */
  live: boolean;
  /** The finger is on its way to it. It runs already, without sound. */
  next: boolean;
  /** It's the one after the one on screen. */
  after: boolean;
  /** It may load, because those before it have. */
  load: boolean;
  sound: boolean; paused: boolean;
  onOn(id: string): void; onReady(id: string): void; onHush(): void; onFail(id: string): void; onTime(share: number): void;
}
/** Every player there is. The tap that turns the sound on has to reach all of them, or the next video would be silent. */
const players = new Set<{ allow(): void }>();

const creeps = (s: Live) => CREEPS && s.after && s.load && !s.next && !s.live && !s.paused;

/** Shorts. YouTube's own player, without its buttons: ours lie on top. */
function Tube(now: Live) {
  const box = useRef<HTMLDivElement>(null), player = useRef<any>(null);
  const say = useRef(now); say.current = now;
  const id = now.item?.yt ?? "", mine = useRef(""), ready = useRef(false), check = useRef(0);
  const [made, setMade] = useState(false), wanted = !!id && (now.live || now.load);
  const slow = useRef(0);
  // It's running, so it can be seen, and heard when it's the one on screen.
  const up = useCallback(() => {
    const p = player.current, s = say.current;
    s.onOn(s.item!.id);
    if (!s.live || !s.sound || !p.isMuted()) return;
    p.unMute();
    // A browser that doesn't allow sound yet stops the video instead of saying so.
    const look = () => {
      const s = say.current, now = p.getPlayerState();
      if (!s.live || s.paused || !s.sound || now === 1) return;
      if (now === 3) check.current = window.setTimeout(look, 500); else { p.mute(); p.playVideo(); s.onHush(); }
    };
    clearTimeout(check.current); check.current = window.setTimeout(look, 500);
  }, []);
  // Whatever it should be doing now, it does.
  const settle = useCallback(() => {
    const p = player.current, s = say.current, want = s.item?.yt ?? "";
    if (!p || !ready.current) return;
    if (!want || !(s.live || s.load)) return void p.pauseVideo();
    if (mine.current !== want) {
      mine.current = want; clearTimeout(slow.current);
      slow.current = window.setTimeout(() => say.current.onReady(want), SLOW);
      p.mute(); p.loadVideoById(want);
      return;
    }
    if (creeps(s)) { p.mute(); p.setPlaybackRate(SLOWLY); if (p.getPlayerState() !== 1) p.playVideo(); return; }
    if (!(s.live || s.next) || s.paused) { p.pauseVideo(); if (!s.live) p.mute(); return; }
    if (CREEPS) p.setPlaybackRate(1);
    if (p.getPlayerState() !== 1) p.playVideo();
    if (p.getPlayerState() === 1) up();
  }, []);
  useEffect(() => { if (wanted) setMade(true); }, [wanted]);
  useEffect(() => {
    if (!made) return;
    let gone = false;
    const one = { allow() { const p = player.current; if (!ready.current) return; p.unMute(); if (!say.current.live) p.mute(); } };
    players.add(one);
    void loadApi().then((YT) => {
      if (gone || !box.current) return;
      const el = document.createElement("div"); box.current.append(el);
      mine.current = say.current.item?.yt ?? "";
      const p = player.current = new YT.Player(el, {
        width: "100%", height: "100%", videoId: mine.current, host: "https://www.youtube-nocookie.com",
        playerVars: { autoplay: 1, mute: 1, controls: 0, disablekb: 1, fs: 0, playsinline: 1, rel: 0, iv_load_policy: 3, origin: location.origin },
        events: {
          onReady: () => { ready.current = true; settle(); if (say.current.item?.yt === mine.current) p.playVideo(); },
          onStateChange: (e: { data: number }) => {
            const s = say.current, id = s.item?.id;
            if (!id || s.item!.yt !== mine.current) return;
            if (e.data === 0 && s.live) { p.seekTo(0); p.playVideo(); }
            if (e.data !== 1) return;
            clearTimeout(slow.current); s.onReady(id);
            // While it's muted YouTube writes the words underneath, where ours are.
            try { p.unloadModule("captions"); } catch { /* it has none */ }
            if (creeps(s)) return p.setPlaybackRate(SLOWLY);
            // It has begun to load. One that isn't on screen yet waits right there.
            if (!(s.live || s.next) || s.paused) return p.pauseVideo();
            up();
          },
          onError: () => { clearTimeout(slow.current); const s = say.current; if (s.item?.yt === mine.current) s.onFail(s.item.id); },
        },
      });
    });
    return () => { gone = true; players.delete(one); clearTimeout(check.current); clearTimeout(slow.current); player.current?.destroy?.(); player.current = null; ready.current = false; };
  }, [made]);
  useEffect(settle, [id, now.live, now.next, now.after, now.load, now.paused]);
  const creeping = creeps(now) && !!id;
  useEffect(() => {
    if (!creeping) return;
    const t = window.setInterval(() => { const p = player.current; if (ready.current && mine.current === id && p.getCurrentTime() > TOO_FAR) p.seekTo(0); }, 500);
    return () => clearInterval(t);
  }, [creeping, id]);
  // Sound only comes on once it runs: a video that isn't allowed to be heard wouldn't start at all.
  useEffect(() => { const p = player.current; if (!ready.current || !now.live) return; if (!now.sound) p.mute(); else if (p.getPlayerState() === 1) up(); }, [now.sound, now.live]);
  useEffect(() => {
    if (!now.live || !id) return;
    const t = window.setInterval(() => { const p = player.current, d = ready.current && mine.current === id && p.getDuration?.(); if (d) say.current.onTime(p.getCurrentTime() / d); }, 250);
    return () => clearInterval(t);
  }, [now.live, id]);
  return <div ref={box} className="nx-reel__tube" hidden={!id} />;
}

/** Every other video: from Reddit, or your own. */
function Clip({ item, live, next, load, sound, paused, onOn, onReady, onHush, onFail, onTime }: Live) {
  const ref = useRef<HTMLVideoElement>(null);
  const alive = useRef(live); alive.current = live;
  const src = item && !item.yt && (live || load) ? item.src : undefined, id = item?.id ?? "";
  const on = useRef(live); on.current = (live || next) && !paused;
  useEffect(() => {
    const one = { allow() { const v = ref.current; if (v) { v.muted = false; if (!alive.current) v.muted = true; } } };
    players.add(one);
    return () => { players.delete(one); };
  }, []);
  useEffect(() => {
    const v = ref.current!;
    if (!src) { v.pause(); if (v.hasAttribute("src")) { v.removeAttribute("src"); v.load(); } return; }
    v.crossOrigin = openly(item!) ?? null; v.src = src;
    const t = window.setTimeout(() => onReady(id), SLOW);
    return () => clearTimeout(t);
  }, [src]);
  useEffect(() => {
    const v = ref.current!; if (!src) return;
    v.muted = !live || !sound;
    if ((live || next) && paused) return v.pause();
    // One that waits starts too, silently, and stops at its first picture. A phone loads nothing before that.
    v.play().catch((e: DOMException) => { if (e.name === "NotAllowedError" && !v.muted) { v.muted = true; onHush(); void v.play().catch(() => {}); } });
    if (on.current && !v.paused && v.readyState > 2) onOn(id);
  }, [src, live, next, sound, paused]);
  return <video ref={ref} loop playsInline preload="auto" hidden={!src} onPlaying={(e) => { onReady(id); if (on.current) onOn(id); else e.currentTarget.pause(); }} onError={() => { if (src) onFail(id); }}
    onTimeUpdate={(e) => { const v = e.currentTarget; if (live && v.duration) onTime(v.currentTime / v.duration); }} />;
}

const wide = (i: Item) => (i.w ?? 9) > (i.h ?? 16) * 1.05 && !(i.yt && i.kind === "short");

function Acts({ item }: { item: Item }) {
  const [v, cast] = useVote(item.id);
  const n = (item.talk ?? 0) + 1;
  return (
    <div className="nx-reel__acts">
      {guest ? !!item.likes && <span title="Likes where it came from"><I.Up size={26} />{short(item.likes)}</span> : (
        <><button type="button" aria-label="Like" aria-pressed={v === "up"} data-like onClick={() => cast("up")}><I.Up size={26} filled={v === "up"} />{item.likes ? short(item.likes + (v === "up" ? 1 : 0)) : "Like"}</button>
          <button type="button" aria-label="Skip" aria-pressed={v === "down"} data-skip onClick={() => cast("down")}><I.Down size={26} filled={v === "down"} />Skip</button></>
      )}
      <a href={`#/item/${item.id}`} aria-label={`${n} in the thread`}><I.Talk size={26} />{n}</a>
      <SaveButton item={item} text />
      <MoreMenu item={item} />
    </div>
  );
}

/** Shorts carry tags and little pictures in their titles so that YouTube finds them. Nobody has to read those. */
const plain = (t: string) => t.replace(/(^|\s)#[\p{L}\p{N}_]+/gu, "").replace(/[\p{Extended_Pictographic}\u{1F1E6}-\u{1F1FF}\u200D\uFE0F]/gu, "").replace(/\s{2,}/g, " ").replace(/[\s|]+$/, "").trim() || t;

function Words({ item }: { item: Item }) {
  const [all, setAll] = useState(false);
  const text = isSaid(item) ? item.text! : item.kind === "short" ? plain(item.title) : item.title;
  const from = item.who ?? item.by;
  return (
    <div className="nx-reel__words">
      <p className="nx-reel__by"><Face item={item} /><span><a href={item.lib ? `#/work/${item.lib.work}` : `#/t/${item.topic}`}>{from}</a><small>{topicOf(item.topic).name}{item.date && !item.lib && `, ${ago(item.date)}`}</small></span></p>
      <h2 data-all={all || undefined}><button type="button" aria-expanded={all} onClick={() => setAll(!all)}>{text}</button></h2>
      <Tag item={item} />
    </div>
  );
}

export function ScrollPage({ on: open }: { on: boolean }) {
  const box = useRef<HTMLElement>(null), bar = useRef<HTMLElement>(null), pop = useRef<HTMLSpanElement>(null);
  const [ids, setIds] = useState(held.ids), [at, setAt] = useState(held.at);
  const [busy, setBusy] = useState(false), [problem, setProblem] = useState("");
  const [sound, setSoundOn] = useState(() => localStorage.getItem(SOUND) === "on");
  const [paused, setPaused] = useState(still), [failed, setFailed] = useState<string[]>([]);
  // The last two that ran: the one on screen and the one that's coming or just left.
  const [on, setOn] = useState<string[]>([]), [next, setNext] = useState(-1);
  // Which videos have loaded far enough to start at once.
  const [ready, setReady] = useState<Record<string, true>>({});
  const muted = useStore((s) => s.muted);
  const list = ids.map((i) => byId[i]).filter((i) => i && !muted.includes(i.topic));
  const here = Math.max(0, Math.min(at, list.length - 1));
  const item = list[here] as Item | undefined;
  const [, cast] = useVote(item?.id ?? "");
  const vote = useStore((s) => (item ? s.votes[item.id] : undefined));

  const setSound = (v: boolean) => {
    localStorage.setItem(SOUND, v ? "on" : "off");
    if (v) { players.forEach((p) => p.allow()); setPaused(false); }
    setSoundOn(v);
  };
  const working = useRef(false);
  const more = useCallback(async () => {
    if (!held.more || working.current) return;
    working.current = true; setBusy(true); setProblem("");
    try { await fetchMore(); setIds(held.ids); } catch (e) { setProblem((e as Error).message); }
    working.current = false; setBusy(false);
  }, []);
  useEffect(() => { if (!open) return; stop(); if (!held.ids.length) void more(); else setIds(held.ids); }, [open, more]);
  useEffect(() => { if (open && list.length && here >= list.length - LEFT && !busy && !problem) void more(); }, [open, here, list.length, busy]);

  useLayoutEffect(() => {
    const b = box.current!;
    const put = () => { if (b.clientHeight) b.scrollTop = held.at * b.clientHeight; };
    put();
    const ro = new ResizeObserver(put); ro.observe(b);
    return () => ro.disconnect();
  }, []);
  // The next one starts as soon as the finger is on its way to it, and takes over when half of it is in view.
  const scrolled = () => {
    if (!open) return;
    const b = box.current!, x = b.scrollTop / b.clientHeight, n = Math.round(x), off = x - n;
    if (n !== held.at) { held.at = n; setAt(n); }
    setNext(Math.abs(off) > 0.03 ? n + Math.sign(off) : -1);
  };
  const step = useCallback((by: number) => { const b = box.current!; b.scrollTo({ top: (held.at + by) * b.clientHeight, behavior: still ? "auto" : "smooth" }); }, []);

  useEffect(() => {
    if (!item || !open) return;
    setPaused(still); if (bar.current) bar.current.style.transform = "scaleX(0)";
    const t = window.setTimeout(() => show(item.id), 900);
    return () => clearTimeout(t);
  }, [item?.id, open]);
  useEffect(() => { for (const i of list.slice(here + 1, here + 6)) if (i.img) new Image().src = i.img; }, [here, list.length]);

  // One that can't be played trades places with a later one before anybody gets to it. The list keeps its
  // length, or a swipe that's under way would jump back. On screen it says so and moves on.
  const fail = (id: string) => {
    dead.add(id); show(id);
    const l = [...held.ids], n = l.indexOf(id), other = l.lastIndexOf(l.filter((x) => !dead.has(x)).at(-1) ?? "");
    if (n > held.at && other > n) { [l[n], l[other]] = [l[other], l[n]]; held.ids = l; setIds(l); return; }
    setReady((r) => ({ ...r, [id]: true })); setFailed((l) => [...l, id]);
  };
  useEffect(() => { if (!open || !item || !failed.includes(item.id)) return; const t = window.setTimeout(() => step(1), 1600); return () => clearTimeout(t); }, [open, failed, item?.id]);
  // Skipping something means seeing something else.
  const was = useRef(vote);
  useEffect(() => { if (open && vote === "down" && was.current !== "down") step(1); was.current = vote; }, [vote]);
  useEffect(() => {
    let mine = false;
    const f = () => { if (document.hidden) setPaused((p) => { mine = !p; return true; }); else if (mine) { mine = false; setPaused(false); } };
    document.addEventListener("visibilitychange", f);
    return () => document.removeEventListener("visibilitychange", f);
  }, []);

  const like = () => {
    if (guest || !item) return;
    if (vote !== "up") cast("up");
    if (pop.current) animate(pop.current, { opacity: [0, 1, 1, 0], scale: [0.5, 1.12, 1, 1], y: [0, 0, 0, -26] }, { duration: 0.7, times: [0, 0.25, 0.65, 1] });
  };
  const taps = useRef(0);
  const tap = () => {
    // The sound was on last time, but a browser waits for a tap before it may be heard. This is that tap.
    if (!sound && localStorage.getItem(SOUND) === "on") return setSound(true);
    if (taps.current) { clearTimeout(taps.current); taps.current = 0; return like(); }
    taps.current = window.setTimeout(() => { taps.current = 0; setPaused((p) => !p); }, 240);
  };
  useEffect(() => {
    if (!open) return;
    const key = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || (e.target as HTMLElement).closest?.("input, textarea, [role=menu]")) return;
      const f = ({ ArrowDown: () => step(1), j: () => step(1), PageDown: () => step(1), ArrowUp: () => step(-1), k: () => step(-1), PageUp: () => step(-1), " ": () => setPaused((p) => !p), m: () => setSound(!sound), l: like } as Record<string, () => void>)[e.key];
      if (f && !(e.key === " " && (e.target as HTMLElement).closest?.("button, a"))) { e.preventDefault(); f(); }
    };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  });

  const calls = {
    onOn: (id: string) => setOn((l) => (l[0] === id ? l : [id, ...l.filter((x) => x !== id)].slice(0, 2))), onReady: (id: string) => setReady((r) => (r[id] ? r : { ...r, [id]: true })), onHush: () => setSoundOn(false), onFail: fail,
    onTime: (x: number) => { if (bar.current) bar.current.style.transform = `scaleX(${Math.min(1, x)})`; },
  };
  // Each place in the list has its own player, so a step gives only one of them something else to do.
  const from = here - BEHIND;
  const turns = Array.from({ length: PLAYERS }, (_, k) => {
    const n = from + ((((k - from) % PLAYERS) + PLAYERS) % PLAYERS), i = list[n] as Item | undefined;
    // The one on screen loads first, then those after it together. While the page is closed only that one does.
    const load = n <= here || (open && !!item && !!ready[item.id]);
    return { k, n, i, load, live: open && n === here, soon: open && n === next && n !== here, after: open && n === here + 1 };
  });
  return (
    <div className="nx-scroll" data-open={open || undefined} inert={!open} aria-hidden={!open || undefined}>
      <main className="nx-reel" ref={box} onScroll={scrolled} aria-label="Scroll">
        {list.map((i, n) => (
          <section key={n} aria-label={i.title} aria-hidden={n !== here || undefined} inert={n !== here}>
            {Math.abs(n - here) < 3 && (
              <div key={i.id} className="nx-reel__frame" data-wide={wide(i) || undefined}>
                {i.img && <img src={i.img} alt="" data-fill={i.kind === "short" || undefined} />}
                <button type="button" className="nx-reel__tap" onClick={tap} aria-label={paused ? "Play" : "Pause"} />
                {n === here && open && (failed.includes(i.id)
                  ? <p className="nx-reel__fail">This one doesn't play here. <a href={i.url} target="_blank" rel="noreferrer">Open it on {i.site}</a></p>
                  : paused ? <span className="nx-reel__play"><I.Play size={38} filled /></span> : !on.includes(i.id) && <span className="nx-reel__wait" role="status" aria-label="Loading" />)}
                <Words item={i} /><Acts item={i} />
              </div>
            )}
          </section>
        ))}
        {/* One that waits lies unseen in the middle of the screen: a browser may not load what's out of view. */}
        {turns.map(({ k, n, i, load, live, soon, after }) => {
          const props = { item: i, live, next: soon, after, load, sound, paused, ...calls };
          return (
            <div key={k} className="nx-reel__live" style={{ top: `${(soon ? n : here) * 100}%` }} data-playing={((live || soon) && !!i && on.includes(i.id) && !failed.includes(i.id)) || undefined}>
              <div className="nx-reel__frame" data-wide={(i && wide(i)) || undefined}><Tube {...props} /><Clip {...props} /></div>
            </div>
          );
        })}
        {(!list.length || !held.more) && !busy && (
          <section><div className="nx-reel__end">
            <p>{problem || (list.length ? "That's all of it for now. New things come in through the day." : "Nothing to scroll through yet. New things come in through the day.")}</p>
            {problem ? <Button variant="secondary" onClick={() => void more()}>Try again</Button> : <Button variant="secondary" onClick={() => go("/")}>Back to home</Button>}
          </div></section>
        )}
        {busy && !list.length && <section aria-label="Loading" role="status"><div className="nx-reel__frame"><span className="nx-reel__wait" /></div></section>}
      </main>
      <div className="nx-reel__over" aria-hidden={!list.length || undefined}>
        <span ref={pop} className="nx-reel__pop"><I.Up size={92} filled /></span>
        {item && <i className="nx-reel__time"><b ref={bar} /></i>}
        {item && <button type="button" className="nx-reel__sound" aria-pressed={sound} aria-label={sound ? "Turn the sound off" : "Turn the sound on"} onClick={() => setSound(!sound)}>{sound ? <I.Sound size={20} /> : <I.Hush size={20} />}{!sound && <span>Tap for sound</span>}</button>}
        <span className="nx-reel__steps"><IconButton variant="secondary" label="Previous" tooltip={false} icon={<I.Up />} disabled={here === 0} onClick={() => step(-1)} /><IconButton variant="secondary" label="Next" tooltip={false} icon={<I.Down />} onClick={() => step(1)} /></span>
      </div>
    </div>
  );
}
