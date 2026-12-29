package generatepackages

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/grpc"

	"github.com/opencharly/sdk"
	"github.com/opencharly/sdk/plugintest"
	"github.com/opencharly/spec/callerror"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

const (
	secretRepo = "github.com/opencharly/plugin-secret"
	secretRev  = "1111111111111111111111111111111111111111"
	doctorRepo = "github.com/opencharly/plugin-doctor"
	doctorRev  = "2222222222222222222222222222222222222222"
)

// storeNodes is an answer of the `node` store: two plugins' candy nodes, each with its project's
// repository and rev (D-PROTO-21), and the four os nodes (D-SRC-2).
const storeNodes = `{
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"description": "d", "module": "` + secretRepo + `", "package": ["gnupg"], "os_override": {"fedora": {"package": ["gnupg2"]}, "debian": {"package": ["gnupg", "pinentry-curses"]}}}, "reference": {}, "file": {}},
  "doctor.plugin-doctor": {"identity": "plugin-doctor", "kind": "candy", "repo": "` + doctorRepo + `", "rev": "` + doctorRev + `", "body": {"description": "d", "module": "` + doctorRepo + `"}, "reference": {}, "file": {}},
  "debian.debian-13": {"identity": "debian-13", "kind": "os", "body": {"description": "d", "family": "debian", "package_manager": "apt", "init": {}}, "reference": {}, "file": {}},
  "ubuntu.ubuntu-26-04": {"identity": "ubuntu-26-04", "kind": "os", "body": {"description": "d", "family": "ubuntu", "inherit": ["debian"], "package_manager": "apt", "init": {}}, "reference": {}, "file": {}},
  "fedora.fedora-43": {"identity": "fedora-43", "kind": "os", "body": {"description": "d", "family": "fedora", "package_manager": "dnf", "init": {}}, "reference": {}, "file": {}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch", "package_manager": "pacman", "init": {}}, "reference": {}, "file": {}}
}`

// closureJSON is the plugin closure core resolved for storeNodes (D-PLUG-6): the secret and
// doctor plugins, each with its word-role key.
const closureJSON = `{"plugin": [
  {"word": "secret", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "via": [[]], "provide": ["type:secret"], "used": true, "run": "binary"},
  {"word": "doctor", "repo": "` + doctorRepo + `", "rev": "` + doctorRev + `", "via": [[]], "provide": ["subcommand:doctor"], "used": true, "run": "binary"}
]}`

// closure decodes a #ClosureOutput answer into its plugin list.
func closure(t *testing.T, raw string) []spec.ClosurePlugin {
	t.Helper()
	var out spec.ClosureOutput
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode the closure answer: %v", err)
	}
	if out.Plugin == nil {
		t.Fatalf("closure %s: no plugin list", raw)
	}
	return out.Plugin
}

// nodeSet decodes a #NodeSet answer.
func nodeSet(t *testing.T, raw string) spec.NodeSet {
	t.Helper()
	var nodes spec.NodeSet
	if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
		t.Fatalf("decode the node store answer: %v", err)
	}
	return nodes
}

// withoutNodes deletes the named entries from the node store answer.
func withoutNodes(t *testing.T, raw string, names ...string) spec.NodeSet {
	t.Helper()
	nodes := nodeSet(t, raw)
	for _, name := range names {
		delete(nodes, name)
	}
	return nodes
}

// testPackaging is the packaging node's packaging block with two plugin-naming variants.
func testPackaging() *spec.Packaging {
	return &spec.Packaging{
		Name:   "charly",
		Format: []string{"deb", "rpm", "pac"},
		Variant: map[string]*spec.PackagingVariant{
			"charly":  {Depend: []string{"doctor", "secret"}},
			"shipped": {Plugin: []string{"secret"}},
		},
	}
}

// The os node the call names with --os is the one the plugins' packages resolve against (D-SRC-2):
// its own name (debian-13) or its family (debian, fedora, arch) selects it, and the first
// os_override key that names it stands in the place of the plugin's list (D-CANDY-6).
func TestTheTargetOsIsTheNamedNode(t *testing.T) {
	pkg := testPackaging()
	for _, c := range []struct {
		osName, format string
		want           []string
	}{
		{"debian", "deb", []string{"gnupg", "pinentry-curses"}},
		{"debian-13", "deb", []string{"gnupg", "pinentry-curses"}},
		{"fedora", "rpm", []string{"gnupg2"}},
		{"arch", "archlinux", []string{"gnupg"}},
	} {
		got, err := resolveVariantPackages("charly", pkg.Variant["charly"], c.osName, []string{c.format}, closure(t, closureJSON), nodeSet(t, storeNodes))
		if err != nil {
			t.Errorf("os %s: %v", c.osName, err)
			continue
		}
		if !reflect.DeepEqual(got[c.format], c.want) {
			t.Errorf("os %s, format %s: packages = %v, want %v", c.osName, c.format, got[c.format], c.want)
		}
	}
}

