package packagekit

// render_test.go — the system-wide config renders into the deb/rpm/archlinux
// package contents (NOT msix — Windows has no /etc).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goreleaser/nfpm/v2"
	"github.com/goreleaser/nfpm/v2/files"
)

// contentsDestinations returns the set of content destinations.
func contentsDestinations(info *nfpm.Info) map[string]bool {
	out := make(map[string]bool)
	for _, c := range info.Contents {
		out[c.Destination] = true
	}
	return out
}

// TestBuildInfoShipsTheSystemConfig — the generated system configuration the build is handed ships at
// /etc/charly/charly.yml as a no-replace config file in every format that can carry one; a build
// handed none ships none; a path that does not exist is refused naming it.
func TestBuildInfoShipsTheSystemConfig(t *testing.T) {
	binary := fixtureBinary(t)
	pkg := testPackaging()
	cfg := filepath.Join(t.TempDir(), "system.yml")
	if err := os.WriteFile(cfg, []byte("plugin:\n    box: {repo: opencharly/plugin-box, release: v2026.353.0953}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, format := range []string{"deb", "rpm", "archlinux"} {
		opts := BuildOptions{Binary: binary, Version: "2026.250.0001", Arch: "amd64", Variant: "minimal", SystemConfig: cfg}
		info, release, err := BuildInfo(pkg, format, opts)
		t.Cleanup(release)
		if err != nil {
			t.Fatalf("BuildInfo(%s): %v", format, err)
		}
		var found bool
		for _, c := range info.Contents {
			if c.Destination != "/etc/charly/charly.yml" {
				continue
			}
			found = true
			if c.Source != cfg {
				t.Errorf("%s: system config source = %q, want %q", format, c.Source, cfg)
			}
			if c.Type != files.TypeConfigNoReplace {
				t.Errorf("%s: system config type = %q, want %q", format, c.Type, files.TypeConfigNoReplace)
			}
		}
		if !found {
			t.Errorf("%s: the package carries no /etc/charly/charly.yml", format)
		}

		none, releaseNone, err := BuildInfo(pkg, format, BuildOptions{Binary: binary, Version: "2026.250.0001", Arch: "amd64", Variant: "minimal"})
		t.Cleanup(releaseNone)
		if err != nil {
			t.Fatalf("BuildInfo(%s) without a system config: %v", format, err)
		}
		if contentsDestinations(none)["/etc/charly/charly.yml"] {
			t.Errorf("%s: a build handed no system config still ships /etc/charly/charly.yml", format)
		}
	}

	missing := filepath.Join(t.TempDir(), "absent.yml")
	_, release, err := BuildInfo(pkg, "deb", BuildOptions{Binary: binary, Version: "2026.250.0001", Arch: "amd64", Variant: "minimal", SystemConfig: missing})
	t.Cleanup(release)
	if err == nil || !strings.Contains(err.Error(), missing) {
		t.Fatalf("a missing system config must be refused naming %s, got: %v", missing, err)
	}
}
