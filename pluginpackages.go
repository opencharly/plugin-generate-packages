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

// wordClasses are the `provide:` role classes whose entries a plugin serves as words (D-PLUG-1):
// a kind, a driver, a verb, a subcommand and a capability type. An api is not a word (D-LAW-10),
// and the other classes name things a project declares.
var wordClasses = map[string]bool{"kind": true, "driver": true, "verb": true, "subcommand": true, "type": true}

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

// candyNode is the part of a plugin candy's node body its OS packages are read from (D-CANDY-6).
type candyNode struct {
	Module     string                     `json:"module"`
	Package    []spec.PackageEntry        `json:"package"`
	OsOverride map[string]candyOSOverride `json:"os_override"`
}

// candyOSOverride is one `os_override:` entry's `package:` list. A nil slice is an override that
// names no packages, which leaves the candy's own list standing (D-CANDY-6).
type candyOSOverride struct {
	Package *[]spec.PackageEntry `json:"package"`
}

// pluginCandy is a plugin candy in the node store: the repository and rev of its project, and its
// body (D-PROTO-21, D-PLUG-6).
type pluginCandy struct {
	repo, rev string
	body      candyNode
}

// osNode is the part of an os node body the os_override keys are read from (D-SRC-2).
type osNode struct {
	Identity string   `json:"-"`
	Family   string   `json:"family"`
	Inherit  []string `json:"inherit"`
}

// pluginPackages returns the OS packages the plugins a variant names need, by nFPM format
// (D-CANDY-6). A variant that names no plugin reads no store. Otherwise each named word is resolved
// through the call project's plugin closure (D-PLUG-8) to its plugin's repository and rev, the
// closure core resolved (D-PLUG-6, `Closure`); the plugin's candy node is read from the `node`
// store (D-PROTO-21) and its `package:` list resolved against the os node `osName` names (--os,
// D-SRC-2), the first of its `os_override:` keys that names the node standing in the list's place.
func pluginPackages(ctx context.Context, pkg *spec.Packaging, variant, osName string, formats []string) (map[string][]string, error) {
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
	closure, err := core.Closure(ctx)
	if err != nil {
		return nil, err
	}
	value, err := core.Get(ctx, spec.StoreKeyWire{Node: &spec.NodeKey{Kind: []spec.Word{"candy", "os"}}})
	if err != nil {
		return nil, err
	}
	if value.Node == nil {
		return nil, callerror.Errorf("invalid", "the answer of core: #StoreValue: it has no `node`, which was asked for")
	}
	return resolveVariantPackages(name, v, osName, formats, closure.Plugin, *value.Node)
}

// resolveVariantPackages returns the OS packages the plugins a variant names need, by nFPM format,
// from the plugin closure core resolved and the node store's answer (D-PLUG-6, D-PROTO-21).
func resolveVariantPackages(name string, v *spec.PackagingVariant, osName string, formats []string, closure []spec.ClosurePlugin, nodes spec.NodeSet) (map[string][]string, error) {
	named := namedPlugins(v)
	candies, osNodes, err := readNodes(nodes)
	if err != nil {
		return nil, err
	}
	plugins := map[string]candyNode{}
	for _, word := range named {
		plugin, ok, err := closurePluginOf(closure, word)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("variant %s names the plugin %s, which the project's plugin closure does not serve (D-PLUG-8)", name, word)
		}
		body, err := pluginCandyOf(candies, plugin)
		if err != nil {
			return nil, err
		}
		plugins[word] = body
	}
	var needs []string
	for _, format := range formats {
		if deploykit.PackageFormatForNFPM(format) != "" {
			needs = append(needs, format)
		}
	}
	if len(needs) == 0 {
		return map[string][]string{}, nil // a format with no package-format tag declares no plugin packages (D-CANDY-6)
	}
	if osName == "" {
		return nil, fmt.Errorf("variant %s names plugins: name the target os node or family with --os so their packages resolve against it", name)
	}
	target, err := targetOS(osNodes, osName)
	if err != nil {
		return nil, err
	}
	keys, err := overrideKeys(target, osNodes)
	if err != nil {
		return nil, err
	}
	pkgs, err := resolvePluginPackages(named, plugins, keys)
	if err != nil {
		return nil, err
	}
	byFormat := map[string][]string{}
	for _, format := range needs {
		byFormat[format] = pkgs
	}
	return byFormat, nil
}

