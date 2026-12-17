// Command serve is the OUT-OF-PROCESS entrypoint for the release-package plugin: a
// thin shim serving the importable CharlyServer over go-plugin gRPC (the SAME server
// compiles INTO charly in-process via registerCompiledPlugin). In CLI mode CLIMain runs
// the command.
package main

import (
	generatepackages "github.com/opencharly/plugin-generate-packages/candy/plugin-generate-packages"
	"github.com/opencharly/sdk"
)

func main() {
	sdk.Main(generatepackages.NewServer(), generatepackages.CLIMain)
}
