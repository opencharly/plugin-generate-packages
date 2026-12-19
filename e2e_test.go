package generatepackages

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// TestGeneratePackagesE2E drives the FULL plugin path (runFromArgs → Kong parse →
// runGeneratePackages → sdk/packagekit.Build) against the testdata fixture and
// asserts the packages land with the right structure: one file per requested format,
// the archlinux .PKGINFO carrying the injected optdepends, and the variant's plugin
// set filtered into the package. The deep per-format structure is covered by the
// sdk/packagekit unit tests; this is the plugin's thin end-to-end smoke.
func TestGeneratePackagesE2E(t *testing.T) {
	dir := t.TempDir()
	binary := writeFakeBinary(t, dir)
	plugins := writeFakePlugins(t, dir)
	out := filepath.Join(dir, "dist")

	// Default variant, the three Linux formats (msix is deferred — no Windows binary).
	args := []string{
		"--candy", "testdata/charly.yml",
		"--binary", binary,
		"--plugins", plugins,
		"--version", "2026.225.1200",
		"--arch", "amd64",
		"--formats", "deb,rpm,archlinux",
		"--out", out,
	}
	if err := runFromArgs(args); err != nil {
		t.Fatalf("runFromArgs (default variant): %v", err)
	}
	for _, f := range []string{"charly_2026.225.1200_amd64.deb", "charly-2026.225.1200-1.x86_64.rpm", "charly-2026.225.1200-1-x86_64.pkg.tar.zst"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("expected package %s: %v", f, err)
		}
	}

	// The archlinux .PKGINFO: name/version/arch + the injected optdepends.
	pkginfo, files, links := readPkg(t, filepath.Join(out, "charly-2026.225.1200-1-x86_64.pkg.tar.zst"))
	// depend: the format's own (core) depends ∪ the variant plugins' declared packages.
	for _, want := range []string{"pkgname = charly", "pkgver = 2026.225.1200", "arch = x86_64", "optdepend = libvirt: for VM management", "depend = podman", "depend = gnupg"} {
		if !strings.Contains(pkginfo, want) {
			t.Errorf(".PKGINFO missing %q:\n%s", want, pkginfo)
		}
	}
	// The default variant's plugin set is filtered into the package (the tar file list):
	// the shared host once + a plugin-<word> symlink per plugin + its .providers.
	for _, want := range []string{"usr/bin/charly", "usr/lib/charly/plugins/charly-lib", "usr/lib/charly/plugins/plugin-a", "usr/lib/charly/plugins/plugin-b", "usr/lib/charly/plugins/plugin-a.providers", "usr/lib/charly/plugins/plugin-b.providers"} {
		if !files[want] {
			t.Errorf("package file list missing %q (have %v)", want, sortedKeys(files))
		}
	}
	// Every plugin entry is a symlink to the shared host.
	for _, p := range []string{"plugin-a", "plugin-b"} {
		if got := links["usr/lib/charly/plugins/"+p]; got != "charly-lib" {
			t.Errorf("%s symlink target = %q, want charly-lib (links=%v)", p, got, links)
		}
	}

	// The minimal variant packages as charly-minimal with only plugin-a.
	minOut := filepath.Join(dir, "dist-minimal")
	args = []string{
		"--candy", "testdata/charly.yml",
		"--binary", binary,
		"--plugins", plugins,
		"--version", "2026.225.1200",
		"--arch", "amd64",
		"--variant", "minimal",
		"--formats", "archlinux",
		"--out", minOut,
	}
	if err := runFromArgs(args); err != nil {
		t.Fatalf("runFromArgs (minimal variant): %v", err)
	}
	minPkg := filepath.Join(minOut, "charly-minimal-2026.225.1200-1-x86_64.pkg.tar.zst")
	if _, err := os.Stat(minPkg); err != nil {
		t.Fatalf("expected charly-minimal package: %v", err)
	}
	minInfo, minFiles, _ := readPkg(t, minPkg)
	if !strings.Contains(minInfo, "pkgname = charly-minimal") {
		t.Errorf("minimal .PKGINFO pkgname not charly-minimal:\n%s", minInfo)
	}
	// The variant family is mutually-exclusive over a shared file set: every
	// variant ships /usr/bin/charly + the plugin paths, so the package declares the
	// family relationship that stops a co-install (opencharly/sdk#348) —
	// `provides` (so `Depends: charly` is satisfied by whichever member is installed)
	// and `conflict` (so `pacman -S charly-minimal` over `charly` removes the seat
	// rather than failing on shared files).
	//
	// It must NOT carry a mutual `replaces` (opencharly/sdk#397): a replacer of an
	// INSTALLED member has to be unique, and three members that replace each other
	// make a routine `pacman -Syu` unresolvable — measured live as
	// "charly-full-…-1 and charly-minimal-…-1 are in conflict" (opencharly/layer-charly#23).
	for _, want := range []string{"provides = charly", "conflict = charly"} {
		if !strings.Contains(minInfo, want) {
			t.Errorf("minimal .PKGINFO missing family relationship %q:\n%s", want, minInfo)
		}
	}
	if strings.Contains(minInfo, "replaces = ") {
		t.Errorf("minimal .PKGINFO declares a `replaces`: a mutual replace makes `pacman -Syu` unresolvable (sdk#397)\n%s", minInfo)
	}
	if minFiles["usr/lib/charly/plugins/plugin-b"] {
		t.Errorf("minimal variant leaked plugin-b into the package (have %v)", sortedKeys(minFiles))
	}
	if !minFiles["usr/lib/charly/plugins/plugin-a"] {
		t.Errorf("minimal variant missing plugin-a (have %v)", sortedKeys(minFiles))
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

// writeFakePlugins writes a shared-host plugins dir — one charly-lib host +
// plugin-<word> symlinks to it + their .providers manifests — and returns the dir.
func writeFakePlugins(t *testing.T, dir string) string {
	t.Helper()
	plugins := filepath.Join(dir, "plugins")
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		t.Fatalf("mkdir plugins: %v", err)
	}
	if err := os.WriteFile(filepath.Join(plugins, "charly-lib"), []byte("#!/bin/sh\necho fake host\n"), 0o755); err != nil {
		t.Fatalf("write fake host: %v", err)
	}
	for _, f := range []string{"plugin-a", "plugin-b"} {
		if err := os.Symlink("charly-lib", filepath.Join(plugins, f)); err != nil {
			t.Fatalf("symlink fake plugin %s: %v", f, err)
		}
		if err := os.WriteFile(filepath.Join(plugins, f+".providers"), []byte("verb:"+f+"\n"), 0o644); err != nil {
			t.Fatalf("write fake providers %s: %v", f, err)
		}
	}
	// Each plugin's candy ships beside it, as a charly release ships it
	// (opencharly/charly#1355). plugin-a declares a format-level package, which needs
	// no --os; plugin-b declares none.
	writeFakePluginCandy(t, plugins, "plugin-a", "        package: [gnupg]\n")
	writeFakePluginCandy(t, plugins, "plugin-b", "")
	return plugins
}

