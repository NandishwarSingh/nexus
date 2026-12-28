import { api, read } from "./api";
import { type Item, byId, learn } from "./data";
import { onAfter } from "./store";

/** Your own films, series, songs, documents and chats. */
export interface PartOf { id: string; title: string; by: string; season: number; episode: number; track: number; len: number; img: string; state: "ready" | "new" | "busy" | "bad" | string; note: string; size: number; subs: string[] | null }
export interface Work { id: string; kind: "film" | "series" | "album"; title: string; by: string; year: number; quality: string; langs: string; cover: string; added: number; quiet: boolean; topic: string; gone: number; size: number; parts: PartOf[] }
export interface Doc { id: string; kind: "document" | "chat" | "media"; title: string; ext: string; size: number; state: string; note: string; words: number; sections: number; added: number; taken: number; gone: number; closed: boolean; people?: { name: string; n: number }[] }
export interface Library { works: Work[]; docs: Doc[]; locked: boolean; free: number }

export let shelf: Library | null = null;
export async function loadLibrary(removed = false): Promise<Library> {
  const r = await read<Omit<Library, "works" | "docs"> & { works: Work[] | null; docs: Doc[] | null; views: Record<string, Item> }>(`library${removed ? "?removed=1" : ""}`);
  const l = { works: r.works ?? [], docs: r.docs ?? [], locked: r.locked, free: r.free };
  if (!removed) { learn(Object.values(r.views)); shelf = l; }
  return l;
}
export const quiet = (work: string, on: boolean) => api("PATCH", `works/${work}`, { Quiet: on });
export const partName = (id: string) => `lib-${id}`;

/* An album or a series plays on in its own order. */
onAfter((id) => {
  const l = byId[id]?.lib;
  if (!l) return null;
  const w = shelf?.works.find((x) => x.id === l.work);
  if (!w) return [];
  const at = w.parts.findIndex((p) => p.id === l.part);
  return w.parts.slice(at + 1).filter((p) => p.state === "ready").map((p) => partName(p.id));
});
