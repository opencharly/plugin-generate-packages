package generatepackages

import (
	"context"
	"strings"
	"testing"

	pb "github.com/opencharly/spec/proto"
)

// TestNewMetaServesTheReleasePackageWord pins the command surface this cutover
// exists to publish: the provider advertises `subcommand:release-package`.
func TestNewMetaServesTheReleasePackageWord(t *testing.T) {
	caps, err := NewMeta().Describe(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range caps.GetProvided() {
		if c.GetClass() == "subcommand" && c.GetWord() == "release-package" {
			return
		}
	}
	t.Fatalf("Describe does not advertise subcommand:release-package: %v", caps.GetProvided())
}

// TestRunFromArgsUsesTheProductionName drives runFromArgs itself: its error carries the
// production grammar's name, so the kong.Name line runs under test.
func TestRunFromArgsUsesTheProductionName(t *testing.T) {
	err := runFromArgs([]string{"--this-flag-does-not-exist"})
	if err == nil {
		t.Fatal("runFromArgs accepted an unknown flag")
	}
	if !strings.Contains(err.Error(), "release-package") {
		t.Fatalf("runFromArgs error does not name the production grammar: %v", err)
	}
}
