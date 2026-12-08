package generatepackages

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"

	pb "github.com/opencharly/spec/proto"
)

// TestCommittedProvidersManifestMatchesTheProvider pins the ONE derived artifact the release
// workflow publishes beside the binary: generate-packages.providers must list exactly the
// capabilities the provider advertises over Describe. discoverBakedPluginWords registers words
// from that manifest, so a stale line makes the host resolve a word the binary does not serve.
func TestCommittedProvidersManifestMatchesTheProvider(t *testing.T) {
	raw, err := os.ReadFile("../../generate-packages.providers")
	if err != nil {
		t.Fatal(err)
	}
	caps, err := NewMeta().Describe(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, c := range caps.GetProvided() {
		want = append(want, c.GetClass()+":"+c.GetWord())
	}
	var got []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			got = append(got, line)
		}
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("committed providers manifest = %q, the provider advertises %q", got, want)
	}
}