// A variant's `plugin` list is read like its `depend` list (D-CANDY-6): both name plugins by word,
// and the packages resolve against the os node --os names.
func TestThePluginListIsRead(t *testing.T) {
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "debian", []string{"deb"}, closure(t, closureJSON), nodeSet(t, storeNodes))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg", "pinentry-curses"}; !reflect.DeepEqual(got["deb"], want) {
		t.Errorf("packages = %v, want %v", got["deb"], want)
	}
}

// A family name selects its os node; an os node that inherits the debian node's words resolves the
// debian override through the inherited word even with no debian node in the load (D-SRC-2).
func TestAFamilyNameSelectsItsOsNodeAndInheritsItsWords(t *testing.T) {
	pkg := testPackaging()
	nodes := withoutNodes(t, storeNodes, "debian.debian-13", "fedora.fedora-43", "arch.arch")
	got, err := resolveVariantPackages("charly", pkg.Variant["charly"], "ubuntu", []string{"deb"}, closure(t, closureJSON), nodes)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg", "pinentry-curses"}; !reflect.DeepEqual(got["deb"], want) {
		t.Errorf("deb packages = %v, want %v", got["deb"], want)
	}
}

// An os name the load does not hold is an error naming it; nothing is built on a guess.
func TestAMissingOsNodeNamesTheArgument(t *testing.T) {
	pkg := testPackaging()
	_, err := resolveVariantPackages("charly", pkg.Variant["charly"], "solaris", []string{"deb"}, closure(t, closureJSON), nodeSet(t, storeNodes))
	if err == nil || !strings.Contains(err.Error(), "solaris") {
		t.Errorf("err = %v, want one naming solaris", err)
	}
}

// A variant that names plugins asks the call for the target os node with --os: none named is an
// error saying so (D-LAW-5: no hidden default).
func TestANamedVariantNeedsTheOsArgument(t *testing.T) {
	pkg := testPackaging()
	_, err := resolveVariantPackages("charly", pkg.Variant["charly"], "", []string{"deb"}, closure(t, closureJSON), nodeSet(t, storeNodes))
	if err == nil || !strings.Contains(err.Error(), "name the target os node or family with --os") {
		t.Errorf("err = %v, want one naming --os", err)
	}
}

// A plugin word the project's plugin closure does not serve is an error naming it (D-PLUG-8): no
// package goes out without its plugins' packages.
func TestAMissingPluginIsNamed(t *testing.T) {
	v := &spec.PackagingVariant{Depend: []string{"doctor", "absent"}}
	_, err := resolveVariantPackages("charly", v, "debian", []string{"deb"}, closure(t, closureJSON), nodeSet(t, storeNodes))
	if err == nil || !strings.Contains(err.Error(), "absent") || !strings.Contains(err.Error(), "closure") {
		t.Errorf("err = %v, want one naming the absent plugin and the closure", err)
	}
}

// A manager package is no OS package (D-CANDY-6): the plugin's `package:` names OS packages only.
func TestAManagerPackageIsRefused(t *testing.T) {
	raw := `{"secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["pip:requests"]}}, "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, closureJSON), nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "pip:requests") {
		t.Errorf("err = %v, want one naming the manager package", err)
	}
}

// A format with no package-format tag declares no plugin packages, so no os is needed for it
// (D-CANDY-6).
func TestAFormatWithNoPackageFormatTagNeedsNoOsNode(t *testing.T) {
	pkg := testPackaging()
	got, err := resolveVariantPackages("charly", pkg.Variant["charly"], "", []string{"apk"}, closure(t, closureJSON), withoutNodes(t, storeNodes, "debian.debian-13", "ubuntu.ubuntu-26-04", "fedora.fedora-43", "arch.arch"))
	if err != nil || len(got) != 0 {
		t.Errorf("packages = %v, err = %v, want none and no error", got, err)
	}
}

// Two os nodes with one own name are an ambiguity, not a pick: the call fails naming both.
func TestTwoOsNodesWithANameAreRefused(t *testing.T) {
	raw := `{
  "a.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "one"}},
  "b.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "two"}},
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"]}}
}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, closureJSON), nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "2 os nodes named arch") {
		t.Errorf("err = %v, want one naming both nodes of the arch name", err)
	}
}

