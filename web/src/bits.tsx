import { IconButton, Menu, MenuItem, MenuSeparator, useToast } from "hosanna-ui";
import { type ReactNode } from "react";
import { type Item, ago, byId, guest, kindName, pageOf, short, topicOf } from "./data";
import * as I from "./icons";
import { go } from "./route";
import { quiet } from "./lib";
import { get, play, set, toggle, useStore, vote } from "./store";

/** Has no picture that moves: radio, podcasts and your own songs. */
export const isSound = (i: Item) => i.kind === "radio" || i.kind === "podcast" || (i.kind === "song" && !i.yt);
/** A video that comes in pieces from another site only plays when the page asks for it openly. */
export const openly = (i: Item) => (i.src?.includes(".m3u8") ? "anonymous" as const : undefined);
/** A post that is all text, as on Mastodon: its title is only its first line. On Reddit the title is written apart. */
export const isSaid = (i: Item) => i.kind === "post" && !!i.text && i.net !== "Reddit" && i.net !== "Lemmy";
export const playable = (i: Item) => !!(i.yt || i.src) && i.kind !== "program" && i.kind !== "picture";
export function open(i: Item) { if (playable(i)) play(i.id); go(pageOf(i)); }

export function useVote(id: string) {
  const v = useStore((s) => s.votes[id]);
  const { toast } = useToast();
  const cast = (to: "up" | "down") => {
    const before = get().votes[id];
    if (before === to) return vote(id, undefined);
    vote(id, to);
    const t = topicOf(byId[id].topic).name;
    toast({
      title: to === "up" ? "Liked" : "Skipped",
      description: byId[id].kind === "song" ? (to === "up" ? "It comes back now and then, and songs like it come up more." : "It won't come back, and songs like it come up less.")
        : to === "up" ? `A little more ${t} from now on.` : `A little less ${t} from now on.`,
      action: { label: "Undo", onClick: () => vote(id, before) }, duration: 5000,
    });
  };
  return [v, cast] as const;
}

export function Votes({ item, column }: { item: Item; column?: boolean }) {
  const [v, cast] = useVote(item.id);
  if (guest) return item.likes ? <span className="nx-act nx-act--still" title="Likes where it came from"><I.Up size={19} /><span>{short(item.likes)}</span></span> : null;
  return (
    <div className="nx-votes" data-column={column || undefined} data-vote={v}>
      <button type="button" aria-label="Like" aria-pressed={v === "up"} onClick={() => cast("up")}><I.Up size={20} filled={v === "up"} /></button>
      {item.likes ? <span title="Likes where it came from">{short(item.likes + (v === "up" ? 1 : 0))}</span> : null}
      <button type="button" aria-label="Skip" aria-pressed={v === "down"} onClick={() => cast("down")}><I.Down size={20} filled={v === "down"} /></button>
    </div>
  );
}

export function SaveButton({ item, text }: { item: Item; text?: boolean }) {
  const saved = useStore((s) => s.saved.includes(item.id));
  const { toast } = useToast();
  const flip = () => {
    toggle("saved", item.id);
    if (!saved) toast({ title: "Saved", description: "Saved things stay until you remove them.", action: { label: "Undo", onClick: () => toggle("saved", item.id) } });
  };
  if (guest) return null;
  return (
    <button type="button" className="nx-act" aria-pressed={saved} aria-label={saved ? "Saved" : "Save"} onClick={flip}>
      <I.Bookmark size={20} filled={saved} />{text && <span>{saved ? "Saved" : "Save"}</span>}
    </button>
  );
}

/** Puts a song in a playlist. */
export function ListButton({ item }: { item: Item }) {
  if (guest || item.kind !== "song") return null;
  return <button type="button" className="nx-act" aria-label="Add to a playlist" onClick={() => set({ listing: item.id })}><I.List size={20} /></button>;
}

