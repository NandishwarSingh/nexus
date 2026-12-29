import { go } from "../route";
import { play } from "../store";
import { step, study, walk } from "./data";

/* A post opens over the page it was tapped on and has its own address, so the phone's back gesture
 * closes it. Going on to the next one doesn't add to the way back. */
let inside = false;
const start = (id: string) => { if (study().by[id]?.kind === "video") play(id); };

export function openPost(id: string, ids?: string[], due = false) {
  if (ids) walk(ids, due);
  start(id); inside = true;
  go(`/learn/${encodeURIComponent(id)}`);
}
export function nextPost(id: string) {
  const { next } = step(id);
  if (!next) return closePost();
  start(next);
  location.replace(`#/learn/${encodeURIComponent(next)}`);
}
export function closePost() { if (inside) { inside = false; history.back(); } else location.replace("#/"); }
