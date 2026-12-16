package apiclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Blinks44/hearth/internal/store"
)

type postmanCollection struct {
	Info struct {
		Name        string `json:"name"`
		Description any    `json:"description"`
	} `json:"info"`
	Item []postmanItem `json:"item"`
}

type postmanItem struct {
	Name    string          `json:"name"`
	Item    []postmanItem   `json:"item"`
	Request *postmanRequest `json:"request"`
}

type postmanRequest struct {
	Method string          `json:"method"`
	Header []postmanKV     `json:"header"`
	URL    json.RawMessage `json:"url"`
	Body   *postmanBody    `json:"body"`
	Auth   *postmanAuth    `json:"auth"`
}

type postmanKV struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Disabled    bool   `json:"disabled"`
	Description any    `json:"description"`
}

type postmanURL struct {
	Raw   string      `json:"raw"`
	Query []postmanKV `json:"query"`
}

type postmanBody struct {
	Mode       string      `json:"mode"`
	Raw        string      `json:"raw"`
	URLEncoded []postmanKV `json:"urlencoded"`
	GraphQL    *struct {
		Query     string `json:"query"`
		Variables string `json:"variables"`
	} `json:"graphql"`
}

type postmanAuth struct {
	Type   string      `json:"type"`
	Bearer []postmanKV `json:"bearer"`
	Basic  []postmanKV `json:"basic"`
	APIKey []postmanKV `json:"apikey"`
}

// ImportPostman parses a Postman Collection v2.1 JSON document into a
// store.APICollection, flattening nested folders into prefixed request names.
func ImportPostman(data []byte) (store.APICollection, error) {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var pc postmanCollection
	if err := json.Unmarshal(data, &pc); err != nil {
		return store.APICollection{}, fmt.Errorf("parse Postman collection: %w", err)
	}
	if pc.Info.Name == "" && len(pc.Item) == 0 {
		return store.APICollection{}, errors.New("not a valid Postman collection v2.1")
	}
	col := store.APICollection{
		ID:   "postman-" + slugID(pc.Info.Name),
		Name: strings.TrimSpace(pc.Info.Name),
	}
	if col.Name == "" {
		col.Name = "Postman Collection"
	}

	seq := 0
	var walk func(items []postmanItem, prefix string)
	walk = func(items []postmanItem, prefix string) {
		for _, it := range items {
			name := strings.TrimSpace(it.Name)
			fullName := name
			if prefix != "" && name != "" {
				fullName = prefix + " / " + name
			}
			if len(it.Item) > 0 {
				walk(it.Item, fullName)
				continue
			}
			if it.Request == nil {
				continue
			}
			seq++
			col.Requests = append(col.Requests, convertPostmanRequest(it.Request, fullName, seq))
		}
	}
	walk(pc.Item, "")
	return col, nil
}

func convertPostmanRequest(pr *postmanRequest, name string, seq int) store.APISavedRequest {
	method := strings.ToUpper(strings.TrimSpace(pr.Method))
	if method == "" {
		method = http.MethodGet
	}

	rawURL, params := parsePostmanURL(pr.URL)
	baseURL, urlParams := splitURLParams(rawURL)
	if len(params) == 0 {
		params = urlParams
	}

	headers := make([]store.APIKeyValue, 0, len(pr.Header))
	for _, h := range pr.Header {
		if strings.TrimSpace(h.Key) == "" {
			continue
		}
		headers = append(headers, store.APIKeyValue{
			Key:     h.Key,
			Value:   h.Value,
			Enabled: !h.Disabled,
		})
	}

	req := store.APISavedRequest{
		ID:       fmt.Sprintf("pm-%d", seq),
		Name:     name,
		Protocol: ProtocolHTTP,
		Method:   method,
		URL:      baseURL,
		Params:   params,
		Headers:  headers,
		Auth:     convertPostmanAuth(pr.Auth),
		BodyType: BodyNone,
	}
	if req.Name == "" {
		req.Name = defaultRequestName(method, baseURL, seq)
	}

	if pr.Body != nil {
		switch strings.ToLower(pr.Body.Mode) {
		case "raw":
			req.Body = pr.Body.Raw
			req.BodyType = detectBodyType(headers, req.Body)
		case "urlencoded":
			var pairs []string
			for _, kv := range pr.Body.URLEncoded {
				if !kv.Disabled && kv.Key != "" {
					pairs = append(pairs, kv.Key+"="+kv.Value)
				}
			}
			req.Body = strings.Join(pairs, "&")
			req.BodyType = BodyForm
		case "graphql":
			if pr.Body.GraphQL != nil {
				req.BodyType = BodyGraphQL
				req.Body = pr.Body.GraphQL.Query
				req.GraphQLVars = pr.Body.GraphQL.Variables
			}
		}
	}

	lower := strings.ToLower(rawURL)
	if strings.HasPrefix(lower, "ws://") || strings.HasPrefix(lower, "wss://") {
		req.Protocol = ProtocolWS
	}
	return req
}

func parsePostmanURL(raw json.RawMessage) (string, []store.APIKeyValue) {
	if len(raw) == 0 {
		return "", nil
	}
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		return asStr, nil
	}
	var pu postmanURL
	if err := json.Unmarshal(raw, &pu); err == nil {
		var params []store.APIKeyValue
		for _, q := range pu.Query {
			if strings.TrimSpace(q.Key) == "" {
				continue
			}
			params = append(params, store.APIKeyValue{
				Key:     q.Key,
				Value:   q.Value,
				Enabled: !q.Disabled,
			})
		}
		return pu.Raw, params
	}
	return "", nil
}

func convertPostmanAuth(pa *postmanAuth) store.APIAuth {
	if pa == nil {
		return store.APIAuth{}
	}
	find := func(list []postmanKV, key string) string {
		for _, kv := range list {
			if strings.EqualFold(kv.Key, key) {
				return kv.Value
			}
		}
		return ""
	}
	switch strings.ToLower(pa.Type) {
	case "bearer":
		return store.APIAuth{Type: AuthBearer, Token: find(pa.Bearer, "token")}
	case "basic":
		return store.APIAuth{
			Type:     AuthBasic,
			Username: find(pa.Basic, "username"),
			Password: find(pa.Basic, "password"),
		}
	case "apikey":
		in := find(pa.APIKey, "in")
		if in == "" {
			in = "header"
		}
		return store.APIAuth{
			Type:        AuthAPIKey,
			APIKeyName:  find(pa.APIKey, "key"),
			APIKeyValue: find(pa.APIKey, "value"),
			APIKeyIn:    in,
		}
	default:
		return store.APIAuth{}
	}
}
