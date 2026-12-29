import { Button, EmptyState, Tab, TabList, Tabs } from "hosanna-ui";
import { useEffect, useState } from "react";
import { read } from "./api";
import { byId, guest, learnLabels, topics } from "./data";
import { Ghosts } from "./Home";
import { useEnd, useList } from "./list";
import type { MapPart } from "./Map";
import { Card } from "./Card";
import { decide, toggle, useStore } from "./store";

export function TopicPage({ id }: { id: string }) {
  const t = topics.find((x) => x.id === id);
  const [sort, setSort] = useState("best");
  const followed = useStore((s) => s.followed.includes(id));
  const muted = useStore((s) => s.muted.includes(id));
  const kept = useStore((s) => s.kept[id]);
  const list = useList(t ? `items?topic=${id}&sort=${sort}` : null);
  const end = useEnd(list.load);
  const [near, setNear] = useState<{ to: string; name: string; how: string }[]>([]);
  useEffect(() => {
    if (!t?.node) return;
    read<MapPart>(`map/${t.node}?n=10`).then((m) => {
      const name = Object.fromEntries(m.nodes.map((n) => [n.id, n.label])); learnLabels(name);
      const ways = new Map<string, string[]>();
      for (const l of m.links) if (l.a === t.node || l.b === t.node) { const to = l.a === t.node ? l.b : l.a; ways.set(to, [...new Set([...(ways.get(to) ?? []), l.how])]); }
      setNear([...ways].map(([to, how]) => ({ to, how: how.join(", "), name: name[to] })));
    }).catch(() => {});
  }, [t?.node]);
  if (!t) return <main className="nx-page"><EmptyState title="No such topic" description="It may have been let go." action={{ label: "Back to home", onClick: () => { location.hash = "/"; } }} /></main>;
  return (
    <main className="nx-topic">
      <header className="nx-topic__head">
        <img src={t.img} alt="" />
        <div><h1>{t.name}</h1><p>{t.about}</p></div>
        {!guest && <div className="nx-topic__acts">
          {t.trial && !kept ? (
            <><Button variant="primary" onClick={() => decide(id, "keep")}>Keep</Button><Button variant="secondary" onClick={() => decide(id, "later")}>Not now</Button></>
          ) : (
            <><Button variant={followed ? "secondary" : "primary"} onClick={() => toggle("followed", id)}>{followed ? "Following" : "Follow"}</Button><Button variant="ghost" aria-pressed={muted} onClick={() => toggle("muted", id)}>{muted ? "Muted" : "Mute"}</Button></>
          )}
        </div>}
      </header>
      {t.trial && <p className="nx-tag nx-tag--wide" data-slot="new"><i /><b>On trial</b><span>{kept === "keep" ? "Kept for a week, then it's up to what you open." : kept === "later" ? "Resting for 30 days." : t.trial}</span></p>}
      <div className="nx-topic__cols">
        <div>
          <Tabs value={sort} onValueChange={setSort}><TabList aria-label="Sort"><Tab value="best">Best</Tab><Tab value="new">New</Tab><Tab value="top">Top</Tab></TabList></Tabs>
          <div className="nx-wall"><div className="nx-cards">{list.ids.map((i) => <Card key={i} item={byId[i]} />)}{list.loading && <Ghosts n={list.ids.length ? 2 : 4} />}</div>
          {list.more ? <div ref={end} /> : !list.loading && !list.ids.length && <p className="nx-quiet nx-pad">{list.problem || "Nothing from it yet. It is asked every few hours."}</p>}</div>
        </div>
        <aside>
          {near.length > 0 && <section><h2>Leads to</h2>
            {near.map((l) => <a key={l.to} href={`#/map/${l.to}`} className="nx-lead"><b>{l.name}</b><span>{l.how}</span></a>)}
            <a className="nx-link" href={`#/map/${t.node}`}>See it on the map</a></section>}
          <section><h2>Comes from</h2><ul>{t.sources.map((s) => <li key={s}>{s}</li>)}</ul></section>
        </aside>
      </div>
    </main>
  );
}
