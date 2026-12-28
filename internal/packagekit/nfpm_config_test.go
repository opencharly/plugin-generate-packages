package packagekit

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/goreleaser/nfpm/v2"
)

// fixtureBinary writes a fake charly binary and returns its path.
func fixtureBinary(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "charly")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\necho charly\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return binary
}

func TestBuildInfo(t *testing.T) {
	binary := fixtureBinary(t)
	pkg := testPackaging()
	opts := BuildOptions{
		Binary:  binary,
		Version: "2026.225.1200",
		Arch:    "amd64",
		Variant: "minimal",
	}

	info, release, err := BuildInfo(pkg, "deb", opts)
	t.Cleanup(release)
	if err != nil {
		t.Fatalf("BuildInfo: %v", err)
	}
	if info.Name != "charly-minimal" {
		t.Errorf("Name = %q, want charly-minimal", info.Name)
	}
	if info.Arch != "amd64" {
		t.Errorf("Arch = %q, want amd64", info.Arch)
	}
	if info.Version != "2026.225.1200" {
		t.Errorf("Version = %q", info.Version)
	}
	if len(info.Contents) != 1 { // the binary carries every built-in plugin (D-PLUG-11)
		t.Fatalf("Contents = %d entries, want the binary alone", len(info.Contents))
	}
	if info.Contents[0].Destination != "/usr/bin/charly" {
		t.Errorf("binary destination = %q", info.Contents[0].Destination)
	}

	// archlinux: the architecture is mapped to the Arch name.
	info, release, err = BuildInfo(pkg, "archlinux", opts)
	t.Cleanup(release)
	if err != nil {
		t.Fatalf("BuildInfo archlinux: %v", err)
	}
	if info.ArchLinux.Arch != "x86_64" {
		t.Errorf("ArchLinux.Arch = %q, want x86_64", info.ArchLinux.Arch)
	}
}

// A release built before 10:00 UTC carries a leading zero, which every package keeps.
func TestBuildInfoKeepsTheCalVerAsWritten(t *testing.T) {
	binary := fixtureBinary(t)
	for _, format := range []string{"deb", "rpm", "archlinux"} {
		info, release, err := BuildInfo(testPackaging(), format, BuildOptions{
			Binary: binary, Version: "2026.347.0634", Arch: "amd64", Variant: "minimal",
		})
		t.Cleanup(release)
		if err != nil {
			t.Fatalf("BuildInfo %s: %v", format, err)
		}
		if got := nfpm.WithDefaults(info).Version; got != "2026.347.0634" {
			t.Errorf("%s: packaged version = %q, want 2026.347.0634", format, got)
		}
	}
}

// A signing key the call names reaches the deb and rpm signature fields; with none, neither is set.
func TestBuildInfoSigningKey(t *testing.T) {
	binary := fixtureBinary(t)
	for _, format := range []string{"deb", "rpm"} {
		signed, release, err := BuildInfo(testPackaging(), format, BuildOptions{
			Binary: binary, Version: "2026.225.1200", Arch: "amd64", Variant: "minimal", SigningKey: "/keys/charly.gpg",
		})
		t.Cleanup(release)
		if err != nil {
			t.Fatalf("BuildInfo %s: %v", format, err)
		}
		if got := keyFile(signed, format); got != "/keys/charly.gpg" {
			t.Errorf("%s Signature.KeyFile = %q, want /keys/charly.gpg", format, got)
		}
		plain, release, err := BuildInfo(testPackaging(), format, BuildOptions{
			Binary: binary, Version: "2026.225.1200", Arch: "amd64", Variant: "minimal",
		})
		t.Cleanup(release)
		if err != nil {
			t.Fatalf("BuildInfo %s: %v", format, err)
		}
		if got := keyFile(plain, format); got != "" {
			t.Errorf("%s Signature.KeyFile = %q with no key, want empty", format, got)
		}
	}
}

// keyFile is the signing key file of the deb or rpm signature section.
func keyFile(info *nfpm.Info, format string) string {
	if format == "deb" {
		return info.Deb.Signature.KeyFile
	}
	return info.RPM.Signature.KeyFile
}

// The packages of a variant are core's own for the format and those of the plugins it names, each once.
func TestBuildInfoDependsOnThePluginsPackages(t *testing.T) {
	pkg := testPackaging()
	pkg.Depend = map[string][]string{"deb": {"podman", "gnupg"}, "rpm": {"podman"}}
	for format, want := range map[string][]string{"deb": {"podman", "gnupg", "pinentry"}, "rpm": {"podman", "gnupg", "pinentry"}} {
		info, release, err := BuildInfo(pkg, format, BuildOptions{
			Binary: fixtureBinary(t), Packages: map[string][]string{"deb": {"gnupg", "pinentry"}, "rpm": {"gnupg", "pinentry"}}, Version: "2026.225.1200", Arch: "amd64",
		})
		t.Cleanup(release)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(info.Depends, want) {
			t.Errorf("%s Depends = %v, want %v", format, info.Depends, want)
		}
	}
}

