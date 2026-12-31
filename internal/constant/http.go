package constant

// HTTP headers the providers set or read.
const (
	HeaderAccept        = "Accept"
	HeaderAuthorization = "Authorization"
	HeaderContentType   = "Content-Type"
	HeaderLocation      = "Location"
	HeaderRetryAfter    = "Retry-After"
)

// BearerPrefix precedes a token in the Authorization header.
const BearerPrefix = "Bearer "

// Media types.
const (
	MediaTypeJSON        = "application/json"
	MediaTypeForm        = "application/x-www-form-urlencoded"
	MediaTypeOctetStream = "application/octet-stream"
)
