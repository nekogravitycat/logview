// Package parse turns raw `docker logs --timestamps` lines into structured
// records: engine timestamp, level, message and flattened fields.
package parse

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Format of a line body.
const (
	FormatJSON   = "json"
	FormatLogfmt = "logfmt"
	FormatText   = "text"
)

// Line is one parsed log line as sent to the browser. Short JSON names keep
// payloads small at 20k lines per view.
type Line struct {
	// T is the engine timestamp corrected to the local clock, in Unix microseconds.
	T int64 `json:"t"`
	// RT is the engine timestamp as reported by the source host.
	RT string `json:"rt,omitempty"`
	// NoTS marks a line without an engine timestamp; T is inherited.
	NoTS bool `json:"nts,omitempty"`
	// Level is trace|debug|info|warn|error|fatal, or "" when unknown.
	Level string `json:"lv,omitempty"`
	// Msg is the message; omitted when equal to Raw.
	Msg string `json:"m,omitempty"`
	// Fields are flattened key/value pairs in display order.
	Fields [][2]string `json:"f,omitempty"`
	// Raw is the line body without the engine timestamp.
	Raw    string `json:"r"`
	Format string `json:"k"`
	// Trunc reports that Raw was cut at the line byte limit.
	Trunc bool `json:"tr,omitempty"`
	// ST is the service-reported time, shown in details only.
	ST string `json:"st,omitempty"`
	// N is the number of continuation lines merged into this one.
	N int `json:"n,omitempty"`
	// Cont marks a live line that continues the previous line of its view;
	// the browser appends it there.
	Cont bool `json:"c,omitempty"`
}

// Options configures field recognition.
type Options struct {
	LevelKeys     []string
	MessageKeys   []string
	TimeKeys      []string
	StripPrefixes []string
	// Priority keys are shown first among fields (correlation keys).
	Priority []string
	MaxBytes int
}

// Parser parses lines with fixed options.
type Parser struct {
	opt      Options
	levelSet map[string]bool
	msgSet   map[string]bool
	timeSet  map[string]bool
	priority map[string]int
}

func New(opt Options) *Parser {
	p := &Parser{opt: opt, levelSet: set(opt.LevelKeys), msgSet: set(opt.MessageKeys), timeSet: set(opt.TimeKeys), priority: map[string]int{}}
	for i, k := range opt.Priority {
		p.priority[k] = i
	}
	return p
}

func set(keys []string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

// SplitTimestamp separates the RFC3339Nano engine timestamp prefix.
func SplitTimestamp(line []byte) (time.Time, []byte, bool) {
	sp := bytes.IndexByte(line, ' ')
	if sp < 20 || sp > 40 {
		return time.Time{}, line, false
	}
	t, err := time.Parse(time.RFC3339Nano, string(line[:sp]))
	if err != nil {
		return time.Time{}, line, false
	}
	return t, line[sp+1:], true
}

// Parse parses a body (timestamp already removed). The caller sets T/RT.
func (p *Parser) Parse(body []byte) Line {
	var l Line
	body = bytes.TrimRight(body, "\r\n")
	if p.opt.MaxBytes > 0 && len(body) > p.opt.MaxBytes {
		// Cut on a rune boundary.
		i := p.opt.MaxBytes
		for i > 0 && !utf8.RuneStart(body[i]) {
			i--
		}
		body = body[:i]
		l.Trunc = true
	}
	raw := string(body)
	if !utf8.ValidString(raw) {
		raw = strings.ToValidUTF8(raw, "�")
	}
	l.Raw = raw
	plain := stripANSI(raw)

	trimmed := strings.TrimSpace(plain)
	if !l.Trunc && len(trimmed) >= 2 && trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}' {
		var obj map[string]any
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		if dec.Decode(&obj) == nil {
			l.Format = FormatJSON
			var kv [][2]string
			flatten("", obj, &kv)
			p.finish(&l, kv)
			return l
		}
	}
	if kv, ok := parseLogfmt(plain); ok {
		l.Format = FormatLogfmt
		p.finish(&l, kv)
		return l
	}
	l.Format = FormatText
	l.Level = guessLevel(plain)
	return l
}

func (p *Parser) finish(l *Line, kv [][2]string) {
	fields := kv[:0:0]
	for _, f := range kv {
		k := f[0]
		for _, pre := range p.opt.StripPrefixes {
			if strings.HasPrefix(k, pre) && len(k) > len(pre) {
				k = k[len(pre):]
				break
			}
		}
		switch {
		case l.Level == "" && p.levelSet[k]:
			if lv := NormalizeLevel(f[1]); lv != "" {
				l.Level = lv
				continue
			}
		case l.Msg == "" && p.msgSet[k]:
			l.Msg = f[1]
			continue
		case l.ST == "" && p.timeSet[k]:
			l.ST = f[1]
			continue
		}
		fields = append(fields, [2]string{k, f[1]})
	}
	if len(p.priority) > 0 {
		sort.SliceStable(fields, func(i, j int) bool {
			pi, iok := p.priority[fields[i][0]]
			pj, jok := p.priority[fields[j][0]]
			if iok != jok {
				return iok
			}
			return iok && pi < pj
		})
	}
	l.Fields = fields
	if l.Level == "" && l.Msg != "" {
		l.Level = guessLevel(l.Msg)
	}
}

