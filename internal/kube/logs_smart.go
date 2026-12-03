package kube

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// ParseJSONFields detects whether a log line is a JSON object and returns its
// top-level fields without pretty-printing.
func ParseJSONFields(text string) (map[string]any, bool) {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return nil, false
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(trimmed), &fields); err != nil || len(fields) == 0 {
		return nil, false
	}
	return fields, true
}

// PrettyJSON formats parsed JSON log fields with two-space indentation.
func PrettyJSON(fields map[string]any) string {
	buf, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return ""
	}
	return string(buf)
}

// ParseJSONLog detects whether a log line is a JSON object, returning its
// top-level fields and indented pretty-printed representation.
func ParseJSONLog(text string) (fields map[string]any, pretty string, ok bool) {
	fields, ok = ParseJSONFields(text)
	if !ok {
		return nil, "", false
	}
	pretty = PrettyJSON(fields)
	if pretty == "" {
		pretty = strings.TrimSpace(text)
	}
	return fields, pretty, true
}

// JSONFieldPairs extracts concise scalar key=value pairs from a parsed JSON log object
// in deterministic priority order for clickable filter chips.
func JSONFieldPairs(fields map[string]any, limit int) [][2]string {
	if len(fields) == 0 || limit <= 0 {
		return nil
	}
	priority := []string{"level", "severity", "service", "component", "logger", "method", "status", "code", "path", "err", "error", "trace_id", "request_id"}
	seen := make(map[string]bool)
	out := make([][2]string, 0, min(len(fields), limit))

	appendIfScalar := func(k string) {
		if len(out) >= limit || seen[k] {
			return
		}
		v, ok := fields[k]
		if !ok || v == nil {
			return
		}
		val, scalar := formatJSONScalar(v)
		if !scalar || val == "" || len(val) > 48 {
			return
		}
		seen[k] = true
		out = append(out, [2]string{k, val})
	}

	for _, k := range priority {
		appendIfScalar(k)
	}
	if len(out) < limit {
		keys := make([]string, 0, len(fields))
		for k := range fields {
			if !seen[k] && k != "msg" && k != "message" && k != "time" && k != "ts" && k != "timestamp" {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		for _, k := range keys {
			appendIfScalar(k)
		}
	}
	return out
}

// MatchesJSONField checks whether a JSON log line contains key with value val.
func MatchesJSONField(text, key, val string) bool {
	if key == "" {
		return true
	}
	fields, ok := ParseJSONFields(text)
	if !ok {
		return false
	}
	v, exists := fields[key]
	if !exists || v == nil {
		return false
	}
	s, scalar := formatJSONScalar(v)
	return scalar && strings.EqualFold(s, val)
}

func formatJSONScalar(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), true
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x)), true
		}
		return fmt.Sprintf("%g", x), true
	case bool:
		if x {
			return "true", true
		}
		return "false", true
	default:
		return "", false
	}
}
