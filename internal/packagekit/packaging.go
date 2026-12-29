package packagekit

// packaging.go — parse the `packaging` node from a charly.yml into the node's
// description and its spec.Packaging block (yaml v4 into the CUE-generated struct —
// no hand-transcribed copy): `name`, `format`, `depend` and `variant` (D-CANDY-11,
// D-CANDY-6). The block is the one source of charly's native-package metadata; the
// OS packages the plugins a variant names need come from core's `node` store
// (pluginpackages.go, D-PROTO-21).

import (
	"fmt"
	"os"
	"strings"

	"github.com/opencharly/spec/spec"
	"go.yaml.in/yaml/v4"
)

// PackagingNode is the node that declares `packaging:`: its description
// (D-CANDY-11: charly's own packaging is the node's `description` and its
// `packaging`) and the packaging block.
type PackagingNode struct {
	Description string
	Packaging   *spec.Packaging
}

// LoadPackaging reads the packaging node from a charly.yml on disk.
func LoadPackaging(path string) (*PackagingNode, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return ParsePackaging(data)
}

// ParsePackaging reads the packaging node from charly.yml bytes (D-CANDY-11): the one top-level
// node whose body declares `packaging`, with its `description` beside the block (D-KIND-3,
// D-VAL-23: a node that declares `packaging` declares nothing else but its `description`). A
// second node declaring `packaging`, a packaging node without its description, or a field beside
// them is refused.
func ParsePackaging(data []byte) (*PackagingNode, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse charly.yml: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, fmt.Errorf("no packaging: section in charly.yml")
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("no packaging: section in charly.yml")
	}
	var declared []string
	var found *PackagingNode
	for i := 0; i+1 < len(root.Content); i += 2 {
		name := root.Content[i].Value
		val := root.Content[i+1]
		if val.Kind != yaml.MappingNode || !mappingHas(val, "packaging") {
			continue
		}
		declared = append(declared, name)
		var node struct {
			Description string          `yaml:"description"`
			Packaging   *spec.Packaging `yaml:"packaging"`
		}
		if err := val.Decode(&node); err != nil {
			return nil, fmt.Errorf("parse charly.yml: %w", err)
		}
		for j := 0; j+1 < len(val.Content); j += 2 {
			switch val.Content[j].Value {
			case "description", "packaging":
			default:
				return nil, fmt.Errorf("node %s: a node that declares `packaging` declares nothing else but its `description` (D-VAL-23), and it carries %q", name, val.Content[j].Value)
			}
		}
		if strings.TrimSpace(node.Description) == "" {
			return nil, fmt.Errorf("node %s: a packaging node declares its `description` (D-KIND-3)", name)
		}
		if node.Packaging == nil {
			return nil, fmt.Errorf("node %s: `packaging` is empty", name)
		}
		found = &PackagingNode{Description: node.Description, Packaging: node.Packaging}
	}
	if len(declared) == 0 {
		return nil, fmt.Errorf("no packaging: section in charly.yml")
	}
	if len(declared) > 1 {
		return nil, fmt.Errorf("no other node declares `packaging` (D-CANDY-11): %s", strings.Join(declared, ", "))
	}
	return found, nil
}

// mappingHas reports whether the mapping node n has a key with this name.
func mappingHas(n *yaml.Node, key string) bool {
	for j := 0; j+1 < len(n.Content); j += 2 {
		if n.Content[j].Value == key {
			return true
		}
	}
	return false
}
