import { useEffect, useState } from "react";
import { send } from "./api";
import type { Channel, Draft, DiscoveryResult, Protocol } from "./contracts";

const prefix = "prismgate.discovery.v1:";
type Entry = {
  fingerprint: string;
  result?: DiscoveryResult;
  fetchedAt: number;
  attemptedAt: number;
  error: string;
  pending?: Promise<void>;
};
const entries = new Map<string, Entry>();
const listeners = new Set<() => void>();
let generation = 0;
const notify = () => listeners.forEach(fn => fn());
export function clearModelDiscoveryCache() {
  generation++;
  entries.clear();
  ephemeralHashes.clear();
  try {
    for (const key of Object.keys(sessionStorage)) if (key.startsWith(prefix)) sessionStorage.removeItem(key);
  } catch { /* Memory-only operation when browser storage is unavailable. */ }
  notify();
}
// Hash configuration so persisted cache contains neither header values nor credentials.
function identity(channel: Channel, draft: Draft) {
  return JSON.stringify([channel, draft.config.keys.filter(k => k.channel_id === channel.id)]);
}
const ephemeralHashes = new Map<string, string>();
async function fingerprint(value: string) {
  if (!crypto.subtle) {
    // Insecure HTTP origins cannot use WebCrypto; keep cache memory-only across reloads.
    if (!ephemeralHashes.has(value)) ephemeralHashes.set(value, crypto.randomUUID?.() ?? String(Math.random()));
    return ephemeralHashes.get(value)!;
  }
  const bytes = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
  return Array.from(new Uint8Array(bytes), n => n.toString(16).padStart(2, "0")).join("");
}
function entryFor(id: string, hash: string): Entry {
  let entry = entries.get(id);
  if (entry?.fingerprint === hash) return entry;
  entry = {fingerprint: hash, fetchedAt: 0, attemptedAt: 0, error: ""};
  try {
    const saved = JSON.parse(sessionStorage.getItem(prefix + id) || "null");
    if (saved?.fingerprint === hash && Number.isFinite(saved.fetchedAt) && saved.fetchedAt <= Date.now() && Array.isArray(saved.result?.items) && saved.result.items.every((m: {name?: unknown}) => typeof m?.name === "string")) {
      entry.result = saved.result;
      entry.fetchedAt = saved.fetchedAt;
    } else sessionStorage.removeItem(prefix + id);
  } catch { /* Invalid/disabled storage is treated as an empty cache. */ }
  entries.set(id, entry);
  return entry;
}
function fetchModels(channel: Channel, draft: Draft, credential: string, entry: Entry, protocol: Protocol, keyID: string) {
  if (entry.pending) return entry.pending;
  entry.error = "";
  entry.attemptedAt = Date.now();
  const task = (async () => {
    try {
      const result = await send<DiscoveryResult>(`channels/${channel.id}/discover-models`, credential, "POST", {
        draft_revision: draft.revision, protocol, key_id: keyID,
      }, 35000);
      if (entries.get(channel.id) !== entry) return;
      // Protocol is a discovery transport option, not a separate candidate list.
      result.items = Array.from(new Map(result.items.map(m => [m.name, m])).values());
      entry.result = result;
      entry.fetchedAt = Date.now();
      try { sessionStorage.setItem(prefix + channel.id, JSON.stringify({fingerprint: entry.fingerprint, fetchedAt: entry.fetchedAt, result})); } catch { /* Quota exhausted: retain the in-memory cache. */ }
    } catch (e) {
      if (entries.get(channel.id) === entry) entry.error = e instanceof Error ? e.message : "获取失败，可手动填写模型名称。";
    } finally {
      entry.pending = undefined;
      notify();
    }
  })();
  entry.pending = task;
  notify();
  return task;
}
export function useModelDiscovery(channel: Channel | undefined, draft: Draft, credential: string, enabled: boolean) {
  const seed = channel ? identity(channel, draft) : "";
  const [current, setCurrent] = useState<{seed: string; entry: Entry} | null>(null);
  const [, render] = useState(0);
  useEffect(() => {
    const listener = () => render(n => n + 1);
    listeners.add(listener);
    return () => { listeners.delete(listener); };
  }, []);
  const ttl = (draft.config.settings.model_discovery_cache_minutes ?? 20) * 60000;
  useEffect(() => {
    let active = true;
    const epoch = generation;
    if (channel) void fingerprint(seed).then(hash => {
      if (!active || generation !== epoch) return;
      const entry = entryFor(channel.id, hash);
      setCurrent({seed, entry});
      if (enabled && (!entry.result || Date.now() - entry.fetchedAt >= ttl) && (!entry.error || Date.now() - entry.attemptedAt > 20000)) {
        void fetchModels(channel, draft, credential, entry, channel.protocols[0], "");
      }
    });
    return () => { active = false; };
  }, [seed, credential, enabled, ttl]);
  const entry = current?.seed === seed && channel && entries.get(channel.id) === current.entry ? current.entry : undefined;
  async function refresh(protocol = channel?.protocols[0], keyID = "") {
    if (!channel || !protocol) return;
    const epoch = generation;
    const hash = await fingerprint(seed);
    if (generation !== epoch) return;
    const next = entryFor(channel.id, hash);
    setCurrent({seed, entry: next});
    await fetchModels(channel, draft, credential, next, protocol, keyID);
  }
  return {result: entry?.result, busy: !!entry?.pending, error: entry?.error || "", fetchedAt: entry?.fetchedAt, refresh};
}