func TestBuildInfoRefusesAMissingBinary(t *testing.T) {
	_, _, err := BuildInfo(testPackaging(), "deb", BuildOptions{Binary: filepath.Join(t.TempDir(), "charly"), Version: "2026.225.1200", Arch: "amd64"})
	if err == nil {
		t.Fatal("a build without its binary succeeded")
	}
}

func TestBuildInfoVariantRelationships(t *testing.T) {
	binary := fixtureBinary(t)
	pkg := testPackaging()
	// The variant family is mutually-exclusive over a shared file set, so each
	// package must Provides the base name and Conflicts every OTHER family member —
	// otherwise `pacman -S charly-minimal` over `charly` aborts on the shared
	// /usr/bin/charly (the defect this covers). It must NOT declare
	// Replaces: the replacer of an INSTALLED member has to be unique, or a routine
	// `pacman -Syu` finds two candidates and dies inside the transaction, and a
	// flavour is meant to keep its flavour across upgrades. The family is
	// format-derived, so assert it directly.
	for _, format := range []string{"archlinux", "deb", "rpm"} {
		family := pkg.PackageNames()
		for _, variant := range []string{"charly", "full", "minimal"} {
			info, release, err := BuildInfo(pkg, format, BuildOptions{
				Binary: binary, Version: "2026.225.1200",
				Arch: "amd64", Variant: variant,
			})
			t.Cleanup(release)
			if err != nil {
				t.Fatalf("BuildInfo(%s, %q): %v", format, variant, err)
			}
			if !reflect.DeepEqual(info.Provides, []string{"charly"}) {
				t.Errorf("%s/%s Provides = %v, want [charly]", format, variant, info.Provides)
			}
			var want []string
			for _, fam := range family {
				if fam != info.Name {
					want = append(want, fam)
				}
			}
			if !reflect.DeepEqual(info.Conflicts, want) {
				t.Errorf("%s/%s Conflicts = %v, want %v", format, variant, info.Conflicts, want)
			}
			if len(info.Replaces) != 0 {
				t.Errorf("%s/%s Replaces = %v, want none: a mutual replace makes `pacman -Syu` unresolvable for the installed member", format, variant, info.Replaces)
			}
			for _, n := range append(append([]string{}, info.Conflicts...), info.Replaces...) {
				if n == info.Name {
					t.Errorf("%s/%s lists ITSELF (%q) in conflicts/replaces", format, variant, n)
				}
			}
		}
	}

	// The family: the variant keyed by the name is plain `charly`.
	info, release, err := BuildInfo(pkg, "deb", BuildOptions{
		Binary: binary, Version: "2026.225.1200",
		Arch: "amd64", Variant: "minimal",
	})
	t.Cleanup(release)
	if err != nil {
		t.Fatalf("BuildInfo(deb, minimal): %v", err)
	}
	if info.Name != "charly-minimal" {
		t.Fatalf("Name = %q, want charly-minimal", info.Name)
	}
	want := []string{"charly", "charly-full"}
	if !reflect.DeepEqual(info.Conflicts, want) {
		t.Errorf("deb/minimal Conflicts = %v, want %v", info.Conflicts, want)
	}
}

func TestBuildInfoValidate(t *testing.T) {
	binary := fixtureBinary(t)
	pkg := testPackaging()
	opts := BuildOptions{
		Binary:  binary,
		Version: "2026.225.1200",
		Arch:    "amd64",
	}
	info, release, err := BuildInfo(pkg, "deb", opts)
	t.Cleanup(release)
	if err != nil {
		t.Fatalf("BuildInfo: %v", err)
	}
	info = nfpm.WithDefaults(info)
	if err := nfpm.Validate(info); err != nil {
		t.Fatalf("nfpm.Validate: %v", err)
	}
}

// A packaging fix to an already-published version is a NEW pkgrel, not a rewritten -1: the
// artifact changed (corrected metadata) while the upstream version did not, and a client that
// already holds -1 would never see a rewritten file under the same name. Empty means the first
// build.
func TestBuildInfoAppliesThePackageRelease(t *testing.T) {
	binary := fixtureBinary(t)
	pkg := testPackaging()
	base := BuildOptions{Binary: binary, Version: "2026.326.1922", Arch: "amd64", Formats: []string{"archlinux"}}

	first, release, err := BuildInfo(pkg, "archlinux", base)
	t.Cleanup(release)
	if err != nil {
		t.Fatalf("BuildInfo (no release): %v", err)
	}
	if first.Release != "" {
		t.Errorf("Release = %q, want empty: a caller that does not ask for a republish must keep nFPM's own naming (deb carries no suffix, rpm/archlinux -1)", first.Release)
	}

	base.Release = "2"
	second, release, err := BuildInfo(pkg, "archlinux", base)
	t.Cleanup(release)
	if err != nil {
		t.Fatalf("BuildInfo (release 2): %v", err)
	}
	if second.Release != "2" {
		t.Errorf("Release = %q, want \"2\"", second.Release)
	}
	if second.Version != "2026.326.1922" {
		t.Errorf("Version = %q, the upstream version must not move with the release", second.Version)
	}
}
