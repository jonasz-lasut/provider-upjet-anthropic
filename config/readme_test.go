// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestReadmeListsDeletionProtectionKinds fails when the kinds that the README
// lists under deletionProtection differ from the generated kinds whose
// Terraform schema has the deletion_protection attribute.
func TestReadmeListsDeletionProtectionKinds(t *testing.T) {
	want := deletionProtectionKindsFromSchema(t)
	got := deletionProtectionKindsFromReadme(t)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("kinds with deletionProtection in README.md: -schema +README:\n%s", diff)
	}
}

func deletionProtectionKindsFromSchema(t *testing.T) []string {
	t.Helper()
	var schema struct {
		ProviderSchemas map[string]struct {
			ResourceSchemas map[string]struct {
				Block struct {
					Attributes map[string]json.RawMessage `json:"attributes"`
				} `json:"block"`
			} `json:"resource_schemas"`
		} `json:"provider_schemas"`
	}
	if err := json.Unmarshal([]byte(providerSchema), &schema); err != nil {
		t.Fatalf("cannot parse schema.json: %v", err)
	}
	raw, err := os.ReadFile("generated.lst")
	if err != nil {
		t.Fatalf("cannot read generated.lst: %v", err)
	}
	var generated []string
	if err := json.Unmarshal(raw, &generated); err != nil {
		t.Fatalf("cannot parse generated.lst: %v", err)
	}
	if len(schema.ProviderSchemas) != 1 {
		t.Fatalf("schema.json has %d provider schemas, want 1", len(schema.ProviderSchemas))
	}
	var kinds []string
	for _, ps := range schema.ProviderSchemas {
		for _, name := range generated {
			rs, ok := ps.ResourceSchemas[name]
			if !ok {
				t.Fatalf("generated resource %s is missing from schema.json", name)
			}
			if _, ok := rs.Block.Attributes["deletion_protection"]; !ok {
				continue
			}
			gk, ok := GroupMap[name]
			if !ok {
				t.Fatalf("generated resource %s has no entry in GroupMap", name)
			}
			group, kind := gk(name)
			kinds = append(kinds, group+"/"+kind)
		}
	}
	sort.Strings(kinds)
	return kinds
}

// deletionProtectionKindsFromReadme reads the table of the deletionProtection
// item under "Behavior to know about" and returns its kinds as group/Kind.
func deletionProtectionKindsFromReadme(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatalf("cannot read README.md: %v", err)
	}
	section, inItem := false, false
	var kinds []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		switch {
		case strings.HasPrefix(line, "## "):
			section = line == "## Behavior to know about"
			inItem = false
			continue
		case !section:
			continue
		case strings.HasPrefix(line, "- "):
			inItem = strings.HasPrefix(line, "- `deletionProtection`")
			continue
		case !inItem:
			continue
		}
		cells := strings.Split(strings.TrimSpace(line), "|")
		if len(cells) != 4 || cells[0] != "" || cells[3] != "" {
			continue
		}
		group := strings.Trim(strings.TrimSpace(cells[1]), "`")
		if group == "API group" || strings.Trim(group, "- ") == "" {
			continue
		}
		for k := range strings.SplitSeq(cells[2], ",") {
			kinds = append(kinds, group+"/"+strings.Trim(strings.TrimSpace(k), "`"))
		}
	}
	if len(kinds) == 0 {
		t.Fatal("README.md lists no kinds under the deletionProtection item of \"Behavior to know about\"")
	}
	sort.Strings(kinds)
	return kinds
}
