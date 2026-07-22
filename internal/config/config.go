// Package config loads and validates the dn-prometheus-sd YAML config file.
package config

import (
	"bytes"
	"fmt"
	"os"
	"regexp"

	"gopkg.in/yaml.v3"
)

// Address family selection modes.
const (
	FamilyPreferIPv4 = "prefer-ipv4" // IPv4 if present, else IPv6
	FamilyIPv4       = "ipv4"        // IPv4 only; skip hosts without one
	FamilyIPv6       = "ipv6"        // IPv6 only; skip hosts without one
)

// jobNameRe restricts job names to characters safe for filenames and
// Prometheus job labels.
var jobNameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

// Mapping associates one full tag with one Prometheus job and port.
type Mapping struct {
	Tag    string            `yaml:"tag"`
	Job    string            `yaml:"job"`
	Port   int               `yaml:"port"`
	Labels map[string]string `yaml:"labels"`
}

// Config is the top-level YAML config.
type Config struct {
	OutputDir     string    `yaml:"output_dir"`
	AddressFamily string    `yaml:"address_family"`
	Mappings      []Mapping `yaml:"mappings"`
}

// Load reads, parses, and validates the config file at path.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config: %w", err)
	}

	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parsing config %s: %w", path, err)
	}

	if cfg.AddressFamily == "" {
		cfg.AddressFamily = FamilyPreferIPv4
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	if c.OutputDir == "" {
		return fmt.Errorf("output_dir is required")
	}
	switch c.AddressFamily {
	case FamilyPreferIPv4, FamilyIPv4, FamilyIPv6:
	default:
		return fmt.Errorf("address_family must be %q, %q, or %q (got %q)",
			FamilyPreferIPv4, FamilyIPv4, FamilyIPv6, c.AddressFamily)
	}
	if len(c.Mappings) == 0 {
		return fmt.Errorf("at least one mapping is required")
	}
	seen := make(map[[2]string]bool)
	for i, m := range c.Mappings {
		if m.Tag == "" {
			return fmt.Errorf("mappings[%d]: tag is required", i)
		}
		if m.Job == "" {
			return fmt.Errorf("mappings[%d] (tag %q): job is required", i, m.Tag)
		}
		if !jobNameRe.MatchString(m.Job) {
			return fmt.Errorf("mappings[%d]: job %q must match %s", i, m.Job, jobNameRe)
		}
		if m.Port < 1 || m.Port > 65535 {
			return fmt.Errorf("mappings[%d] (tag %q): port must be 1-65535 (got %d)", i, m.Tag, m.Port)
		}
		key := [2]string{m.Tag, m.Job}
		if seen[key] {
			return fmt.Errorf("mappings[%d]: duplicate mapping of tag %q to job %q", i, m.Tag, m.Job)
		}
		seen[key] = true
	}
	return nil
}

// Jobs returns the set of configured job names.
func (c *Config) Jobs() map[string]bool {
	jobs := make(map[string]bool, len(c.Mappings))
	for _, m := range c.Mappings {
		jobs[m.Job] = true
	}
	return jobs
}
