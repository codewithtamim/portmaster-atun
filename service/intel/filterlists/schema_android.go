//go:build android

package filterlists

import (
	"fmt"
	"strings"
)

const supportedSchemaMajor = "v2"

// checkListIndexSchema returns an error if the major schema version of the index
// is not supported. The previous index then stays in use.
func checkListIndexSchema(index *ListIndexFile) error {
	major, _, _ := strings.Cut(strings.TrimSpace(index.SchemaVersion), ".")
	if major != supportedSchemaMajor {
		return fmt.Errorf("intel/filterlists: list index schema %q is not supported, need %s.x", index.SchemaVersion, supportedSchemaMajor)
	}
	return nil
}
