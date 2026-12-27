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
			`{"candy":"c","binary":"b","version":"v","maintainer":"m","license_file":"l","arch":"amd64","out":"o"}`:                                             true,
			`{"candy":"c","binary":"b","version":"v","maintainer":"m","license_file":"l","arch":"amd64","out":"o","formats":["deb","rpm"],"variant":"minimal"}`: true,
			`{}`:            false,
			`{"candy":"c"}`: false,
			`{"candy":"c","binary":"b","version":"v","maintainer":"m","license_file":"l","arch":"amd64","out":"o","formats":"deb"}`: false,
			`{"candy":"c","binary":"b","version":"v","maintainer":"m","license_file":"l","arch":"amd64","out":"o","word":"x"}`:      false,
		},
	})
}
