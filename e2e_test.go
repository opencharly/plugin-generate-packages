package generatepackages

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/opencharly/plugin-generate-packages/params"
	"github.com/opencharly/sdk"
	"github.com/opencharly/spec/spec"
)

// run is one call of the command, typed in this directory.
func run(t *testing.T, flags []string) error {
	t.Helper()
	directory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	a := argsOf(t, append([]string{"--maintainer", "The Hive <packages@example.org>", "--license-file", "LICENSE"}, flags...))
	return releasePackage(context.Background(), sdk.Command{Directory: directory, Stdout: io.Discard, Stderr: io.Discard}, a)
}

// argsOf reads a call written as flags into the argument definition's type.
func argsOf(t *testing.T, flags []string) params.ReleasePackageArgument {
	t.Helper()
	var a params.ReleasePackageArgument
	for i := 0; i < len(flags); i += 2 {
		if i+1 >= len(flags) || !strings.HasPrefix(flags[i], "--") {
			t.Fatalf("flags %v: want --name value pairs", flags)
		}
		value := flags[i+1]
		switch flags[i] {
		case "--candy":
			a.Candy = spec.Text(value)
		case "--binary":
			a.Binary = spec.Text(value)
		case "--version":
			a.Version = spec.Text(value)
		case "--release":
			a.Release = spec.Text(value)
		case "--maintainer":
			a.Maintainer = spec.Text(value)
		case "--homepage":
			a.Homepage = spec.Text(value)
		case "--license-file":
			a.License_file = spec.Text(value)
		case "--arch":
			a.Arch = spec.Text(value)
		case "--variant":
			a.Variant = spec.Text(value)
		case "--formats":
			for _, f := range strings.Split(value, ",") {
				a.Formats = append(a.Formats, spec.Text(f))
			}
		case "--out":
			a.Out = spec.Text(value)
		case "--signing-key":
			a.Signing_key = spec.Text(value)
		case "--msix-pfx":
			a.Msix_pfx = spec.Text(value)
		case "--msix-logo":
			a.Msix_logo = spec.Text(value)
		case "--system-config":
			a.System_config = spec.Text(value)
		default:
			t.Fatalf("unknown flag %s", flags[i])
		}
	}
	return a
}

// TestGeneratePackagesE2E builds the packages of the fixture: one file per format, and the binary as
// the only program in it.
func TestGeneratePackagesE2E(t *testing.T) {
	dir := t.TempDir()
	binary := writeFakeBinary(t, dir)
	out := filepath.Join(dir, "dist")

	// Default variant, the three Linux formats (msix is deferred — no Windows binary).
	args := []string{
		"--candy", "testdata/charly.yml",
		"--binary", binary,
		"--version", "2026.225.1200",
		"--arch", "amd64",
		"--formats", "deb,rpm,archlinux",
		"--out", out,
	}
	if err := run(t, args); err != nil {
		t.Fatalf("releasePackage (default variant): %v", err)
	}
	for _, f := range []string{"charly_2026.225.1200_amd64.deb", "charly-2026.225.1200-1.x86_64.rpm", "charly-2026.225.1200-1-x86_64.pkg.tar.zst"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("expected package %s: %v", f, err)
		}
	}

	// The archlinux .PKGINFO: name/version/arch and the depends.
	pkginfo, files, links := readPkg(t, filepath.Join(out, "charly-2026.225.1200-1-x86_64.pkg.tar.zst"))
	// depend: the format's own (core) depends ∪ the variant plugins' declared packages.
	for _, want := range []string{"pkgname = charly", "pkgver = 2026.225.1200", "arch = x86_64", "depend = podman"} {
		if !strings.Contains(pkginfo, want) {
			t.Errorf(".PKGINFO missing %q:\n%s", want, pkginfo)
		}
	}
	if !files["usr/bin/charly"] || len(links) > 0 {
		t.Errorf("the package ships %v with links %v, want the binary and no plugin beside it", sortedKeys(files), links)
	}

	// The minimal variant packages as charly-minimal.
	minOut := filepath.Join(dir, "dist-minimal")
	args = []string{
		"--candy", "testdata/charly.yml",
		"--binary", binary,
		"--version", "2026.225.1200",
		"--arch", "amd64",
		"--variant", "minimal",
		"--formats", "archlinux",
		"--out", minOut,
	}
	if err := run(t, args); err != nil {
		t.Fatalf("releasePackage (minimal variant): %v", err)
	}
	minPkg := filepath.Join(minOut, "charly-minimal-2026.225.1200-1-x86_64.pkg.tar.zst")
	if _, err := os.Stat(minPkg); err != nil {
		t.Fatalf("expected charly-minimal package: %v", err)
	}
	minInfo, _, _ := readPkg(t, minPkg)
	if !strings.Contains(minInfo, "pkgname = charly-minimal") {
		t.Errorf("minimal .PKGINFO pkgname not charly-minimal:\n%s", minInfo)
	}
	// The variant family is mutually-exclusive over a shared file set: every
	// variant ships /usr/bin/charly, the binary alone, so the package declares the
	// family relationship that stops a co-install —
	// `provides` (so `Depends: charly` is satisfied by whichever member is installed)
	// and `conflict` (so `pacman -S charly-minimal` over `charly` removes the seat
	// rather than failing on shared files).
	//
	// It must NOT carry a mutual `replaces`: a replacer of an INSTALLED member has
	// to be unique, and three members that replace each other make a routine
	// `pacman -Syu` unresolvable ("charly-full-…-1 and charly-minimal-…-1 are in conflict").
	for _, want := range []string{"provides = charly", "conflict = charly"} {
		if !strings.Contains(minInfo, want) {
			t.Errorf("minimal .PKGINFO missing family relationship %q:\n%s", want, minInfo)
		}
	}
	if strings.Contains(minInfo, "replaces = ") {
		t.Errorf("minimal .PKGINFO declares a `replaces`: a mutual replace makes `pacman -Syu` unresolvable\n%s", minInfo)
	}
}

