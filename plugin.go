// Package generatepackages is the `charly release-package` command (D-PLUG-1): it builds charly's own
// native packages from the `packaging:` metadata.
//
// One server serves it in both places a plugin runs: core calls NewServer in its own process for the
// copy its binary carries, and cmd/serve starts the same server as a process of its own (D-CORE-4,
// D-PROTO-3). So the command writes to its call and works in the directory the call names, never in the
// process's own (D-PROTO-10, D-PROTO-16).
package generatepackages

import (
	"context"
	"fmt"
	"os"

	"github.com/opencharly/sdk"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

// module is the Go module that serves the plugin.
const module = "github.com/opencharly/plugin-generate-packages"

// word is the command the plugin serves, as its registry key has it, and typed is the command as a
// person writes it (D-NAME-2).
const (
	word  = "release_package"
	typed = "release-package"
)

// NewMeta is the plugin's `describe` answer: its module and the method of its one key (D-PROTO-5).
func NewMeta() *sdk.Meta {
	d := spec.DescribeOutput{Module: module}
	d.Method.Subcommand = map[string][]spec.Word{word: {"run"}}
	return sdk.NewMeta(d)
}

// server answers `describe` through sdk.Meta and `run` through sdk.ServeCommand. Every other method of
// the table is refused.
type server struct{ *sdk.Meta }

// NewServer is the plugin's method-table server.
func NewServer() pb.CharlyServer { return server{NewMeta()} }

// Run answers the `run` row.
func (server) Run(stream pb.Charly_RunServer) error {
	return sdk.ServeCommand(stream, word, func(_ context.Context, cmd sdk.Command) error {
		return releasePackage(cmd)
	})
}

// CLIMain refuses: charly runs the command, and tells it where it was typed.
func CLIMain(args []string) int {
	fmt.Fprintf(os.Stderr, "plugin-generate-packages: run it as `charly %s` (asked with %q)\n", typed, args)
	return 2
}
