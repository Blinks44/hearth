package store

import (
	"slices"
	"strings"
)

// APIEnvironmentKind identifies an API environment's safety tier.
const (
	APIEnvLocal   = "local"
	APIEnvStaging = "staging"
	APIEnvProd    = "prod"
)

// APIEnvVar is one variable in an APIEnvironment.
// When Secret is true, Value MUST remain empty in settings.json; the actual
// secret lives exclusively in internal/secretstore under APISecretKey.
type APIEnvVar struct {
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Secret   bool   `json:"secret,omitempty"`
	Remember bool   `json:"remember,omitempty"` // true = OS keychain, false = session memory
}

// APIEnvironment stores variable definitions for one API target environment
// (Local, Staging, Prod, or a custom environment).
type APIEnvironment struct {
	ID                   string      `json:"id"`
	Name                 string      `json:"name"`
	Kind                 string      `json:"kind,omitempty"` // "local", "staging", "prod"
	AutoLocal            bool        `json:"autoLocal,omitempty"`
	ConfirmProdMutations *bool       `json:"confirmProdMutations,omitempty"` // defaults to true for prod
	Variables            []APIEnvVar `json:"variables,omitempty"`
}

// APISecretKey returns the secretstore key for a secret variable in envID.
func APISecretKey(envID, varName string) string {
	envID = strings.TrimSpace(envID)
	varName = strings.TrimSpace(varName)
	if envID == "" || varName == "" {
		return ""
	}
	return "api:" + envID + ":" + varName
}

// ConfirmMutations reports whether mutating HTTP methods require explicit
// confirmation in this environment.
func (e APIEnvironment) ConfirmMutations() bool {
	if e.ConfirmProdMutations != nil {
		return *e.ConfirmProdMutations
	}
	return strings.EqualFold(strings.TrimSpace(e.Kind), APIEnvProd)
}

// Sanitized returns a copy of e with all secret variable values cleared so
// secrets can never be written into settings.json.
func (e APIEnvironment) Sanitized() APIEnvironment {
	out := e
	if e.ConfirmProdMutations != nil {
		v := *e.ConfirmProdMutations
		out.ConfirmProdMutations = &v
	}
	if e.Variables != nil {
		out.Variables = make([]APIEnvVar, len(e.Variables))
		for i, v := range e.Variables {
			if v.Secret {
				v.Value = ""
			}
			out.Variables[i] = v
		}
	}
	return out
}

// Clone returns a deep copy of e.
func (e APIEnvironment) Clone() APIEnvironment {
	return e.Sanitized()
}

// APIKeyValue is a toggleable query parameter or header entry.
type APIKeyValue struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Enabled     bool   `json:"enabled"`
	Description string `json:"description,omitempty"`
}

// APIAuth stores request-level authentication settings (values may reference
// {{var}} templates backed by secretstore rather than literal secrets).
type APIAuth struct {
	Type           string `json:"type,omitempty"` // "", "none", "bearer", "basic", "apikey", "oauth2"
	Token          string `json:"token,omitempty"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	APIKeyName     string `json:"apiKeyName,omitempty"`
	APIKeyValue    string `json:"apiKeyValue,omitempty"`
	APIKeyIn       string `json:"apiKeyIn,omitempty"` // "header" or "query"
	OAuthTokenURL  string `json:"oauthTokenURL,omitempty"`
	OAuthClientID  string `json:"oauthClientID,omitempty"`
	OAuthSecretRef string `json:"oauthSecretRef,omitempty"` // template e.g. {{oauth_secret}}
	OAuthScope     string `json:"oauthScope,omitempty"`
}

// APISavedRequest is a saved request inside a personal Hearth API collection.
type APISavedRequest struct {
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	Protocol        string        `json:"protocol,omitempty"` // "http", "ws", "sse"
	Method          string        `json:"method"`
	URL             string        `json:"url"`
	Params          []APIKeyValue `json:"params,omitempty"`
	Headers         []APIKeyValue `json:"headers,omitempty"`
	Auth            APIAuth       `json:"auth,omitzero"`
	BodyType        string        `json:"bodyType,omitempty"` // "none", "json", "graphql", "text", "form"
	Body            string        `json:"body,omitempty"`
	GraphQLVars     string        `json:"graphqlVars,omitempty"`
	TimeoutSec      int           `json:"timeoutSec,omitempty"`
	CustomCAPath    string        `json:"customCAPath,omitempty"`
	ProxyURL        string        `json:"proxyURL,omitempty"`
	FollowRedirects *bool         `json:"followRedirects,omitempty"`
}

// Clone returns a deep copy of r.
func (r APISavedRequest) Clone() APISavedRequest {
	out := r
	out.Params = slices.Clone(r.Params)
	out.Headers = slices.Clone(r.Headers)
	if r.FollowRedirects != nil {
		v := *r.FollowRedirects
		out.FollowRedirects = &v
	}
	return out
}

// APICollection is a user-managed collection stored in Hearth settings.
type APICollection struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	EnvID       string            `json:"envID,omitempty"`
	Requests    []APISavedRequest `json:"requests,omitempty"`
}

// Clone returns a deep copy of c.
func (c APICollection) Clone() APICollection {
	out := c
	if c.Requests != nil {
		out.Requests = make([]APISavedRequest, len(c.Requests))
		for i, r := range c.Requests {
			out.Requests[i] = r.Clone()
		}
	}
	return out
}

// APIProxySettings configures the opt-in local HTTP(S) forward proxy used by
// the Live HTTP & Webhook Inspector. The proxy is ALWAYS off at startup.
type APIProxySettings struct {
	Port      int      `json:"port,omitempty"` // 0 uses default (8888)
	Allowlist []string `json:"allowlist,omitempty"`
}

// Clone returns a deep copy of p.
func (p APIProxySettings) Clone() APIProxySettings {
	return APIProxySettings{
		Port:      p.Port,
		Allowlist: slices.Clone(p.Allowlist),
	}
}

// UpsertAPIEnvironment inserts or replaces env by ID.
func UpsertAPIEnvironment(list []APIEnvironment, env APIEnvironment) []APIEnvironment {
	env.ID = strings.TrimSpace(env.ID)
	if env.ID == "" {
		return slices.Clone(list)
	}
	env = env.Sanitized()
	out := make([]APIEnvironment, len(list))
	for i, item := range list {
		out[i] = item.Sanitized()
	}
	for i := range out {
		if out[i].ID == env.ID {
			out[i] = env
			return out
		}
	}
	return append(out, env)
}

// DeleteAPIEnvironment removes the environment with id from list.
func DeleteAPIEnvironment(list []APIEnvironment, id string) []APIEnvironment {
	out := make([]APIEnvironment, 0, len(list))
	for _, e := range list {
		if e.ID != id {
			out = append(out, e.Sanitized())
		}
	}
	return out
}

// UpsertAPICollection inserts or replaces col by ID.
func UpsertAPICollection(list []APICollection, col APICollection) []APICollection {
	col.ID = strings.TrimSpace(col.ID)
	if col.ID == "" {
		return slices.Clone(list)
	}
	out := make([]APICollection, len(list))
	for i, item := range list {
		out[i] = item.Clone()
	}
	for i := range out {
		if out[i].ID == col.ID {
			out[i] = col.Clone()
			return out
		}
	}
	return append(out, col.Clone())
}

// DeleteAPICollection removes the collection with id from list.
func DeleteAPICollection(list []APICollection, id string) []APICollection {
	out := make([]APICollection, 0, len(list))
	for _, c := range list {
		if c.ID != id {
			out = append(out, c.Clone())
		}
	}
	return out
}