// writeFakeBinary writes a minimal executable "binary" (a shell script) and returns
// its path.
func writeFakeBinary(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "charly")
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho fake charly\n"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	return p
}

// readPkg reads an archlinux .pkg.tar.zst (zstd → tar) and returns the .PKGINFO
// text, the set of entry names in the tar (the package file list), and the
// symlink targets (entry name → linkname).
func readPkg(t *testing.T, pkgPath string) (string, map[string]bool, map[string]string) {
	t.Helper()
	f, err := os.Open(pkgPath)
	if err != nil {
		t.Fatalf("open %s: %v", pkgPath, err)
	}
	defer func() { _ = f.Close() }()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatalf("zstd reader: %v", err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	files := map[string]bool{}
	links := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar next: %v", err)
		}
		files[hdr.Name] = true
		if hdr.Typeflag == tar.TypeSymlink {
			links[hdr.Name] = hdr.Linkname
		}
		if hdr.Name == ".PKGINFO" {
			var buf bytes.Buffer
			if _, err := io.Copy(&buf, tr); err != nil {
				t.Fatalf("read .PKGINFO: %v", err)
			}
			return buf.String(), files, links
		}
	}
	t.Fatalf("no .PKGINFO in %s", pkgPath)
	return "", nil, nil
}

// sortedKeys returns the sorted keys of m for stable error messages.
func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// A republish of an already-shipped version is a new pkgrel, not a rewritten one: the CLI's
// --release reaches nFPM end to end, and the file name carries it; a client holding -1 would
// never see a rewritten -1.
func TestGeneratePackagesReleaseFlag(t *testing.T) {
	binary := writeFakeBinary(t, t.TempDir())
	out := t.TempDir()
	args := []string{
		"--candy", "testdata/charly.yml",
		"--binary", binary,
		"--version", "2026.326.1922",
		"--release", "2",
		"--arch", "amd64",
		"--formats", "archlinux",
		"--out", out,
	}
	if err := run(t, args); err != nil {
		t.Fatalf("releasePackage (release 2): %v", err)
	}
	pkg := filepath.Join(out, "charly-2026.326.1922-2-x86_64.pkg.tar.zst")
	if _, err := os.Stat(pkg); err != nil {
		t.Fatalf("the release did not reach the package name: %v", err)
	}
	info, _, _ := readPkg(t, pkg)
	if !strings.Contains(info, "pkgver = 2026.326.1922-2") {
		t.Errorf(".PKGINFO does not carry the release:\n%s", info)
	}
}

// TestGeneratePackagesRefusesRetiredFormats — charly's packages are deb, rpm and pac:
// the command fails on --formats apk and --formats ipk instead of writing a package.
// The fixture DECLARES both formats, so the refusal comes from the unregistered
// packagers, not a missing entry.
func TestGeneratePackagesRefusesRetiredFormats(t *testing.T) {
	dir := t.TempDir()
	binary := writeFakeBinary(t, dir)
	for _, format := range []string{"apk", "ipk"} {
		out := filepath.Join(dir, "dist-"+format)
		err := run(t, []string{
			"--candy", "testdata/charly-retired-formats.yml",
			"--binary", binary,
			"--version", "2026.225.1200",
			"--arch", "amd64",
			"--formats", format,
			"--out", out,
		})
		if err == nil {
			t.Errorf("--formats %s succeeded; want an error (the %s format is retired)", format, format)
		}
	}
}

// readPkgFile returns the bytes of one entry of an archlinux package (tar.zst).
func readPkgFile(t *testing.T, pkgPath, name string) string {
	t.Helper()
	f, err := os.Open(pkgPath)
	if err != nil {
		t.Fatalf("open %s: %v", pkgPath, err)
	}
	defer func() { _ = f.Close() }()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatalf("zstd reader: %v", err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			t.Fatalf("%s carries no %s", pkgPath, name)
		}
		if err != nil {
			t.Fatalf("tar next: %v", err)
		}
		if hdr.Name != name {
			continue
		}
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, tr); err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return buf.String()
	}
}

