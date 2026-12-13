package apiclient

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Blinks44/hearth/internal/store"
)

// HTTPFileVar is a file-scoped `@name = value` declaration in a .http file.
type HTTPFileVar struct {
	Name  string
	Value string
}

// HTTPFile represents a parsed JetBrains HTTP Client / VS Code REST Client
// `.http` file while keeping file-level variables and comments intact.
type HTTPFile struct {
	Path         string
	LeadingLines []string // top-of-file comments preserved before @vars
	Variables    []HTTPFileVar
	Requests     []Request
}

// VarMap returns file-scoped variables as a map for template substitution.
func (f HTTPFile) VarMap() map[string]string {
	if len(f.Variables) == 0 {
		return nil
	}
	m := make(map[string]string, len(f.Variables))
	for _, v := range f.Variables {
		m[v.Name] = v.Value
	}
	return m
}

var httpMethods = map[string]bool{
	http.MethodGet:     true,
	http.MethodPost:    true,
	http.MethodPut:     true,
	http.MethodPatch:   true,
	http.MethodDelete:  true,
	http.MethodHead:    true,
	http.MethodOptions: true,
	"WEBSOCKET":        true,
	"WS":               true,
	"SSE":              true,
}

// ParseHTTPFile parses a standard `.http` / `.rest` file into variables and
// requests separated by `###` lines.
func ParseHTTPFile(raw string) HTTPFile {
	raw = strings.TrimPrefix(raw, "\ufeff")
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")

	var file HTTPFile
	var currentLines []string
	var currentName string
	seenSection := false
	seenRequest := false

	flush := func() {
		req, ok := parseHTTPSection(currentLines, currentName, len(file.Requests)+1)
		if ok {
			file.Requests = append(file.Requests, req)
			seenRequest = true
		}
		currentLines = nil
		currentName = ""
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "###") {
			if seenSection || len(currentLines) > 0 {
				flush()
			}
			seenSection = true
			currentName = strings.TrimSpace(strings.TrimPrefix(trimmed, "###"))
			continue
		}
		// File-scoped variables before any request or section.
		if !seenSection && !seenRequest && strings.HasPrefix(trimmed, "@") {
			if name, val, ok := parseFileVarLine(trimmed); ok {
				file.Variables = append(file.Variables, HTTPFileVar{Name: name, Value: val})
				continue
			}
		}
		if !seenSection && !seenRequest && len(file.Variables) == 0 && len(currentLines) == 0 && (trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//")) {
			if trimmed != "" {
				file.LeadingLines = append(file.LeadingLines, line)
			}
			continue
		}
		currentLines = append(currentLines, line)
	}
	if len(currentLines) > 0 || currentName != "" {
		flush()
	}

	return file
}

func parseFileVarLine(trimmed string) (name, val string, ok bool) {
	rest := strings.TrimPrefix(trimmed, "@")
	idx := strings.IndexByte(rest, '=')
	if idx <= 0 {
		return "", "", false
	}
	name = strings.TrimSpace(rest[:idx])
	if name == "" || strings.ContainsAny(name, " \t") {
		return "", "", false
	}
	val = strings.TrimSpace(rest[idx+1:])
	return name, val, true
}

