package generatepackages

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/opencharly/plugin-generate-packages/internal/packagekit"
	"github.com/opencharly/plugin-generate-packages/params"
	"github.com/opencharly/sdk"
	"github.com/opencharly/spec/spec"
)

// releasePackage builds the packages of the call and prints the path of each. A path the user typed
// is relative to where the command was typed (D-PROTO-16).
func releasePackage(ctx context.Context, c sdk.Command, a params.ReleasePackageArgument) error {
	at := func(path spec.Text) string {
		if path == "" || filepath.IsAbs(string(path)) {
			return string(path)
		}
		return filepath.Join(c.Directory, string(path))
	}
	node, err := packagekit.LoadPackaging(at(a.Candy))
	if err != nil {
		return fmt.Errorf("%s: load packaging: %w", typed, err)
	}
	pkg := node.Packaging
	if strings.TrimSpace(string(a.Maintainer)) == "" {
		return fmt.Errorf("%s: --maintainer is empty: a package says who publishes it", typed)
	}
	license, err := packagekit.LicenseOf(at(a.License_file))
	if err != nil {
		return fmt.Errorf("%s: %w", typed, err)
	}
	var formats []string
	for _, f := range a.Formats {
		formats = append(formats, string(f))
	}
	if len(formats) == 0 {
		formats = packagekit.DeclaredFormats(pkg)
	}
	packages, err := pluginPackages(ctx, pkg, string(a.Variant), formats)
	if err != nil {
		return fmt.Errorf("%s: %w", typed, err)
	}
	written, err := packagekit.Build(pkg, packagekit.BuildOptions{
		Binary:      at(a.Binary),
		Description: node.Description,
		Version:     string(a.Version),
		Release:     string(a.Release),
		Maintainer:  string(a.Maintainer),
		Homepage:    string(a.Homepage),
		License:     license,
		Arch:        string(a.Arch),
		Variant:     string(a.Variant),
		Formats:     formats,
		Packages:    packages,
		Out:         at(a.Out),
		SigningKey:  at(a.Signing_key),
		MSIXPFX:     at(a.Msix_pfx),
		MSIXLogo:    at(a.Msix_logo),
	})
	if err != nil {
		return fmt.Errorf("%s: build: %w", typed, err)
	}
	for _, p := range written {
		if _, err := fmt.Fprintln(c.Stdout, p); err != nil {
			return err
		}
	}
	return nil
}
