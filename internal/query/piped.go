package query

import (
	"io"
	"strings"
)

// MaxStdinContextBytes is the most piped stdin sent to the model as context.
const MaxStdinContextBytes = 32 << 10

// ReadPipedContext reads up to limit bytes from r. truncated reports whether
// more input was available.
func ReadPipedContext(r io.Reader, limit int) (text string, truncated bool, err error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return "", false, err
	}
	if len(data) > limit {
		return string(data[:limit]), true, nil
	}
	return string(data), false, nil
}

// AppendPipedContext adds piped stdin text to the query sent to the model.
func AppendPipedContext(query, piped string, truncated bool) string {
	if strings.TrimSpace(piped) == "" {
		return query
	}
	out := query + "\n\nContext (piped from stdin):\n" + strings.TrimRight(piped, "\n")
	if truncated {
		out += "\n[context truncated]"
	}
	return out
}
