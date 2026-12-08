//go:build ignore

package sub

const flagged = "2026-10"

var rawFlagged = `2027-04`

const trailing = "2026-07" // api-version-literal: ok (pins an older version on purpose)

// api-version-literal: ok (a marker on its own line does not cover the next line)
const nextLine = "2025-10"

var notVersions = []string{"2026-03", "20261-10", "2026-101", "2026-10-01T00:00:00Z", "2026-10-1"}

var call = fmt("2026-01") // other comment

const jsonBody = `{"error": {"code": "INVALID_ARGUMENT"},
	"details": {"api_version": "2026-10"}}`

var header = "X-Pinecone-Api-Version: 2025-04"

var message = "unsupported API version 2026-10" // api-version-literal: ok (quoted server text)
