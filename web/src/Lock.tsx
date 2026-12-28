import { Button, Field, Input } from "hosanna-ui";
import { useState } from "react";
import { api } from "./api";
import { type Vault } from "./data";
import * as I from "./icons";
import { go } from "./route";
import { load, set, useStore } from "./store";

/** Choosing, changing and typing the master password. It goes to the home lab and is never kept on this device. */
export function LockPage() {
  const v = useStore((s) => s.vault);
  const [mode, setMode] = useState<"" | "change">("");
  const [old, setOld] = useState(""), [one, setOne] = useState(""), [two, setTwo] = useState("");
  const [problem, setProblem] = useState(""), [busy, setBusy] = useState(false), [show, setShow] = useState(false);
  const first = !v.password, change = mode === "change";
  const type = show ? "text" : "password";
  const done = (n: Vault) => { set({ vault: n }); setOld(""); setOne(""); setTwo(""); setMode(""); void load(); };
  const send = async (path: string, body: object, then?: () => void, how: "POST" | "DELETE" = "POST") => {
    setBusy(true); setProblem("");
    try { done(await api<Vault>(how, `vault/${path}`, body, 120000)); then?.(); } catch (e) { setProblem((e as Error).message); }
    setBusy(false);
  };
  const eye = <button type="button" className="nx-act" onClick={() => setShow(!show)}>{show ? "Hide" : "Show"}</button>;

  if (!first && v.open && !change) {
    return (
      <main className="nx-page nx-locked">
        <I.Unlock size={34} /><h1>Open</h1>
        <p>Your likes, history, files and chats are open for you, here and on your other devices. Lock it and they can't be read until the password is typed again.</p>
        <div className="nx-map__do"><Button variant="primary" startIcon={<I.Lock size={17} />} loading={busy} onClick={() => void send("lock", {})}>Lock now</Button><Button variant="secondary" onClick={() => { setMode("change"); setProblem(""); }}>Change the password</Button></div>
        {problem && <p className="nx-wrong" role="alert"><i />{problem}</p>}
        <section className="nx-lock__board">
          <h2>The board</h2>
          <p className="nx-state"><i data-on={(v.board && v.here) || undefined} />{v.board ? (v.here ? "Set up and plugged in" : "Set up, not plugged in") : v.here ? "Plugged in, not set up" : "Not plugged in"}</p>
          <p>{v.board ? "Pull it out of the home lab and everything locks within a few seconds. Plug it in and everything opens again." : "Once it's set up, everything is open while the board is plugged into the home lab, and locks when it's pulled out."}</p>
          {v.board ? <Button variant="secondary" size="sm" loading={busy} onClick={() => void send("board", {}, undefined, "DELETE")}>Stop using it</Button>
            : <Button variant="secondary" size="sm" loading={busy} disabled={!v.here} onClick={() => void send("board", {})}>Set it up</Button>}
        </section>
      </main>
    );
  }
  if (first || change) {
    const short = one.length > 0 && one.length < 8, differ = two.length > 0 && one !== two;
    return (
      <main className="nx-page nx-locked">
        <I.Lock size={34} /><h1>{first ? "Choose your master password" : "Change the master password"}</h1>
        <p>{first ? "It locks your likes, history, notes, files and chats on the home lab. It opens everything by itself, even without the board, so it's also your way back in." : "Everything stays as it is, only the key changes."}</p>
        <form onSubmit={(e) => { e.preventDefault(); if (one === two && one.length >= 8) void send("password", { Password: old, Next: one }, () => go(first ? "/" : "/lock")); }}>
          <input type="text" name="username" autoComplete="username" value="nexus" readOnly hidden />
          {change && <Field label="Password now"><Input type={type} autoComplete="current-password" value={old} onChange={(e) => setOld(e.target.value)} /></Field>}
          <Field label={change ? "New password" : "Password"} error={short ? "At least 8 characters" : undefined}><Input type={type} autoFocus autoComplete="new-password" value={one} onChange={(e) => setOne(e.target.value)} endSlot={eye} /></Field>
          <Field label="Once more" error={differ ? "These two aren't the same" : undefined}><Input type={type} autoComplete="new-password" value={two} onChange={(e) => setTwo(e.target.value)} /></Field>
          {problem && <p className="nx-wrong" role="alert"><i />{problem}</p>}
          <p className="nx-quiet">Nobody can reset it, not even the hub. Forget it with no board set up, and what's locked is lost.</p>
          <div className="nx-map__do"><Button variant="primary" type="submit" loading={busy} disabled={one.length < 8 || one !== two || (change && !old)}>{first ? "Lock it with this" : "Change it"}</Button><Button variant="ghost" type="button" onClick={() => (first ? go("/") : setMode(""))}>{first ? "Later" : "Cancel"}</Button></div>
        </form>
      </main>
    );
  }
  return (
    <main className="nx-page nx-locked">
      <I.Lock size={34} /><h1>Locked</h1>
      <p>Type your master password{v.board && !v.here ? ", or plug the board into the home lab and it opens by itself" : ""}.</p>
      <form onSubmit={(e) => { e.preventDefault(); void send("unlock", { Password: old }, () => (history.length > 1 ? history.back() : go("/"))); }}>
        <input type="text" name="username" autoComplete="username" value="nexus" readOnly hidden />
        <Field label="Master password"><Input type={type} autoFocus autoComplete="current-password" value={old} onChange={(e) => setOld(e.target.value)} endSlot={eye} /></Field>
        {problem && <p className="nx-wrong" role="alert"><i />{problem}</p>}
        <div className="nx-map__do"><Button variant="primary" type="submit" loading={busy} disabled={!old}>Unlock</Button>{v.board && v.here && <Button variant="secondary" type="button" loading={busy} onClick={() => void send("board/open", {}, () => (history.length > 1 ? history.back() : go("/")))}>Open with the board</Button>}</div>
      </form>
    </main>
  );
}
