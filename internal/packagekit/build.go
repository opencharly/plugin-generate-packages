package packagekit

// build.go — call the nfpm packagers (deb/rpm/archlinux) via the
// library API. The blank imports register each packager with nfpm.Get.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/goreleaser/nfpm/v2"
	_ "github.com/goreleaser/nfpm/v2/arch"
	_ "github.com/goreleaser/nfpm/v2/deb"
	_ "github.com/goreleaser/nfpm/v2/rpm"
	"github.com/opencharly/sdk/deploykit"
	"github.com/opencharly/spec/spec"
)

// DeclaredFormats returns the nFPM formats the packaging node's `format` list
// names, in nfpm.Enumerate order.
func DeclaredFormats(pkg *spec.Packaging) []string {
	var out []string
	for _, f := range nfpm.Enumerate() {
		if tag := deploykit.PackageFormatForNFPM(f); tag != "" && slices.Contains(pkg.Format, tag) {
			out = append(out, f)
		}
	}
	return out
}

// Build builds the requested formats for one (variant, arch) and returns the
// written package file paths. Formats defaults to those the packaging node declares; a node
// whose `format` list names no buildable format is refused, naming the list.
func Build(pkg *spec.Packaging, opts BuildOptions) ([]string, error) {
	if len(opts.Formats) == 0 {
		opts.Formats = DeclaredFormats(pkg)
	}
	if len(opts.Formats) == 0 {
		return nil, fmt.Errorf("packaging.format %v names no format this build can build", pkg.Format)
	}
	if err := os.MkdirAll(opts.Out, 0o755); err != nil {
		return nil, fmt.Errorf("create out dir: %w", err)
	}
	var written []string
	for _, format := range opts.Formats {
		path, err := buildOne(pkg, format, opts)
		if err != nil {
			return nil, err
		}
		written = append(written, path)
	}
	return written, nil
}

// buildOne builds a single format and returns the written package path.
func buildOne(pkg *spec.Packaging, format string, opts BuildOptions) (string, error) {
	packager, err := nfpm.Get(format)
	if err != nil {
		return "", err
	}
	info, release, err := buildInfo(pkg, format, opts)
	if err != nil {
		return "", err
	}
	defer release()
	if err := nfpm.Validate(info); err != nil {
		return "", fmt.Errorf("validate %s package: %w", format, err)
	}
	if err := nfpm.PrepareForPackager(info, format); err != nil {
		return "", fmt.Errorf("prepare %s package: %w", format, err)
	}
	path := filepath.Join(opts.Out, packager.ConventionalFileName(info))
	f, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("create %s: %w", path, err)
	}
	if err := packager.Package(info, f); err != nil {
		_ = f.Close() // best-effort close on the error path; the package error is primary
		return "", fmt.Errorf("build %s package: %w", format, err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close %s: %w", path, err)
	}
	return path, nil
}

// buildInfo constructs the nfpm.Info for one (pkg, format, opts) with nFPM's
// defaults. buildOne is the only caller.
func buildInfo(pkg *spec.Packaging, format string, opts BuildOptions) (*nfpm.Info, func(), error) {
	info, release, err := BuildInfo(pkg, format, opts)
	if err != nil {
		return nil, func() {}, err
	}
	return nfpm.WithDefaults(info), release, nil
}
