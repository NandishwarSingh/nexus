import { IconButton } from "hosanna-ui";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { isSound, openly } from "./bits";
import { whole } from "./ask";
import { byId, pageOf } from "./data";
import * as I from "./icons";
import { shelf } from "./lib";
import { get, next, over, play, set, stop, useStore } from "./store";

/* One player for the whole app. It is never unmounted while something plays,
 * because moving an iframe in the page reloads it: it is laid over the empty slot
 * for it, on an item's page or in the feed. With no slot in view it sits in the corner. */

interface Slot { el: HTMLElement; id: string; feed: boolean }
let slot: Slot | null = null;
const slotSubs = new Set<() => void>();
const tell = () => slotSubs.forEach((f) => f());
export function PlayerSlot({ id, feed = false }: { id: string; feed?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const mine = { el: ref.current!, id, feed };
    slot = mine; tell();
    return () => { if (slot === mine) { slot = null; tell(); } };
  }, [id, feed]);
  return <div ref={ref} className="nx-slot" data-feed={feed || undefined} data-sound={isSound(byId[id]) || undefined} data-cover={byId[id].kind === "song" && !byId[id].yt ? true : undefined} data-tall={byId[id].kind === "short" || undefined} />;
}

interface YTPlayer {
  loadVideoById(id: string): void; seekTo(s: number, ahead: boolean): void; playVideo(): void; pauseVideo(): void; destroy(): void;
  getPlayerState(): number; getCurrentTime(): number; getDuration(): number; getVideoLoadedFraction(): number; isMuted(): boolean; mute(): void; unMute(): void;
  loadModule(name: string): void; unloadModule(name: string): void; setOption(module: string, name: string, value: unknown): void;
}
declare global { interface Window { YT?: any; onYouTubeIframeAPIReady?: () => void } }
let api: Promise<any> | null = null;
export function loadApi() {
  api ??= new Promise((res) => {
    if (window.YT?.Player) return res(window.YT);
    window.onYouTubeIframeAPIReady = () => res(window.YT);
    const s = document.createElement("script"); s.src = "https://www.youtube.com/iframe_api"; document.head.append(s);
  });
  return api;
}

function YouTube({ id, img }: { id: string; img?: string }) {
  const box = useRef<HTMLDivElement>(null);
  const player = useRef<YTPlayer | null>(null);
  const want = useRef(id);
  const [failed, setFailed] = useState(false);
  // An iPhone starts nothing until its own player was touched once, so nothing may lie over it before that.
  const [begun, setBegun] = useState(false);
  // The picture hides the black box while a video loads. It goes for good reasons only: it plays, it needs a touch, or it takes too long.
  const [cover, setCover] = useState(true);
  useEffect(() => { if (!cover) return; const t = window.setTimeout(() => setCover(false), 12000); return () => clearTimeout(t); }, [cover, id]);
  const misses = useRef(0);
  const playing = useStore((s) => s.playing);
  useEffect(() => {
    let gone = false;
    loadApi().then((YT) => {
      if (gone || !box.current) return;
      const el = document.createElement("div"); box.current.append(el);
      player.current = new YT.Player(el, {
        width: "100%", height: "100%", videoId: want.current, host: "https://www.youtube-nocookie.com",
        playerVars: { autoplay: 1, playsinline: 1, rel: 0, controls: 0, disablekb: 1, iv_load_policy: 3, origin: location.origin },
        events: {
          onReady: () => window.setTimeout(() => { if (player.current?.getPlayerState?.() !== 3) setCover(false); }, 1200),
          onStateChange: (e: { data: number }) => {
            if (e.data === 1 || e.data === 2) setCover(false);
            if (e.data === 1) { misses.current = 0; setBegun(true); set({ playing: true, ended: false }); }
            if (e.data === 2) set({ playing: false });
            if (e.data === 0) over();
          },
          // One that can't be played here is skipped, unless they all fail.
          onError: () => { const s = get(); if (++misses.current < 4 && s.queue.length && byId[s.now!]?.kind === "song") next(); else { setFailed(true); setCover(false); } },
        },
      });
    });
    return () => { gone = true; player.current?.destroy?.(); player.current = null; };
  }, []);
  useEffect(() => {
    if (want.current === id) return;
    want.current = id; setFailed(false); setCover(true); player.current?.loadVideoById?.(id);
  }, [id]);
  const ended = useStore((s) => s.ended);
  const wasOver = useRef(ended);
  useEffect(() => { if (wasOver.current && !ended && want.current === id) { player.current?.seekTo?.(0, true); player.current?.playVideo?.(); } wasOver.current = ended; }, [ended, id]);
  useEffect(() => { playing ? player.current?.playVideo?.() : player.current?.pauseVideo?.(); }, [playing]);
  return (
    <>
      <div ref={box} className="nx-stage__frame" hidden={failed} />
      {!failed && begun && <Controls key={id} player={player} />}
      {cover && img && <div className="nx-stage__cover"><img src={img} alt="" /><p className="nx-starting" role="status">Starting</p></div>}
      {failed && (
        <div className="nx-stage__fail">
          <p>YouTube won't play this one here.</p>
          <a href={`https://www.youtube.com/watch?v=${id}`} target="_blank" rel="noreferrer">Open it on YouTube</a>
        </div>
      )}
    </>
  );
}

