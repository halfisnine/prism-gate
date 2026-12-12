package domain

import "testing"

func TestPricingReviewCannotBeClearedByRestoringMarker(t *testing.T) {
	m := Model{ID: "m", ChannelID: "ch", Routes: []TargetRoute{{ID: "t", DownstreamName: "native"}}, ReferencePricing: &ReferencePricing{}, RepricingRequired: true}
	before := BusinessConfig{Models: []Model{m}}
	after := BusinessConfig{Models: []Model{m}}
	after.Models[0].RepricingRequired = false
	ReconcilePricingReview(&before, &after)
	if !after.Models[0].RepricingRequired {
		t.Fatal("restored boolean cleared pending review")
	}
	after.Models[0].RepricingRequired = false
	after.Models[0].PricingReviewedMapping = m.ReferenceMappingFingerprint()
	ReconcilePricingReview(&before, &after)
	if after.Models[0].RepricingRequired || after.Models[0].PricingReviewedMapping != "" {
		t.Fatal("validated current review not consumed")
	}
	after.Models[0].Routes = []TargetRoute{{ID: "t2", DownstreamName: "other"}}
	after.Models[0].PricingReviewedMapping = m.ReferenceMappingFingerprint()
	ReconcilePricingReview(&before, &after)
	if !after.Models[0].RepricingRequired {
		t.Fatal("late review cleared changed mapping")
	}
}
