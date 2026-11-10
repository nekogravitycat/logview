package parse

import (
	"regexp"
	"time"
)

// DefaultContinuation matches lines that continue the previous one: indented
// lines (Java/Python/Go stack frames), Java "Caused by:" and "... N more".
const DefaultContinuation = `^(?:[ \t]+\S|Caused by: |\.\.\. \d+ (?:more|common frames omitted))`

// Multiline decides whether a line continues the one before it.
type Multiline struct {
	re     *regexp.Regexp
	window time.Duration
}

// NewMultiline compiles a continuation rule; an empty pattern uses
// DefaultContinuation.
func NewMultiline(pattern string, window time.Duration) (*Multiline, error) {
	if pattern == "" {
		pattern = DefaultContinuation
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	return &Multiline{re: re, window: window}, nil
}

// Continues reports whether body (stamped ts) continues a line stamped
// prev. Lines without a timestamp are judged by the pattern alone.
func (m *Multiline) Continues(prev time.Time, ts time.Time, hasTS bool, body []byte) bool {
	if m == nil || len(body) == 0 || !m.re.Match(body) {
		return false
	}
	if !hasTS || prev.IsZero() || m.window <= 0 {
		return true
	}
	d := ts.Sub(prev)
	return d >= 0 && d <= m.window
}