const clock = (s: number) => { const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = String(Math.floor(s % 60)).padStart(2, "0"); return h ? `${h}:${String(m).padStart(2, "0")}:${x}` : `${m}:${x}`; };

/** Our own controls over YouTube's player. Its own lead away to what YouTube wants played next. */
function Controls({ player }: { player: React.RefObject<YTPlayer | null> }) {
  const playing = useStore((s) => s.playing), more = useStore((s) => s.queue.length > 0), full = useStore((s) => s.full);
  const [t, setT] = useState({ at: 0, all: 0, got: 0 });
  // An advert stands still in the video's own time. Its "Skip" button has to stay within reach.
  const [still, setStill] = useState(0);
  const [awake, setAwake] = useState(true);
  const [quiet, setQuiet] = useState(false), [words, setWords] = useState(false);
  const held = useRef<number | null>(null);
  const sleep = useRef(0);
  const wake = () => { setAwake(true); clearTimeout(sleep.current); sleep.current = window.setTimeout(() => setAwake(false), 2600); };
  useEffect(() => { wake(); return () => clearTimeout(sleep.current); }, [playing]);
  useEffect(() => {
    let last = -1;
    const look = () => {
      const p = player.current; if (!p?.getCurrentTime) return;
      const at = p.getCurrentTime() || 0, all = p.getDuration() || 0;
      setStill((n) => (!get().playing || Math.abs(at - last) > 0.01 ? 0 : n + 1)); last = at;
      setT({ at: held.current ?? at, all, got: p.getVideoLoadedFraction?.() || 0 }); setQuiet(!!p.isMuted?.());
    };
    look(); const n = window.setInterval(look, 250);
    return () => clearInterval(n);
  }, [player]);
  // YouTube writes its captions where it also puts its title and other videos: down there is only in view while they're read.
  const open = words && playing && !awake;
  const flip = () => set({ playing: !get().playing });
  const to = (s: number) => { const p = player.current; if (!p) return; const at = Math.max(0, Math.min(s, (p.getDuration() || s) - 0.5)); p.seekTo(at, true); setT((o) => ({ ...o, at })); };
  const mute = () => { const p = player.current; if (!p) return; if (p.isMuted()) p.unMute(); else p.mute(); setQuiet(!quiet); };
  const read = () => { const p = player.current; if (!p) return; if (words) p.unloadModule("captions"); else { p.loadModule("captions"); p.setOption("captions", "track", { languageCode: "en" }); } setWords(!words); };
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (e.metaKey || e.ctrlKey || e.altKey || el.closest("input:not([type=range]), textarea, [contenteditable], [role=dialog], button, a")) return;
      const p = player.current; if (!p) return;
      const now = p.getCurrentTime();
      const does: Record<string, () => void> = { " ": flip, k: flip, ArrowLeft: () => to(now - 5), ArrowRight: () => to(now + 5), j: () => to(now - 10), l: () => to(now + 10), m: mute, f: () => set({ full: !get().full }) };
      if (e.key === "Escape" && get().full) return set({ full: false });
      if (does[e.key]) { e.preventDefault(); does[e.key](); wake(); }
    };
    addEventListener("keydown", key);
    return () => removeEventListener("keydown", key);
  });
  const show = awake || !playing;
  return (
    <div className="nx-ctl" data-words={open || undefined} data-show={show || undefined} data-ad={still > 5 || undefined} onPointerMove={(e) => { if (e.pointerType === "mouse") wake(); }} onPointerLeave={(e) => { if (e.pointerType === "mouse" && playing) setAwake(false); }}>
      <button type="button" className="nx-ctl__lid" tabIndex={-1} aria-hidden="true" onDoubleClick={() => set({ full: !full })}
        onPointerUp={(e) => { if (e.pointerType === "mouse" ? e.button === 0 : show) flip(); wake(); }} />
      <div className="nx-ctl__bar">
        <input type="range" min={0} max={Math.max(1, t.all)} step={0.5} value={t.at} aria-label="Where it is" aria-valuetext={`${clock(t.at)} of ${clock(t.all)}`} style={{ "--at": `${(t.at / Math.max(1, t.all)) * 100}%`, "--got": `${t.got * 100}%` } as React.CSSProperties}
          onChange={(e) => { held.current = +e.target.value; setT({ ...t, at: held.current }); wake(); }} onPointerUp={() => { if (held.current !== null) { to(held.current); held.current = null; } }} onKeyUp={() => { if (held.current !== null) { to(held.current); held.current = null; } }} />
        <button type="button" aria-label={playing ? "Pause" : "Play"} onClick={flip}>{playing ? <I.Pause size={24} /> : <I.Play size={24} filled />}</button>
        {more && <button type="button" aria-label="Next" onClick={() => next()}><I.Next size={24} /></button>}
        <button type="button" aria-label={quiet ? "Sound on" : "Sound off"} onClick={mute}>{quiet ? <I.Hush size={24} /> : <I.Sound size={24} />}</button>
        <span>{clock(t.at)} / {clock(t.all)}</span>
        <button type="button" aria-label="Captions" aria-pressed={words} onClick={read}><I.Words size={24} /></button>
        <button type="button" aria-label={full ? "Leave full screen" : "Full screen"} onClick={() => set({ full: !full })}>{full ? <I.Unfill size={24} /> : <I.Fill size={24} />}</button>
      </div>
    </div>
  );
}