func flatten(prefix string, v any, out *[][2]string) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		// encoding/json loses key order; sorting keeps output stable.
		sort.Strings(keys)
		if len(keys) == 0 && prefix != "" {
			*out = append(*out, [2]string{prefix, "{}"})
		}
		for _, k := range keys {
			name := k
			if prefix != "" {
				name = prefix + "." + k
			}
			flatten(name, x[k], out)
		}
	case []any:
		b, _ := json.Marshal(x)
		*out = append(*out, [2]string{prefix, string(b)})
	case string:
		*out = append(*out, [2]string{prefix, x})
	case json.Number:
		*out = append(*out, [2]string{prefix, x.String()})
	case bool:
		*out = append(*out, [2]string{prefix, strconv.FormatBool(x)})
	case nil:
		*out = append(*out, [2]string{prefix, "null"})
	}
}

// parseLogfmt accepts a line when at least two tokens are key=value pairs
// and they make up most of the line.
func parseLogfmt(s string) ([][2]string, bool) {
	var kv [][2]string
	tokens, pairs := 0, 0
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		tokens++
		start := i
		for i < len(s) && s[i] != '=' && s[i] != ' ' && s[i] != '\t' && s[i] != '"' {
			i++
		}
		key := s[start:i]
		if i < len(s) && s[i] == '=' && isLogfmtKey(key) {
			i++
			var val string
			if i < len(s) && s[i] == '"' {
				j := i + 1
				var b strings.Builder
				for j < len(s) && s[j] != '"' {
					if s[j] == '\\' && j+1 < len(s) {
						j++
						switch s[j] {
						case 'n':
							b.WriteByte('\n')
						case 't':
							b.WriteByte('\t')
						default:
							b.WriteByte(s[j])
						}
					} else {
						b.WriteByte(s[j])
					}
					j++
				}
				if j >= len(s) {
					return nil, false
				}
				val = b.String()
				i = j + 1
			} else {
				vs := i
				for i < len(s) && s[i] != ' ' && s[i] != '\t' {
					i++
				}
				val = s[vs:i]
			}
			kv = append(kv, [2]string{key, val})
			pairs++
			continue
		}
		// Skip a non-pair token (quoted or bare).
		if i < len(s) && s[i] == '"' {
			j := strings.IndexByte(s[i+1:], '"')
			if j < 0 {
				return nil, false
			}
			i += j + 2
		}
		for i < len(s) && s[i] != ' ' && s[i] != '\t' {
			i++
		}
	}
	if pairs < 2 || pairs*2 < tokens+1 {
		return nil, false
	}
	return kv, true
}

func isLogfmtKey(k string) bool {
	if k == "" {
		return false
	}
	for i, r := range k {
		ok := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && (r >= '0' && r <= '9' || r == '.' || r == '-' || r == '@' || r == '/')
		if !ok {
			return false
		}
	}
	return true
}

// NormalizeLevel maps common level spellings to the six levels.
func NormalizeLevel(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "trace", "trc", "finest", "verbose", "10":
		return "trace"
	case "debug", "dbg", "fine", "20":
		return "debug"
	case "info", "inf", "information", "informational", "notice", "30":
		return "info"
	case "warn", "warning", "wrn", "40":
		return "warn"
	case "error", "err", "eror", "severe", "50":
		return "error"
	case "fatal", "ftl", "critical", "crit", "panic", "emerg", "emergency", "alert", "dpanic", "60":
		return "fatal"
	}
	return ""
}

var levelWord = regexp.MustCompile(`\b(TRACE|DEBUG|INFO|NOTICE|WARN|WARNING|ERROR|ERR|FATAL|CRITICAL|CRIT|PANIC|EMERG|[Tt]race|[Dd]ebug|[Ii]nfo|[Ww]arn|[Ww]arning|[Ee]rror|[Ff]atal|[Cc]ritical|[Pp]anic)\b`)

// guessLevel finds the first level keyword in a plain-text line. Title- and
// lowercase spellings only count inside brackets or before ':' to avoid
// matching ordinary words such as "no error".
func guessLevel(s string) string {
	if len(s) > 512 {
		s = s[:512]
	}
	for _, m := range levelWord.FindAllStringIndex(s, 4) {
		w := s[m[0]:m[1]]
		if w == strings.ToUpper(w) {
			return NormalizeLevel(w)
		}
		before, after := byte(0), byte(0)
		if m[0] > 0 {
			before = s[m[0]-1]
		}
		if m[1] < len(s) {
			after = s[m[1]]
		}
		if before == '[' || before == '<' || after == ']' || after == ':' || after == '>' || before == '|' {
			return NormalizeLevel(w)
		}
	}
	return ""
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func stripANSI(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	return ansiRE.ReplaceAllString(s, "")
}
