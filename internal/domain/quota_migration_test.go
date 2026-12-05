package domain

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestQuotaMigrationAndExplicitEmpty(t *testing.T) {
	old := EmptyConfig()
	old.SchemaVersion = 5
	custom := []QuotaRule{}
	for i := 0; i < 16; i++ {
		custom = append(custom, QuotaRule{ID: fmt.Sprintf("custom_%d", i), Enabled: true, Message: "Account funds exhausted", Reason: "balance"})
	}
	custom[0].ID = "preset_wallet"
	old.Channels = []Channel{{ID: "a", Adapter: NewAPI, QuotaRules: custom}, {ID: "b", Adapter: Sub2API}}
	raw, _ := json.Marshal(old)
	migrated, err := DecodeConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if migrated.SchemaVersion != 7 || len(migrated.Channels[0].QuotaRules) != 23 || len(migrated.Channels[1].QuotaRules) != 0 {
		t.Fatal(migrated)
	}
	if _, err = CompileQuotaRules(migrated.Channels[0].QuotaRules); err != nil {
		t.Fatal(err)
	}
	if migrated.Channels[0].QuotaRules[5].ID != "preset_wallet_2" || migrated.Channels[0].QuotaRules[7].ID != "preset_wallet" {
		t.Fatal("collision/order")
	}
	migrated.Channels[0].QuotaRules = []QuotaRule{}
	for i := 0; i < 2; i++ {
		raw, _ = json.Marshal(migrated)
		migrated, err = DecodeConfig(raw)
		if err != nil || len(migrated.Channels[0].QuotaRules) != 0 {
			t.Fatal("defaults resurrected", err)
		}
	}
	// Reading an old version for rollback produces defaults without mutating history.
	oldRaw, _ := json.Marshal(old)
	if string(oldRaw) == string(raw) {
		t.Fatal("test invalid")
	}
	restored, err := DecodeConfig(oldRaw)
	if err != nil || len(restored.Channels[0].QuotaRules) != 23 {
		t.Fatal(err)
	}
}
func TestQuotaNewChannelAndOmittedEdit(t *testing.T) {
	in := ChannelInput{Name: "new", Adapter: NewAPI}
	ch := Channel{}
	in.Apply(&ch)
	if len(ch.QuotaRules) != 7 {
		t.Fatal("new defaults")
	}
	ch.QuotaRules[0].Enabled = false
	in.Apply(&ch)
	if ch.QuotaRules[0].Enabled {
		t.Fatal("omission resets edit")
	}
	in.QuotaRules = []QuotaRule{}
	in.Apply(&ch)
	if len(ch.QuotaRules) != 0 {
		t.Fatal("empty not applied")
	}
}

func TestQuotaWriteOmittedVersusEmptyJSON(t *testing.T) {
	omitted, err := json.Marshal(ChannelInput{})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := json.Marshal(ChannelInput{QuotaRules: []QuotaRule{}})
	if err != nil {
		t.Fatal(err)
	}
	var a, b map[string]json.RawMessage
	json.Unmarshal(omitted, &a)
	json.Unmarshal(empty, &b)
	if _, ok := a["quota_rules"]; ok {
		t.Fatal("nil must be omitted")
	}
	if string(b["quota_rules"]) != "[]" {
		t.Fatal("explicit empty must survive encoding")
	}
}