// TestGeneratePackagesSystemConfigFlag: --system-config hands the generated system
// configuration to the build, and the package installs those exact bytes at
// /etc/charly/charly.yml (D-PLUG-5); a build handed none ships none.
func TestGeneratePackagesSystemConfigFlag(t *testing.T) {
	binary := writeFakeBinary(t, t.TempDir())
	cfg := filepath.Join(t.TempDir(), "charly-system.yml")
	want := "plugin:\n    box: {repo: opencharly/plugin-box, release: v2026.353.0953}\n"
	if err := os.WriteFile(cfg, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	build := func(extra ...string) string {
		out := t.TempDir()
		args := append([]string{
			"--candy", "testdata/charly.yml", "--binary", binary, "--version", "2026.326.1922", "--arch", "amd64", "--formats", "archlinux", "--out", out,
		}, extra...)
		if err := run(t, args); err != nil {
			t.Fatalf("releasePackage %v: %v", extra, err)
		}
		return filepath.Join(out, "charly-2026.326.1922-1-x86_64.pkg.tar.zst")
	}
	with := build("--system-config", cfg)
	if got := readPkgFile(t, with, "etc/charly/charly.yml"); got != want {
		t.Errorf("the package carries %q at /etc/charly/charly.yml, want the handed bytes %q", got, want)
	}
	_, files, _ := readPkg(t, build())
	if files["etc/charly/charly.yml"] {
		t.Error("a build handed no system configuration still ships /etc/charly/charly.yml")
	}
}

// A variant that names plugins needs their OS packages (D-CANDY-6). Without them the command writes
// nothing, rather than a package that lacks them.
func TestReleasePackageRefusesAVariantWhosePackagesItCannotKnow(t *testing.T) {
	dir := t.TempDir()
	doc := filepath.Join(dir, "charly.yml")
	if err := os.WriteFile(doc, []byte("fixture-packaging:\n    packaging:\n        name: charly\n        format: [deb]\n        variant:\n            charly: {depend: [secret]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "dist")
	err := run(t, []string{"--candy", doc, "--binary", writeFakeBinary(t, dir), "--version", "2026.225.1200", "--arch", "amd64", "--formats", "deb", "--out", out})
	if err == nil || !strings.Contains(err.Error(), "secret") {
		t.Errorf("err = %v, want one that names the plugin", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the refused build wrote its output directory")
	}
}

// A variant naming plugins in its `plugin` list needs their OS packages (D-CANDY-6) too; without them
// the command writes nothing.
func TestReleasePackageRefusesAVariantWhosePluginListItCannotKnow(t *testing.T) {
	dir := t.TempDir()
	doc := filepath.Join(dir, "charly.yml")
	if err := os.WriteFile(doc, []byte("fixture-packaging:\n    packaging:\n        name: charly\n        format: [deb]\n        variant:\n            charly: {plugin: [secret]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "dist")
	err := run(t, []string{"--candy", doc, "--binary", writeFakeBinary(t, dir), "--version", "2026.225.1200", "--arch", "amd64", "--formats", "deb", "--out", out})
	if err == nil || !strings.Contains(err.Error(), "secret") {
		t.Errorf("err = %v, want one that names the plugin", err)
	}
}

// An unknown variant fails naming it, rather than building nothing or the default.
func TestReleasePackageRefusesAnUnknownVariant(t *testing.T) {
	dir := t.TempDir()
	err := run(t, []string{"--candy", "testdata/charly.yml", "--binary", writeFakeBinary(t, dir), "--version", "2026.225.1200", "--arch", "amd64", "--variant", "nope", "--out", filepath.Join(dir, "dist")})
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("err = %v, want one naming the unknown variant", err)
	}
}

// A path is relative to where the command was typed, and the package paths go to the call's output (D-PROTO-10, D-PROTO-16).
func TestReleasePackageWorksWhereItWasTyped(t *testing.T) {
	dir := t.TempDir()
	writeFakeBinary(t, dir)
	fixture, err := os.ReadFile("testdata/charly.yml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "charly.yml"), fixture, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte(ownLicense(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	err = releasePackage(context.Background(), sdk.Command{
		Directory: dir, Stdout: &stdout, Stderr: io.Discard,
	}, params.ReleasePackageArgument{
		Candy: "charly.yml", Binary: "charly", Version: "2026.225.1200", Arch: "amd64", Out: "dist",
		Maintainer: "The Hive <packages@example.org>", License_file: "LICENSE", Formats: []spec.Text{"deb"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "dist", "charly_2026.225.1200_amd64.deb")
	if got := strings.TrimSpace(stdout.String()); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Error(err)
	}
}
