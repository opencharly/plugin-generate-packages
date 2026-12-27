package packagekit

// packaging.go — parse the `packaging:` section from a charly.yml into the
// spec.Packaging type (yaml v4 into the CUE-generated struct — no hand-transcribed
// copy). The packaging section is the SINGLE source of truth for all distro-specific
// package metadata (name, description, per-format deps, variants); the
// generate-packages plugin reads ONLY this file, never a deps table or PKGBUILD/spec/
// debian-control.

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
