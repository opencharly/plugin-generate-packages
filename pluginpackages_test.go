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

// storeNodes is an answer of the `node` store: the packaging node, two plugins imported under
// their words, and the four os nodes a package format resolves against (D-PROTO-21).
const storeNodes = `{
  "charly-packaging": {"identity": "charly-packaging", "kind": "candy", "body": {"description": "d", "packaging": {"name": "charly", "format": ["deb", "rpm", "pac"], "variant": {"charly": {"depend": ["doctor", "secret"]}}}}, "reference": {}, "file": {}},
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["gnupg"], "os_override": {"fedora": {"package": ["gnupg2"]}, "debian": {"package": ["gnupg", "pinentry-curses"]}}}, "reference": {}, "file": {}},
  "doctor.plugin-doctor": {"identity": "plugin-doctor", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-doctor", "provide": {"subcommand": {"doctor": {}}}}, "reference": {}, "file": {}},
  "debian.debian-13": {"identity": "debian-13", "kind": "os", "body": {"description": "d", "family": "debian", "package_manager": "apt", "init": {}}, "reference": {}, "file": {}},
  "ubuntu.ubuntu-26-04": {"identity": "ubuntu-26-04", "kind": "os", "body": {"description": "d", "family": "ubuntu", "inherit": ["debian"], "package_manager": "apt", "init": {}}, "reference": {}, "file": {}},
  "fedora.fedora-43": {"identity": "fedora-43", "kind": "os", "body": {"description": "d", "family": "fedora", "package_manager": "dnf", "init": {}}, "reference": {}, "file": {}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch", "package_manager": "pacman", "init": {}}, "reference": {}, "file": {}}
}`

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

// Each package format resolves its plugins' packages against its own os node (D-CANDY-6): the
// debian node for deb, the fedora node for rpm, the arch node for pac, the first os_override key
// that names the node standing in the list's place.
func TestTheOsNodeFollowsTheFormat(t *testing.T) {
	pkg := testPackaging()
	got, err := resolveVariantPackages("charly", pkg.Variant["charly"], []string{"deb", "rpm", "archlinux"}, nodeSet(t, storeNodes))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"deb":       {"gnupg", "pinentry-curses"},
		"rpm":       {"gnupg2"},
		"archlinux": {"gnupg"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("packages = %v, want %v", got, want)
	}
}

// A variant's `plugin` list is read like its `depend` list (D-CANDY-6): both name plugins by word.
func TestThePluginListIsRead(t *testing.T) {
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], []string{"deb", "archlinux"}, nodeSet(t, storeNodes))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"deb": {"gnupg", "pinentry-curses"}, "archlinux": {"gnupg"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("packages = %v, want %v", got, want)
	}
}

// An os node that inherits the debian node's vocabulary resolves the debian override through the
// inherited word, with no debian node of its own in the load (D-SRC-2):
// `pac -> arch, rpm -> fedora, deb -> debian (else ubuntu)`.
func TestDebFallsBackToUbuntuAndInheritsDebian(t *testing.T) {
	pkg := testPackaging()
	nodes := withoutNodes(t, storeNodes, "debian.debian-13", "fedora.fedora-43", "arch.arch")
	got, err := resolveVariantPackages("charly", pkg.Variant["charly"], []string{"deb"}, nodes)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg", "pinentry-curses"}; !reflect.DeepEqual(got["deb"], want) {
		t.Errorf("deb packages = %v, want %v", got["deb"], want)
	}
}

// A format whose os node the load does not hold is an error naming the format; nothing is built on
// a guess.
func TestAMissingOsNodeNamesTheFormat(t *testing.T) {
	pkg := testPackaging()
	_, err := resolveVariantPackages("charly", pkg.Variant["charly"], []string{"rpm"}, withoutNodes(t, storeNodes, "debian.debian-13", "ubuntu.ubuntu-26-04", "fedora.fedora-43", "arch.arch"))
	if err == nil || !strings.Contains(err.Error(), "rpm") || !strings.Contains(err.Error(), "fedora") {
		t.Errorf("err = %v, want one naming the format rpm and the fedora os node", err)
	}
}

