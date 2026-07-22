// Package filesd turns Defined Networking hosts into Prometheus file_sd
// target files.
package filesd

import (
	"encoding/json"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"

	"github.com/johnmaguire/dn-prometheus-sd/internal/config"
	"github.com/johnmaguire/dn-prometheus-sd/internal/dnapi"
)

// TargetGroup is one entry in a file_sd JSON file.
type TargetGroup struct {
	Targets []string          `json:"targets"`
	Labels  map[string]string `json:"labels,omitempty"`
}

// Build maps hosts through the configured tag→job mappings and returns the
// target groups for every configured job. Jobs with no matching hosts are
// present with an empty (non-nil) slice so they still produce a valid file.
func Build(hosts []dnapi.Host, cfg *config.Config, logger *slog.Logger) map[string][]TargetGroup {
	mappedTags := make(map[string]bool)
	for _, m := range cfg.Mappings {
		mappedTags[m.Tag] = true
	}

	jobs := make(map[string][]TargetGroup)
	for job := range cfg.Jobs() {
		jobs[job] = []TargetGroup{}
	}

	for _, h := range hosts {
		if h.IsBlocked {
			logger.Debug("skipping blocked host", "host", h.Name)
			continue
		}
		for _, tag := range h.Tags {
			if !mappedTags[tag] {
				logger.Debug("ignoring unmapped tag", "host", h.Name, "tag", tag)
			}
		}

		addr, ok := pickAddress(h, cfg.AddressFamily, logger)
		if !ok {
			continue
		}
		for _, m := range cfg.Mappings {
			if !slices.Contains(h.Tags, m.Tag) {
				continue
			}
			labels := map[string]string{"dn_name": h.Name}
			maps.Copy(labels, m.Labels)
			jobs[m.Job] = append(jobs[m.Job], TargetGroup{
				Targets: []string{net.JoinHostPort(addr, strconv.Itoa(m.Port))},
				Labels:  labels,
			})
		}
	}

	for job, groups := range jobs {
		slices.SortStableFunc(groups, func(a, b TargetGroup) int {
			if c := cmpStr(a.Labels["dn_name"], b.Labels["dn_name"]); c != 0 {
				return c
			}
			return cmpStr(a.Targets[0], b.Targets[0])
		})
		jobs[job] = slices.CompactFunc(groups, func(a, b TargetGroup) bool {
			return equalGroups(a, b)
		})
	}
	return jobs
}

func cmpStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func equalGroups(a, b TargetGroup) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// pickAddress selects the host address per the configured family. IPv6
// addresses are returned unbracketed; net.JoinHostPort adds brackets.
func pickAddress(h dnapi.Host, family string, logger *slog.Logger) (string, bool) {
	var v4, v6 string
	for _, s := range h.IPAddresses {
		addr, err := netip.ParseAddr(s)
		if err != nil {
			logger.Warn("unparseable host address", "host", h.Name, "address", s)
			continue
		}
		switch {
		case addr.Is4() && v4 == "":
			v4 = addr.String()
		case addr.Is6() && v6 == "":
			v6 = addr.String()
		}
	}

	switch family {
	case config.FamilyIPv4:
		if v4 == "" {
			logger.Warn("skipping host without IPv4 address", "host", h.Name)
			return "", false
		}
		return v4, true
	case config.FamilyIPv6:
		if v6 == "" {
			logger.Warn("skipping host without IPv6 address", "host", h.Name)
			return "", false
		}
		return v6, true
	default: // prefer-ipv4
		if v4 != "" {
			return v4, true
		}
		if v6 != "" {
			return v6, true
		}
		logger.Warn("skipping host without any usable address", "host", h.Name)
		return "", false
	}
}

// Marshal renders target groups as deterministic, human-readable JSON with a
// trailing newline. encoding/json sorts map keys, so byte-identical input
// yields byte-identical output.
func Marshal(groups []TargetGroup) ([]byte, error) {
	if groups == nil {
		groups = []TargetGroup{}
	}
	out, err := json.MarshalIndent(groups, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}
