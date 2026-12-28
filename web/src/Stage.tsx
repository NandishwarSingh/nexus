import { IconButton } from "hosanna-ui";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { isSound, openly } from "./bits";
import { whole } from "./ask";
import { byId } from "./data";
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

interface YTPlayer { loadVideoById(id: string): void; seekTo(s: number, ahead: boolean): void; playVideo(): void; pauseVideo(): void; destroy(): void }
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

function YouTube({ id }: { id: string }) {
  const box = useRef<HTMLDivElement>(null);
  const player = useRef<YTPlayer | null>(null);
  const want = useRef(id);
  const [failed, setFailed] = useState(false);
  // An iPhone starts nothing until its own player was touched once, so nothing may lie over it before that.
  const [begun, setBegun] = useState(false);
  const misses = useRef(0);
  const playing = useStore((s) => s.playing);
  useEffect(() => {
    let gone = false;
    loadApi().then((YT) => {
      if (gone || !box.current) return;
      const el = document.createElement("div"); box.current.append(el);
      player.current = new YT.Player(el, {
        width: "100%", height: "100%", videoId: want.current, host: "https://www.youtube-nocookie.com",
        playerVars: { autoplay: 1, playsinline: 1, rel: 0, origin: location.origin },
        events: {
          onStateChange: (e: { data: number }) => {
            if (e.data === 1) { misses.current = 0; setBegun(true); set({ playing: true, ended: false }); }
            if (e.data === 2) set({ playing: false });
            if (e.data === 0) over();
          },
          // One that can't be played here is skipped, unless they all fail.
          onError: () => { const s = get(); if (++misses.current < 4 && s.queue.length && byId[s.now!]?.kind === "song") next(); else setFailed(true); },
        },
      });
    });
    return () => { gone = true; player.current?.destroy?.(); player.current = null; };
  }, []);
  useEffect(() => {
    if (want.current === id) return;
    want.current = id; setFailed(false); player.current?.loadVideoById?.(id);
  }, [id]);
  const ended = useStore((s) => s.ended);
  const wasOver = useRef(ended);
  useEffect(() => { if (wasOver.current && !ended && want.current === id) { player.current?.seekTo?.(0, true); player.current?.playVideo?.(); } wasOver.current = ended; }, [ended, id]);
  useEffect(() => { playing ? player.current?.playVideo?.() : player.current?.pauseVideo?.(); }, [playing]);
  return (
    <>
      <div ref={box} className="nx-stage__frame" hidden={failed} />
      {/* The title up there leads away to YouTube, and from there everything that follows is YouTube's. */}
      {!failed && begun && <button type="button" className="nx-stage__lid" data-paused={!playing || undefined} tabIndex={-1} aria-hidden="true" onClick={() => set({ playing: !get().playing })} />}
      {failed && (
        <div className="nx-stage__fail">
          <p>YouTube won't play this one here.</p>
          <a href={`https://www.youtube.com/watch?v=${id}`} target="_blank" rel="noreferrer">Open it on YouTube</a>
        </div>
      )}
    </>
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
  useEffect(() => {
    document.documentElement.dataset.mini = now && mini ? (isSound(byId[now]) ? "bar" : feed ? "over" : "video") : "";
  }, [now, mini, feed]);

  if (!now) return null;
  const it = byId[now];
  return (
    <section className="nx-stage" data-mode={mini ? "mini" : "docked"} data-feed={(feed && !mini) || undefined} data-kind={it.kind} data-sound={isSound(it) || undefined} style={mini ? undefined : rect!} aria-label="Player">
      <div className="nx-stage__media">{it.yt ? <YouTube id={it.yt} /> : <Own key={isSound(it) ? "sound" : it.id} id={it.id} />}{starting && !mini && <p className="nx-starting" role="status">Starting</p>}{ended && !isSound(it) && <Then />}</div>
      {mini && (
        <div className="nx-stage__bar">
          <a className="nx-stage__title" href={`#/item/${it.id}`}><strong>{it.title}</strong><span>{starting ? "Starting" : it.by}</span></a>
          <IconButton size="sm" variant="ghost" label={playing ? "Pause" : "Play"} icon={playing ? <I.Pause /> : <I.Play />} onClick={() => set({ playing: !playing })} />
          {queue.length > 0 && <IconButton size="sm" variant="ghost" label="Next" icon={<I.Next />} onClick={() => next()} />}
          <IconButton size="sm" variant="ghost" label="Close player" icon={<I.Close />} onClick={stop} />
        </div>
      )}
    </section>
  );
}
