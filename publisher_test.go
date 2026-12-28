package generatepackages

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opencharly/plugin-generate-packages/params"
	"github.com/opencharly/sdk"
	"github.com/opencharly/spec/spec"
)

// publish builds the fixture's package in the given formats and returns the directory it is in.
func publish(t *testing.T, formats, maintainer, license string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte(license), 0o600); err != nil {
		t.Fatal(err)
	}
	candy, err := filepath.Abs("testdata/charly.yml")
	if err != nil {
		t.Fatal(err)
	}
	writeFakeBinary(t, dir)
	var out strings.Builder
	return filepath.Join(dir, "dist"), releasePackage(context.Background(), sdk.Command{
		Directory: dir, Stdout: &out, Stderr: &out,
	}, params.ReleasePackageArgument{
		Candy: spec.Text(candy), Binary: "charly", Version: "2026.225.1200", Arch: "amd64", Out: "dist",
		Maintainer: spec.Text(maintainer), Homepage: "https://example.org/charly", License_file: "LICENSE",
		Formats: []spec.Text{spec.Text(formats)},
	})
}

func ownLicense(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile("LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestAnArchPackageSaysWhoPublishesIt(t *testing.T) {
	out, err := publish(t, "archlinux", "The Hive <packages@example.org>", ownLicense(t))
	if err != nil {
		t.Fatal(err)
	}
	info, _, _ := readPkg(t, filepath.Join(out, "charly-2026.225.1200-1-x86_64.pkg.tar.zst"))
	for _, want := range []string{"packager = The Hive <packages@example.org>", "url = https://example.org/charly", "license = MIT"} {
		if !strings.Contains(info, want+"\n") {
			t.Errorf(".PKGINFO lacks %q:\n%s", want, info)
		}
	}
}

func TestADebPackageSaysWhoPublishesIt(t *testing.T) {
	tool, err := exec.LookPath("dpkg-deb")
	if err != nil {
		t.Skip("dpkg-deb is not installed")
	}
	out, err := publish(t, "deb", "The Hive <packages@example.org>", ownLicense(t))
	if err != nil {
		t.Fatal(err)
	}
	fields, err := exec.Command(tool, "-f", filepath.Join(out, "charly_2026.225.1200_amd64.deb"), "Maintainer", "Homepage").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(fields), "Maintainer: The Hive <packages@example.org>\nHomepage: https://example.org/charly\n"; got != want {
		t.Errorf("the control file says %q, want %q", got, want)
	}
}

// The packages carry the packaging node's own description: the Arch .PKGINFO's pkgdesc and the
// deb control's Description (D-CANDY-11).
func TestThePackagesCarryTheNodesDescription(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "charly.yml"), []byte("fixture-packaging:\n    description: The hive packaging fixture.\n    packaging:\n        name: charly\n        format: [deb, pac]\n        variant:\n            charly: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte(ownLicense(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFakeBinary(t, dir)
	var out strings.Builder
	if err := releasePackage(context.Background(), sdk.Command{Directory: dir, Stdout: &out, Stderr: &out}, params.ReleasePackageArgument{
		Candy: "charly.yml", Binary: "charly", Version: "2026.225.1200", Arch: "amd64", Out: "dist",
		Maintainer: "The Hive <packages@example.org>", License_file: "LICENSE",
		Formats: []spec.Text{"deb", "archlinux"},
	}); err != nil {
		t.Fatalf("releasePackage: %v\n%s", err, out.String())
	}
	info, _, _ := readPkg(t, filepath.Join(dir, "dist", "charly-2026.225.1200-1-x86_64.pkg.tar.zst"))
	if !strings.Contains(info, "pkgdesc = The hive packaging fixture.\n") {
		t.Errorf(".PKGINFO lacks the node's description:\n%s", info)
	}
	control := readDebControl(t, filepath.Join(dir, "dist", "charly_2026.225.1200_amd64.deb"))
	if !strings.Contains(control, "Description: The hive packaging fixture.") {
		t.Errorf("deb control lacks the node's description:\n%s", control)
	}
}

func TestAPackageWithoutAPublisherOrALicenseIsRefused(t *testing.T) {
	mit := ownLicense(t)
	for name, c := range map[string]struct{ maintainer, license, want string }{
		"no publisher":  {" ", mit, "--maintainer is empty"},
		"no license":    {"x", "All rights reserved.\n", "exactly one known license"},
		"mostly prose":  {"x", mit + strings.Repeat("Some more words that are no license at all. ", 200), "exactly one known license"},
		"only the link": {"x", "https://opensource.org/licenses/MIT\n", "exactly one known license"},
		"two licenses":  {"x", mit + "\n" + mit, "exactly one known license"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := publish(t, "deb", c.maintainer, c.license)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("a refused build left %s", out)
			}
		})
	}
}
