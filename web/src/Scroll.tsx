import { Button, IconButton } from "hosanna-ui";
import { animate } from "motion";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { read } from "./api";
import { MoreMenu, SaveButton, Tag, isSaid, openly, useVote } from "./bits";
import { type Item, ago, byId, guest, learn, short, topicOf } from "./data";
import * as I from "./icons";
import { Face } from "./Post";
import { go } from "./route";
import { loadApi } from "./Stage";
import { show, stop, useStore } from "./store";

/* One thing at a time over the whole screen. There is one player for shorts and one for other
 * videos, and both stay in the page while you scroll: a phone only lets a player make sound that
 * was allowed to once, so a new one for every video would start silent each time. */

/** What came in and where you were. Kept while the app is open, so coming back from a thread goes on from there. */
const held = { name: "", ids: [] as string[], more: true, at: 0 };
const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
const SOUND = "nexus-scroll-sound";

interface Live { item: Item; sound: boolean; paused: boolean; onOn(): void; onHush(): void; onFail(): void; onTime(share: number): void }

/** Shorts. YouTube's own player, without its buttons: ours lie on top. */
function Tube({ item, sound, paused, onOn, onHush, onFail, onTime }: Live) {
  const box = useRef<HTMLDivElement>(null), player = useRef<any>(null);
  const say = useRef({ item, sound, paused, onOn, onHush, onFail, onTime }); say.current = { item, sound, paused, onOn, onHush, onFail, onTime };
  const id = item.yt;
  useEffect(() => {
    let gone = false, check = 0;
    void loadApi().then((YT) => {
      if (gone || !box.current) return;
      const el = document.createElement("div"); box.current.append(el);
      const p = new YT.Player(el, {
        width: "100%", height: "100%", videoId: say.current.item.yt, host: "https://www.youtube-nocookie.com",
        playerVars: { autoplay: 1, mute: 1, controls: 0, disablekb: 1, fs: 0, playsinline: 1, rel: 0, iv_load_policy: 3, origin: location.origin },
        events: {
          onReady: () => { player.current = p; if (say.current.paused) p.pauseVideo(); },
          onStateChange: (e: { data: number }) => {
            const now = say.current;
            if (e.data === 0 && now.item.yt) { p.seekTo(0); p.playVideo(); }
            if (e.data !== 1) return;
            if (!now.item.yt || now.paused) return p.pauseVideo();
            now.onOn();
            if (now.sound && p.isMuted()) {
              p.unMute();
              // A phone that doesn't allow sound yet stops the video instead of saying so.
              clearTimeout(check); check = window.setTimeout(() => { if (!say.current.paused && p.getPlayerState() === 2) { p.mute(); p.playVideo(); say.current.onHush(); } }, 500);
            }
          },
          onError: () => { if (say.current.item.yt) say.current.onFail(); },
        },
      });
    });
    const t = window.setInterval(() => { const p = player.current, d = p?.getDuration?.(); if (d && say.current.item.yt) say.current.onTime(p.getCurrentTime() / d); }, 250);
    return () => { gone = true; clearInterval(t); clearTimeout(check); player.current?.destroy?.(); player.current = null; };
  }, []);
  const first = useRef(id);
  useEffect(() => {
    if (first.current === id) return;
    first.current = id;
    if (id) player.current?.loadVideoById?.(id); else player.current?.pauseVideo?.();
  }, [id]);
  useEffect(() => { if (id) paused ? player.current?.pauseVideo?.() : player.current?.playVideo?.(); }, [paused, id]);
  useEffect(() => { sound ? player.current?.unMute?.() : player.current?.mute?.(); }, [sound]);
  return <div ref={box} className="nx-reel__tube" hidden={!id} />;
}