// Two os nodes of one family are an ambiguity too: the call fails naming them.
func TestTwoOsNodesOfAFamilyAreRefused(t *testing.T) {
	raw := `{
  "fedora-43.fedora-43": {"identity": "fedora-43", "kind": "os", "body": {"description": "d", "family": "fedora"}},
  "fedora-44.fedora-44": {"identity": "fedora-44", "kind": "os", "body": {"description": "d", "family": "fedora"}},
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"]}}
}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "fedora", []string{"rpm"}, closure(t, closureJSON), nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "family fedora") || !strings.Contains(err.Error(), "fedora-43") || !strings.Contains(err.Error(), "fedora-44") {
		t.Errorf("err = %v, want one naming the family and both nodes", err)
	}
}

// An os name the load does not hold is refused by name: no pick is invented for a name nobody
// supplied.
func TestANameWithNoOsNodeIsRefused(t *testing.T) {
	if _, err := targetOS(nil, "apk"); err == nil || !strings.Contains(err.Error(), "apk") {
		t.Errorf("err = %v, want one naming apk", err)
	}
}

// Only a plugin candy — one with `module:` — is a plugin: a candy of the same repository with no
// `module:` is not the plugin's candy, and the command fails telling which repository it sought.
func TestANonPluginCandyIsNoPlugin(t *testing.T) {
	raw := `{
  "web": {"identity": "web", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"description": "d", "package": ["nginx"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	candies, _, err := readNodes(nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(candies) != 0 {
		t.Errorf("a non-plugin candy was taken for a plugin candy: %v", candies)
	}
	pkg := testPackaging()
	_, err = resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, closureJSON), nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), secretRepo) {
		t.Errorf("err = %v, want one naming the repository %s", err, secretRepo)
	}
}

// A plugin of the closure whose candy the node store does not hold is an error naming the
// repository (D-PROTO-21).
func TestAClosurePluginWhoseCandyIsNotInTheStore(t *testing.T) {
	pkg := testPackaging()
	nodes := withoutNodes(t, storeNodes, "secret.plugin-secret")
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, closureJSON), nodes)
	if err == nil || !strings.Contains(err.Error(), "holds no candy") || !strings.Contains(err.Error(), secretRepo) {
		t.Errorf("err = %v, want one saying the store holds no candy of %s", err, secretRepo)
	}
}

// Two closure plugins serving one word are an error naming both repositories; nothing is picked.
func TestTwoClosurePluginsServingOneWordAreRefused(t *testing.T) {
	raw := `{"plugin": [
  {"word": "secret", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "via": [[]], "provide": ["type:secret"], "used": true, "run": "binary"},
  {"word": "secret", "repo": "github.com/opencharly/plugin-other", "rev": "` + doctorRev + `", "via": [[]], "provide": ["type:secret"], "used": true, "run": "binary"}
]}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, raw), nodeSet(t, storeNodes))
	if err == nil || !strings.Contains(err.Error(), secretRepo) || !strings.Contains(err.Error(), "plugin-other") {
		t.Errorf("err = %v, want one naming both repositories", err)
	}
}

// The plugin's candy is matched by its repository and rev: a candy at another rev is not it.
func TestAPluginCandyIsMatchedByRepoAndRev(t *testing.T) {
	raw := `{
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + doctorRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	pkg := testPackaging()
	if _, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, closureJSON), nodeSet(t, raw)); err == nil || !strings.Contains(err.Error(), "holds no candy") || !strings.Contains(err.Error(), secretRepo) {
		t.Errorf("err = %v, want one saying the store holds no candy of %s at its rev", err, secretRepo)
	}
}

// The keys follow an os node's inherited word to the os node of that name and add what that node
// declares — its family and its own inherited words — in order (D-SRC-2).
func TestAnInheritedWordAddsTheNamedOsNodesKeys(t *testing.T) {
	raw := `{
  "fedora-43.fedora-43": {"identity": "fedora-43", "kind": "os", "body": {"description": "d", "family": "fedora", "inherit": ["rhel"]}},
  "rhel.rhel": {"identity": "rhel", "kind": "os", "body": {"description": "d", "family": "rhelbase", "inherit": ["centos"]}},
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"], "os_override": {"centos": {"package": ["gnupg-centos"]}}}}
}`
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "fedora", []string{"rpm"}, closure(t, closureJSON), nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg-centos"}; !reflect.DeepEqual(got["rpm"], want) {
		t.Errorf("rpm packages = %v, want %v from the key the inherited rhel node's own inherit adds", got["rpm"], want)
	}
}

