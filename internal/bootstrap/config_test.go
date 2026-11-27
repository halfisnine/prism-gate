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