// closurePluginOf is the closure plugin that serves word (D-PLUG-8): its own word is the word, or
// one of its role keys names it. Two plugins of the closure serving one word are an error.
func closurePluginOf(closure []spec.ClosurePlugin, word string) (spec.ClosurePlugin, bool, error) {
	var found []spec.ClosurePlugin
	for _, p := range closure {
		if servesWord(p, word) {
			found = append(found, p)
		}
	}
	if len(found) == 1 {
		return found[0], true, nil
	}
	if len(found) > 1 {
		repos := make([]string, 0, len(found))
		for _, p := range found {
			repos = append(repos, string(p.Repo))
		}
		slices.Sort(repos)
		return spec.ClosurePlugin{}, false, fmt.Errorf("the project's plugin closure serves the word %s twice: %s", word, strings.Join(repos, ", "))
	}
	return spec.ClosurePlugin{}, false, nil
}

// servesWord reports whether a closure plugin's manifest (its `provide` of role words, D-PLUG-12)
// names word as a word-role key.
func servesWord(p spec.ClosurePlugin, word string) bool {
	for _, k := range p.Provide {
		if role, name, ok := strings.Cut(string(k), ":"); ok && wordClasses[role] && name == word {
			return true
		}
	}
	return false
}

// pluginCandyOf is the candy node of the closure plugin: a plugin candy whose project repository
// and rev are the plugin's (both exact — a working tree's own candy has no rev, D-REF-9, and a
// plugin at another rev is another plugin, D-PLUG-8). Two matching candies are an error.
func pluginCandyOf(candies []pluginCandy, p spec.ClosurePlugin) (candyNode, error) {
	var found []pluginCandy
	for _, c := range candies {
		if c.repo != string(p.Repo) || c.rev != string(p.Rev) {
			continue
		}
		found = append(found, c)
	}
	switch len(found) {
	case 0:
		return candyNode{}, fmt.Errorf("the node store holds no candy of the plugin %s at rev %q: import its project (D-PROTO-21)", p.Repo, p.Rev)
	case 1:
		return found[0].body, nil
	default:
		return candyNode{}, fmt.Errorf("the node store holds %d plugin candies of %s at rev %q: the plugin's candy is ambiguous", len(found), p.Repo, p.Rev)
	}
}

// readNodes splits the node store's answer: every plugin candy (a candy whose body carries
// `module:`), with its project's repository and rev, and every os node.
func readNodes(nodes spec.NodeSet) ([]pluginCandy, []osNode, error) {
	var candies []pluginCandy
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
			candies = append(candies, pluginCandy{repo: string(n.Repo), rev: string(n.Rev), body: body})
		case "os":
			body, err := decodeNode[osNode](name, n.Body)
			if err != nil {
				return nil, nil, err
			}
			body.Identity = string(n.Identity)
			osNodes = append(osNodes, body)
		}
	}
	return candies, osNodes, nil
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

// targetOS is the os node the call names with --os: the node whose own name is the word, or whose
// family is; two nodes of one name or family are an error, and so is none.
func targetOS(osNodes []osNode, want string) (osNode, error) {
	var byName, byFamily []osNode
	for _, n := range osNodes {
		if n.Identity == want {
			byName = append(byName, n)
		}
		if n.Family == want {
			byFamily = append(byFamily, n)
		}
	}
	switch {
	case len(byName) == 1:
		return byName[0], nil
	case len(byName) > 1:
		return osNode{}, fmt.Errorf("the load holds %d os nodes named %s: %s", len(byName), want, osNodeNames(byName))
	case len(byFamily) == 1:
		return byFamily[0], nil
	case len(byFamily) > 1:
		return osNode{}, fmt.Errorf("the load holds %d os nodes of family %s: %s", len(byFamily), want, osNodeNames(byFamily))
	}
	return osNode{}, fmt.Errorf("the load holds no os node named %s, nor of family %s: import it or name another os node with --os", want, want)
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
