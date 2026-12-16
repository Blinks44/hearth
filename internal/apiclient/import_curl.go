package apiclient

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/shlex"

	"github.com/Blinks44/hearth/internal/store"
)

// ParseCurl parses a copied curl command (single or multi-line with backslash
// continuations) into a Request using github.com/google/shlex.
func ParseCurl(raw string) (Request, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return Request{}, errors.New("empty curl command")
	}
	// Collapse Unix shell line continuations ("\\\n" and "\\\r\n").
	cleaned = strings.ReplaceAll(cleaned, "\\\r\n", " ")
	cleaned = strings.ReplaceAll(cleaned, "\\\n", " ")

	tokens, err := shlex.Split(cleaned)
	if err != nil {
		return Request{}, fmt.Errorf("parse curl syntax: %w", err)
	}
	if len(tokens) == 0 {
		return Request{}, errors.New("empty curl command")
	}
	if strings.EqualFold(tokens[0], "curl") {
		tokens = tokens[1:]
	}

	req := Request{
		Protocol: ProtocolHTTP,
		Method:   "",
		BodyType: BodyNone,
	}
	var dataParts []string
	var forceGet bool
	var rawURL string

	takeNext := func(i int) (string, int, bool) {
		if i+1 < len(tokens) {
			return tokens[i+1], i + 1, true
		}
		return "", i, false
	}

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch {
		case tok == "-X" || tok == "--request":
			if v, ni, ok := takeNext(i); ok {
				req.Method = strings.ToUpper(strings.TrimSpace(v))
				i = ni
			}
		case strings.HasPrefix(tok, "-X") && len(tok) > 2:
			req.Method = strings.ToUpper(strings.TrimSpace(tok[2:]))
		case tok == "-H" || tok == "--header":
			if v, ni, ok := takeNext(i); ok {
				if k, val, found := strings.Cut(v, ":"); found {
					req.Headers = append(req.Headers, store.APIKeyValue{
						Key:     strings.TrimSpace(k),
						Value:   strings.TrimSpace(val),
						Enabled: true,
					})
				}
				i = ni
			}
		case tok == "-d" || tok == "--data" || tok == "--data-raw" || tok == "--data-binary" || tok == "--data-ascii" || tok == "--data-urlencode":
			if v, ni, ok := takeNext(i); ok {
				dataParts = append(dataParts, v)
				i = ni
			}
		case tok == "--json":
			if v, ni, ok := takeNext(i); ok {
				dataParts = append(dataParts, v)
				req.BodyType = BodyJSON
				ensureHeader(&req.Headers, "Content-Type", "application/json")
				ensureHeader(&req.Headers, "Accept", "application/json")
				i = ni
			}
		case tok == "-F" || tok == "--form":
			if v, ni, ok := takeNext(i); ok {
				dataParts = append(dataParts, v)
				req.BodyType = BodyForm
				i = ni
			}
		case tok == "-u" || tok == "--user":
			if v, ni, ok := takeNext(i); ok {
				user, pass, _ := strings.Cut(v, ":")
				req.Auth = store.APIAuth{
					Type:     AuthBasic,
					Username: user,
					Password: pass,
				}
				i = ni
			}
		case tok == "-A" || tok == "--user-agent":
			if v, ni, ok := takeNext(i); ok {
				ensureHeader(&req.Headers, "User-Agent", v)
				i = ni
			}
		case tok == "-b" || tok == "--cookie":
			if v, ni, ok := takeNext(i); ok {
				ensureHeader(&req.Headers, "Cookie", v)
				i = ni
			}
		case tok == "-G" || tok == "--get":
			forceGet = true
		case tok == "--url":
			if v, ni, ok := takeNext(i); ok {
				rawURL = v
				i = ni
			}
		case tok == "-L" || tok == "--location":
			t := true
			req.FollowRedirects = &t
		case tok == "-x" || tok == "--proxy":
			if v, ni, ok := takeNext(i); ok {
				req.ProxyURL = v
				i = ni
			}
		case tok == "--cacert":
			if v, ni, ok := takeNext(i); ok {
				req.CustomCAPath = v
				i = ni
			}
		case tok == "-m" || tok == "--max-time":
			if _, ni, ok := takeNext(i); ok {
				i = ni
			}
		case strings.HasPrefix(tok, "-"):
			// Ignore other curl flags (-s, -S, -i, -v, -k, --compressed, etc.).
			continue
		default:
			if rawURL == "" {
				rawURL = tok
			}
		}
	}

	if rawURL == "" {
		return Request{}, errors.New("no URL found in curl command")
	}

	baseURL, params := splitURLParams(rawURL)
	req.URL = baseURL
	req.Params = params

	if len(dataParts) > 0 {
		joined := strings.Join(dataParts, "&")
		if forceGet {
			for part := range strings.SplitSeq(joined, "&") {
				if part == "" {
					continue
				}
				k, v, _ := strings.Cut(part, "=")
				req.Params = append(req.Params, store.APIKeyValue{Key: k, Value: v, Enabled: true})
			}
		} else {
			req.Body = joined
			if req.BodyType == BodyNone {
				req.BodyType = detectBodyType(req.Headers, req.Body)
			}
			if req.Method == "" {
				req.Method = http.MethodPost
			}
		}
	}
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	for _, h := range req.Headers {
		if strings.EqualFold(h.Key, "Accept") && strings.Contains(strings.ToLower(h.Value), "text/event-stream") {
			req.Protocol = ProtocolSSE
		}
	}
	lowerURL := strings.ToLower(rawURL)
	if strings.HasPrefix(lowerURL, "ws://") || strings.HasPrefix(lowerURL, "wss://") {
		req.Protocol = ProtocolWS
	}
	req.Name = defaultRequestName(req.Method, req.URL, 1)
	return req, nil
}

