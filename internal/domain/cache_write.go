package domain

// DurationAmounts expands historical unified cache-write prices without
// mutating persisted configuration. New duration quotes keep nil distinct from 0.
func (q QuoteAmounts) DurationAmounts() QuoteAmounts {
	if q.CacheWriteMode == "" && q.CacheWrite1h == nil && q.CacheWrite12h == nil {
		q.CacheWrite1h, q.CacheWrite12h = q.CacheWrite, q.CacheWrite
	}
	q.CacheWriteMode = "duration"
	return q
}

func (p Price) WithDurationCacheWrites() Price {
	q := p.Amounts().DurationAmounts()
	p.CacheWriteMode, p.CacheWrite1h, p.CacheWrite12h = q.CacheWriteMode, q.CacheWrite1h, q.CacheWrite12h
	return p
}
