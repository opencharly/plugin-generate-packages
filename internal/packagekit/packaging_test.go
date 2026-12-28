package packagekit

import (
	"reflect"
	"strings"
	"testing"
)

const fixtureCharlyYAML = `charly-packaging:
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

// An empty document and a sequence root whose odd entry is a mapping are refused as no packaging
// section, never crashed on or mis-read.
func TestParsePackagingRefusesEmptyAndNonMapping(t *testing.T) {
	for name, data := range map[string]string{
		"empty":    "",
		"sequence": "- first\n- description: d\n  packaging:\n    name: charly\n    format: [deb]\n",
	} {
		if _, err := ParsePackaging([]byte(data)); err == nil || !strings.Contains(err.Error(), "no packaging") {
			t.Errorf("%s: err = %v, want one saying no packaging", name, err)
		}
	}
}

// A packaging node declares its description (D-KIND-3) and nothing else but it (D-VAL-23), and no
// other node declares `packaging` (D-CANDY-11): each departure is refused by name.
func TestParsePackagingRefusesANonConformingNode(t *testing.T) {
	for name, c := range map[string]struct{ doc, want string }{
		"no description":  {"charly-packaging:\n    packaging:\n        name: charly\n        format: [deb]\n", "description"},
		"extra field":     {"charly-packaging:\n    description: d\n    packaging:\n        name: charly\n        format: [deb]\n    var: {A: b}\n", "var"},
		"second node":     {"charly-packaging:\n    description: d\n    packaging:\n        name: charly\n        format: [deb]\nother-packaging:\n    description: e\n    packaging:\n        name: x\n        format: [deb]\n", "other-packaging"},
		"empty packaging": {"charly-packaging:\n    description: d\n    packaging:\n", "is empty"},
	} {
		if _, err := ParsePackaging([]byte(c.doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one naming %q", name, err, c.want)
		}
	}
}

func TestParsePackagingMissing(t *testing.T) {
	_, err := ParsePackaging([]byte("some-node:\n    description: no packaging here\n"))
	if err == nil {
		t.Fatal("expected error for missing packaging section")
	}
	if !strings.Contains(err.Error(), "no packaging") {
		t.Errorf("error = %v, want 'no packaging'", err)
	}
}

// fixtureRealCandyCharlyYAML has a top-level scalar (`version:`) BEFORE the
// packaging node; ParsePackaging skips it and reads the node.
const fixtureRealCandyCharlyYAML = `version: 2026.261.1747
charly-packaging:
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
		t.Fatalf("ParsePackaging with a top-level scalar: %v", err)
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