func parseHTTPSection(lines []string, sectionName string, seq int) (Request, bool) {
	var leadingComments []string
	reqLineIdx := -1
	explicitName := sectionName

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			if rawName, ok := strings.CutPrefix(trimmed, "# @name "); ok {
				if n := strings.TrimSpace(rawName); n != "" && explicitName == "" {
					explicitName = n
				}
			}
			leadingComments = append(leadingComments, line)
			continue
		}
		reqLineIdx = i
		break
	}
	if reqLineIdx < 0 {
		return Request{}, false
	}

	method, rawURL, proto := parseRequestLine(strings.TrimSpace(lines[reqLineIdx]))
	if rawURL == "" {
		return Request{}, false
	}

	// Consume multi-line query continuation lines (?foo=1 / &bar=2).
	i := reqLineIdx + 1
	var urlBuilder strings.Builder
	urlBuilder.WriteString(rawURL)
	for i < len(lines) {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "?") || strings.HasPrefix(t, "&") {
			urlBuilder.WriteString(t)
			i++
			continue
		}
		break
	}
	fullURL := urlBuilder.String()

	var headers []store.APIKeyValue
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			break
		}
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			i++
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon > 0 {
			key := strings.TrimSpace(line[:colon])
			val := strings.TrimSpace(line[colon+1:])
			headers = append(headers, store.APIKeyValue{
				Key:     key,
				Value:   val,
				Enabled: true,
			})
			if strings.EqualFold(key, "Accept") && strings.Contains(strings.ToLower(val), "text/event-stream") {
				proto = ProtocolSSE
			}
		}
		i++
	}

	// Remaining lines form the request body (trim trailing blank lines only).
	bodyLines := lines[i:]
	for len(bodyLines) > 0 && strings.TrimSpace(bodyLines[len(bodyLines)-1]) == "" {
		bodyLines = bodyLines[:len(bodyLines)-1]
	}
	body := strings.Join(bodyLines, "\n")

	baseURL, params := splitURLParams(fullURL)
	bodyType := detectBodyType(headers, body)
	if explicitName == "" {
		explicitName = defaultRequestName(method, baseURL, seq)
	}

	return Request{
		ID:              fmt.Sprintf("req-%d", seq),
		Name:            explicitName,
		Protocol:        proto,
		Method:          method,
		URL:             baseURL,
		Params:          params,
		Headers:         headers,
		BodyType:        bodyType,
		Body:            body,
		LeadingComments: leadingComments,
	}, true
}

func parseRequestLine(line string) (method, rawURL, proto string) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", "", ProtocolHTTP
	}
	proto = ProtocolHTTP
	first := strings.ToUpper(fields[0])
	if httpMethods[first] && len(fields) >= 2 {
		method = first
		rawURL = fields[1]
		switch first {
		case "WEBSOCKET", "WS":
			method = http.MethodGet
			proto = ProtocolWS
		case "SSE":
			method = http.MethodGet
			proto = ProtocolSSE
		}
	} else {
		method = http.MethodGet
		rawURL = fields[0]
	}
	lower := strings.ToLower(rawURL)
	if strings.HasPrefix(lower, "ws://") || strings.HasPrefix(lower, "wss://") {
		proto = ProtocolWS
	}
	return method, rawURL, proto
}

func splitURLParams(raw string) (base string, params []store.APIKeyValue) {
	before, queryStr, ok := strings.Cut(raw, "?")
	if !ok {
		return raw, nil
	}
	base = before
	queryStr, _, _ = strings.Cut(queryStr, "#")
	for part := range strings.SplitSeq(queryStr, "&") {
		if part == "" {
			continue
		}
		k, v, hasEq := strings.Cut(part, "=")
		if dk, err := url.QueryUnescape(k); err == nil && !strings.Contains(k, "{{") {
			k = dk
		}
		if hasEq {
			if dv, err := url.QueryUnescape(v); err == nil && !strings.Contains(v, "{{") {
				v = dv
			}
		}
		params = append(params, store.APIKeyValue{
			Key:     k,
			Value:   v,
			Enabled: true,
		})
	}
	return base, params
}

func detectBodyType(headers []store.APIKeyValue, body string) string {
	if strings.TrimSpace(body) == "" {
		return BodyNone
	}
	for _, h := range headers {
		if !h.Enabled {
			continue
		}
		if strings.EqualFold(h.Key, "Content-Type") {
			ct := strings.ToLower(h.Value)
			switch {
			case strings.Contains(ct, "json"):
				return BodyJSON
			case strings.Contains(ct, "x-www-form-urlencoded"):
				return BodyForm
			case strings.Contains(ct, "graphql"):
				return BodyGraphQL
			default:
				return BodyText
			}
		}
	}
	trimmed := strings.TrimSpace(body)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return BodyJSON
	}
	return BodyText
}

