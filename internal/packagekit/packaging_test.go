package packagekit

import (
	"reflect"
	"strings"
	"testing"
)

const fixtureCharlyYAML = `charly:
    candy:
        version: 2026.225.1200
        description: The charly CLI and its native packages.
        packaging:
            name: charly
            format: [deb, rpm, pac]
            depend:
                deb: [libc6]
                pac: [glibc]
                rpm: [glibc]
            variant:
                charly:
                    plugin: [secret, udev, preempt]
                minimal:
                    plugin: [doctor, clean]
`

func TestParsePackaging(t *testing.T) {
	node, err := ParsePackaging([]byte(fixtureCharlyYAML))
	if err != nil {
		t.Fatalf("ParsePackaging: %v", err)
	}
	if node.Description != "The charly CLI and its native packages." {
		t.Errorf("Description = %q, want the node's description", node.Description)
	}
	pkg := node.Packaging
	if pkg.Name != "charly" {
		t.Errorf("Name = %q, want charly", pkg.Name)
	}
	if want := []string{"deb", "rpm", "pac"}; !reflect.DeepEqual(pkg.Format, want) {
		t.Errorf("Format = %v, want %v", pkg.Format, want)
	}
	if len(pkg.Variant) != 2 {
		t.Errorf("Variant = %d entries, want 2", len(pkg.Variant))
	}
	if got := pkg.Variant["charly"].Plugin; !reflect.DeepEqual(got, []string{"secret", "udev", "preempt"}) {
		t.Errorf("charly variant plugins = %v", got)
	}
	if got := pkg.Depend["pac"]; len(got) != 1 || got[0] != "glibc" {
		t.Errorf("depend.pac = %v, want [glibc]", got)
	}
}

func TestParsePackagingMissing(t *testing.T) {
	_, err := ParsePackaging([]byte("charly:\n    candy:\n        version: 2026.225.1200\n"))
	if err == nil {
		t.Fatal("expected error for missing packaging section")
	}
	if !strings.Contains(err.Error(), "no packaging") {
		t.Errorf("error = %v, want 'no packaging'", err)
	}
}

// fixtureRealCandyCharlyYAML mirrors a REAL candy charly.yml: a top-level
// `version: <calver>` SCALAR appears FIRST, before the `charly:` candy key.
// This is the shape that broke ParsePackaging — the old implementation
// unmarshalled the whole document into map[string]struct{…} and failed on the
// scalar before reaching the candy body, so `charly generate-packages` errored
// on every real candy (reproduced against layer-charly and plugin-check). The
// earlier fixture hid the bug by indenting `version:` INSIDE `candy:`.
const fixtureRealCandyCharlyYAML = `version: 2026.261.1747
charly:
    candy:
        version: 2026.243.0100
        description: The charly CLI and its native packages.
        packaging:
            name: charly
            format: [deb, pac]
            variant:
                charly:
                    plugin: [secret]
                minimal:
                    plugin: [doctor]
`

func TestParsePackaging_TopLevelScalarVersion(t *testing.T) {
	node, err := ParsePackaging([]byte(fixtureRealCandyCharlyYAML))
	if err != nil {
		t.Fatalf("ParsePackaging with top-level version scalar: %v", err)
	}
	pkg := node.Packaging
	if pkg.Name != "charly" {
		t.Errorf("Name = %q, want charly", pkg.Name)
	}
	if len(pkg.Variant) != 2 {
		t.Errorf("Variant = %d entries, want 2", len(pkg.Variant))
	}
	if len(pkg.Variant["charly"].Plugin) != 1 {
		t.Errorf("charly variant plugins = %d, want 1", len(pkg.Variant["charly"].Plugin))
	}
}