// The first key of the target os node that the plugin's `os_override:` holds stands in the place
// of its `package:` list, most specific first (D-CANDY-6, D-SRC-2): ubuntu wins over the debian
// override it inherits.
func TestTheFirstMatchingOverrideKeyWins(t *testing.T) {
	raw := `{
  "ubuntu.ubuntu-26-04": {"identity": "ubuntu-26-04", "kind": "os", "body": {"description": "d", "family": "ubuntu", "inherit": ["debian"]}},
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"], "os_override": {"ubuntu": {"package": ["gnupg-ubuntu"]}, "debian": {"package": ["gnupg-debian"]}}}}
}`
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "ubuntu", []string{"deb"}, closure(t, closureJSON), nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg-ubuntu"}; !reflect.DeepEqual(got["deb"], want) {
		t.Errorf("deb packages = %v, want %v from the more specific ubuntu override", got["deb"], want)
	}
}

// The packages of the plugins a variant names are a union, each package once (D-CANDY-6): a
// package two plugins name, or one plugin lists twice, appears once.
func TestAPackageIsListedOnce(t *testing.T) {
	raw := `{
  "a.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"]}},
  "b.plugin-clean": {"identity": "plugin-clean", "kind": "candy", "repo": "github.com/opencharly/plugin-clean", "rev": "3333333333333333333333333333333333333333", "body": {"module": "github.com/opencharly/plugin-clean", "package": ["gnupg", "bash", "gnupg"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	cl := `{"plugin": [
  {"word": "secret", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "via": [[]], "provide": ["type:secret"], "used": true, "run": "binary"},
  {"word": "clean", "repo": "github.com/opencharly/plugin-clean", "rev": "3333333333333333333333333333333333333333", "via": [[]], "provide": ["subcommand:clean"], "used": true, "run": "binary"}
]}`
	v := &spec.PackagingVariant{Depend: []string{"secret", "clean"}}
	got, err := resolveVariantPackages("x", v, "arch", []string{"archlinux"}, closure(t, cl), nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg", "bash"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v, each once", got["archlinux"], want)
	}
}

// A word a variant lists in both `plugin:` and `depend:` is one plugin, named once.
func TestAWordInBothListsIsNamedOnce(t *testing.T) {
	got := namedPlugins(&spec.PackagingVariant{Plugin: []string{"secret"}, Depend: []string{"secret", "doctor"}})
	if want := []string{"secret", "doctor"}; !reflect.DeepEqual(got, want) {
		t.Errorf("namedPlugins = %v, want %v", got, want)
	}
}

// An os node with an empty family adds no empty key: an `os_override:` entry keyed `""` never
// applies.
func TestAnEmptyFamilyKeyIsIgnored(t *testing.T) {
	raw := `{
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": ""}},
  "a.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"], "os_override": {"": {"package": ["gnupg-empty"]}}}}
}`
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, closureJSON), nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v", got["archlinux"], want)
	}
}

// An os_override entry that names no packages leaves the plugin's own `package:` list standing
// (D-CANDY-6).
func TestAnOverrideWithoutPackagesLeavesThePluginsList(t *testing.T) {
	raw := `{
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"], "os_override": {"arch": {"var": {"FOO": "bar"}}}}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, closureJSON), nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v from the plugin's own list", got["archlinux"], want)
	}
}

