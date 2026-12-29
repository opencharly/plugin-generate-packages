package packagekit

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goreleaser/nfpm/v2"
	"github.com/klauspost/compress/zstd"
)

// readPkgInfo returns the .PKGINFO of an Arch package.
func readPkgInfo(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zstd.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Name == ".PKGINFO" {
			data, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
	}
	t.Fatal("no .PKGINFO found")
	return ""
}

// TestBuild exercises the full nFPM build for deb, rpm and archlinux from a
// fixture packaging section + binary, and asserts the written
// package structure (contents + deps + variant relationships).
func TestBuild(t *testing.T) {
	binary := fixtureBinary(t)
	pkg := testPackaging()
	out := t.TempDir()
	opts := BuildOptions{
		Binary:  binary,
		Version: "2026.225.1200",
		Arch:    "amd64",
		Variant: "minimal",
		Formats: []string{"deb", "rpm", "archlinux"},
		Out:     out,
	}
	written, err := Build(pkg, opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(written) != 3 {
		t.Fatalf("written = %d packages, want 3", len(written))
	}
	for _, path := range written {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("written package %s: %v", path, err)
		}
	}
	var archPkg string
	for _, path := range written {
		if strings.HasSuffix(path, ".pkg.tar.zst") {
			archPkg = path
		}
	}
	if archPkg == "" {
		t.Fatal("no archlinux package written")
	}
	got := readPkgInfo(t, archPkg)
	// The variant relationships, asserted at the ARTIFACT boundary: the written
	// package's own .PKGINFO must refuse co-install with its siblings and must NOT
	// declare a replace. A mutual replace makes a routine `pacman -Syu` unresolvable
	// for the installed member — pacman finds two sibling replacers and the
	// transaction dies:
	//     error: unresolvable package conflicts detected
	//     :: charly-full-<ver> and charly-minimal-<ver> are in conflict
	if !strings.Contains(got, "provides = charly") {
		t.Errorf("archlinux package must Provides the base name:\n%s", got)
	}
	for _, sibling := range []string{"charly", "charly-full"} {
		if !strings.Contains(got, "conflict = "+sibling) {
			t.Errorf("archlinux package must Conflict %s:\n%s", sibling, got)
		}
	}
	if strings.Contains(got, "\nreplaces = ") {
		t.Errorf("archlinux package must NOT declare replaces (a mutual replace makes `-Syu` unresolvable):\n%s", got)
	}
}

// TestBuildNameVariant builds the variant keyed by the packaging name (plain `charly`).
func TestBuildNameVariant(t *testing.T) {
	binary := fixtureBinary(t)
	pkg := testPackaging()
	out := t.TempDir()
	opts := BuildOptions{
		Binary:  binary,
		Version: "2026.225.1200",
		Arch:    "amd64",
		Formats: []string{"deb"},
		Out:     out,
	}
	written, err := Build(pkg, opts)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(written) != 1 {
		t.Fatalf("written = %d, want 1", len(written))
	}
	if !strings.Contains(filepath.Base(written[0]), "charly_2026.225.1200") {
		t.Errorf("name-variant package name = %s, want charly_2026.225.1200", filepath.Base(written[0]))
	}
}

// TestBuildRefusesRetiredFormats — charly's packages are deb, rpm and pac;
// Alpine (apk) and OpenWrt (ipk) have no registered nFPM packager, so a request
// for either fails loudly instead of writing a package, though a node's `format`
// list may name them.
func TestBuildRefusesRetiredFormats(t *testing.T) {
	binary := fixtureBinary(t)
	for _, format := range []string{"apk", "ipk"} {
		_, err := Build(testPackaging(), BuildOptions{
			Binary: binary, Version: "2026.225.1200",
			Arch: "amd64", Variant: "minimal", Formats: []string{format}, Out: t.TempDir(),
		})
		if err == nil {
			t.Errorf("Build(%s) succeeded; want an error (the %s packager is retired)", format, format)
		}
	}
	for _, f := range nfpm.Enumerate() {
		if f == "apk" || f == "ipk" {
			t.Errorf("nfpm.Enumerate() still registers %q", f)
		}
	}
}

// A packaging node whose `format` list names no buildable format, called with no Formats, is
// refused naming the list: nothing is built silently.
func TestBuildRefusesAPackagingWithNoBuildableFormat(t *testing.T) {
	pkg := testPackaging()
	pkg.Format = []string{"apk", "ipk"}
	_, err := Build(pkg, BuildOptions{Binary: fixtureBinary(t), Version: "2026.225.1200", Arch: "amd64", Variant: "minimal", Out: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "apk") {
		t.Errorf("err = %v, want one naming the format list", err)
	}
}

// Build with no Formats builds the formats the packaging node's `format` list declares.
func TestBuildUsesTheDeclaredFormats(t *testing.T) {
	written, err := Build(testPackaging(), BuildOptions{
		Binary: fixtureBinary(t), Version: "2026.225.1200", Arch: "amd64", Variant: "minimal", Out: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(written) != 3 {
		t.Fatalf("written = %d packages, want 3 (deb, rpm, archlinux from the node's format list)", len(written))
	}
}
