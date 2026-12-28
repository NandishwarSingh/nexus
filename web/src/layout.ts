import { forceCollide, forceLink, forceManyBody, forceSimulation, forceX, forceY } from "d3-force";

/* Places the names on the map. Whatever is on it already stays where it is, so the map
 * you know doesn't jump when something is added. The last pass pushes labels apart. */
export interface P { id: string; x: number; y: number; w: number; h: number; fx?: number; fy?: number }
export interface Size { id: string; w: number; h: number }

export function layout(nodes: Size[], links: { a: string; b: string }[], old: Record<string, P> = {}): Record<string, P> {
  const near = (id: string) => { for (const l of links) { const o = l.a === id ? l.b : l.b === id ? l.a : ""; if (o && old[o]) return old[o]; } };
  const fresh = !Object.keys(old).length;
  const ps: P[] = nodes.map((n, i) => {
    const had = old[n.id];
    if (had) return { ...n, x: had.x, y: had.y, fx: had.x, fy: had.y };
    const by = near(n.id), r = fresh ? 40 * Math.sqrt(i) : 120;
    return { ...n, x: (by?.x ?? 0) + Math.cos(i * 2.4) * r, y: (by?.y ?? 0) + Math.sin(i * 2.4) * r * 0.75 };
  });
  const has = new Set(ps.map((p) => p.id));
  forceSimulation(ps as never[])
    .force("link", forceLink(links.filter((l) => has.has(l.a) && has.has(l.b)).map((l) => ({ source: l.a, target: l.b })) as never[]).id((d: any) => d.id).distance(96).strength(0.8))
    .force("charge", forceManyBody().strength(-520).distanceMax(520))
    .force("hit", forceCollide((d: any) => d.w * 0.4))
    .force("x", forceX(0).strength(fresh ? 0.13 : 0.01)).force("y", forceY(0).strength(fresh ? 0.075 : 0.01))
    .stop().tick(fresh ? 300 : 120);
  for (let r = 0; r < 200; r++) {
    let moved = false;
    for (let i = 0; i < ps.length; i++) for (let j = i + 1; j < ps.length; j++) {
      const a = ps[i], b = ps[j];
      if (a.fx !== undefined && b.fx !== undefined) continue;
      const ox = (a.w + b.w) / 2 + 18 - Math.abs(a.x - b.x), oy = (a.h + b.h) / 2 + 16 - Math.abs(a.y - b.y);
      if (ox <= 0 || oy <= 0) continue;
      moved = true;
      const [ka, kb] = a.fx !== undefined ? [0, 1] : b.fx !== undefined ? [1, 0] : [0.5, 0.5];
      if (oy < ox) { const s = a.y < b.y ? -oy : oy; a.y += s * ka; b.y -= s * kb; } else { const s = a.x < b.x ? -ox : ox; a.x += s * ka; b.x -= s * kb; }
    }
    if (!moved) break;
  }
  return Object.fromEntries(ps.map(({ id, x, y, w, h }) => [id, { id, x, y, w, h }]));
}
