package schwab

import "net/http"

// Not generated. Internals the external tests check.

var (
	DateTimeKeys          = dateTimeKeys
	DateTimeKeysOtherwise = dateTimeKeysOtherwise
)

// HTTPClientOf is the http.Client behind New's guard.
func HTTPClientOf(c *ClientWithResponses) *http.Client {
	return c.ClientInterface.(*Client).Client.(readOnly).next.(*http.Client)
}

// ColonOffsets is the timestamp rewrite the guard applies to a JSON body.
var ColonOffsets = colonOffsets