// writeFakePluginCandy writes <plugins>/<name>.candy.yml with the given package
// declarations (indented under `candy:`).
func writeFakePluginCandy(t *testing.T, plugins, name, decl string) {
	t.Helper()
	doc := name + ":\n    candy:\n        description: fake plugin\n" + decl
	if err := os.WriteFile(filepath.Join(plugins, name+".candy.yml"), []byte(doc), 0o644); err != nil {
		t.Fatalf("write fake candy %s: %v", name, err)
	}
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
// --release reaches nFPM end to end, and the file name carries it (opencharly/layer-charly#23 —
// the charly packages at 2026.326.1922 must be republished with corrected metadata, and a client
// holding -1 would never see a rewritten -1).
func TestGeneratePackagesReleaseFlag(t *testing.T) {
	binary := writeFakeBinary(t, t.TempDir())
	plugins := writeFakePlugins(t, t.TempDir())
	out := t.TempDir()
	args := []string{
		"--candy", "testdata/charly.yml",
		"--binary", binary,
		"--plugins", plugins,
		"--version", "2026.326.1922",
		"--release", "2",
		"--arch", "amd64",
		"--formats", "archlinux",
		"--out", out,
	}
	if err := runFromArgs(args); err != nil {
		t.Fatalf("runFromArgs (release 2): %v", err)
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

// TestGeneratePackagesOSFlag: a plugin declaring an OS-level section fails the
// build without --os, naming the plugin, and with --os the package depends on that
// section's packages (opencharly/sdk#680 PluginDepends, D-CANDY-6).
func TestGeneratePackagesOSFlag(t *testing.T) {
	dir := t.TempDir()
	binary := writeFakeBinary(t, dir)
	plugins := writeFakePlugins(t, dir)
	writeFakePluginCandy(t, plugins, "plugin-a", "        os_override:\n            arch:\n                package: [pinentry]\n")
	base := []string{
		"--candy", "testdata/charly.yml",
		"--binary", binary,
		"--plugins", plugins,
		"--version", "2026.225.1200",
		"--arch", "amd64",
		"--formats", "archlinux",
	}
	err := runFromArgs(append(append([]string{}, base...), "--out", filepath.Join(dir, "no-os")))
	if err == nil || !strings.Contains(err.Error(), "plugin-a declares OS-level packages") {
		t.Fatalf("without --os: err = %v, want the plugin-a OS-level refusal", err)
	}
	out := filepath.Join(dir, "with-os")
	if err := runFromArgs(append(append([]string{}, base...), "--os", "arch", "--out", out)); err != nil {
		t.Fatalf("with --os arch: %v", err)
	}
	pkginfo, _, _ := readPkg(t, filepath.Join(out, "charly-2026.225.1200-1-x86_64.pkg.tar.zst"))
	for _, want := range []string{"depend = podman", "depend = pinentry"} {
		if !strings.Contains(pkginfo, want) {
			t.Errorf(".PKGINFO missing %q:\n%s", want, pkginfo)
		}
	}
}

// TestGeneratePackagesRefusesRetiredFormats — charly publishes no Alpine or OpenWrt
// package any more (opencharly/opencharly#1419): the command fails on --formats apk
// and --formats ipk instead of writing a package. The fixture still DECLARES both
// formats, so the refusal comes from the unregistered packagers, not a missing entry.
func TestGeneratePackagesRefusesRetiredFormats(t *testing.T) {
	dir := t.TempDir()
	binary := writeFakeBinary(t, dir)
	plugins := writeFakePlugins(t, dir)
	for _, format := range []string{"apk", "ipk"} {
		out := filepath.Join(dir, "dist-"+format)
		err := runFromArgs([]string{
			"--candy", "testdata/charly-retired-formats.yml",
			"--binary", binary,
			"--plugins", plugins,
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
	plugins := writeFakePlugins(t, t.TempDir())
	cfg := filepath.Join(t.TempDir(), "charly-system.yml")
	want := "plugin:\n    box: {repo: opencharly/plugin-box, release: v2026.353.0953}\n"
	if err := os.WriteFile(cfg, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	build := func(extra ...string) string {
		out := t.TempDir()
		args := append([]string{
			"--candy", "testdata/charly.yml", "--binary", binary, "--plugins", plugins,
			"--version", "2026.326.1922", "--arch", "amd64", "--formats", "archlinux", "--out", out,
		}, extra...)
		if err := runFromArgs(args); err != nil {
			t.Fatalf("runFromArgs %v: %v", extra, err)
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
