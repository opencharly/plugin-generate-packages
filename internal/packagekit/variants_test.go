package packagekit

import (
	"reflect"
	"testing"

	"github.com/opencharly/spec/spec"
)

func testPackaging() *spec.Packaging {
	return &spec.Packaging{
		Name:   "charly",
		Format: []string{"deb", "rpm", "pac"},
		Variant: map[string]*spec.PackagingVariant{
			"charly":  {Plugin: []string{"doctor", "clean"}},
			"minimal": {Plugin: []string{"doctor"}},
			"full":    {Plugin: []string{"doctor", "clean", "secrets"}},
		},
	}
}

func TestResolveVariant(t *testing.T) {
	pkg := testPackaging()
	cases := []struct {
		format, variant, wantName string
		wantPlugins               []string
	}{
		{"deb", "", "charly", []string{"doctor", "clean"}},       // "" → the variant keyed by the name
		{"deb", "minimal", "charly-minimal", []string{"doctor"}}, // any other variant → charly-<variant>
		{"archlinux", "", "charly", []string{"doctor", "clean"}}, // the family is the same in every format
		{"archlinux", "full", "charly-full", []string{"doctor", "clean", "secrets"}},
		{"rpm", "charly", "charly", []string{"doctor", "clean"}}, // naming the name-keyed variant is the plain package
	}
	for _, c := range cases {
		name, v, err := ResolveVariant(pkg, c.format, c.variant)
		if err != nil {
			t.Errorf("ResolveVariant(%q, %q): %v", c.format, c.variant, err)
			continue
		}
		if name != c.wantName {
			t.Errorf("ResolveVariant(%q, %q) name = %q, want %q", c.format, c.variant, name, c.wantName)
		}
		if !reflect.DeepEqual(v.Plugin, c.wantPlugins) {
			t.Errorf("ResolveVariant(%q, %q) plugins = %v, want %v", c.format, c.variant, v.Plugin, c.wantPlugins)
		}
	}
}

func TestResolveVariantUnknown(t *testing.T) {
	pkg := testPackaging()
	if _, _, err := ResolveVariant(pkg, "deb", "nope"); err == nil {
		t.Fatal("expected error for unknown variant")
	}
	if _, _, err := ResolveVariant(pkg, "nope", ""); err == nil {
		t.Fatal("expected error for unknown format")
	}
}

func TestResolveVariantRefusesAnIncompletePackaging(t *testing.T) {
	if _, _, err := ResolveVariant(nil, "deb", ""); err == nil {
		t.Fatal("a nil packaging must be refused")
	}
	if _, _, err := ResolveVariant(&spec.Packaging{Format: []string{"deb"}}, "deb", ""); err == nil {
		t.Fatal("a packaging without a name must be refused")
	}
}

func TestResolveVariantRefusesAFormatTheNodeDoesNotDeclare(t *testing.T) {
	pkg := testPackaging()
	pkg.Format = []string{"deb"}
	if _, _, err := ResolveVariant(pkg, "rpm", ""); err == nil {
		t.Fatal("a registered format the node's format list does not declare must be refused")
	}
}
