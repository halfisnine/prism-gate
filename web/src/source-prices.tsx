import { useEffect, useRef, useState } from 'react';
import { ApiError, get, send } from './api';
import type { Channel, Draft, PricingResult, SourcePrice } from './contracts';
import { QuoteValues } from './reference-pricing';

export type BillingKind = 'token' | 'request' | 'complex' | 'unknown';
export function sourceBilling(price?: SourcePrice | null): BillingKind {
  if (['token', 'request', 'complex', 'unknown'].includes(price?.billing_kind ?? '')) return price!.billing_kind as BillingKind;
  return !price?.error && (price?.billing_type === 'token' || price?.billing_type === 'request') ? price.billing_type : 'unknown';
}
export const billingLabels: Record<BillingKind, string> = { token: '按量', request: '按次', complex: '复杂计费', unknown: '未知' };
export function SourcePriceValue({ price, snapshot, channel, error }: { price?: SourcePrice | null; snapshot?: PricingResult; channel?: Channel; error?: string }) {
  if (price?.error) return <span className="source-price-status" title={price.error}>{price.tiered && <QuoteValues quote={price} tierCacheWriteOptions={price.cache_write_tier_options}/>}<span className="source-price-error">{price.error}</span></span>;
  if (price) return <span title={error ? `刷新失败，显示已有价格：${error}` : snapshot ? `价格获取时间：${snapshot.fetched_at}` : undefined}><QuoteValues quote={price} tierCacheWriteOptions={price.cache_write_tier_options}/>{error && <small className="error"> · 刷新失败</small>}</span>;
  const text = !channel?.pricing_source ? '未配置价格来源' : error ? '价格获取失败' : snapshot ? '来源未提供该模型价格' : '尚未获取价格';
  return <span className="source-price-status" title={error || text}>{text}</span>;
}

type View = { identity: string; snapshots: Record<string, PricingResult>; errors: Record<string, string> };
export function useSourcePrices(channels: Channel[], draft: Draft, credential: string) {
  const identity = JSON.stringify([credential, channels.map(c => [c.id, c.pricing_source])]);
  const [view, setView] = useState<View>({ identity: '', snapshots: {}, errors: {} });
  const [loading, setLoading] = useState(false), sequence = useRef(0);
  const currentIdentity = useRef(identity); currentIdentity.current = identity;
  const snapshots = view.identity === identity ? view.snapshots : {}, errors = view.identity === identity ? view.errors : {};
  async function load(refresh: boolean, onlyMissing = false, ids?: string[]) {
    const task = ++sequence.current, seed = identity;
    setLoading(true);
    // The management API has two shared operation slots. A single source view
    // loads sequentially so that other page operations can still proceed.
    const values: Array<{id: string; result?: PricingResult; error?: string}> = [];
    for (const c of channels.filter(c => c.pricing_source && (!ids || ids.includes(c.id)))) {
      if (task !== sequence.current || seed !== currentIdentity.current) return null;
      try {
        if (onlyMissing && snapshots[c.id]) { values.push({ id: c.id, result: snapshots[c.id] }); continue; }
        const result = refresh && c.pricing_source?.mode === 'remote'
          ? await send<PricingResult>(`channels/${c.id}/pricing-snapshots`, credential, 'POST', { draft_revision: draft.revision }, 35000)
          : await get<PricingResult>(`channels/${c.id}/pricing-snapshots`, credential);
        values.push({ id: c.id, result });
      } catch (e) {
        values.push({ id: c.id, error: e instanceof ApiError && e.status === 404 ? '' : e instanceof Error ? e.message : '读取失败' });
      }
    }
    if (task !== sequence.current || seed !== currentIdentity.current) return null;
    const next: View = { identity: seed, snapshots: { ...snapshots }, errors: { ...errors } };
    for (const v of values) {
      delete next.errors[v.id];
      if (v.result) next.snapshots[v.id] = v.result;
      if (v.error) next.errors[v.id] = v.error;
    }
    setView(next); setLoading(false);
    return { ...next, failed: values.some(v=>!!v.error) };
  }
  useEffect(() => { void load(false); return () => { sequence.current++; }; }, [identity]);
  return { snapshots, errors, loading, reload: () => load(false), refresh: (ids?: string[]) => load(true, false, ids), ensure: (ids?: string[]) => load(true, true, ids) };
}
