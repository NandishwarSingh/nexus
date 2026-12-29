/* When a wrong answer comes back, what stands first, and how study posts and the feed are mixed.
 * Nothing in here knows the page or the hub, so it can be tested by itself. */

export interface Mark { state?: "right" | "wrong" | "read"; misses?: number; at?: string; saved?: boolean }
export type Marks = Record<string, Mark>;

const AFTER = 3;
/** The morning a wrong answer comes back, so it's there from the first look at the phone that day. */
export function returns(at: string | number, days = AFTER) {
  const d = new Date(at);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + days).getTime();
}

/** Wrong answers that are due now, the longest waiting first, and when the next of the others is. */
export function due(marks: Marks, now = Date.now()) {
  const wrong = Object.entries(marks).flatMap(([id, m]) => (m.state === "wrong" && m.at ? [{ id, when: returns(m.at) }] : [])).sort((a, b) => a.when - b.when);
  const later = wrong.filter((w) => w.when > now);
  return { ids: wrong.filter((w) => w.when <= now).map((w) => w.id), later: later.length, next: later[0]?.when };
}

const settled = (m?: Mark) => m?.state === "right" || m?.state === "read";
/** What hasn't been done yet comes first. The rest keeps its order. */
export const arrange = (order: string[], marks: Marks) => [...order.filter((id) => !settled(marks[id])), ...order.filter((id) => settled(marks[id]))];
/** Only what hasn't been done yet. */
export const undone = (order: string[], marks: Marks) => order.filter((id) => !settled(marks[id]));

export type Cell = { id: string; study: boolean };
/** One study post, then two from the feed, and so on. When one side runs out the other goes on alone,
 * but while more of the feed is on its way the study posts wait for it. Or they'd all move when it comes. */
export function blend(study: string[], feed: string[], more = false): Cell[] {
  const out: Cell[] = [];
  let s = 0, f = 0;
  while (s < study.length || f < feed.length) {
    const turn = out.length % 3 === 0 && s < study.length;
    if (!turn && f >= feed.length && more) break;
    if (turn || f >= feed.length) out.push({ id: study[s++], study: true });
    else out.push({ id: feed[f++], study: false });
  }
  return out;
}
