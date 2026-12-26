package generatepackages

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/opencharly/plugin-generate-packages/internal/packagekit"
	"github.com/opencharly/sdk"
)

// grammar is `charly release-package`.
type grammar struct {
	Candy        string   `name:"candy" help:"the charly.yml whose packaging: metadata describes the packages" required:""`
	Binary       string   `name:"binary" help:"the charly binary to package" required:""`
	Version      string   `name:"version" help:"the CalVer of the packages" required:""`
	Release      string   `name:"release" help:"the package release, when a version that already shipped is published again"`
	Maintainer   string   `name:"maintainer" help:"who publishes the packages: Name <address>" required:""`
	Homepage     string   `name:"homepage" help:"the page of the packages"`
	LicenseFile  string   `name:"license-file" help:"the text of the license the packages are published under" required:""`
	Arch         string   `name:"arch" help:"the architecture of the binary: amd64 or arm64" required:""`
	Variant      string   `name:"variant" help:"the variant to build (default: the one keyed by the packaging name)"`
	Formats      []string `name:"formats" help:"the formats to build (default: all)" sep:","`
	Out          string   `name:"out" help:"the directory the packages are written to" required:""`
	SigningKey   string   `name:"signing-key" help:"the GPG key file for deb and rpm (passphrase: NFPM_PASSPHRASE)"`
	MSIXPFX      string   `name:"msix-pfx" help:"the PFX certificate file for msix (passphrase: NFPM_MSIX_PASSPHRASE)"`
	MSIXLogo     string   `name:"msix-logo" help:"the logo file msix requires"`
	SystemConfig string   `name:"system-config" help:"the system configuration the package installs at /etc/charly/charly.yml"`
}

// releasePackage parses the arguments of the call, builds the packages and prints the path of each.
func releasePackage(c sdk.Command) error {
	return sdk.RunInProcCLI(typed, &grammar{}, c.Args, kong.Bind(c), kong.Writers(c.Stdout, c.Stderr))
}

// Run builds the packages. A path the user typed is relative to where the command was typed (D-PROTO-16).
func (g *grammar) Run(c sdk.Command) error {
	at := func(path string) string {
		if path == "" || filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(c.Directory, path)
	}
	node, err := packagekit.LoadPackaging(at(g.Candy))
	if err != nil {
		return fmt.Errorf("%s: load packaging: %w", typed, err)
	}
	pkg := node.Packaging
	if err := pluginPackagesKnown(pkg, g.Variant); err != nil {
		return fmt.Errorf("%s: %w", typed, err)
	}
	if strings.TrimSpace(g.Maintainer) == "" {
		return fmt.Errorf("%s: --maintainer is empty: a package says who publishes it", typed)
	}
	license, err := packagekit.LicenseOf(at(g.LicenseFile))
	if err != nil {
		return fmt.Errorf("%s: %w", typed, err)
	}
	written, err := packagekit.Build(pkg, packagekit.BuildOptions{
		Binary:       at(g.Binary),
		Description:  node.Description,
		Version:      g.Version,
		Release:      g.Release,
		Maintainer:   g.Maintainer,
		Homepage:     g.Homepage,
		License:      license,
		Arch:         g.Arch,
		Variant:      g.Variant,
		Formats:      g.Formats,
		Out:          at(g.Out),
		SigningKey:   at(g.SigningKey),
		MSIXPFX:      at(g.MSIXPFX),
		MSIXLogo:     at(g.MSIXLogo),
		SystemConfig: at(g.SystemConfig),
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
