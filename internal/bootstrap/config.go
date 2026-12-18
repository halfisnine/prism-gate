package bootstrap

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

type UpstreamKey struct {
	ID    string `yaml:"id"`
	Value string `yaml:"value"`
}

type Config struct {
	Cluster struct {
		ID         string `yaml:"id"`
		InstanceID string `yaml:"instance_id"`
		AuthEpoch  int64  `yaml:"auth_epoch"`
	} `yaml:"cluster"`

	Responses struct {
		Retention time.Duration `yaml:"retention"`
		Capacity  int           `yaml:"capacity"`
	} `yaml:"responses"`
	Server struct {
		Listen string `yaml:"listen"`
	} `yaml:"server"`
	Auth struct {
		UpstreamKeys []UpstreamKey `yaml:"upstream_keys"`
		AdminKey     string        `yaml:"admin_key"`
	} `yaml:"auth"`
	Storage struct {
		Driver  string `yaml:"driver"`
		DataDir string `yaml:"data_dir"`
		DSNFile string `yaml:"dsn_file,omitempty"`
	} `yaml:"storage"`
	Limits struct {
		SSEFirstBytes          int64         `yaml:"sse_first_bytes"`
		SSEEventBytes          int64         `yaml:"sse_event_bytes"`
		InferenceConcurrency   int           `yaml:"inference_concurrency"`
		AdmissionQueue         int           `yaml:"admission_queue"`
		AdmissionWait          time.Duration `yaml:"admission_wait"`
		RequestBodyBytes       int64         `yaml:"request_body_bytes"`
		ResponseBodyBytes      int64         `yaml:"response_body_bytes"`
		MaxRequestDuration     time.Duration `yaml:"max_request_duration"`
		ParseMemoryBytes       int64         `yaml:"parse_memory_bytes"`
		TemporaryBytes         int64         `yaml:"temporary_bytes"`
		SnapshotBytes          int64         `yaml:"snapshot_bytes"`
		DiagnosticSummaryBytes int64         `yaml:"diagnostic_summary_bytes"`
		DiagnosticBodyBytes    int64         `yaml:"diagnostic_body_bytes"`
		LogsDatabaseBytes      int64         `yaml:"logs_database_bytes"`
	} `yaml:"limits"`
	Shutdown struct {
		DrainTimeout    time.Duration `yaml:"drain_timeout"`
		LogFlushTimeout time.Duration `yaml:"log_flush_timeout"`
	} `yaml:"shutdown"`
}

func Defaults() Config {
	var c Config
	c.Cluster.AuthEpoch = 1
	c.Responses.Retention = 24 * time.Hour
	c.Responses.Capacity = 50000
	c.Server.Listen = ":8080"
	c.Storage.Driver = "sqlite"
	c.Storage.DataDir = "data"
	c.Limits.SSEFirstBytes = 64 << 10
	c.Limits.SSEEventBytes = 1 << 20
	c.Limits.InferenceConcurrency = 16
	c.Limits.AdmissionQueue = 8
	c.Limits.AdmissionWait = 2 * time.Second
	c.Limits.RequestBodyBytes = 8 << 20
	c.Limits.ResponseBodyBytes = 8 << 20
	c.Limits.MaxRequestDuration = time.Hour
	c.Limits.ParseMemoryBytes = 32 << 20
	c.Limits.TemporaryBytes = 128 << 20
	c.Limits.SnapshotBytes = 16 << 20
	c.Limits.LogsDatabaseBytes = 512 << 20
	c.Limits.DiagnosticSummaryBytes = 128 << 20
	c.Limits.DiagnosticBodyBytes = 512 << 20
	c.Shutdown.DrainTimeout = 120 * time.Second
	c.Shutdown.LogFlushTimeout = 5 * time.Second
	return c
}