// A plugin word is compared as it is written (D-NAME-2, D-LAW-1): the closure serves
// `release_package`, so a variant naming `release-package` does not find it, and one naming
// `release_package` does.
func TestAWordIsComparedAsWritten(t *testing.T) {
	raw := `{
  "rel.plugin-generate-packages": {"identity": "plugin-generate-packages", "kind": "candy", "repo": "github.com/opencharly/plugin-generate-packages", "rev": "` + secretRev + `", "body": {"module": "github.com/opencharly/plugin-generate-packages", "package": ["gnupg"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	cl := `{"plugin": [{"word": "release_package", "repo": "github.com/opencharly/plugin-generate-packages", "rev": "` + secretRev + `", "via": [[]], "provide": ["subcommand:release_package"], "used": true, "run": "binary"}]}`
	hyphen := &spec.PackagingVariant{Plugin: []string{"release-package"}}
	if _, err := resolveVariantPackages("shipped", hyphen, "arch", []string{"archlinux"}, closure(t, cl), nodeSet(t, raw)); err == nil || !strings.Contains(err.Error(), "release-package") {
		t.Errorf("err = %v, want one naming release-package as not served by the closure", err)
	}
	exact := &spec.PackagingVariant{Plugin: []string{"release_package"}}
	got, err := resolveVariantPackages("shipped", exact, "arch", []string{"archlinux"}, closure(t, cl), nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v", got["archlinux"], want)
	}
}

// An api name is no plugin word (D-LAW-10): a variant naming an api a closure plugin provides does
// not resolve that plugin; only the word role classes do.
func TestAnApiNameIsNoPluginWord(t *testing.T) {
	raw := `{
  "pod.plugin-podman": {"identity": "plugin-podman", "kind": "candy", "repo": "github.com/opencharly/plugin-podman", "rev": "` + secretRev + `", "body": {"module": "github.com/opencharly/plugin-podman", "package": ["gnupg"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	cl := `{"plugin": [{"word": "podman", "repo": "github.com/opencharly/plugin-podman", "rev": "` + secretRev + `", "via": [[]], "provide": ["driver:podman", "api:image_load"], "used": true, "run": "binary"}]}`
	api := &spec.PackagingVariant{Depend: []string{"image_load"}}
	if _, err := resolveVariantPackages("shipped", api, "arch", []string{"archlinux"}, closure(t, cl), nodeSet(t, raw)); err == nil || !strings.Contains(err.Error(), "image_load") {
		t.Errorf("err = %v, want one naming image_load as not a plugin word", err)
	}
	word := &spec.PackagingVariant{Depend: []string{"podman"}}
	got, err := resolveVariantPackages("shipped", word, "arch", []string{"archlinux"}, closure(t, cl), nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v from the driver word", got["archlinux"], want)
	}
}

// Two os nodes of one name reached through an inherited word are an ambiguity, refused rather
// than picked (D-SRC-2).
func TestTwoOsNodesOfAnAncestorNameAreRefused(t *testing.T) {
	raw := `{
  "fedora-43.fedora-43": {"identity": "fedora-43", "kind": "os", "body": {"description": "d", "family": "fedora", "inherit": ["rhel"]}},
  "a.rhel": {"identity": "rhel", "kind": "os", "body": {"description": "d", "family": "one"}},
  "b.rhel": {"identity": "rhel", "kind": "os", "body": {"description": "d", "family": "two"}},
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"]}}
}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "fedora", []string{"rpm"}, closure(t, closureJSON), nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "2 os nodes named rhel") {
		t.Errorf("err = %v, want one refusing the two rhel nodes", err)
	}
}

// A plugin candy of another repository at the same rev is not the plugin's candy: the repository
// and the rev both match (D-PLUG-8: one plugin may run at several revs, each (repo, rev) its own).
func TestAPluginCandyOfAnotherRepoAtTheSameRevIsNotIt(t *testing.T) {
	raw := `{
  "other.plugin-other": {"identity": "plugin-other", "kind": "candy", "repo": "github.com/opencharly/plugin-other", "rev": "` + secretRev + `", "body": {"module": "github.com/opencharly/plugin-other", "package": ["nginx"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, closureJSON), nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "holds no candy") || !strings.Contains(err.Error(), secretRepo) {
		t.Errorf("err = %v, want one saying the store holds no candy of %s", err, secretRepo)
	}
}

// A closure plugin without a rev (a working tree's own candy has none, D-REF-9) is matched by the
// rev-less candy alone: a rev'd candy of the same repository is another plugin, and is not picked.
func TestARevLessClosurePluginPicksTheRevLessCandy(t *testing.T) {
	cl := `{"plugin": [{"word": "secret", "repo": "` + secretRepo + `", "via": [[]], "provide": ["type:secret"], "used": true, "run": "binary"}]}`
	both := `{
  "a.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"]}},
  "b.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg-rev"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, cl), nodeSet(t, both))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v from the rev-less candy alone", got["archlinux"], want)
	}
	revdOnly := `{
  "b.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg-rev"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	if _, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, cl), nodeSet(t, revdOnly)); err == nil || !strings.Contains(err.Error(), "holds no candy") {
		t.Errorf("err = %v, want one saying the store holds no rev-less candy", err)
	}
}

// Two plugin candies matching the closure plugin (same repository and rev) are an ambiguity,
// refused rather than picked (D-REF-6: one load may hold a repository at several revs).
func TestTwoMatchingPluginCandiesAreRefused(t *testing.T) {
	raw := `{
  "a.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"]}},
  "b.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["nginx"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, closureJSON), nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "2 plugin candies") || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("err = %v, want one refusing the two matching candies", err)
	}
}

// A word is served only by the closure plugin's manifest — its `provide` of role words (D-PLUG-12):
// a plugin whose own word names it but whose `provide` names another word does not serve it.
func TestAWordIsServedOnlyByTheRoleKeys(t *testing.T) {
	raw := `{
  "a.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "body": {"module": "` + secretRepo + `", "package": ["gnupg"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	cl := `{"plugin": [{"word": "secret", "repo": "` + secretRepo + `", "rev": "` + secretRev + `", "via": [[]], "provide": ["type:other"], "used": true, "run": "binary"}]}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], "arch", []string{"archlinux"}, closure(t, cl), nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "closure") {
		t.Errorf("err = %v, want one saying the closure serves no word secret", err)
	}
}

// storeCore answers the `node` store with storeNodes and the closure row with closureJSON, and
// refuses every other row.
type storeCore struct {
	pb.UnimplementedCharlyServer
}

func (storeCore) Get(_ context.Context, in *pb.GetInput) (*pb.GetOutput, error) {
	if string(in.GetGet()) != `{"node":{"kind":["candy","os"]}}` {
		return nil, callerror.Errorf("denied", "%s", in.GetGet())
	}
	return &pb.GetOutput{Get: []byte(`{"node":` + storeNodes + `}`)}, nil
}

func (storeCore) Closure(_ context.Context, _ *pb.ClosureInput) (*pb.ClosureOutput, error) {
	return &pb.ClosureOutput{Closure: []byte(closureJSON)}, nil
}

// call runs `charly release-package` through the plugin's own process, as core starts it, with host
// answering its host rows; it returns the exit status and the combined output.
func call(t *testing.T, host pb.CharlyServer, directory, config string) (int, string) {
	t.Helper()
	stream, err := plugintest.Start(t, "./cmd/serve", host).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	header := `{"call_id":"` + id + `","key":"subcommand:release_package","project":"sha256:` + strings.Repeat("b", 64) + `","deadline":"1m"}`
	input := `{"directory":"` + directory + `","format":"text","config":` + config + `}`
	if err := stream.Send(&pb.TerminalFrame{HeaderJson: []byte(header), CallId: id, InputJson: []byte(input)}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for {
		frame, err := stream.Recv()
		if err == io.EOF {
			t.Fatal("the run ended with no exit status")
		}
		if err != nil {
			t.Fatal(err)
		}
		var arm struct {
			Chunk *struct{ Data string }
			Exit  *struct {
				ExitStatus int `json:"exit_status"`
			}
		}
		if err := json.Unmarshal(frame.GetStreamJson(), &arm); err != nil {
			t.Fatal(err)
		}
		if arm.Chunk != nil {
			data, err := base64.StdEncoding.DecodeString(arm.Chunk.Data)
			if err != nil {
				t.Fatal(err)
			}
			out.Write(data)
		}
		if arm.Exit != nil {
			return arm.Exit.ExitStatus, out.String()
		}
	}
}

// TestReleasePackageReadsTheNodeStore drives the command through cmd/serve with a host answering
// the closure row and the `node` store: a deb built for --os debian depends on the debian node's
// packages, an Arch package built for --os arch on the arch node's (D-CANDY-6, D-PROTO-21).
func TestReleasePackageReadsTheNodeStore(t *testing.T) {
	dir := storeFixture(t)
	config := func(format, osName, out string) string {
		return `{"candy":"charly.yml","binary":"charly","version":"2026.225.1200","maintainer":"The Hive <packages@example.org>","license_file":"LICENSE","arch":"amd64","format":["` + format + `"],"os":"` + osName + `","out":"` + out + `"}`
	}
	status, said := call(t, storeCore{}, dir, config("deb", "debian", "dist-deb"))
	if status != 0 {
		t.Fatalf("deb: exit %d: %s", status, said)
	}
	control := readDebControl(t, filepath.Join(dir, "dist-deb", "charly_2026.225.1200_amd64.deb"))
	for _, want := range []string{"podman", "gnupg", "pinentry-curses"} {
		if !strings.Contains(control, want) {
			t.Errorf("deb control missing %q:\n%s", want, control)
		}
	}
	status, said = call(t, storeCore{}, dir, config("archlinux", "arch", "dist-arch"))
	if status != 0 {
		t.Fatalf("archlinux: exit %d: %s", status, said)
	}
	info, _, _ := readPkg(t, filepath.Join(dir, "dist-arch", "charly-2026.225.1200-1-x86_64.pkg.tar.zst"))
	for _, want := range []string{"depend = podman", "depend = gnupg"} {
		if !strings.Contains(info, want) {
			t.Errorf(".PKGINFO missing %q:\n%s", want, info)
		}
	}
	if strings.Contains(info, "gnupg2") || strings.Contains(info, "pinentry-curses") {
		t.Errorf("the Arch package carries another os node's packages:\n%s", info)
	}
}

// A variant naming a plugin the project's plugin closure does not serve fails naming it and
// writes no output directory.
func TestReleasePackageRefusesAPluginTheStoreDoesNotHold(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "charly.yml"), []byte("fixture-packaging:\n    description: d\n    packaging:\n        name: charly\n        format: [deb]\n        variant:\n            charly: {plugin: [absent]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte(ownLicense(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := `{"candy":"charly.yml","binary":"charly","version":"2026.225.1200","maintainer":"The Hive <packages@example.org>","license_file":"LICENSE","arch":"amd64","format":["deb"],"os":"debian","out":"dist"}`
	status, said := call(t, storeCore{}, dir, config)
	if status == 0 || !strings.Contains(said, "absent") {
		t.Errorf("exit %d, output %q: want a failure naming the absent plugin", status, said)
	}
	if _, err := os.Stat(filepath.Join(dir, "dist")); err == nil {
		t.Error("the refused build wrote its output directory")
	}
}

// hostClient answers the `node` store and the closure row on the executor core puts on the
// context of a built-in command in its own process (D-CORE-4, D-PROTO-2).
type hostClient struct{ pb.CharlyClient }

func (hostClient) Get(_ context.Context, in *pb.GetInput, _ ...grpc.CallOption) (*pb.GetOutput, error) {
	if string(in.GetGet()) != `{"node":{"kind":["candy","os"]}}` {
		return nil, callerror.Errorf("denied", "%s", in.GetGet())
	}
	return &pb.GetOutput{Get: []byte(`{"node":` + storeNodes + `}`)}, nil
}

func (hostClient) Closure(_ context.Context, _ *pb.ClosureInput, _ ...grpc.CallOption) (*pb.ClosureOutput, error) {
	return &pb.ClosureOutput{Closure: []byte(closureJSON)}, nil
}

// emptyCore answers the `node` store get with a #StoreValue that lacks the `node` arm.
type emptyCore struct{ pb.UnimplementedCharlyServer }

func (emptyCore) Get(_ context.Context, in *pb.GetInput) (*pb.GetOutput, error) {
	if string(in.GetGet()) != `{"node":{"kind":["candy","os"]}}` {
		return nil, callerror.Errorf("denied", "%s", in.GetGet())
	}
	return &pb.GetOutput{Get: []byte(`{}`)}, nil
}

func (emptyCore) Closure(_ context.Context, _ *pb.ClosureInput) (*pb.ClosureOutput, error) {
	return &pb.ClosureOutput{Closure: []byte(closureJSON)}, nil
}

// An answer of the `node` store that lacks the `node` arm is refused naming it; nothing is guessed.
func TestAnAnswerWithoutTheNodeArmIsRefused(t *testing.T) {
	dir := storeFixture(t)
	config := `{"candy":"charly.yml","binary":"charly","version":"2026.225.1200","maintainer":"The Hive <packages@example.org>","license_file":"LICENSE","arch":"amd64","format":["deb"],"os":"debian","out":"dist"}`
	status, said := call(t, emptyCore{}, dir, config)
	if status == 0 || !strings.Contains(said, "node") {
		t.Errorf("exit %d, output %q: want a failure naming the missing node arm", status, said)
	}
	if _, err := os.Stat(filepath.Join(dir, "dist")); err == nil {
		t.Error("the refused build wrote its output directory")
	}
}

// storeFixture writes the packaging node, the license and a fake binary into a fresh directory.
func storeFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "charly.yml"), []byte("fixture-packaging:\n    description: d\n    packaging:\n        name: charly\n        format: [deb, pac]\n        depend:\n            deb: [podman]\n            pac: [podman]\n        variant:\n            charly: {depend: [doctor, secret]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFakeBinary(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte(ownLicense(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Without --format the command builds the node's declared formats and resolves the plugins'
// packages for them against --os (D-CANDY-6): both default formats carry the arch node's packages.
func TestReleasePackageDefaultsTheFormatsBeforeTheNodeRead(t *testing.T) {
	dir := storeFixture(t)
	config := `{"candy":"charly.yml","binary":"charly","version":"2026.225.1200","maintainer":"The Hive <packages@example.org>","license_file":"LICENSE","arch":"amd64","os":"arch","out":"dist"}`
	status, said := call(t, storeCore{}, dir, config)
	if status != 0 {
		t.Fatalf("exit %d: %s", status, said)
	}
	info, _, _ := readPkg(t, filepath.Join(dir, "dist", "charly-2026.225.1200-1-x86_64.pkg.tar.zst"))
	for _, want := range []string{"depend = podman", "depend = gnupg"} {
		if !strings.Contains(info, want) {
			t.Errorf(".PKGINFO missing %q:\n%s", want, info)
		}
	}
	control := readDebControl(t, filepath.Join(dir, "dist", "charly_2026.225.1200_amd64.deb"))
	for _, want := range []string{"podman", "gnupg"} {
		if !strings.Contains(control, want) {
			t.Errorf("deb control missing %q:\n%s", want, control)
		}
	}
	if strings.Contains(control, "pinentry-curses") {
		t.Errorf("the deb control carries the debian override's package although --os named arch:\n%s", control)
	}
}

// TestTheInProcessCommandReadsTheNodeStore drives releasePackage as core calls the built-in
// command: in core's own process, with the executor on the context (D-CORE-4, D-PROTO-2) and no
// host socket in the environment.
func TestTheInProcessCommandReadsTheNodeStore(t *testing.T) {
	dir := storeFixture(t)
	header := `{"call_id":"` + strings.Repeat("a", 32) + `","key":"subcommand:release_package","project":"sha256:` + strings.Repeat("b", 64) + `","deadline":"1m"}`
	ctx := sdk.ContextWithExecutor(sdk.ContextWithCallHeader(context.Background(), []byte(header)), sdk.NewInProcExecutor(hostClient{}, ""))
	a := argsOf(t, []string{"--candy", "charly.yml", "--binary", "charly", "--version", "2026.225.1200", "--maintainer", "The Hive <packages@example.org>", "--license-file", "LICENSE", "--arch", "amd64", "--format", "deb", "--os", "debian", "--out", "dist"})
	if err := releasePackage(ctx, sdk.Command{Directory: dir, Stdout: io.Discard, Stderr: io.Discard}, a); err != nil {
		t.Fatalf("releasePackage in-process: %v", err)
	}
	control := readDebControl(t, filepath.Join(dir, "dist", "charly_2026.225.1200_amd64.deb"))
	for _, want := range []string{"podman", "gnupg", "pinentry-curses"} {
		if !strings.Contains(control, want) {
			t.Errorf("deb control missing %q:\n%s", want, control)
		}
	}
}

// readDebControl returns the control file of a .deb (D-CANDY-6 depends are in it).
func readDebControl(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rest, ok := bytes.CutPrefix(data, []byte("!<arch>\n"))
	if !ok {
		t.Fatalf("%s is no ar archive", path)
	}
	for len(rest) >= 60 {
		name := strings.TrimSuffix(strings.TrimSpace(string(rest[0:16])), "/")
		size, err := strconv.Atoi(strings.TrimSpace(string(rest[48:58])))
		if err != nil {
			t.Fatalf("ar header size %q: %v", string(rest[48:58]), err)
		}
		body := rest[60 : 60+size]
		rest = rest[60+size:]
		if size%2 == 1 && len(rest) > 0 {
			rest = rest[1:]
		}
		if name != "control.tar.gz" {
			continue
		}
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = zr.Close() }()
		tr := tar.NewReader(zr)
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if hdr.Name != "./control" && hdr.Name != "control" {
				continue
			}
			var buf bytes.Buffer
			if _, err := io.Copy(&buf, tr); err != nil {
				t.Fatal(err)
			}
			return buf.String()
		}
	}
	t.Fatalf("%s carries no control.tar.gz", path)
	return ""
}
