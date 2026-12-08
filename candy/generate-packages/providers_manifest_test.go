package generatepackages

import (
	"os"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestCommittedProvidersManifestMatchesTheCandy pins the ONE derived artifact the release
// workflow publishes beside the binary: generate-packages.providers must list exactly the
// candy's declared plugin.providers. discoverBakedPluginWords registers words from that
// manifest, so a stale line makes the host resolve a word the binary does not serve.
func TestCommittedProvidersManifestMatchesTheCandy(t *testing.T) {
	raw, err := os.ReadFile("../../generate-packages.providers")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("charly.yml")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]struct {
		Candy struct {
			Plugin struct {
				Providers []string
			}
		}
	}
	if err := yaml.Unmarshal(src, &doc); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, entity := range doc {
		want = append(want, entity.Candy.Plugin.Providers...)
	}
	var got []string
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			got = append(got, line)
		}
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("committed providers manifest = %q, candy declares %q", got, want)
	}
}
