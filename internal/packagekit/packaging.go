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

// ParsePackaging reads the packaging node from charly.yml bytes: the top-level
// node whose body declares `packaging` (D-CANDY-11), with its `description`
// beside it (D-VAL-23). Any other top-level key is skipped, a scalar among them.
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
	for i := 0; i+1 < len(root.Content); i += 2 {
		val := root.Content[i+1]
		if val.Kind != yaml.MappingNode {
			continue
		}
		var node struct {
			Description string          `yaml:"description"`
			Packaging   *spec.Packaging `yaml:"packaging"`
		}
		if err := val.Decode(&node); err != nil {
			return nil, fmt.Errorf("parse charly.yml: %w", err)
		}
		if node.Packaging != nil {
			return &PackagingNode{Description: node.Description, Packaging: node.Packaging}, nil
		}
	}
	return nil, fmt.Errorf("no packaging: section in charly.yml")
}