/** Every other video: from Reddit, or your own. */
function Clip({ item, sound, paused, onOn, onHush, onFail, onTime }: Live) {
  const ref = useRef<HTMLVideoElement>(null);
  const src = item.yt ? undefined : item.src;
  useEffect(() => {
    const v = ref.current!;
    if (!src) { v.pause(); v.removeAttribute("src"); v.load(); return; }
    v.crossOrigin = openly(item) ?? null; v.src = src;
  }, [src]);
  useEffect(() => {
    const v = ref.current!; if (!src) return;
    v.muted = !sound;
    if (paused) return v.pause();
    v.play().catch((e: DOMException) => { if (e.name === "NotAllowedError" && !v.muted) { v.muted = true; onHush(); void v.play().catch(() => {}); } });
  }, [src, sound, paused]);
  return <video ref={ref} loop playsInline hidden={!src} onPlaying={onOn} onError={() => { if (src) onFail(); }} onTimeUpdate={(e) => { const v = e.currentTarget; if (v.duration) onTime(v.currentTime / v.duration); }} />;
}

const moves = (i: Item) => !!(i.yt || i.src) && i.kind !== "program";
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

function Words({ item }: { item: Item }) {
  const [all, setAll] = useState(false);
  const text = isSaid(item) ? item.text! : item.title;
  const from = item.who ?? item.by;
  return (
    <div className="nx-reel__words">
      <p className="nx-reel__by"><Face item={item} /><span><a href={item.lib ? `#/work/${item.lib.work}` : `#/t/${item.topic}`}>{from}</a><small>{topicOf(item.topic).name}{item.date && !item.lib && `, ${ago(item.date)}`}</small></span></p>
      <h2 data-all={all || undefined}><button type="button" aria-expanded={all} onClick={() => setAll(!all)}>{text}</button></h2>
      <Tag item={item} />
      {item.credit && item.kind === "picture" && <small className="nx-reel__credit">{item.credit}</small>}
    </div>
  );
}