// A plugin the project's node store does not hold is an error naming it: no package goes out
// without its plugins' packages.
func TestAMissingPluginIsNamed(t *testing.T) {
	v := &spec.PackagingVariant{Depend: []string{"doctor", "absent"}}
	_, err := resolveVariantPackages("charly", v, []string{"deb"}, nodeSet(t, storeNodes))
	if err == nil || !strings.Contains(err.Error(), "absent") {
		t.Errorf("err = %v, want one naming the absent plugin", err)
	}
}

// A manager package is no OS package (D-CANDY-6): the plugin's `package:` names OS packages only.
func TestAManagerPackageIsRefused(t *testing.T) {
	raw := `{"secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["pip:requests"]}}, "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], []string{"archlinux"}, nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "pip:requests") {
		t.Errorf("err = %v, want one naming the manager package", err)
	}
}

// A format with no package-format tag declares no plugin packages, so it resolves no os node
// (D-CANDY-6).
func TestAFormatWithNoPackageFormatTagNeedsNoOsNode(t *testing.T) {
	pkg := testPackaging()
	got, err := resolveVariantPackages("charly", pkg.Variant["charly"], []string{"apk"}, withoutNodes(t, storeNodes, "debian.debian-13", "ubuntu.ubuntu-26-04", "fedora.fedora-43", "arch.arch"))
	if err != nil || len(got) != 0 {
		t.Errorf("packages = %v, err = %v, want none and no error", got, err)
	}
}

// Two os nodes with one own name are an ambiguity, not a pick: the format fails naming both,
// and nothing is built on a guess.
func TestTwoOsNodesWithANameAreRefused(t *testing.T) {
	raw := `{
  "a.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "one"}},
  "b.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "two"}},
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["gnupg"]}}
}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], []string{"archlinux"}, nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "2 os nodes named arch") {
		t.Errorf("err = %v, want one naming both nodes of the arch name", err)
	}
}

