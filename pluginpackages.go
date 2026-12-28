package generatepackages

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/opencharly/plugin-generate-packages/internal/packagekit"
	"github.com/opencharly/sdk"
	"github.com/opencharly/sdk/deploykit"
	"github.com/opencharly/spec/callerror"
	"github.com/opencharly/spec/spec"
)

// formatOS names the os node each package format resolves the plugins' packages against:
// `arch` for pac, `fedora` for rpm, `debian` for deb and ubuntu when the load holds no debian node.
var formatOS = map[string][]string{
	"pac": {"arch"},
	"rpm": {"fedora"},
	"deb": {"debian", "ubuntu"},
}

// namedPlugins are the plugins a variant names, each once, in the order the variant lists them.
func namedPlugins(v *spec.PackagingVariant) []string {
	var out []string
	seen := map[string]bool{}
	for _, list := range [][]string{v.Plugin, v.Depend} {
		for _, w := range list {
			if !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
	}
	return out
}

// candyNode is the part of a candy's node body a plugin's OS packages are read from (D-CANDY-6).
type candyNode struct {
	Module     string                     `json:"module"`
	Provide    map[string]any             `json:"provide"`
	Package    []spec.PackageEntry        `json:"package"`
	OsOverride map[string]candyOSOverride `json:"os_override"`
}

// candyOSOverride is one `os_override:` entry's `package:` list. A nil slice is an override that
// names no packages, which leaves the candy's own list standing (D-CANDY-6).
type candyOSOverride struct {
	Package *[]spec.PackageEntry `json:"package"`
}

// osNode is the part of an os node body the os_override keys are read from (D-SRC-2).
type osNode struct {
	Identity string   `json:"-"`
	Family   string   `json:"family"`
	Inherit  []string `json:"inherit"`
}

// pluginPackages returns the OS packages the plugins a variant names need, by nFPM format
// (D-CANDY-6). A variant that names no plugin reads no store. Otherwise the answer is read from
// core's `node` store (D-PROTO-21): every plugin is the candy node whose body carries `module:` and
// `provide:`, named by each word its `provide:` lists, and every os node is kind `os`. Each
// plugin's `package:` is resolved against the os node of the format (formatOS), the first of its
// `os_override:` keys that names the node standing in the list's place (D-SRC-2).
func pluginPackages(ctx context.Context, pkg *spec.Packaging, variant string, formats []string) (map[string][]string, error) {
	name, v, err := packagekit.Variant(pkg, variant)
	if err != nil {
		return nil, err
	}
	if len(namedPlugins(v)) == 0 {
		return nil, nil
	}
	// ExecutorForInvoke is the one handle to core's rows for either placement: the built-in
	// command in core's own process gets the executor on its context (D-CORE-4), a fetched
	// plugin the host client of its inherited descriptor (D-PROTO-2).
	core, err := sdk.ExecutorForInvoke(ctx, "")
	if err != nil {
		return nil, callerror.Errorf("unavailable", "%s", err)
	}
	value, err := core.Get(ctx, spec.StoreKeyWire{Node: &spec.NodeKey{Kind: []spec.Word{"candy", "os"}}})
	if err != nil {
		return nil, err
	}
	if value.Node == nil {
		return nil, callerror.Errorf("invalid", "the answer of core: #StoreValue: it has no `node`, which was asked for")
	}
	return resolveVariantPackages(name, v, formats, *value.Node)
}

// resolveVariantPackages returns the OS packages the plugins a variant names need, by nFPM format,
// from the node store's answer (D-PROTO-21).
func resolveVariantPackages(name string, v *spec.PackagingVariant, formats []string, nodes spec.NodeSet) (map[string][]string, error) {
	named := namedPlugins(v)
	plugins, osNodes, err := readNodes(nodes)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, word := range named {
		if _, ok := plugins[word]; !ok {
			missing = append(missing, word)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("variant %s names the plugin %s, which the project's node store does not import: import the plugin's project (D-PROTO-21)", name, strings.Join(missing, ", "))
	}
	byFormat := map[string][]string{}
	for _, format := range formats {
		tag := deploykit.PackageFormatForNFPM(format)
		if tag == "" {
			continue // a format with no package-format tag declares no plugin packages (D-CANDY-6)
		}
		target, err := targetOS(osNodes, tag)
		if err != nil {
			return nil, fmt.Errorf("format %s: %w", format, err)
		}
		keys, err := overrideKeys(target, osNodes)
		if err != nil {
			return nil, fmt.Errorf("format %s: %w", format, err)
		}
		byFormat[format], err = resolvePluginPackages(named, plugins, keys)
		if err != nil {
			return nil, fmt.Errorf("format %s: %w", format, err)
		}
	}
	return byFormat, nil
}

// wordClasses are the `provide:` role classes whose entries a plugin serves as words (D-PLUG-1):
// a kind, a driver, a verb, a subcommand and a capability type. An api is not a word (D-LAW-10),
// and the other classes name things a project declares.
var wordClasses = map[string]bool{"kind": true, "driver": true, "verb": true, "subcommand": true, "type": true}

// readNodes splits the node store's answer: every plugin candy by each word of the role classes
// its `provide:` lists, and every os node.
func readNodes(nodes spec.NodeSet) (map[string]candyNode, []osNode, error) {
	plugins := map[string]candyNode{}
	var osNodes []osNode
	for _, name := range slices.Sorted(maps.Keys(nodes)) {
		n := nodes[name]
		switch string(n.Kind) {
		case "candy":
			body, err := decodeNode[candyNode](name, n.Body)
			if err != nil {
				return nil, nil, err
			}
			if body.Module == "" {
				continue // a candy that is no plugin
			}
			for class, entries := range body.Provide {
				if !wordClasses[class] {
					continue
				}
				words, ok := entries.(map[string]any)
				if !ok {
					continue
				}
				for word := range words {
					plugins[word] = body
				}
			}
		case "os":
			body, err := decodeNode[osNode](name, n.Body)
			if err != nil {
				return nil, nil, err
			}
			body.Identity = string(n.Identity)
			osNodes = append(osNodes, body)
		}
	}
	return plugins, osNodes, nil
}

// decodeNode reads a node body into T.
func decodeNode[T any](name string, body spec.Opaque) (T, error) {
	var out T
	raw, err := json.Marshal(body)
	if err != nil {
		return out, fmt.Errorf("node %s: encode its body: %w", name, err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("node %s: decode its body: %w", name, err)
	}
	return out, nil
}

// targetOS is the os node a package format resolves the plugins' packages against: the node whose
// own name is the format's, or whose family is; when several share the family the one whose own
// name matches stands. An absent os node is an error naming the format (formatOS).
func targetOS(osNodes []osNode, tag string) (osNode, error) {
	names, ok := formatOS[tag]
	if !ok {
		return osNode{}, fmt.Errorf("no os node is named for package format %s", tag)
	}
	for _, want := range names {
		var byName, byFamily []osNode
		for _, n := range osNodes {
			if n.Identity == want {
				byName = append(byName, n)
			}
			if n.Family == want {
				byFamily = append(byFamily, n)
			}
		}
		if len(byName) == 1 {
			return byName[0], nil
		}
		if len(byName) == 0 && len(byFamily) == 1 {
			return byFamily[0], nil
		}
		if len(byName) > 1 {
			return osNode{}, fmt.Errorf("the load holds %d os nodes named %s: %s", len(byName), want, osNodeNames(byName))
		}
		if len(byFamily) > 1 {
			return osNode{}, fmt.Errorf("the load holds %d os nodes of family %s: %s", len(byFamily), want, osNodeNames(byFamily))
		}
	}
	return osNode{}, fmt.Errorf("the load holds no os node named %s: import it for the plugins' packages", strings.Join(names, " or "))
}

// osNodeNames lists the nodes' own names for an error.
func osNodeNames(nodes []osNode) string {
	names := make([]string, 0, len(nodes))
	for _, n := range nodes {
		names = append(names, n.Identity)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// overrideKeys are the keys a plugin's `os_override:` is read against for the target os node, most
// specific first: the node's own name, its family, and the words it inherits, in their order, each
// followed by those the os node of that name adds the same way (D-SRC-2). Two os nodes of one name
// are an ambiguity, refused rather than picked.
func overrideKeys(target osNode, osNodes []osNode) ([]string, error) {
	byName := map[string][]osNode{}
	for _, n := range osNodes {
		byName[n.Identity] = append(byName[n.Identity], n)
	}
	var out []string
	seen := map[string]bool{}
	var add func(words ...string) error
	add = func(words ...string) error {
		for _, w := range words {
			if w == "" || seen[w] {
				continue
			}
			seen[w] = true
			out = append(out, w)
			switch ns := byName[w]; len(ns) {
			case 0:
			case 1:
				if err := add(append([]string{ns[0].Family}, ns[0].Inherit...)...); err != nil {
					return err
				}
			default:
				return fmt.Errorf("the load holds %d os nodes named %s: the os node of that name is ambiguous (D-SRC-2)", len(ns), w)
			}
		}
		return nil
	}
	if err := add(append([]string{target.Identity, target.Family}, target.Inherit...)...); err != nil {
		return nil, err
	}
	return out, nil
}

// resolvePluginPackages reads the OS packages of every plugin the variant names, against the
// override keys most specific first: the first key the plugin's `os_override:` holds stands in the
// place of its own `package:` list (D-CANDY-6). A manager package is no OS package.
func resolvePluginPackages(named []string, plugins map[string]candyNode, keys []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, word := range named {
		candy := plugins[word]
		entries := candy.Package
		for _, k := range keys {
			if override, ok := candy.OsOverride[k]; ok {
				if override.Package != nil {
					entries = *override.Package
				}
				break
			}
		}
		for _, e := range entries {
			name := e.Name()
			if strings.Contains(name, ":") {
				return nil, fmt.Errorf("the plugin %s names %s, which is no package of an operating system (D-CANDY-6)", word, name)
			}
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out, nil
}
