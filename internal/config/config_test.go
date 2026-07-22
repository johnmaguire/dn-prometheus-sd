package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const validConfig = `
output_dir: /etc/prometheus/targets
mappings:
  - tag: svc:node-exporter
    job: node
    port: 9100
  - tag: svc:node-exporter
    job: node-secondary
    port: 9100
    labels:
      env: prod
`

func TestLoad(t *testing.T) {
	cfg, err := Load(writeConfig(t, validConfig))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AddressFamily != FamilyPreferIPv4 {
		t.Errorf("default address_family = %q, want %q", cfg.AddressFamily, FamilyPreferIPv4)
	}
	if len(cfg.Mappings) != 2 {
		t.Fatalf("got %d mappings, want 2", len(cfg.Mappings))
	}
	if cfg.Mappings[1].Labels["env"] != "prod" {
		t.Errorf("labels not parsed: %v", cfg.Mappings[1].Labels)
	}
	jobs := cfg.Jobs()
	if !jobs["node"] || !jobs["node-secondary"] || len(jobs) != 2 {
		t.Errorf("Jobs() = %v", jobs)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "missing output_dir",
			content: "mappings:\n  - {tag: a:b, job: j, port: 1}\n",
			wantErr: "output_dir",
		},
		{
			name:    "bad address_family",
			content: "output_dir: /x\naddress_family: dual\nmappings:\n  - {tag: a:b, job: j, port: 1}\n",
			wantErr: "address_family",
		},
		{
			name:    "no mappings",
			content: "output_dir: /x\n",
			wantErr: "at least one mapping",
		},
		{
			name:    "missing tag",
			content: "output_dir: /x\nmappings:\n  - {job: j, port: 1}\n",
			wantErr: "tag is required",
		},
		{
			name:    "missing job",
			content: "output_dir: /x\nmappings:\n  - {tag: a:b, port: 1}\n",
			wantErr: "job is required",
		},
		{
			name:    "bad job name",
			content: "output_dir: /x\nmappings:\n  - {tag: a:b, job: ../evil, port: 1}\n",
			wantErr: "must match",
		},
		{
			name:    "bad port",
			content: "output_dir: /x\nmappings:\n  - {tag: a:b, job: j, port: 70000}\n",
			wantErr: "port must be",
		},
		{
			name:    "missing port",
			content: "output_dir: /x\nmappings:\n  - {tag: a:b, job: j}\n",
			wantErr: "port must be",
		},
		{
			name:    "duplicate mapping",
			content: "output_dir: /x\nmappings:\n  - {tag: a:b, job: j, port: 1}\n  - {tag: a:b, job: j, port: 2}\n",
			wantErr: "duplicate mapping",
		},
		{
			name:    "unknown field",
			content: "output_dir: /x\noutput_dirs: /y\nmappings:\n  - {tag: a:b, job: j, port: 1}\n",
			wantErr: "not found",
		},
		{
			name:    "invalid yaml",
			content: "output_dir: [\n",
			wantErr: "parsing config",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tt.content))
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q does not contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("expected error for missing file")
	}
}
