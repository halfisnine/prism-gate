package httpapi

import (
	"github.com/halfisnine/prism-gate/internal/domain"
	"reflect"
	"testing"
)

func TestDiscoveryCacheSettingsImmediateCompatibilityAndCAS(t *testing.T) {
	f := entitySetup(t)
	before := f.live()
	if before.Config.Settings.ModelDiscoveryCacheMinutes != nil {
		t.Fatal("legacy setting should remain optional")
	}
	for _, value := range []int{0, -1, 1441} {
		settings := before.Config.Settings
		settings.ModelDiscoveryCacheMinutes = &value
		f.call("PATCH", "live/draft", domain.SettingsPatch{DraftRevision: before.Revision, Settings: settings}, 422, nil)
		if !reflect.DeepEqual(before, f.live()) {
			t.Fatal("invalid setting changed live config")
		}
	}
	pending := f.draft()
	pendingSettings := pending.Config.Settings
	pendingSettings.Timeouts.Total++
	f.call("PATCH", "draft", domain.SettingsPatch{DraftRevision: pending.Revision, Settings: pendingSettings}, 200, nil)
	pending = f.draft()
	for _, value := range []int{1, 20, 1440} {
		old := f.live()
		settings := old.Config.Settings
		settings.ModelDiscoveryCacheMinutes = &value
		req := domain.SettingsPatch{DraftRevision: old.Revision, Settings: settings}
		f.call("PATCH", "live/draft", req, 200, nil)
		current := f.live()
		if current.Config.Settings.ModelDiscoveryCacheMinutes == nil || *current.Config.Settings.ModelDiscoveryCacheMinutes != value {
			t.Fatal("setting did not persist", current)
		}
		f.call("PATCH", "live/draft", req, 409, nil)
	}
	if retained := f.draft(); !reflect.DeepEqual(pending.Config, retained.Config) || pending.BaseVersionID != retained.BaseVersionID {
		t.Fatal("pending legacy draft changed")
	}
	old := f.live()
	settings := old.Config.Settings
	settings.ModelDiscoveryCacheMinutes = nil
	f.call("PATCH", "live/draft", domain.SettingsPatch{DraftRevision: old.Revision, Settings: settings}, 200, nil)
	if f.live().Config.Settings.ModelDiscoveryCacheMinutes != nil {
		t.Fatal("optional setting must round trip for old clients")
	}
}
