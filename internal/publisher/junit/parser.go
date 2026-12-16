// Package junit reads bounded, untrusted JUnit reports without retaining logs.
package junit

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/qali-project/qali/internal/repository/domain"
)

const MaxBytes = 16 << 20
const maxResults = 10000

var errReport = errors.New("invalid or oversized JUnit report")

type attempt struct {
	status string
	ms     int64
}
type testcase struct {
	name          string
	id            *uuid.UUID
	main          attempt
	before, after []attempt
}

type parser struct {
	stack   []string
	suites  []string
	current *testcase
	rows    []domain.AutomationInput
}

// Parse consumes the entire stream before publishing anything. The byte cap
// also bounds a single XML token. Never allocate from declared suite counts.
func Parse(r io.Reader) ([]domain.AutomationInput, error) {
	limit := &io.LimitedReader{R: r, N: MaxBytes + 1}
	buffered := bufio.NewReader(limit)
	if head, _ := buffered.Peek(3); bytes.Equal(head, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = buffered.Discard(3)
	}
	decoder := xml.NewDecoder(buffered)
	var p parser
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errReport
		}
		switch v := token.(type) {
		case xml.Directive:
			return nil, errReport
		case xml.ProcInst:
			if v.Target != "xml" || len(p.stack) > 0 || len(p.rows) > 0 {
				return nil, errReport
			}
		case xml.CharData:
			if len(p.stack) == 0 && len(bytes.TrimSpace(v)) != 0 {
				return nil, errReport
			}
		case xml.StartElement:
			if !p.start(v) {
				return nil, errReport
			}
		case xml.EndElement:
			if !p.end(v.Name.Local) {
				return nil, errReport
			}
		}
	}
	if limit.N == 0 || len(p.rows) == 0 || len(p.stack) != 0 {
		return nil, errReport
	}
	return p.rows, nil
}

func duration(s string) (int64, bool) {
	if s == "" {
		return 0, true
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || n < 0 || n > 900719925.474 {
		return 0, false
	}
	return int64(math.Round(n * 1000)), true
}

func (p *parser) start(e xml.StartElement) bool {
	if len(p.stack) >= 64 || len(e.Attr) > 128 {
		return false
	}
	tag := e.Name.Local
	parent := ""
	if len(p.stack) > 0 {
		parent = p.stack[len(p.stack)-1]
	} else if len(p.rows) > 0 || tag != "testsuite" && tag != "testsuites" {
		return false
	}
	attrs := map[string]string{}
	for _, a := range e.Attr {
		if _, found := attrs[a.Name.Local]; found {
			return false
		}
		if len(a.Value) > 65536 {
			return false
		}
		attrs[a.Name.Local] = a.Value
	}
	p.stack = append(p.stack, tag)
	switch tag {
	case "testsuites", "testsuite":
		if parent != "" && parent != "testsuite" && parent != "testsuites" {
			return false
		}
		if tag == "testsuite" {
			p.suites = append(p.suites, attrs["name"])
		}
	case "testcase":
		if parent != "testsuite" || p.current != nil || len(p.rows) >= maxResults {
			return false
		}
		name := strings.TrimSpace(attrs["name"])
		if name == "" {
			return false
		}
		prefix := attrs["classname"]
		if prefix == "" {
			prefix = strings.Trim(strings.Join(p.suites, "."), ".")
		}
		if prefix != "" {
			name = prefix + "." + name
		}
		ms, ok := duration(attrs["time"])
		if !ok || !domain.CIName(name) || !utf8.ValidString(name) {
			return false
		}
		p.current = &testcase{name: name, main: attempt{"passed", ms}}
	case "property":
		if p.current != nil && parent == "properties" && attrs["name"] == "qali.caseId" {
			id, err := uuid.Parse(attrs["value"])
			if err != nil || id == uuid.Nil || p.current.id != nil {
				return false
			}
			p.current.id = &id
		}
	case "failure", "error", "skipped", "rerunFailure", "rerunError", "flakyFailure", "flakyError":
		if parent != "testcase" || p.current == nil {
			return false
		}
		c := p.current
		switch tag {
		case "failure", "error", "skipped":
			if c.main.status != "passed" {
				return false
			}
			c.main.status = map[string]string{"failure": "failed", "error": "error", "skipped": "skipped"}[tag]
		default:
			if len(p.rows)+len(c.before)+len(c.after)+2 > maxResults {
				return false
			}
			ms, ok := duration(attrs["time"])
			if !ok {
				return false
			}
			a := attempt{"failed", ms}
			if strings.HasSuffix(tag, "Error") {
				a.status = "error"
			}
			if strings.HasPrefix(tag, "flaky") {
				c.before = append(c.before, a)
			} else {
				c.after = append(c.after, a)
			}
		}
	}
	return true
}

func (p *parser) end(tag string) bool {
	if len(p.stack) == 0 {
		return false
	}
	p.stack = p.stack[:len(p.stack)-1]
	switch tag {
	case "testsuite":
		p.suites = p.suites[:len(p.suites)-1]
	case "testcase":
		c := p.current
		for _, a := range append(append(c.before, c.main), c.after...) {
			p.rows = append(p.rows, domain.AutomationInput{Name: c.name, CaseID: c.id, Status: a.status, DurationMs: a.ms})
		}
		p.current = nil
	}
	return len(p.stack) > 0 || len(p.rows) > 0
}