/** Remembers where you stopped, for anything longer than a song. */
function usePlace(id: string, media: React.RefObject<HTMLMediaElement | null>) {
  const long = byId[id].kind !== "song" && byId[id].kind !== "radio";
  useEffect(() => {
    if (!long || !get().vault.open || get().away) return;
    let ok = false, last = 0, gone = false;
    void whole(id, true).then((w) => { const m = media.current; if (!gone && m && w.place > 15 && m.currentTime < 5) m.currentTime = w.place; }).catch(() => {}).finally(() => { ok = true; });
    const tell = (force: boolean) => {
      const m = media.current; if (!ok || !m || !m.duration || (!force && Math.abs(m.currentTime - last) < 15)) return;
      last = m.currentTime;
      const done = m.currentTime > m.duration * 0.95;
      void fetch(`/api/places/${id}`, { method: "PUT", keepalive: true, headers: { "Content-Type": "application/json" }, body: JSON.stringify({ Sec: done ? 0 : m.currentTime, Done: done }) }).catch(() => {});
    };
    const t = window.setInterval(() => tell(false), 5000);
    const hide = () => { if (document.hidden) tell(true); };
    document.addEventListener("visibilitychange", hide);
    return () => { tell(true); gone = true; clearInterval(t); document.removeEventListener("visibilitychange", hide); };
  }, [id, long]);
}

