import { api, read } from "./api";
import { type Comment, type Item, byId, learn, learnLabels } from "./data";

/** One item with everything the hub knows about it. */
export interface Note { id: number; who: "you" | "nexus"; text: string; at: string }
export interface Whole { item: Item; comments: Comment[] | null; notes: Note[] | null; near: Item[] | null; nodes?: Record<string, string>; place: number }
const held = new Map<string, Promise<Whole>>();
export function whole(id: string, fresh = false): Promise<Whole> {
  if (fresh || !held.has(id)) {
    const p = read<Whole>(`items/${id}`).then((w) => { learn([w.item]); learn(w.near); learnLabels(w.nodes); return w; });
    p.catch(() => held.delete(id));
    held.set(id, p);
    if (held.size > 60) held.delete(held.keys().next().value!);
  }
  return held.get(id)!;
}
export interface Answer { text: string; path?: string[]; items?: Item[]; look?: string; by: string }
export async function ask(text: string, item = ""): Promise<{ answer: Answer; notes?: Note[] }> {
  const r = await api<{ answer: Answer; nodes: Record<string, string>; notes?: Note[] }>("POST", "ask", { Text: text, Item: item }, 180000);
  learnLabels(r.nodes); learn(r.answer.items);
  if (r.answer.items) r.answer.items = r.answer.items.map((i) => byId[i.id]);
  held.delete(item);
  return r;
}
export const lookFor = (about: string) => api("POST", "goals", { About: about });