func defaultRequestName(method, rawURL string, seq int) string {
	if u, err := url.Parse(rawURL); err == nil && u.Path != "" {
		return fmt.Sprintf("%s %s", method, u.Path)
	}
	// Handle templated URLs like {{baseUrl}}/api/orders
	if _, after, ok := strings.Cut(rawURL, "}}"); ok {
		if rest := strings.TrimSpace(after); rest != "" {
			return fmt.Sprintf("%s %s", method, rest)
		}
	}
	return fmt.Sprintf("%s request %d", method, seq)
}

// FormatHTTPFile serializes f back into clean JetBrains/VS Code `.http` syntax.
// Template placeholders ({{var}}) are preserved verbatim and environment secrets
// are never expanded into the file.
func FormatHTTPFile(f HTTPFile) string {
	var b strings.Builder
	for _, line := range f.LeadingLines {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	for _, v := range f.Variables {
		fmt.Fprintf(&b, "@%s = %s\n", v.Name, v.Value)
	}
	if len(f.LeadingLines) > 0 || len(f.Variables) > 0 {
		b.WriteByte('\n')
	}
	for i, req := range f.Requests {
		if i > 0 {
			b.WriteByte('\n')
		}
		if name := strings.TrimSpace(req.Name); name != "" {
			fmt.Fprintf(&b, "### %s\n", name)
		} else {
			b.WriteString("###\n")
		}
		for _, c := range req.LeadingComments {
			b.WriteString(c)
			b.WriteByte('\n')
		}
		fullURL := BuildURLWithParams(req.URL, req.Params)
		method := strings.ToUpper(strings.TrimSpace(req.Method))
		if method == "" {
			method = http.MethodGet
		}
		switch NormalizeProtocol(req.Protocol) {
		case ProtocolWS:
			fmt.Fprintf(&b, "WEBSOCKET %s\n", fullURL)
		default:
			fmt.Fprintf(&b, "%s %s\n", method, fullURL)
		}
		hasAccept := false
		for _, h := range req.Headers {
			if !h.Enabled || strings.TrimSpace(h.Key) == "" {
				continue
			}
			if strings.EqualFold(h.Key, "Accept") {
				hasAccept = true
			}
			fmt.Fprintf(&b, "%s: %s\n", strings.TrimSpace(h.Key), strings.TrimSpace(h.Value))
		}
		if NormalizeProtocol(req.Protocol) == ProtocolSSE && !hasAccept {
			b.WriteString("Accept: text/event-stream\n")
		}
		if strings.TrimSpace(req.Body) != "" {
			b.WriteByte('\n')
			b.WriteString(strings.TrimRight(req.Body, "\n"))
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// BuildURLWithParams appends enabled query parameters to baseURL while leaving
// {{var}} placeholders intact (not percent-encoded).
func BuildURLWithParams(baseURL string, params []store.APIKeyValue) string {
	baseURL = strings.TrimSpace(baseURL)
	var enabled []string
	for _, p := range params {
		if !p.Enabled || strings.TrimSpace(p.Key) == "" {
			continue
		}
		k := encodeQueryPartPreservingVars(p.Key)
		v := encodeQueryPartPreservingVars(p.Value)
		enabled = append(enabled, k+"="+v)
	}
	if len(enabled) == 0 {
		return baseURL
	}
	sep := "?"
	if strings.Contains(baseURL, "?") {
		sep = "&"
	}
	return baseURL + sep + strings.Join(enabled, "&")
}

func encodeQueryPartPreservingVars(s string) string {
	if !strings.Contains(s, "{{") {
		return url.QueryEscape(s)
	}
	var b strings.Builder
	rest := s
	for {
		start := strings.Index(rest, "{{")
		if start < 0 {
			b.WriteString(url.QueryEscape(rest))
			break
		}
		b.WriteString(url.QueryEscape(rest[:start]))
		rest = rest[start:]
		end := strings.Index(rest, "}}")
		if end < 0 {
			b.WriteString(url.QueryEscape(rest))
			break
		}
		b.WriteString(rest[:end+2])
		rest = rest[end+2:]
	}
	return b.String()
}
