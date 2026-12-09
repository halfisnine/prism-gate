package bootstrap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGeneratedConfigIsPrivateValidAndNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := Generate(path); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(c.Storage.DataDir) || c.Storage.Driver != "sqlite" {
		t.Fatal("relative data directory not resolved")
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatal("configuration is not private")
	}
	before, _ := os.ReadFile(path)
	if err := Generate(path); err == nil {
		t.Fatal("overwrote existing credentials")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("configuration changed")
	}
	c.Auth.AdminKey = c.Auth.UpstreamKeys[0].Value
	if err := c.Validate(); err == nil {
		t.Fatal("duplicate credentials accepted")
	}
}

func TestInvalidConfigurationDoesNotEchoSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := Generate(path); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(path)
	for _, suffix := range []string{"\nunknown_field: secret-value-not-for-output\n", "\n---\nfoo: bar\n"} {
		if err := os.WriteFile(path, append(append([]byte{}, original...), []byte(suffix)...), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := Load(path)
		if err == nil {
			t.Fatal("invalid configuration accepted")
		}
		if strings.Contains(err.Error(), "secret-value-not-for-output") {
			t.Fatal("configuration value leaked")
		}
	}
}

func TestAdminAndUpstreamCredentialLengthBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := Generate(path); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name     string
		admin    string
		upstream string
		valid    bool
	}{
		{name: "six byte admin", admin: strings.Repeat("a", 6), valid: true},
		{name: "short admin", admin: strings.Repeat("a", 5)},
		{name: "maximum admin", admin: strings.Repeat("a", 512), valid: true},
		{name: "oversized admin", admin: strings.Repeat("a", 513)},
		{name: "admin whitespace", admin: "abc de"},
		{name: "admin placeholder", admin: "REPLACE_WITH_ADMIN_KEY"},
		{name: "short upstream", admin: strings.Repeat("a", 6), upstream: strings.Repeat("b", 31)},
		{name: "minimum upstream", admin: strings.Repeat("a", 6), upstream: strings.Repeat("b", 32), valid: true},
		{name: "oversized upstream", upstream: strings.Repeat("b", 513)},
	} {
		t.Run(test.name, func(t *testing.T) {
			next := c
			next.Auth.UpstreamKeys = append([]UpstreamKey(nil), c.Auth.UpstreamKeys...)
			if test.admin != "" {
				next.Auth.AdminKey = test.admin
			}
			if test.upstream != "" {
				next.Auth.UpstreamKeys[0].Value = test.upstream
			}
			err := next.Validate()
			if (err == nil) != test.valid {
				t.Fatalf("valid=%v, error=%v", test.valid, err)
			}
		})
	}
}

func TestSSELimitsAreConfiguredAndBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := Generate(path); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Limits.SSEFirstBytes != 64<<10 || c.Limits.SSEEventBytes != 1<<20 {
		t.Fatal(c.Limits)
	}
	for _, limits := range [][2]int64{{0, 1 << 20}, {65536, 32768}, {65536, (1 << 20) + 1}} {
		next := c
		next.Limits.SSEFirstBytes, next.Limits.SSEEventBytes = limits[0], limits[1]
		if next.Validate() == nil {
			t.Fatal("invalid SSE bounds accepted", limits)
		}
	}
	c.Limits.SSEFirstBytes = 32 << 10
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestResponsesRetentionAndCapacityDefaults(t *testing.T) {
	c := Defaults()
	if c.Responses.Retention != 24*time.Hour || c.Responses.Capacity != 50000 {
		t.Fatal(c.Responses)
	}
}
