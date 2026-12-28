import { useEffect, useRef, useSyncExternalStore } from "react";
import { read } from "./api";
import { type Item, learn } from "./data";
import { get, useStore } from "./store";

/* Lists from the hub, a piece at a time. They're kept while the app is open, so going
 * back shows the same list at the same place. */
interface Held { ids: string[]; more: boolean; loading: boolean; problem: string; rev: number }
const START: Held = { ids: [], more: true, loading: false, problem: "", rev: -1 };
const held = new Map<string, Held>();
const subs = new Set<() => void>();
const put = (k: string, p: Partial<Held>) => { held.set(k, { ...(held.get(k) ?? START), ...p }); subs.forEach((f) => f()); };

async function fetchMore(path: string, fresh = false) {
  const h = held.get(path) ?? START;
  if (h.loading || (!h.more && !fresh)) return;
  put(path, { loading: true, problem: "" });
  try {
    const at = fresh ? 0 : h.ids.length;
    const r = await read<{ items: Item[] | null }>(`${path}${path.includes("?") ? "&" : "?"}at=${at}&n=24`);
    const got = learn(r.items);
    const ids = fresh ? got : [...h.ids, ...got.filter((i) => !h.ids.includes(i))];
    put(path, { ids, more: got.length >= 24, loading: false, rev: get().rev });
  } catch (e) { put(path, { loading: false, more: false, problem: (e as Error).message, rev: get().rev }); }
}

export function useList(path: string | null, always = false) {
  const h = useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f); }, () => (path && held.get(path)) || START);
  const rev = useStore((s) => s.rev);
  const first = useRef("");
  useEffect(() => {
    if (!path) return;
    const now = held.get(path);
    if (!now || now.rev !== rev || (always && first.current !== path)) void fetchMore(path, true);
    first.current = path;
  }, [path, rev, always]);
  return { ...h, load: () => { if (path) void fetchMore(path); }, again: () => { if (path) void fetchMore(path, true); } };
}

/** Calls near() when the end of a list is about to come into view. */
export function useEnd(near: () => void) {
  const ref = useRef<HTMLDivElement>(null);
  const f = useRef(near); f.current = near;
  useEffect(() => {
    const io = new IntersectionObserver(([e]) => { if (e.isIntersecting) f.current(); }, { rootMargin: "0px 0px 1400px" });
    if (ref.current) io.observe(ref.current);
    return () => io.disconnect();
  });
  return ref;
}
