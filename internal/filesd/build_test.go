package filesd

import (
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/johnmaguire/dn-prometheus-sd/internal/config"
	"github.com/johnmaguire/dn-prometheus-sd/internal/dnapi"
)

var update = flag.Bool("update", false, "rewrite golden files")

func discard() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func host(name string, addrs []string, tags []string) dnapi.Host {
	return dnapi.Host{Name: name, IPAddresses: addrs, Tags: tags}
}

var testHosts = []dnapi.Host{
	host("zeta.example.net", []string{"192.168.100.30", "fdef:c0::30"}, []string{"svc:node-exporter", "svc:cadvisor"}),
	host("alpha.example.net", []string{"192.168.100.10"}, []string{"svc:node-exporter", "unmapped:tag"}),
	host("v6only.example.net", []string{"fdef:c0::20"}, []string{"svc:node-exporter"}),
	{Name: "blocked.example.net", IPAddresses: []string{"192.168.100.40"}, Tags: []string{"svc:node-exporter"}, IsBlocked: true},
	host("noaddr.example.net", nil, []string{"svc:node-exporter"}),
}

func testConfig(family string) *config.Config {
	return &config.Config{
		OutputDir:     "/unused",
		AddressFamily: family,
		Mappings: []config.Mapping{
			{Tag: "svc:node-exporter", Job: "node", Port: 9100},
			{Tag: "svc:cadvisor", Job: "cadvisor", Port: 8080, Labels: map[string]string{"team": "infra"}},
			{Tag: "svc:nothing-matches", Job: "empty", Port: 1234},
		},
	}
}

func TestBuildGolden(t *testing.T) {
	for _, family := range []string{config.FamilyPreferIPv4, config.FamilyIPv4, config.FamilyIPv6} {
		t.Run(family, func(t *testing.T) {
			jobs := Build(testHosts, testConfig(family), discard())
			for job, groups := range jobs {
				got, err := Marshal(groups)
				if err != nil {
					t.Fatalf("Marshal(%s): %v", job, err)
				}
				golden := filepath.Join("testdata", family+"_"+job+".golden")
				if *update {
					if err := os.WriteFile(golden, got, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Fatalf("missing golden file (run with -update): %v", err)
				}
				if string(got) != string(want) {
					t.Errorf("%s mismatch:\n%s", golden, Diff(want, got))
				}
			}
		})
	}
}

func TestBuildDeterministic(t *testing.T) {
	cfg := testConfig(config.FamilyPreferIPv4)
	a := Build(testHosts, cfg, discard())
	// Same hosts in a different order must produce identical bytes.
	reversed := make([]dnapi.Host, len(testHosts))
	for i, h := range testHosts {
		reversed[len(testHosts)-1-i] = h
	}
	b := Build(reversed, cfg, discard())
	for job := range a {
		ja, _ := Marshal(a[job])
		jb, _ := Marshal(b[job])
		if string(ja) != string(jb) {
			t.Errorf("job %s not deterministic:\n%s", job, Diff(ja, jb))
		}
	}
}

func TestBuildTagToMultipleJobs(t *testing.T) {
	cfg := &config.Config{
		AddressFamily: config.FamilyPreferIPv4,
		Mappings: []config.Mapping{
			{Tag: "svc:node-exporter", Job: "node", Port: 9100},
			{Tag: "svc:node-exporter", Job: "node-alt", Port: 9101},
		},
	}
	jobs := Build([]dnapi.Host{host("a", []string{"192.0.2.1"}, []string{"svc:node-exporter"})}, cfg, discard())
	if len(jobs["node"]) != 1 || jobs["node"][0].Targets[0] != "192.0.2.1:9100" {
		t.Errorf("node = %+v", jobs["node"])
	}
	if len(jobs["node-alt"]) != 1 || jobs["node-alt"][0].Targets[0] != "192.0.2.1:9101" {
		t.Errorf("node-alt = %+v", jobs["node-alt"])
	}
}

func TestBuildDuplicateTagOnHost(t *testing.T) {
	cfg := &config.Config{
		AddressFamily: config.FamilyPreferIPv4,
		Mappings:      []config.Mapping{{Tag: "svc:x", Job: "x", Port: 1}},
	}
	// A host can carry the same tag value twice; output must be deduplicated.
	jobs := Build([]dnapi.Host{host("a", []string{"192.0.2.1"}, []string{"svc:x", "svc:x"})}, cfg, discard())
	if len(jobs["x"]) != 1 {
		t.Errorf("expected 1 group after dedupe, got %+v", jobs["x"])
	}
}

func TestBuildIPv6Bracketing(t *testing.T) {
	cfg := &config.Config{
		AddressFamily: config.FamilyIPv6,
		Mappings:      []config.Mapping{{Tag: "svc:x", Job: "x", Port: 9100}},
	}
	jobs := Build([]dnapi.Host{host("a", []string{"192.0.2.1", "fdef:c0::1"}, []string{"svc:x"})}, cfg, discard())
	if got := jobs["x"][0].Targets[0]; got != "[fdef:c0::1]:9100" {
		t.Errorf("target = %q, want bracketed IPv6", got)
	}
}

func TestBuildLabels(t *testing.T) {
	cfg := &config.Config{
		AddressFamily: config.FamilyPreferIPv4,
		Mappings: []config.Mapping{{
			Tag: "svc:x", Job: "x", Port: 1,
			// dn_name in mapping labels overrides the host name.
			Labels: map[string]string{"env": "prod", "dn_name": "override"},
		}},
	}
	jobs := Build([]dnapi.Host{host("a", []string{"192.0.2.1"}, []string{"svc:x"})}, cfg, discard())
	labels := jobs["x"][0].Labels
	if labels["env"] != "prod" || labels["dn_name"] != "override" {
		t.Errorf("labels = %v", labels)
	}
}

func TestMarshalEmpty(t *testing.T) {
	got, err := Marshal(nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "[]\n" {
		t.Errorf("Marshal(nil) = %q, want %q", got, "[]\n")
	}
}