func ensureHeader(headers *[]store.APIKeyValue, key, val string) {
	for _, h := range *headers {
		if strings.EqualFold(h.Key, key) {
			return
		}
	}
	*headers = append(*headers, store.APIKeyValue{Key: key, Value: val, Enabled: true})
}

// ToCurl formats req as a runnable curl command.
// By default (includeSecrets=false), secret environment values and sensitive
// headers (Authorization, Cookie, API keys, signatures) are masked so secrets
// never leak accidentally via clipboard.
func ToCurl(req Request, vars map[string]string, secretValues []string, includeSecrets bool) string {
	resolve := func(s string) string {
		expanded := ResolveTemplate(s, vars)
		if !includeSecrets {
			return MaskSecrets(expanded, secretValues)
		}
		return expanded
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}

	fullURL := resolve(BuildURLWithParams(req.URL, req.Params))
	if req.Auth.Type == AuthAPIKey && strings.EqualFold(req.Auth.APIKeyIn, "query") && req.Auth.APIKeyName != "" {
		val := resolve(req.Auth.APIKeyValue)
		if !includeSecrets {
			val = RedactedPlaceholder
		}
		sep := "?"
		if strings.Contains(fullURL, "?") {
			sep = "&"
		}
		fullURL += sep + req.Auth.APIKeyName + "=" + val
	}

	parts := []string{"curl"}
	if method != http.MethodGet {
		parts = append(parts, "-X", method)
	}
	parts = append(parts, shellQuote(fullURL))

	hasAuthHeader := false
	for _, h := range req.Headers {
		if !h.Enabled || strings.TrimSpace(h.Key) == "" {
			continue
		}
		if strings.EqualFold(h.Key, "Authorization") {
			hasAuthHeader = true
		}
		val := resolve(h.Value)
		if !includeSecrets && IsSensitiveHeader(h.Key) {
			val = RedactedPlaceholder
		}
		parts = append(parts, "-H", shellQuote(fmt.Sprintf("%s: %s", strings.TrimSpace(h.Key), val)))
	}

	if !hasAuthHeader {
		switch req.Auth.Type {
		case AuthBearer:
			tok := resolve(req.Auth.Token)
			if !includeSecrets {
				tok = RedactedPlaceholder
			}
			if tok != "" {
				parts = append(parts, "-H", shellQuote("Authorization: Bearer "+tok))
			}
		case AuthBasic:
			user := resolve(req.Auth.Username)
			pass := resolve(req.Auth.Password)
			if !includeSecrets {
				parts = append(parts, "-H", shellQuote("Authorization: Basic "+RedactedPlaceholder))
			} else if user != "" || pass != "" {
				enc := base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
				parts = append(parts, "-H", shellQuote("Authorization: Basic "+enc))
			}
		case AuthAPIKey:
			if !strings.EqualFold(req.Auth.APIKeyIn, "query") && req.Auth.APIKeyName != "" {
				val := resolve(req.Auth.APIKeyValue)
				if !includeSecrets {
					val = RedactedPlaceholder
				}
				parts = append(parts, "-H", shellQuote(fmt.Sprintf("%s: %s", req.Auth.APIKeyName, val)))
			}
		}
	}

	bodyPayload := resolvedBody(req, resolve)
	if bodyPayload != "" {
		parts = append(parts, "--data-raw", shellQuote(bodyPayload))
	}
	if req.ProxyURL != "" {
		parts = append(parts, "-x", shellQuote(resolve(req.ProxyURL)))
	}
	if req.CustomCAPath != "" {
		parts = append(parts, "--cacert", shellQuote(req.CustomCAPath))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
