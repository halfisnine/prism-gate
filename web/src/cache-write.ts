import type { PriceInput, QuoteAmounts, TieredQuote } from './contracts';

// Expand legacy unified quotes in memory only. Missing duration prices on new
// quotes stay absent, including when ordinary cache write has an explicit zero.
export function durationAmounts<T extends QuoteAmounts>(q:T):T {
  return {...q,cache_write_mode:'duration',...(!q.cache_write_mode&&q.cache_write_1h==null&&q.cache_write_12h==null?{cache_write_1h:q.cache_write,cache_write_12h:q.cache_write}:{})};
}
export function durationTiers(q:TieredQuote):TieredQuote {
  const legacy=q.tiers.every(t=>!t.cache_write_mode&&t.cache_write_1h==null&&t.cache_write_12h==null);
  const tiers=q.tiers.map(durationAmounts);
  if(legacy){
    // Old Silvermoon expressions discover variables across every tier. A
    // variable used elsewhere but omitted from this leaf already billed at 0.
    // Materialize that effective price only when explicitly editing a legacy
    // schedule; unused dimensions remain absent, and reads never write it back.
    for(const field of ['cache_read','cache_write','cache_write_1h','cache_write_12h','audio_input','audio_output'] as const){
      if(tiers.some(t=>t[field]!=null))for(const tier of tiers)if(tier[field]==null)tier[field]='0';
    }
  }
  return {...q,tiers};
}
export function durationPrice<T extends PriceInput>(p:T):T {
  return {...p,cache_write_mode:'duration',...(!p.cache_write_mode&&p.cache_write_1h_usd_per_million==null&&p.cache_write_12h_usd_per_million==null?{cache_write_1h_usd_per_million:p.cache_write_usd_per_million,cache_write_12h_usd_per_million:p.cache_write_usd_per_million}:{}),...(p.tiered?{tiered:durationTiers(p.tiered)}:{})};
}
