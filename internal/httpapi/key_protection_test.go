package httpapi

import (
	"context"
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"testing"
)

func TestKeyProtectionAPIIsImmediateRevisionedAndAudited(t *testing.T) {
	f := entitySetup(t)
	ch := f.channel()
	keys := f.importKey(ch, "single", "protected-api-key")
	id := keys.Items[0].KeyID
	before := f.draft()
	yes, no := true, false
	var state domain.KeyState
	f.call("PATCH", "keys/"+id+"/auto-disable-protection", domain.KeyProtectionWrite{ExpectedRevision: 1, PreventAutoDisable: &yes}, 200, &state)
	if !state.Enabled || !state.PreventAutoDisable || state.Revision != 2 {
		t.Fatal(state)
	}
	f.call("PATCH", "keys/"+id+"/auto-disable-protection", domain.KeyProtectionWrite{ExpectedRevision: 1, PreventAutoDisable: &no}, 409, nil)
	f.call("PATCH", "keys/"+id+"/auto-disable-protection", domain.KeyProtectionWrite{ExpectedRevision: 2}, 422, nil)
	var page domain.KeyPage
	f.call("GET", "keys?channel_id="+ch, nil, 200, &page)
	if !page.Items[0].PreventAutoDisable {
		t.Fatal(page)
	}
	if !reflect.DeepEqual(before, f.draft()) {
		t.Fatal("protection modified business revision")
	}
	var states domain.StateResults
	f.call("POST", "keys/state", domain.StateWrite{Enabled: false, Items: []domain.StateItem{{KeyID: id, ExpectedRevision: 2}}}, 200, &states)
	if states.Items[0].State.Enabled || !states.Items[0].State.PreventAutoDisable {
		t.Fatal(states)
	}
	stored, e := f.repo.ReadState(context.Background(), id)
	if e != nil || stored.Enabled {
		t.Fatal(stored, e)
	}
	var audits domain.AuditPage
	f.call("GET", "audits?action=key.protection", nil, 200, &audits)
	if len(audits.Items) != 1 || audits.Items[0].Details.BeforeProtection == nil || *audits.Items[0].Details.BeforeProtection || audits.Items[0].Details.AfterProtection == nil || !*audits.Items[0].Details.AfterProtection || audits.Items[0].EntityName == "" {
		t.Fatal(audits)
	}
}
