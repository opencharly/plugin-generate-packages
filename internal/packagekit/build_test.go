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

// TestBuild exercises the full nFPM build for every registered format from a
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

// TestBuildOneAppliesPassphrases proves the buildOne wiring: the env-var
// passphrase must reach the nfpm.Info that buildOne constructs (via buildInfo).
// It fails if the applyPassphrases call is removed from the build path —
// TestApplyPassphrases alone would not catch that, since it exercises the
// helper in isolation.
func TestBuildOneAppliesPassphrases(t *testing.T) {
	t.Setenv("NFPM_PASSPHRASE", "general")
	t.Setenv("NFPM_RPM_PASSPHRASE", "rpm-only")
	binary := fixtureBinary(t)
	opts := BuildOptions{
		Binary:  binary,
		Version: "2026.225.1200",
		Arch:    "amd64",
		Variant: "minimal",
		Out:     t.TempDir(),
	}
	deb, release, err := buildInfo(testPackaging(), "deb", opts)
	t.Cleanup(release)
	if err != nil {
		t.Fatalf("buildInfo(deb): %v", err)
	}
	if deb.Deb.Signature.KeyPassphrase != "general" {
		t.Errorf("deb passphrase = %q, want general (from the buildOne wiring)", deb.Deb.Signature.KeyPassphrase)
	}
	rpm, release, err := buildInfo(testPackaging(), "rpm", opts)
	t.Cleanup(release)
	if err != nil {
		t.Fatalf("buildInfo(rpm): %v", err)
	}
	if rpm.RPM.Signature.KeyPassphrase != "rpm-only" {
		t.Errorf("rpm passphrase = %q, want rpm-only (per-format override)", rpm.RPM.Signature.KeyPassphrase)
	}
}

// TestApplyPassphrases verifies the NFPM_*_PASSPHRASE env vars reach the
// nfpm.Info signing fields (the struct-direct path skips nFPM's Parse-time
// env expansion). Precedence: the general NFPM_PASSPHRASE fills deb/rpm,
// and the per-format override wins.
func TestApplyPassphrases(t *testing.T) {
	t.Setenv("NFPM_PASSPHRASE", "general")
	t.Setenv("NFPM_RPM_PASSPHRASE", "rpm-only")
	t.Setenv("NFPM_MSIX_PASSPHRASE", "msix-only")
	info := &nfpm.Info{}
	applyPassphrases(info)
	if info.Deb.Signature.KeyPassphrase != "general" {
		t.Errorf("deb passphrase = %q, want general", info.Deb.Signature.KeyPassphrase)
	}
	if info.RPM.Signature.KeyPassphrase != "rpm-only" {
		t.Errorf("rpm passphrase = %q, want rpm-only (per-format override)", info.RPM.Signature.KeyPassphrase)
	}
	if info.MSIX.Signature.KeyPassphrase != "msix-only" {
		t.Errorf("msix passphrase = %q, want msix-only", info.MSIX.Signature.KeyPassphrase)
	}
}

// TestBuildRefusesRetiredFormats — charly's packages are deb, rpm and pac;
// Alpine (apk) and OpenWrt (ipk) have no registered nFPM packager, so a request
// for either fails loudly instead of writing a package, and a node's `format`
// list cannot name them.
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