export function MoreMenu({ item }: { item: Item }) {
  const { toast } = useToast();
  const t = topicOf(item.topic);
  const own = item.lib;
  return (
    <Menu label="More" align="end" trigger={<IconButton size="sm" variant="ghost" label="More" tooltip={false} icon={<I.More size={20} />} />}>
      {item.path.length > 0 && <MenuItem icon={<I.MapIcon size={18} />} onSelect={() => go(`/map/${item.path[item.path.length - 1]}`)}>Show on the map</MenuItem>}
      {own ? (
        <>
          <MenuItem icon={<I.Library size={18} />} onSelect={() => go(`/work/${own.work}`)}>Show in the library</MenuItem>
          <MenuSeparator />
          <MenuItem icon={<I.Minus size={18} />} onSelect={() => { void quiet(own.work, true); toast({ title: "Kept out of the feed", description: "It stays in your library.", action: { label: "Undo", onClick: () => void quiet(own.work, false) } }); }}>Keep out of the feed</MenuItem>
        </>
      ) : <><MenuItem icon={<I.Out size={18} />} onSelect={() => window.open(item.url, "_blank", "noreferrer")}>Open on {item.site}</MenuItem>{!guest && <MenuSeparator />}</>}
      {!own && !guest && <MenuItem icon={<I.Minus size={18} />} onSelect={() => { toggle("muted", t.id); toast({ title: `${t.name} muted`, description: "Nothing from it until you turn it back on.", action: { label: "Undo", onClick: () => toggle("muted", t.id) } }); }}>Mute {t.name}</MenuItem>}
    </Menu>
  );
}

/** Says why a card is here. Liked things need no label. */
export function Tag({ item }: { item: Item }) {
  if (item.aim) return <p className="nx-tag" data-slot="aim"><i /><b>For your goal</b><span>{item.aim.help || item.aim.what}</span></p>;
  if (item.note) return <p className="nx-tag"><i /><b>{item.note}</b></p>;
  if (item.fresh === "maker") return <p className="nx-tag" data-slot="new"><i /><b>New here</b><span>{item.why.startsWith("You like") ? item.why.replace(/\.$/, "") : `first time under ${topicOf(item.topic).name}`}</span></p>;
  if (item.slot === "like") return null;
  const word = item.slot === "surprise" ? "Surprise" : item.fresh === "kind" ? "New kind" : "New topic";
  return (
    <p className="nx-tag" data-slot={item.slot}>
      <i /><b>{word}</b>{item.because && <span>{item.slot === "surprise" ? `because you like ${item.because}` : item.because}</span>}
    </p>
  );
}

export function Meta({ item, topic }: { item: Item; topic?: boolean }) {
  const bits: ReactNode[] = [<span key="by">{item.by}</span>];
  if (topic && !item.lib) bits.unshift(<a key="t" href={`#/t/${item.topic}`} className="nx-link">{topicOf(item.topic).name}</a>);
  if (item.views) bits.push(<span key="v">{short(item.views)} {item.kind === "song" ? "plays" : "views"}</span>);
  if (item.date) bits.push(<span key="d">{ago(item.date)}</span>);
  if (item.net) bits.splice(1, 0, <span key="n">{item.net}</span>);
  if (!item.views && item.kind !== "post" && item.kind !== "article") bits.push(<span key="k">{kindName[item.kind]}</span>);
  return <p className="nx-meta">{bits}</p>;
}

export const Len = ({ item }: { item: Item }) =>
  item.kind === "radio" ? <span className="nx-len"><i />Live</span> : item.kind === "program" ? <span className="nx-len">Runs here</span> : item.len && item.kind !== "article" ? <span className="nx-len">{item.kind === "song" && <I.Note size={13} />}{item.len}</span> : null;

export const Mark = ({ topic }: { topic: string }) => {
  const t = topicOf(topic);
  if (topic === "library") return <a href="#/library" className="nx-mark nx-mark--own" aria-label="My library"><I.Library size={20} /></a>;
  return <a href={`#/t/${topic}`} className="nx-mark" aria-label={t.name} title={t.name}><img src={t.img} alt="" loading="lazy" /></a>;
};