func Load(path string) (Config, error) {
	c := Defaults()
	f, err := os.Open(path)
	if err != nil {
		return c, fmt.Errorf("open configuration: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return c, errors.New("configuration unreadable or larger than 1 MiB")
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return c, errors.New("invalid configuration YAML or unknown field")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return c, errors.New("configuration must contain exactly one YAML document")
	}
	if err := c.Validate(); err != nil {
		return c, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return c, err
	}
	if !filepath.IsAbs(c.Storage.DataDir) {
		c.Storage.DataDir = filepath.Join(filepath.Dir(abs), c.Storage.DataDir)
	}
	if c.Storage.DSNFile != "" && !filepath.IsAbs(c.Storage.DSNFile) {
		c.Storage.DSNFile = filepath.Join(filepath.Dir(abs), c.Storage.DSNFile)
	}
	return c, nil
}

func (c Config) Validate() error {
	for _, n := range []int64{c.Limits.DiagnosticSummaryBytes, c.Limits.DiagnosticBodyBytes} {
		if n < 1<<20 || n > 64<<30 {
			return errors.New("invalid diagnostic storage budget")
		}
	}
	if c.Responses.Retention <= 0 || c.Responses.Retention > 365*24*time.Hour || c.Responses.Capacity < 1 || c.Responses.Capacity > 1000000 {
		return errors.New("invalid responses retention or capacity")
	}
	if _, _, err := net.SplitHostPort(c.Server.Listen); err != nil {
		return errors.New("server.listen must be host:port")
	}
	if c.Storage.Driver != "sqlite" && c.Storage.Driver != "postgres" {
		return errors.New("storage.driver must be sqlite or postgres")
	}
	if c.Storage.Driver == "postgres" {
		valid := regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,128}$`)
		if !valid.MatchString(c.Cluster.ID) || !valid.MatchString(c.Cluster.InstanceID) || c.Cluster.AuthEpoch < 1 || c.Cluster.AuthEpoch > 9007199254740991 {
			return errors.New("postgres requires cluster.id, unique instance_id and positive auth_epoch")
		}
	}
	if c.Storage.Driver == "postgres" && c.Storage.DSNFile == "" {
		return errors.New("postgres requires storage.dsn_file")
	}
	if strings.TrimSpace(c.Storage.DataDir) == "" {
		return errors.New("storage.data_dir is required")
	}
	if len(c.Auth.UpstreamKeys) != 2 {
		return errors.New("exactly two upstream credentials are required")
	}
	seenID, seenKey := map[string]bool{}, map[[32]byte]bool{}
	credentials := []string{c.Auth.AdminKey}
	for _, k := range c.Auth.UpstreamKeys {
		if (k.ID != "upstream-a" && k.ID != "upstream-b") || seenID[k.ID] {
			return errors.New("upstream slot IDs must be upstream-a and upstream-b")
		}
		seenID[k.ID] = true
		credentials = append(credentials, k.Value)
	}
	for i, key := range credentials {
		minimum := 32
		if i == 0 {
			minimum = 6
		}
		digest := sha256.Sum256([]byte(key))
		if len(key) < minimum || len(key) > 512 || strings.ContainsAny(key, "\r\n") || strings.IndexFunc(key, unicode.IsSpace) >= 0 || strings.Contains(strings.ToUpper(key), "REPLACE_") || strings.Contains(key, "sk-demo-only") {
			return errors.New("admin credential must be 6–512 bytes and upstream credentials 32–512 bytes, without whitespace or example placeholders")
		}
		if seenKey[digest] {
			return errors.New("admin and upstream credentials must be distinct")
		}
		seenKey[digest] = true
	}
	if c.Limits.SSEFirstBytes < 1024 || c.Limits.SSEEventBytes < c.Limits.SSEFirstBytes || c.Limits.SSEEventBytes > 1<<20 {
		return errors.New("SSE limits require 1024 <= sse_first_bytes <= sse_event_bytes <= 1048576")
	}
	if c.Limits.InferenceConcurrency < 1 || c.Limits.AdmissionQueue < 0 || c.Limits.AdmissionWait <= 0 || c.Limits.RequestBodyBytes < 1 || c.Limits.ResponseBodyBytes < 1 || c.Limits.MaxRequestDuration < 900*time.Second || c.Limits.ParseMemoryBytes < 1 || c.Limits.TemporaryBytes < 1 || c.Limits.LogsDatabaseBytes < 1 || c.Limits.SnapshotBytes < 1 {
		return errors.New("invalid resource limits; max_request_duration must allow the initial 900s business default")
	}
	if c.Shutdown.DrainTimeout <= 0 || c.Shutdown.LogFlushTimeout <= 0 {
		return errors.New("shutdown deadlines must be positive")
	}
	return nil
}

// Generate writes a new file exclusively; it never overwrites existing credentials.
func Generate(path string) error {
	c := Defaults()
	randomKey := func() (string, error) {
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		return base64.RawURLEncoding.EncodeToString(b[:]), nil
	}
	for _, id := range []string{"upstream-a", "upstream-b"} {
		key, err := randomKey()
		if err != nil {
			return err
		}
		c.Auth.UpstreamKeys = append(c.Auth.UpstreamKeys, UpstreamKey{id, key})
	}
	key, err := randomKey()
	if err != nil {
		return err
	}
	c.Auth.AdminKey = key
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	return f.Close()
}
