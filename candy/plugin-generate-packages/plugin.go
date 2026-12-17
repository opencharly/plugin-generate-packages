// Package generatepackages is the importable form of the charly plugin owning the
// `charly release-package` command — the native-package surface (nFPM). It serves the
// `subcommand:release-package` key's `run` row (the bidirectional terminal stream,
// DESIGN §4.2) and answers `describe` with sdk.Meta, usable in BOTH placements:
// COMPILED INTO charly in-process (the same server is registered via
// plugins_generated.go) or served OUT-OF-PROCESS by cmd/serve through transport.Main.
//
// The plugin is the command surface ONLY: every nFPM/parsing/variant/optdepends
// function lives in sdk/packagekit (shared with the sdk's localpkg replacement). The
// plugin reads the `packaging:` section from the charly.yml named by --candy and builds
// the packages from that + the flags — no deps table, no other metadata resource.
package generatepackages

import (
	"embed"
	"fmt"

	"github.com/opencharly/sdk"
	pb "github.com/opencharly/spec/proto"
)

//go:embed schema/*.cue
var schemaFS embed.FS

// NewMeta returns the shared describe half of this plugin's CharlyServer: its subcommand
// capability (`subcommand:release-package`) and the plugin's CUE schema.
func NewMeta() *sdk.Meta {
	return sdk.NewMeta(
		[]sdk.ProvidedCapability{{Class: "subcommand", Word: "release-package"}},
		schemaFS)
}

// server serves the rows of the `subcommand` role this plugin provides: sdk.Meta answers
// `describe`, and Run serves the `run` row.
type server struct{ *sdk.Meta }

// NewServer is the plugin's CharlyServer: the one constructor the per-plugin cmd/serve
// passes to sdk.Main and a shared charly-lib registry names for this plugin.
func NewServer() pb.CharlyServer { return server{NewMeta()} }

// CLIMain is the command-mode entry point when the binary is executed directly (not in
// go-plugin serve mode).
func CLIMain(args []string) int {
	if err := runFromArgs(args); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
