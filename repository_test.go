package generatepackages

import (
	"testing"

	"github.com/opencharly/sdk/plugintest"
)

func TestTheRepositorySaysWhatThePluginDescribes(t *testing.T) {
	plugintest.Repository(t, plugintest.Start(t, "./cmd/serve", nil))
}

func TestTheSchemaTakesWhatTheCommandTakes(t *testing.T) {
	plugintest.Schema(t, map[string]map[string]bool{
		"#ReleasePackageSubcommand": {
			`{"args":["--binary","charly"]}`: true,
			`{"args":[]}`:                    true,
			`{}`:                             false,
			`{"args":"--help"}`:              false,
			`{"args":[],"word":"x"}`:         false,
		},
	})
}
