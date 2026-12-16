package apiclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// PrettyJSON formats raw JSON bytes with 2-space indentation.
// Returns (formatted, true) when raw is valid JSON, otherwise (string(raw), false).
func PrettyJSON(raw []byte) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", false
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, trimmed, "", "  "); err != nil {
		return string(raw), false
	}
	return buf.String(), true
}

// ExtractJSONPath evaluates a practical JSONPath subset against a JSON document:
// e.g. `$.access_token`, `$.data.user.id`, `$.items[0].id`, `items[0].email`.
// Returns the extracted scalar as a string, or compact JSON for objects/arrays.
func ExtractJSONPath(raw []byte, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("empty JSONPath")
	}
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return "", fmt.Errorf("response is not valid JSON: %w", err)
	}

	p := strings.TrimPrefix(path, "$")
	p = strings.TrimPrefix(p, ".")
	if p == "" {
		return formatExtractedValue(root), nil
	}

	cur := root
	tokens := parseJSONPathTokens(p)
	for _, tok := range tokens {
		if tok.isIndex {
			arr, ok := cur.([]any)
			if !ok {
				return "", fmt.Errorf("expected array at index [%d]", tok.index)
			}
			if tok.index < 0 || tok.index >= len(arr) {
				return "", fmt.Errorf("index [%d] out of bounds (len %d)", tok.index, len(arr))
			}
			cur = arr[tok.index]
			continue
		}
		obj, ok := cur.(map[string]any)
		if !ok {
			return "", fmt.Errorf("expected object for key %q", tok.key)
		}
		val, exists := obj[tok.key]
		if !exists {
			return "", fmt.Errorf("key %q not found", tok.key)
		}
		cur = val
	}
	return formatExtractedValue(cur), nil
}

type pathToken struct {
	key     string
	index   int
	isIndex bool
}

func parseJSONPathTokens(p string) []pathToken {
	var out []pathToken
	for segment := range strings.SplitSeq(p, ".") {
		if segment == "" {
			continue
		}
		for segment != "" {
			bIdx := strings.IndexByte(segment, '[')
			if bIdx < 0 {
				out = append(out, pathToken{key: segment})
				break
			}
			if bIdx > 0 {
				out = append(out, pathToken{key: segment[:bIdx]})
			}
			end := strings.IndexByte(segment[bIdx:], ']')
			if end < 0 {
				out = append(out, pathToken{key: segment[bIdx:]})
				break
			}
			inner := strings.Trim(segment[bIdx+1:bIdx+end], `"' `)
			if idx, err := strconv.Atoi(inner); err == nil {
				out = append(out, pathToken{index: idx, isIndex: true})
			} else if inner != "" {
				out = append(out, pathToken{key: inner})
			}
			segment = segment[bIdx+end+1:]
		}
	}
	return out
}

func formatExtractedValue(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprint(val)
		}
		return string(b)
	}
}

// DiffKind classifies one line in a response diff.
type DiffKind int

const (
	DiffEqual DiffKind = iota
	DiffRemoved
	DiffAdded
)

// DiffLine is one line in a computed response diff.
type DiffLine struct {
	Kind DiffKind
	Text string
}

// HeaderDiff summarizes header differences between two responses.
type HeaderDiff struct {
	Key   string
	Left  string
	Right string
	Kind  DiffKind // DiffAdded, DiffRemoved, or DiffEqual (changed value)
}

// ResponseDiff compares a baseline (Left) response against a current (Right) response.
type ResponseDiff struct {
	LeftStatus  string
	RightStatus string
	StatusSame  bool
	HeaderDiffs []HeaderDiff
	BodyLines   []DiffLine
	AddedCount  int
	RemovedCnt  int
}

// DiffResponses computes a structural diff between two responses (status,
// headers with sensitive values masked, and formatted JSON or text body).
func DiffResponses(left, right *Response) ResponseDiff {
	out := ResponseDiff{}
	if left == nil && right == nil {
		return out
	}
	if left != nil {
		out.LeftStatus = left.Status
	}
	if right != nil {
		out.RightStatus = right.Status
	}
	out.StatusSame = out.LeftStatus == out.RightStatus

	// Header diff (redacted so secrets do not leak into diff output).
	lh := RedactHeaders(nil)
	rh := RedactHeaders(nil)
	if left != nil {
		lh = RedactHeaders(left.Headers)
	}
	if right != nil {
		rh = RedactHeaders(right.Headers)
	}
	keySet := map[string]bool{}
	for k := range lh {
		keySet[k] = true
	}
	for k := range rh {
		keySet[k] = true
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		lv := strings.Join(lh.Values(k), ", ")
		rv := strings.Join(rh.Values(k), ", ")
		if lv == rv {
			continue
		}
		kind := DiffEqual
		if lv == "" {
			kind = DiffAdded
		} else if rv == "" {
			kind = DiffRemoved
		}
		out.HeaderDiffs = append(out.HeaderDiffs, HeaderDiff{
			Key:   k,
			Left:  lv,
			Right: rv,
			Kind:  kind,
		})
	}

	leftText := ""
	rightText := ""
	if left != nil {
		if pretty, ok := PrettyJSON(left.Body); ok {
			leftText = pretty
		} else {
			leftText = string(left.Body)
		}
	}
	if right != nil {
		if pretty, ok := PrettyJSON(right.Body); ok {
			rightText = pretty
		} else {
			rightText = string(right.Body)
		}
	}

	out.BodyLines = diffLines(splitLines(leftText), splitLines(rightText))
	for _, l := range out.BodyLines {
		switch l.Kind {
		case DiffAdded:
			out.AddedCount++
		case DiffRemoved:
			out.RemovedCnt++
		}
	}
	return out
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Split(s, "\n")
}

// diffLines computes an LCS-based line diff (bounded to avoid quadratic blowup on huge payloads).
func diffLines(a, b []string) []DiffLine {
	const maxMatrixLines = 600
	if len(a) > maxMatrixLines || len(b) > maxMatrixLines {
		// Fall back to simple prefix/suffix comparison on huge bodies.
		var out []DiffLine
		for _, l := range a {
			out = append(out, DiffLine{Kind: DiffRemoved, Text: l})
		}
		for _, l := range b {
			out = append(out, DiffLine{Kind: DiffAdded, Text: l})
		}
		return out
	}

	m, n := len(a), len(b)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	var out []DiffLine
	i, j := 0, 0
	for i < m && j < n {
		switch {
		case a[i] == b[j]:
			out = append(out, DiffLine{Kind: DiffEqual, Text: a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, DiffLine{Kind: DiffRemoved, Text: a[i]})
			i++
		default:
			out = append(out, DiffLine{Kind: DiffAdded, Text: b[j]})
			j++
		}
	}
	for ; i < m; i++ {
		out = append(out, DiffLine{Kind: DiffRemoved, Text: a[i]})
	}
	for ; j < n; j++ {
		out = append(out, DiffLine{Kind: DiffAdded, Text: b[j]})
	}
	return out
}