// Two os nodes of one family are an ambiguity too: the format fails naming them.
func TestTwoOsNodesOfAFamilyAreRefused(t *testing.T) {
	raw := `{
  "fedora-43.fedora-43": {"identity": "fedora-43", "kind": "os", "body": {"description": "d", "family": "fedora"}},
  "fedora-44.fedora-44": {"identity": "fedora-44", "kind": "os", "body": {"description": "d", "family": "fedora"}},
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["gnupg"]}}
}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], []string{"rpm"}, nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "family fedora") || !strings.Contains(err.Error(), "fedora-43") || !strings.Contains(err.Error(), "fedora-44") {
		t.Errorf("err = %v, want one naming the family and both nodes", err)
	}
}

// A package format with no os node named for it is refused by name (D-CANDY-6): no pick is
// invented for a format nobody named.
func TestAFormatWithNoOsNodeNamedIsRefused(t *testing.T) {
	if _, err := targetOS(nil, "apk"); err == nil || !strings.Contains(err.Error(), "apk") {
		t.Errorf("err = %v, want one naming the format apk", err)
	}
}

// Only a plugin candy — one with `module:` — is a plugin by its provided words: a box or candy
// that provides a word and has no `module:` is not one (D-PLUG-1, D-PROTO-21).
func TestANonPluginCandyIsNoPlugin(t *testing.T) {
	raw := `{
  "web": {"identity": "web", "kind": "candy", "body": {"description": "d", "provide": {"subcommand": {"web": {}}}, "package": ["nginx"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	plugins, _, err := readNodes(nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := plugins["web"]; ok {
		t.Errorf("a non-plugin candy was indexed as the plugin web: %v", plugins)
	}
	v := &spec.PackagingVariant{Depend: []string{"web"}}
	if _, err := resolveVariantPackages("x", v, []string{"archlinux"}, nodeSet(t, raw)); err == nil || !strings.Contains(err.Error(), "web") {
		t.Errorf("err = %v, want one naming web as missing", err)
	}
}

// The keys follow an os node's inherited word to the os node of that name and add what that node
// declares — its family and its own inherited words — in order (D-SRC-2): an override keyed by
// that node's inherited word applies.
func TestAnInheritedWordAddsTheNamedOsNodesKeys(t *testing.T) {
	raw := `{
  "fedora-43.fedora-43": {"identity": "fedora-43", "kind": "os", "body": {"description": "d", "family": "fedora", "inherit": ["rhel"]}},
  "rhel.rhel": {"identity": "rhel", "kind": "os", "body": {"description": "d", "family": "rhelbase", "inherit": ["centos"]}},
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["gnupg"], "os_override": {"centos": {"package": ["gnupg-centos"]}}}}
}`
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], []string{"rpm"}, nodeSet(t, raw))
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
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["gnupg"], "os_override": {"ubuntu": {"package": ["gnupg-ubuntu"]}, "debian": {"package": ["gnupg-debian"]}}}}
}`
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], []string{"deb"}, nodeSet(t, raw))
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
  "a.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["gnupg"]}},
  "b.plugin-clean": {"identity": "plugin-clean", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-clean", "provide": {"subcommand": {"clean": {}}}, "package": ["gnupg", "bash", "gnupg"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	v := &spec.PackagingVariant{Depend: []string{"secret", "clean"}}
	got, err := resolveVariantPackages("x", v, []string{"archlinux"}, nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg", "bash"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v, each once", got["archlinux"], want)
	}
}

// A word a variant lists in both `plugin:` and `depend:` is one plugin, named once in the refusal
// when the store does not hold it.
func TestAWordInBothListsIsNamedOnce(t *testing.T) {
	v := &spec.PackagingVariant{Plugin: []string{"absent"}, Depend: []string{"absent"}}
	_, err := resolveVariantPackages("x", v, []string{"deb"}, nodeSet(t, storeNodes))
	if err == nil || strings.Count(err.Error(), "absent") != 1 {
		t.Errorf("err = %v, want one naming absent once", err)
	}
}

// A word-class `provide:` entry that is not a map is skipped, not a panic: a malformed store
// answer does not crash the command.
func TestANonMapProvideEntryIsSkipped(t *testing.T) {
	raw := `{
  "a.plugin-doctor": {"identity": "plugin-doctor", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-doctor", "provide": {"subcommand": {"doctor": {}}, "kind": "not-a-map"}, "package": ["gnupg"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	v := &spec.PackagingVariant{Depend: []string{"doctor"}}
	got, err := resolveVariantPackages("x", v, []string{"archlinux"}, nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v", got["archlinux"], want)
	}
}

// An os node with an empty family adds no empty key: an `os_override:` entry keyed `""` never
// applies.
func TestAnEmptyFamilyKeyIsIgnored(t *testing.T) {
	raw := `{
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": ""}},
  "a.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["gnupg"], "os_override": {"": {"package": ["gnupg-empty"]}}}}
}`
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], []string{"archlinux"}, nodeSet(t, raw))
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
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["gnupg"], "os_override": {"arch": {"var": {"FOO": "bar"}}}}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	pkg := testPackaging()
	got, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], []string{"archlinux"}, nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v from the plugin's own list", got["archlinux"], want)
	}
}