/** Plays files and streams. The same element plays every song of an album, or a locked phone would stop after one. */
function Own({ id }: { id: string }) {
  const it = byId[id];
  const ref = useRef<HTMLVideoElement & HTMLAudioElement>(null);
  const playing = useStore((s) => s.playing);
  const [failed, setFailed] = useState(false);
  usePlace(id, ref);
  useEffect(() => setFailed(false), [id]);
  useEffect(() => {
    const m = ref.current; if (!m) return;
    if (playing) m.play().catch((e: DOMException) => { if (e.name === "NotAllowedError" && m.isConnected) set({ playing: false, starting: false }); }); else m.pause();
  }, [playing, id]);
  // The lock screen of a phone shows what's on and gets its own buttons.
  useEffect(() => {
    if (!("mediaSession" in navigator)) return;
    navigator.mediaSession.metadata = new MediaMetadata({ title: it.title, artist: it.by, artwork: it.img ? [{ src: it.img }] : [] });
    navigator.mediaSession.setActionHandler("play", () => set({ playing: true }));
    navigator.mediaSession.setActionHandler("pause", () => set({ playing: false }));
    navigator.mediaSession.setActionHandler("nexttrack", get().queue.length ? () => next() : null);
    return () => { navigator.mediaSession.metadata = null; };
  }, [id]);
  const on = { onPlay: () => set({ playing: true }), onPlaying: () => set({ starting: false }), onEnded: () => over(), onError: () => { setFailed(true); set({ starting: false, playing: false }); },
    // A player that has just been replaced also says it paused. That isn't about the new one.
    onPause: () => { const m = ref.current; if (get().now === id && m?.isConnected && !m.ended) set({ playing: false }); } };
  const work = shelf?.works.find((w) => w.id === it.lib?.work)?.parts.find((p) => p.id === it.lib?.part);
  if (isSound(it)) {
    return (
      <>
        {it.img && <img src={it.img} alt="" className="nx-stage__still" data-square={(it.w ?? 2) < (it.h ?? 1) * 1.2 || undefined} />}
        <audio ref={ref} src={it.src} controls={it.kind !== "radio"} preload="none" {...on} />
        {failed && <p className="nx-starting" role="status">{it.kind === "radio" ? "The station isn't answering" : "This doesn't play right now"}</p>}
      </>
    );
  }
  if (failed) return <div className="nx-stage__fail"><p>This one doesn't play right now.</p>{it.url && <a href={it.url} target="_blank" rel="noreferrer">Open it on {it.site}</a>}</div>;
  return (
    <video ref={ref} src={it.src} crossOrigin={openly(it)} poster={it.img} controls playsInline className="nx-stage__frame" {...on}>
      {(work?.subs ?? []).map((s) => { const [file, label] = s.split("|"); return <track key={file} kind="subtitles" src={`/art/${file}`} label={label} srcLang={label === "Hindi" ? "hi" : "en"} />; })}
    </video>
  );
}

/** Covers the end of a video, where YouTube would show its own suggestions. */
function Then() {
  const now = useStore((s) => s.now)!, n = useStore((s) => s.queue[0]);
  const [stay, setStay] = useState(false);
  const it = n ? byId[n] : undefined;
  useEffect(() => {
    if (!n || stay) return;
    const t = window.setTimeout(next, 7000);
    return () => clearTimeout(t);
  }, [n, stay]);
  return (
    <div className="nx-then">
      {it ? (
        <><button type="button" className="nx-then__pic" onClick={() => next()} aria-label={`Play ${it.title}`}>{it.img && <img src={it.img} alt="" />}<span><I.Play size={26} filled /></span>{!stay && <i />}</button>
          <div><small>Next</small><p>{it.title}</p><small>{it.by}</small>
            <span><button type="button" onClick={() => next()}>Play now</button>{!stay && <button type="button" onClick={() => setStay(true)}>Stay here</button>}<button type="button" onClick={() => play(now)}>Again</button></span></div></>
      ) : <span><button type="button" onClick={() => play(now)}>Play it again</button></span>}
    </div>
  );
}

