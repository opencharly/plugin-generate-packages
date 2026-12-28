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
		"#ReleasePackageArgument": {
			`{"candy":"c","binary":"b","version":"v","maintainer":"m","license_file":"l","arch":"amd64","out":"o"}`:                                                          true,
			`{"candy":"c","binary":"b","version":"v","maintainer":"m","license_file":"l","arch":"amd64","out":"o","format":["deb","rpm"],"os":"debian","variant":"minimal"}`: true,
			`{}`:            false,
			`{"candy":"c"}`: false,
			`{"candy":"c","binary":"b","version":"v","maintainer":"m","license_file":"l","arch":"amd64","out":"o","format":"deb"}`: false,
			`{"candy":"c","binary":"b","version":"v","maintainer":"m","license_file":"l","arch":"amd64","out":"o","os":1}`:         false,
			`{"candy":"c","binary":"b","version":"v","maintainer":"m","license_file":"l","arch":"amd64","out":"o","word":"x"}`:     false,
		},
	})
}

func TestCLIMainRefuses(t *testing.T) {
	if rc := CLIMain([]string{"--candy", "charly.yml"}); rc != 2 {
		t.Errorf("CLIMain = %d, want 2: charly runs the command", rc)
	}
}
