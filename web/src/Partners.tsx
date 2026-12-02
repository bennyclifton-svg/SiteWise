// The organisations outside the host's that hold a record on this project,
// and the level each reads at. A party sees only what is addressed or
// copied to it. A partner at the register level sees every item and
// response except those kept within the host's side; at the whole-project
// level, every item and response. Only an owner of the organisation sets a
// level. Nobody here is ever a member of the host's organisation.

import { useCallback, useEffect, useState } from "react";
import { ApiError, request } from "./api";

interface Partner { org_id: string; name: string; level: "party" | "register" | "project" }

const LEVELS: [Partner["level"], string][] = [["party", "Party: only what is addressed to them"], ["register", "Partner, register: every item and response"], ["project", "Partner, whole project"]];

export function PartnersForm({ projectId, onClose }: { projectId: string; onClose: () => void }) {
  const [partners, setPartners] = useState<Partner[] | null>(null);
  const [email, setEmail] = useState("");
  const [level, setLevel] = useState<Partner["level"]>("register");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const load = useCallback(() => {
    request<{ partners: Partner[] }>("GET", `/projects/${projectId}/partners`).then(v => setPartners(v.partners)).catch(() => setNote("The list could not be read. Try again."));
  }, [projectId]);
  useEffect(load, [load]);
  const set = (address: string, to: Partner["level"]) => {
    setBusy(true); setNote("");
    void request<Partner>("PUT", `/projects/${projectId}/partners`, { email: address, level: to })
      .then(p => { setNote(`${p.name} is now ${to === "party" ? "a party" : to === "register" ? "a partner at the register level" : "a whole-project partner"}.`); setEmail(""); load(); })
      .catch(e => setNote(e instanceof ApiError && e.status === 403 ? "Only an owner of the organisation sets a partner's level." : e instanceof ApiError && e.message ? e.message : "Not saved. Try again."))
      .finally(() => setBusy(false));
  };
  return <form className="register-days register-terms" onSubmit={e => { e.preventDefault(); if (email.trim()) set(email.trim(), level); }}>
    <p className="register-muted">Organisations outside yours that hold a record on this project. A party is added when you lodge an item with them and they sign in from its email.</p>
    {partners === null ? <p role="status">Reading…</p> : partners.length === 0 ? <p>No outside organisation is on this project yet.</p>
      : <ul className="register-addressees">{partners.map(p => <li key={p.org_id}><strong>{p.name}</strong> · {LEVELS.find(l => l[0] === p.level)?.[1] ?? p.level}</li>)}</ul>}
    <label>Set the level of <input value={email} maxLength={320} placeholder="An email address of a person there" aria-label="A person at the organisation" onChange={e => setEmail(e.target.value)} /></label>
    <label>to <select value={level} aria-label="Level" onChange={e => setLevel(e.target.value as Partner["level"])}>{LEVELS.map(([id, words]) => <option key={id} value={id}>{words}</option>)}</select></label>
    <p className="register-muted">A whole-project partner reads every item and response here. The Cost Plan, Procurement, Program and Report stay yours alone.</p>
    <p><button className="btn btn-small" disabled={busy || !email.trim()}>Set</button> <button type="button" className="cell-link" onClick={onClose}>Close</button></p>
    {note && <p role="status">{note}</p>}
  </form>;
}