interface Place { top: number; left: number; width: number; height: number }

export function Stage() {
  const now = useStore((s) => s.now);
  const playing = useStore((s) => s.playing);
  const queue = useStore((s) => s.queue);
  const starting = useStore((s) => s.starting), ended = useStore((s) => s.ended);
  const [rect, setRect] = useState<Place | null>(null);
  const [feed, setFeed] = useState(false);

  useLayoutEffect(() => {
    if (!now) { setRect(null); return; }
    let seen = true;
    let io: IntersectionObserver | undefined;
    const measure = () => {
      const mine = slot?.id === now ? slot : null;
      setFeed(!!mine?.feed);
      if (!mine || !seen) return setRect(null);
      const r = mine.el.getBoundingClientRect();
      setRect({ top: r.top + scrollY, left: r.left + scrollX, width: r.width, height: r.height });
    };
    const ro = new ResizeObserver(measure);
    const watch = () => {
      io?.disconnect(); ro.disconnect(); ro.observe(document.body); seen = true;
      if (slot?.id === now) {
        ro.observe(slot.el);
        // In the feed it goes to the corner once most of it has scrolled away. If it was paused by then, it's over.
        if (slot.feed) {
          io = new IntersectionObserver(([e]) => {
            seen = e.intersectionRatio >= 0.35;
            if (!seen && !get().playing) stop(); else measure();
          }, { rootMargin: "-100px 0px 0px", threshold: 0.35 });
          io.observe(slot.el);
        }
      }
      measure();
    };
    watch();
    slotSubs.add(watch); addEventListener("resize", measure);
    return () => { slotSubs.delete(watch); io?.disconnect(); ro.disconnect(); removeEventListener("resize", measure); };
  }, [now]);

  const mini = !rect;
  // Full screen is the browser's own where it allows it. An iPhone doesn't, so there the player covers the page, turned on its side.
  const full = useStore((s) => s.full);
  const box = useRef<HTMLElement>(null);
  useEffect(() => {
    if (full) void box.current?.requestFullscreen?.().catch(() => {}); else if (document.fullscreenElement) void document.exitFullscreen();
    document.documentElement.toggleAttribute("data-full", full);
  }, [full]);
  useEffect(() => { const left = () => { if (!document.fullscreenElement) set({ full: false }); }; document.addEventListener("fullscreenchange", left); return () => document.removeEventListener("fullscreenchange", left); }, []);
  useEffect(() => { if (!now) set({ full: false }); }, [now]);
  useEffect(() => {
    document.documentElement.dataset.mini = now && mini ? (isSound(byId[now]) ? "bar" : feed ? "over" : "video") : "";
  }, [now, mini, feed]);

  if (!now) return null;
  const it = byId[now];
  return (
    <section ref={box} className="nx-stage" data-full={full || undefined} data-mode={mini ? "mini" : "docked"} data-feed={(feed && !mini) || undefined} data-kind={it.kind} data-sound={isSound(it) || undefined} style={mini ? undefined : rect!} aria-label="Player">
      <div className="nx-stage__media">{it.yt ? <YouTube id={it.yt} img={it.img} /> : <Own key={isSound(it) ? "sound" : it.id} id={it.id} />}{starting && !mini && <p className="nx-starting" role="status">Starting</p>}{ended && !isSound(it) && <Then />}</div>
      {mini && (
        <div className="nx-stage__bar">
          <a className="nx-stage__title" href={`#${pageOf(it)}`}><strong>{it.title}</strong><span>{starting ? "Starting" : it.by}</span></a>
          <IconButton size="sm" variant="ghost" label={playing ? "Pause" : "Play"} icon={playing ? <I.Pause /> : <I.Play />} onClick={() => set({ playing: !playing })} />
          {queue.length > 0 && <IconButton size="sm" variant="ghost" label="Next" icon={<I.Next />} onClick={() => next()} />}
          <IconButton size="sm" variant="ghost" label="Close player" icon={<I.Close />} onClick={stop} />
        </div>
      )}
    </section>
  );
}
