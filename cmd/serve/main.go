// Command serve runs the plugin as a process of its own, on the descriptors core hands it (D-PROTO-2).
package main

import (
	generatepackages "github.com/opencharly/plugin-generate-packages"
	"github.com/opencharly/sdk"
)

func main() { sdk.Main(generatepackages.NewServer(), generatepackages.CLIMain) }
