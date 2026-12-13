package apiclient

import (
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/store"
)

var templateVarRe = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}`)

// DefaultEnvironments returns the initial Local, Staging, and Prod environments
// used when the user has not configured custom environments yet.
func DefaultEnvironments() []store.APIEnvironment {
	confirmProd := true
	return []store.APIEnvironment{
		{
			ID:        "local",
			Name:      "Local",
			Kind:      store.APIEnvLocal,
			AutoLocal: true,
			Variables: []store.APIEnvVar{
				{Name: "baseUrl", Value: "http://127.0.0.1:3000"},
			},
		},
		{
			ID:   "staging",
			Name: "Staging",
			Kind: store.APIEnvStaging,
			Variables: []store.APIEnvVar{
				{Name: "baseUrl", Value: "https://staging.example.com"},
			},
		},
		{
			ID:                   "prod",
			Name:                 "Prod",
			Kind:                 store.APIEnvProd,
			ConfirmProdMutations: &confirmProd,
			Variables: []store.APIEnvVar{
				{Name: "baseUrl", Value: "https://api.example.com"},
			},
		},
	}
}

// EnsureEnvironments returns envs if non-empty, otherwise DefaultEnvironments.
func EnsureEnvironments(envs []store.APIEnvironment) []store.APIEnvironment {
	if len(envs) > 0 {
		out := make([]store.APIEnvironment, len(envs))
		for i, e := range envs {
			out[i] = e.Sanitized()
		}
		return out
	}
	return DefaultEnvironments()
}

// FindEnvironment locates envID in envs, falling back to the first environment.
func FindEnvironment(envs []store.APIEnvironment, envID string) store.APIEnvironment {
	list := EnsureEnvironments(envs)
	for _, e := range list {
		if e.ID == envID {
			return e
		}
	}
	return list[0]
}

// ExtractTemplateVars returns unique {{varName}} placeholders found in s, in order.
func ExtractTemplateVars(s string) []string {
	matches := templateVarRe.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		name := m[1]
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// ResolveTemplate substitutes {{varName}} occurrences in s using vars.
// Unknown variables are preserved verbatim so missing values stay visible.
func ResolveTemplate(s string, vars map[string]string) string {
	if len(vars) == 0 || !strings.Contains(s, "{{") {
		return s
	}
	return templateVarRe.ReplaceAllStringFunc(s, func(raw string) string {
		m := templateVarRe.FindStringSubmatch(raw)
		if len(m) < 2 {
			return raw
		}
		if val, ok := vars[m[1]]; ok {
			return val
		}
		return raw
	})
}

// BuildLocalAutoVars builds automatic variables for the Local environment from
// the active project's local domain URL, detected dev-server ports, and
// Kubernetes port-forward local ports.
func BuildLocalAutoVars(localDomainURL string, devPorts []int, kubeForwardPorts []int) map[string]string {
	out := map[string]string{}
	if u := strings.TrimRight(strings.TrimSpace(localDomainURL), "/"); u != "" {
		out["baseUrl"] = u
		out["localDomain"] = u
	} else if len(devPorts) > 0 && devPorts[0] > 0 {
		out["baseUrl"] = fmt.Sprintf("http://127.0.0.1:%d", devPorts[0])
	}
	if len(devPorts) > 0 && devPorts[0] > 0 {
		out["port"] = strconv.Itoa(devPorts[0])
		out["localPort"] = strconv.Itoa(devPorts[0])
	}
	if len(kubeForwardPorts) > 0 && kubeForwardPorts[0] > 0 {
		out["kubePort"] = strconv.Itoa(kubeForwardPorts[0])
		out["kubeUrl"] = fmt.Sprintf("http://127.0.0.1:%d", kubeForwardPorts[0])
		if _, hasBase := out["baseUrl"]; !hasBase {
			out["baseUrl"] = out["kubeUrl"]
		}
	}
	return out
}

// ResolveEnvironment merges variables in precedence order (lowest to highest):
//  1. fileVars (@var = value from the active .http file)
//  2. env.Variables (plain values from store, secret values from secretstore)
//  3. autoLocalVars (when env.AutoLocal is true)
//  4. sessionVars (variables extracted during this session)
//
// It returns the resolved map and the list of non-empty secret values so callers
// can mask them in curl exports and logs.
func ResolveEnvironment(
	env store.APIEnvironment,
	secrets *secretstore.Manager,
	fileVars map[string]string,
	autoLocalVars map[string]string,
	sessionVars map[string]string,
) (resolved map[string]string, secretValues []string) {
	resolved = make(map[string]string, len(fileVars)+len(env.Variables)+len(autoLocalVars)+len(sessionVars))
	maps.Copy(resolved, fileVars)
	secretSet := map[string]bool{}
	for _, v := range env.Variables {
		name := strings.TrimSpace(v.Name)
		if name == "" {
			continue
		}
		if v.Secret {
			if secrets != nil {
				key := store.APISecretKey(env.ID, name)
				var val string
				var err error
				if v.Remember {
					val, err = secrets.Get(key)
				} else {
					val, err = secrets.GetSession(key)
				}
				if err == nil && val != "" {
					resolved[name] = val
					if !secretSet[val] {
						secretSet[val] = true
						secretValues = append(secretValues, val)
					}
				}
			}
			continue
		}
		resolved[name] = v.Value
	}
	if env.AutoLocal {
		for k, v := range autoLocalVars {
			if v != "" {
				resolved[k] = v
			}
		}
	}
	maps.Copy(resolved, sessionVars)
	return resolved, secretValues
}

// IsMutatingMethod reports whether an HTTP method can modify server state.
func IsMutatingMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

// RequiresProdConfirm reports whether executing method in env must prompt for
// explicit confirmation before sending.
func RequiresProdConfirm(env store.APIEnvironment, method string, unlockedForSession bool) bool {
	if unlockedForSession {
		return false
	}
	return env.ConfirmMutations() && IsMutatingMethod(method)
}

// MaskSecrets replaces every non-empty secret value in text with RedactedPlaceholder.
func MaskSecrets(text string, secretValues []string) string {
	for _, s := range secretValues {
		if len(s) >= 2 {
			text = strings.ReplaceAll(text, s, RedactedPlaceholder)
		}
	}
	return text
}
