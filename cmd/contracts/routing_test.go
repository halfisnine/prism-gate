package main

import (
	"encoding/json"
	"testing"
)

func TestNormalizedModelRequiresPolicyButWritesAllowOmission(t *testing.T) {
	var doc struct {
		Defs map[string]struct {
			Required []string `json:"required"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(generated()["docs/business.schema.json"], &doc); err != nil {
		t.Fatal(err)
	}
	contains := func(v []string, s string) bool {
		for _, x := range v {
			if x == s {
				return true
			}
		}
		return false
	}
	if !contains(doc.Defs["Model"].Required, "routing_policy") {
		t.Fatal("normalized Model omitted required routing_policy")
	}
	if contains(doc.Defs["ModelWrite"].Required, "routing_policy") {
		t.Fatal("legacy model writes cannot omit routing_policy")
	}
}
