package generatepackages

import (
	"fmt"

	"github.com/opencharly/spec/spec"
)

// pluginPackagesKnown refuses a variant that names plugins. Their OS packages belong in the package
// (D-CANDY-6), and core has no method that answers them (opencharly/opencharly#2507).
func pluginPackagesKnown(pkg *spec.Packaging, variant string) error {
	if variant == "" {
		variant = pkg.Name
	}
	v := pkg.Variant[variant]
	if v == nil {
		return nil // the build names the unknown variant
	}
	if named := append(append([]string{}, v.Plugin...), v.Depend...); len(named) > 0 {
		return fmt.Errorf("variant %s names the plugins %v, and core does not say which OS packages they need", variant, named)
	}
	return nil
}
