package packagekit

// variants.go — resolve a variant from the packaging section (DESIGN D-CANDY-6).
// Each `variant` entry is one package of the family: the variant keyed by the
// packaging `name` is the package of that name, and every other variant `<v>` is
// the package `<name>-<v>`. No format carries a default of its own: the family is
// the same in every format.

import (
	"fmt"
	"slices"

	"github.com/opencharly/sdk/deploykit"
	"github.com/opencharly/spec/spec"
)

// ResolveVariant returns the package name and the variant for a (format, variant)
// pair. variant == "" selects the variant keyed by the packaging name. The format
// must be one the section builds (an entry of `format`).
func ResolveVariant(pkg *spec.Packaging, format, variant string) (name string, v *spec.PackagingVariant, err error) {
	if pkg == nil {
		return "", nil, fmt.Errorf("no packaging section")
	}
	if pkg.Name == "" {
		return "", nil, fmt.Errorf("packaging.name is empty")
	}
	if tag := deploykit.PackageFormatForNFPM(format); tag == "" || !slices.Contains(pkg.Format, tag) {
		return "", nil, fmt.Errorf("packaging.format declares no package format for %q", format)
	}
	variant, v, err = Variant(pkg, variant)
	if err != nil {
		return "", nil, err
	}
	return pkg.VariantPackageName(variant), v, nil
}

// Variant returns the variant key and its entry: "" names the one keyed by the packaging name.
func Variant(pkg *spec.Packaging, variant string) (string, *spec.PackagingVariant, error) {
	if pkg == nil {
		return "", nil, fmt.Errorf("no packaging section")
	}
	if pkg.Name == "" {
		return "", nil, fmt.Errorf("packaging.name is empty")
	}
	if variant == "" {
		variant = pkg.Name
	}
	v := pkg.Variant[variant]
	if v == nil {
		return "", nil, fmt.Errorf("packaging.variant has no %q entry", variant)
	}
	return variant, v, nil
}