export function ScrollPage() {
  const box = useRef<HTMLElement>(null), bar = useRef<HTMLElement>(null), pop = useRef<HTMLSpanElement>(null);
  const [ids, setIds] = useState(held.ids), [at, setAt] = useState(held.at);
  const [busy, setBusy] = useState(false), [problem, setProblem] = useState("");
  const [sound, setSoundOn] = useState(() => localStorage.getItem(SOUND) === "on");
  const [paused, setPaused] = useState(still), [on, setOn] = useState(""), [failed, setFailed] = useState("");
  const muted = useStore((s) => s.muted);
  const list = ids.map((i) => byId[i]).filter((i) => i && !muted.includes(i.topic));
  const item = list[Math.min(at, list.length - 1)] as Item | undefined;
  const [, cast] = useVote(item?.id ?? "");
  const vote = useStore((s) => (item ? s.votes[item.id] : undefined));

  const setSound = (v: boolean) => { localStorage.setItem(SOUND, v ? "on" : "off"); setSoundOn(v); if (v) setPaused(false); };
  const more = useCallback(async () => {
    if (!held.more) return;
    setBusy(true); setProblem("");
    try {
      const r = await read<{ name: string; items: Item[] | null }>(`reel?name=${held.name}&at=${held.ids.length}&n=12`);
      const got = learn(r.items).filter((i) => !held.ids.includes(i));
      held.name = r.name; held.ids = [...held.ids, ...got]; held.more = got.length > 0; setIds(held.ids);
    } catch (e) { setProblem((e as Error).message); }
    setBusy(false);
  }, []);
  useEffect(() => { stop(); if (!held.ids.length) void more(); }, [more]);
  useEffect(() => { if (list.length && at >= list.length - 5 && !busy && !problem) void more(); }, [at, list.length]);

  useLayoutEffect(() => {
    const b = box.current!;
    const put = () => { b.scrollTop = held.at * b.clientHeight; };
    put();
    const ro = new ResizeObserver(put); ro.observe(b);
    return () => ro.disconnect();
  }, []);
  // The next one starts once more than half of it is in view, so it's running by the time it stops.
  const scrolled = () => { const b = box.current!, n = Math.round(b.scrollTop / b.clientHeight); if (n !== held.at) { held.at = n; setAt(n); } };
  const step = useCallback((by: number) => { const b = box.current!; b.scrollTo({ top: (held.at + by) * b.clientHeight, behavior: still ? "auto" : "smooth" }); }, []);

  useEffect(() => {
    if (!item) return;
    setPaused(still); setOn(""); if (bar.current) bar.current.style.transform = "scaleX(0)";
    for (const n of [1, 2]) { const i = list[at + n]; if (i?.img) new Image().src = i.img; }
    const t = window.setTimeout(() => show(item.id), 900);
    return () => clearTimeout(t);
  }, [item?.id]);
  // Skipping something means seeing something else.
  const was = useRef(vote);
  useEffect(() => { if (vote === "down" && was.current !== "down") step(1); was.current = vote; }, [vote]);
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
    if (taps.current) { clearTimeout(taps.current); taps.current = 0; return like(); }
    taps.current = window.setTimeout(() => { taps.current = 0; if (item && moves(item)) setPaused((p) => !p); }, 240);
  };
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || (e.target as HTMLElement).closest?.("input, textarea, [role=menu]")) return;
      const f = ({ ArrowDown: () => step(1), j: () => step(1), PageDown: () => step(1), ArrowUp: () => step(-1), k: () => step(-1), PageUp: () => step(-1), " ": () => setPaused((p) => !p), m: () => setSound(!sound), l: like } as Record<string, () => void>)[e.key];
      if (f && !(e.key === " " && (e.target as HTMLElement).closest?.("button, a"))) { e.preventDefault(); f(); }
    };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  });

  const live = item && moves(item) ? item : undefined;
  const [seen, setSeen] = useState({ tube: false, clip: false });
  useEffect(() => { if (live) setSeen((s) => ({ tube: s.tube || !!live.yt, clip: s.clip || !live.yt })); }, [live?.id]);
  const props = item && { item: live ?? { ...item, yt: undefined, src: undefined }, sound, paused, onOn: () => setOn(item.id), onHush: () => setSoundOn(false), onFail: () => setFailed(item.id), onTime: (x: number) => { if (bar.current) bar.current.style.transform = `scaleX(${Math.min(1, x)})`; } };
  return (
    <>
      <main className="nx-reel" ref={box} onScroll={scrolled} aria-label="Scroll">
        {list.map((i, n) => (
          <section key={i.id} aria-label={i.title} aria-hidden={n !== at || undefined} inert={n !== at}>
            {Math.abs(n - at) < 3 && (
              <div className="nx-reel__frame" data-wide={wide(i) || undefined} data-kind={i.kind}>
                {i.img && <img src={i.img} alt={moves(i) ? "" : i.title} data-fill={i.kind === "short" || undefined} />}
                <button type="button" className="nx-reel__tap" onClick={tap} aria-label={!moves(i) ? "Tap twice to like" : paused ? "Play" : "Pause"} />
                {n === at && live && (failed === i.id
                  ? <p className="nx-reel__fail">This one doesn't play here. <a href={i.url} target="_blank" rel="noreferrer">Open it on {i.site}</a></p>
                  : paused ? <span className="nx-reel__play"><I.Play size={38} filled /></span> : on !== i.id && <span className="nx-reel__wait" role="status" aria-label="Loading" />)}
                <Words item={i} /><Acts item={i} />
              </div>
            )}
          </section>
        ))}
        {props && (
          <div className="nx-reel__live" style={{ top: `${Math.min(at, list.length - 1) * 100}%` }} data-on={(!!live && on === item.id && failed !== item.id) || undefined}>
            <div className="nx-reel__frame" data-wide={wide(item) || undefined}>{seen.tube && <Tube {...props} />}{seen.clip && <Clip {...props} />}</div>
          </div>
        )}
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
        {live && <i className="nx-reel__time"><b ref={bar} /></i>}
        {live && <button type="button" className="nx-reel__sound" aria-pressed={sound} aria-label={sound ? "Turn the sound off" : "Turn the sound on"} onClick={() => setSound(!sound)}>{sound ? <I.Sound size={20} /> : <I.Hush size={20} />}{!sound && <span>Tap for sound</span>}</button>}
        <span className="nx-reel__steps"><IconButton variant="secondary" label="Previous" tooltip={false} icon={<I.Up />} disabled={at === 0} onClick={() => step(-1)} /><IconButton variant="secondary" label="Next" tooltip={false} icon={<I.Down />} onClick={() => step(1)} /></span>
      </div>
    </>
  );
}