// A plugin word is compared as it is written (D-NAME-2, D-LAW-1): the provided word is
// `release_package`, so a variant naming `release-package` does not find it, and one naming
// `release_package` does.
func TestAWordIsComparedAsWritten(t *testing.T) {
	raw := `{
  "rel.plugin-generate-packages": {"identity": "plugin-generate-packages", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-generate-packages", "provide": {"subcommand": {"release_package": {}}}, "package": ["gnupg"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	hyphen := &spec.PackagingVariant{Plugin: []string{"release-package"}}
	if _, err := resolveVariantPackages("shipped", hyphen, []string{"archlinux"}, nodeSet(t, raw)); err == nil || !strings.Contains(err.Error(), "release-package") {
		t.Errorf("err = %v, want one naming release-package as not in the store", err)
	}
	exact := &spec.PackagingVariant{Plugin: []string{"release_package"}}
	got, err := resolveVariantPackages("shipped", exact, []string{"archlinux"}, nodeSet(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gnupg"}; !reflect.DeepEqual(got["archlinux"], want) {
		t.Errorf("archlinux packages = %v, want %v", got["archlinux"], want)
	}
}

// An api name is no plugin word (D-LAW-10): a variant naming an api a plugin provides does not
// resolve that plugin; only the word role classes do.
func TestAnApiNameIsNoPluginWord(t *testing.T) {
	raw := `{
  "pod.plugin-podman": {"identity": "plugin-podman", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-podman", "provide": {"driver": {"podman": {}}, "api": {"image_load": {}}}, "package": ["gnupg"]}},
  "arch.arch": {"identity": "arch", "kind": "os", "body": {"description": "d", "family": "arch"}}
}`
	api := &spec.PackagingVariant{Depend: []string{"image_load"}}
	if _, err := resolveVariantPackages("shipped", api, []string{"archlinux"}, nodeSet(t, raw)); err == nil || !strings.Contains(err.Error(), "image_load") {
		t.Errorf("err = %v, want one naming image_load as not a plugin word", err)
	}
	word := &spec.PackagingVariant{Depend: []string{"podman"}}
	got, err := resolveVariantPackages("shipped", word, []string{"archlinux"}, nodeSet(t, raw))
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
  "secret.plugin-secret": {"identity": "plugin-secret", "kind": "candy", "body": {"description": "d", "module": "github.com/opencharly/plugin-secret", "provide": {"type": {"secret": {}}}, "package": ["gnupg"]}}
}`
	pkg := testPackaging()
	_, err := resolveVariantPackages("shipped", pkg.Variant["shipped"], []string{"rpm"}, nodeSet(t, raw))
	if err == nil || !strings.Contains(err.Error(), "2 os nodes named rhel") {
		t.Errorf("err = %v, want one refusing the two rhel nodes", err)
	}
}

// storeCore answers the `node` store with storeNodes and refuses every other row.
type storeCore struct {
	pb.UnimplementedCharlyServer
}

func (storeCore) Get(_ context.Context, in *pb.GetInput) (*pb.GetOutput, error) {
	if string(in.GetGet()) != `{"node":{"kind":["candy","os"]}}` {
		return nil, callerror.Errorf("denied", "%s", in.GetGet())
	}
	return &pb.GetOutput{Get: []byte(`{"node":` + storeNodes + `}`)}, nil
}

// call runs `charly release-package` through the plugin's own process, as core starts it, with host
// answering its store reads; it returns the exit status and the combined output.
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
// the `node` store: the deb package depends on the debian node's packages, the Arch package on the
// arch node's (D-CANDY-6, D-PROTO-21).
func TestReleasePackageReadsTheNodeStore(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "charly.yml"), []byte("fixture-packaging:\n    description: d\n    packaging:\n        name: charly\n        format: [deb, pac]\n        depend:\n            deb: [podman]\n            pac: [podman]\n        variant:\n            charly: {depend: [doctor, secret]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFakeBinary(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte(ownLicense(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "dist")
	config := `{"candy":"charly.yml","binary":"charly","version":"2026.225.1200","maintainer":"The Hive <packages@example.org>","license_file":"LICENSE","arch":"amd64","formats":["deb","archlinux"],"out":"dist"}`
	status, said := call(t, storeCore{}, dir, config)
	if status != 0 {
		t.Fatalf("exit %d: %s", status, said)
	}
	control := readDebControl(t, filepath.Join(out, "charly_2026.225.1200_amd64.deb"))
	for _, want := range []string{"podman", "gnupg", "pinentry-curses"} {
		if !strings.Contains(control, want) {
			t.Errorf("deb control missing %q:\n%s", want, control)
		}
	}
	info, _, _ := readPkg(t, filepath.Join(out, "charly-2026.225.1200-1-x86_64.pkg.tar.zst"))
	for _, want := range []string{"depend = podman", "depend = gnupg"} {
		if !strings.Contains(info, want) {
			t.Errorf(".PKGINFO missing %q:\n%s", want, info)
		}
	}
	if strings.Contains(info, "gnupg2") || strings.Contains(info, "pinentry-curses") {
		t.Errorf("the Arch package carries another os node's packages:\n%s", info)
	}
}

// A variant naming a plugin the project's node store does not hold fails naming it and writes no
// output directory.
func TestReleasePackageRefusesAPluginTheStoreDoesNotHold(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "charly.yml"), []byte("fixture-packaging:\n    packaging:\n        name: charly\n        format: [deb]\n        variant:\n            charly: {plugin: [absent]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte(ownLicense(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	config := `{"candy":"charly.yml","binary":"charly","version":"2026.225.1200","maintainer":"The Hive <packages@example.org>","license_file":"LICENSE","arch":"amd64","formats":["deb"],"out":"dist"}`
	status, said := call(t, storeCore{}, dir, config)
	if status == 0 || !strings.Contains(said, "absent") {
		t.Errorf("exit %d, output %q: want a failure naming the absent plugin", status, said)
	}
	if _, err := os.Stat(filepath.Join(dir, "dist")); err == nil {
		t.Error("the refused build wrote its output directory")
	}
}

// hostClient answers the `node` store get on the executor core puts on the context of a
// built-in command in its own process (D-CORE-4, D-PROTO-2).
type hostClient struct{ pb.CharlyClient }

func (hostClient) Get(_ context.Context, in *pb.GetInput, _ ...grpc.CallOption) (*pb.GetOutput, error) {
	if string(in.GetGet()) != `{"node":{"kind":["candy","os"]}}` {
		return nil, callerror.Errorf("denied", "%s", in.GetGet())
	}
	return &pb.GetOutput{Get: []byte(`{"node":` + storeNodes + `}`)}, nil
}

// emptyCore answers the `node` store get with a #StoreValue that lacks the `node` arm.
type emptyCore struct{ pb.UnimplementedCharlyServer }

func (emptyCore) Get(_ context.Context, in *pb.GetInput) (*pb.GetOutput, error) {
	if string(in.GetGet()) != `{"node":{"kind":["candy","os"]}}` {
		return nil, callerror.Errorf("denied", "%s", in.GetGet())
	}
	return &pb.GetOutput{Get: []byte(`{}`)}, nil
}

// An answer of the `node` store that lacks the `node` arm is refused naming it; nothing is guessed.
func TestAnAnswerWithoutTheNodeArmIsRefused(t *testing.T) {
	dir := storeFixture(t)
	config := `{"candy":"charly.yml","binary":"charly","version":"2026.225.1200","maintainer":"The Hive <packages@example.org>","license_file":"LICENSE","arch":"amd64","formats":["deb"],"out":"dist"}`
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

// Without --formats the command builds the node's declared formats and resolves the plugins'
// packages for them (D-CANDY-6): the Arch package carries the arch node's packages and the deb
// package the debian node's.
func TestReleasePackageDefaultsTheFormatsBeforeTheNodeRead(t *testing.T) {
	dir := storeFixture(t)
	config := `{"candy":"charly.yml","binary":"charly","version":"2026.225.1200","maintainer":"The Hive <packages@example.org>","license_file":"LICENSE","arch":"amd64","out":"dist"}`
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
	for _, want := range []string{"podman", "gnupg", "pinentry-curses"} {
		if !strings.Contains(control, want) {
			t.Errorf("deb control missing %q:\n%s", want, control)
		}
	}
}

// TestTheInProcessCommandReadsTheNodeStore drives releasePackage as core calls the built-in
// command: in core's own process, with the executor on the context (D-CORE-4, D-PROTO-2) and no
// host socket in the environment.
func TestTheInProcessCommandReadsTheNodeStore(t *testing.T) {
	dir := storeFixture(t)
	ctx := sdk.ContextWithExecutor(context.Background(), sdk.NewInProcExecutor(hostClient{}, ""))
	a := argsOf(t, []string{"--candy", "charly.yml", "--binary", "charly", "--version", "2026.225.1200", "--maintainer", "The Hive <packages@example.org>", "--license-file", "LICENSE", "--arch", "amd64", "--formats", "deb", "--out", "dist"})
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
