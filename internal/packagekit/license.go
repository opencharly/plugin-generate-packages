package packagekit

import (
	"fmt"
	"os"

	"github.com/google/licensecheck"
)

// licenseCoverage is the share of a license file, in percent, that has to be the text of the license it
// is recognized as. The rest is what a holder adds, such as the copyright line.
const licenseCoverage = 75

// LicenseOf returns the SPDX identifier of the one license whose text the file at path holds.
func LicenseOf(path string) (string, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read the license: %w", err)
	}
	found := licensecheck.Scan(text)
	if len(found.Match) != 1 || found.Percent < licenseCoverage {
		var ids []string
		for _, m := range found.Match {
			ids = append(ids, m.ID)
		}
		return "", fmt.Errorf("%s holds no text of exactly one known license: found %v in %.0f%% of it", path, ids, found.Percent)
	}
	return found.Match[0].ID, nil
}
