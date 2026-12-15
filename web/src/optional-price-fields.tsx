import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import type { QuoteAmounts, TieredQuote } from './contracts';
import { durationAmounts, durationTiers } from './cache-write';

export const priceFields = ['input', 'output', 'cache_read', 'cache_write', 'cache_write_1h', 'cache_write_12h', 'audio_input', 'audio_output'] as const;
export type PriceField = typeof priceFields[number];
export const priceFieldNames = {input:'输入', output:'输出', cache_read:'缓存读', cache_write:'缓存写·普通', cache_write_1h:'缓存写·1小时', cache_write_12h:'缓存写·12小时', audio_input:'音频输入', audio_output:'音频输出'};
export type VisibilityQuote = QuoteAmounts & { tiered?: TieredQuote | null };
export const PriceVisibilityContext = createContext<readonly VisibilityQuote[]>([]);

// Explicit zero and an unfinished manual input both count as present. Expand
// legacy unified prices exactly as the editor does; never change stored data.
export function populatedPriceFields(quotes: readonly VisibilityQuote[]): PriceField[] {
  const amounts = quotes.flatMap<QuoteAmounts>(q => q.tiered ? durationTiers(q.tiered).tiers : [durationAmounts(q)]);
  return priceFields.filter(f => amounts.some(q => q[f] != null));
}
export function usePriceFields(values: readonly VisibilityQuote[], related: readonly VisibilityQuote[] = []) {
  const context = useContext(PriceVisibilityContext);
  const present = populatedPriceFields(values);
  const signature = present.join(',');
  const [revealed, setRevealed] = useState<PriceField[]>(present);
  // Keep a field in place after clearing it or switching it off during editing.
  useEffect(() => { setRevealed(old => present.every(f => old.includes(f)) ? old : [...new Set([...old, ...present])]); }, [signature]);
  const available = new Set([...present, ...revealed, ...populatedPriceFields([...context, ...related])]);
  const fields = priceFields.filter(f => f === 'input' || f === 'output' || available.has(f));
  return {fields, reveal: (field: PriceField) => setRevealed(old => old.includes(field) ? old : [...old, field])};
}
export function AddPriceField({fields, onAdd, disabled=false}: {fields: readonly PriceField[]; onAdd: (field: PriceField) => void; disabled?: boolean}) {
  const hidden = priceFields.filter(f => !fields.includes(f));
  if (!hidden.length) return null;
  return <label className="add-price-field"><select aria-label="添加报价项" value="" disabled={disabled} onChange={e => {if (e.target.value) onAdd(e.target.value as PriceField);}}>
    <option value="" disabled>＋ 添加报价项</option>
    {hidden.map(f => <option key={f} value={f}>{priceFieldNames[f]}</option>)}
  </select></label>;
}
export function PriceFieldVisibility({value, children}: {value: VisibilityQuote; children: (visibility: ReturnType<typeof usePriceFields>) => ReactNode}) {
  const visibility = usePriceFields([value]);
  return children(visibility);
}
