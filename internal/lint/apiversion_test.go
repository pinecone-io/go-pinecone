package lint

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNoAPIVersionLiterals fails on any API version such as "2026-10" in a string literal in this
// module, outside generated code. Use gen.PineconeApiVersion instead, or end the
// line with a "// api-version-literal: ok" comment that says why the literal is intentional.
func TestNoAPIVersionLiterals(t *testing.T) {
	root := moduleRoot(t)
	found, err := FindAPIVersionLiterals(root)
	require.NoError(t, err)
	for _, lit := range found {
		t.Errorf("%s: API version literal %q: use gen.PineconeApiVersion, or add a trailing // %s comment with a reason",
			lit.Pos, lit.Value, APIVersionLiteralMarker)
	}
}

func TestFindAPIVersionLiterals(t *testing.T) {
	found, err := FindAPIVersionLiterals(filepath.Join("testdata", "apiversion"))
	require.NoError(t, err)
	assert.Equal(t, []APIVersionLiteral{
		{Pos: "sub/fixture.go:5:17", Value: "2026-10"},  // api-version-literal: ok (fixture expectation)
		{Pos: "sub/fixture.go:7:19", Value: "2027-04"},  // api-version-literal: ok (fixture expectation)
		{Pos: "sub/fixture.go:12:18", Value: "2025-10"}, // api-version-literal: ok (fixture expectation)
		{Pos: "sub/fixture.go:16:16", Value: "2026-01"}, // api-version-literal: ok (fixture expectation)
		{Pos: "sub/fixture.go:19:30", Value: "2026-10"}, // api-version-literal: ok (fixture expectation)
		{Pos: "sub/fixture.go:21:14", Value: "2025-04"}, // api-version-literal: ok (fixture expectation)
	}, found)
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "no go.mod above %s", dir)
		dir = parent
	}
}
