package apiclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Blinks44/hearth/internal/store"
)

// ImportOpenAPI parses an OpenAPI 3.x or Swagger 2.0 specification (YAML or JSON)
// into a store.APICollection with sample JSON bodies generated from schemas.
func ImportOpenAPI(data []byte) (store.APICollection, error) {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if len(bytes.TrimSpace(data)) == 0 {
		return store.APICollection{}, errors.New("empty OpenAPI document")
	}

	var root map[string]any
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		if err := json.Unmarshal(data, &root); err != nil {
			return store.APICollection{}, fmt.Errorf("parse OpenAPI JSON: %w", err)
		}
	} else {
		if err := yaml.Unmarshal(data, &root); err != nil {
			return store.APICollection{}, fmt.Errorf("parse OpenAPI YAML: %w", err)
		}
	}

	if root["openapi"] == nil && root["swagger"] == nil {
		return store.APICollection{}, errors.New("document is neither OpenAPI 3.x nor Swagger 2.0")
	}

	col := store.APICollection{
		ID:   "openapi-" + slugID(asString(nestedMap(root, "info")["title"])),
		Name: asString(nestedMap(root, "info")["title"]),
	}
	if col.Name == "" {
		col.Name = "OpenAPI Collection"
	}
	col.Description = asString(nestedMap(root, "info")["version"])

	basePrefix := "{{baseUrl}}"
	if servers := asSlice(root["servers"]); len(servers) > 0 {
		if srv := asMap(servers[0]); srv != nil {
			if u := strings.TrimRight(asString(srv["url"]), "/"); u != "" && !strings.HasPrefix(u, "/") {
				// Keep {{baseUrl}} if user has an environment, or embed server path prefix.
				basePrefix = "{{baseUrl}}"
			} else if strings.HasPrefix(u, "/") {
				basePrefix = "{{baseUrl}}" + u
			}
		}
	} else if bp := strings.TrimRight(asString(root["basePath"]), "/"); bp != "" {
		basePrefix = "{{baseUrl}}" + bp
	}

	paths := asMap(root["paths"])
	if len(paths) == 0 {
		return col, nil
	}

	pathKeys := make([]string, 0, len(paths))
	for k := range paths {
		pathKeys = append(pathKeys, k)
	}
	slices.Sort(pathKeys)

	methodOrder := []string{"get", "post", "put", "patch", "delete", "head", "options"}
	seq := 0

	for _, p := range pathKeys {
		pathItem := asMap(paths[p])
		if pathItem == nil {
			continue
		}
		pathLevelParams := asSlice(pathItem["parameters"])
		for _, m := range methodOrder {
			op := asMap(pathItem[m])
			if op == nil {
				continue
			}
			seq++
			method := strings.ToUpper(m)
			name := asString(op["summary"])
			if name == "" {
				name = asString(op["operationId"])
			}
			if name == "" {
				name = method + " " + p
			}

			req := store.APISavedRequest{
				ID:       fmt.Sprintf("oa-%d", seq),
				Name:     name,
				Protocol: ProtocolHTTP,
				Method:   method,
				URL:      basePrefix + openAPIPathToVars(p),
				BodyType: BodyNone,
			}

			allParams := append(append([]any(nil), pathLevelParams...), asSlice(op["parameters"])...)
			for _, rawParam := range allParams {
				pm := resolveRefMap(root, asMap(rawParam), 0)
				if pm == nil {
					continue
				}
				pName := asString(pm["name"])
				pIn := strings.ToLower(asString(pm["in"]))
				pDesc := asString(pm["description"])
				pEx := sampleParamValue(root, pm)
				switch pIn {
				case "query":
					req.Params = append(req.Params, store.APIKeyValue{
						Key:         pName,
						Value:       pEx,
						Enabled:     asBool(pm["required"]),
						Description: pDesc,
					})
				case "header":
					req.Headers = append(req.Headers, store.APIKeyValue{
						Key:         pName,
						Value:       pEx,
						Enabled:     asBool(pm["required"]),
						Description: pDesc,
					})
				case "body":
					// Swagger 2.0 body parameter.
					if schema := asMap(pm["schema"]); schema != nil {
						if bodyJSON := sampleJSONFromSchema(root, schema, 0); bodyJSON != "" {
							req.BodyType = BodyJSON
							req.Body = bodyJSON
							ensureHeader(&req.Headers, "Content-Type", "application/json")
						}
					}
				}
			}

			// OpenAPI 3.x requestBody.
			if rb := resolveRefMap(root, asMap(op["requestBody"]), 0); rb != nil {
				content := asMap(rb["content"])
				if jsonMedia := asMap(content["application/json"]); jsonMedia != nil {
					if bodyJSON := sampleFromMedia(root, jsonMedia); bodyJSON != "" {
						req.BodyType = BodyJSON
						req.Body = bodyJSON
						ensureHeader(&req.Headers, "Content-Type", "application/json")
					}
				} else if formMedia := asMap(content["application/x-www-form-urlencoded"]); formMedia != nil {
					req.BodyType = BodyForm
					ensureHeader(&req.Headers, "Content-Type", "application/x-www-form-urlencoded")
				}
			}

			col.Requests = append(col.Requests, req)
		}
	}

	return col, nil
}

func openAPIPathToVars(p string) string {
	// Convert OpenAPI {id} path params to Hearth {{id}} placeholders.
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '{' {
			if end := strings.IndexByte(p[i:], '}'); end > 1 {
				b.WriteString("{{")
				b.WriteString(p[i+1 : i+end])
				b.WriteString("}}")
				i += end
				continue
			}
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

func sampleParamValue(root, pm map[string]any) string {
	if ex, ok := pm["example"]; ok && ex != nil {
		return fmt.Sprint(ex)
	}
	if schema := resolveRefMap(root, asMap(pm["schema"]), 0); schema != nil {
		if ex, ok := schema["example"]; ok && ex != nil {
			return fmt.Sprint(ex)
		}
		if def, ok := schema["default"]; ok && def != nil {
			return fmt.Sprint(def)
		}
		if enum := asSlice(schema["enum"]); len(enum) > 0 {
			return fmt.Sprint(enum[0])
		}
	}
	return ""
}

func sampleFromMedia(root, media map[string]any) string {
	if ex, ok := media["example"]; ok && ex != nil {
		if b, err := json.MarshalIndent(ex, "", "  "); err == nil {
			return string(b)
		}
	}
	if schema := asMap(media["schema"]); schema != nil {
		return sampleJSONFromSchema(root, schema, 0)
	}
	return ""
}

func sampleJSONFromSchema(root, schema map[string]any, depth int) string {
	val := sampleValueFromSchema(root, schema, depth)
	if val == nil {
		return ""
	}
	b, err := json.MarshalIndent(val, "", "  ")
	if err != nil {
		return ""
	}
	return string(b)
}

func sampleValueFromSchema(root, schema map[string]any, depth int) any {
	if depth > 6 || schema == nil {
		return nil
	}
	schema = resolveRefMap(root, schema, depth)
	if schema == nil {
		return nil
	}
	if ex, ok := schema["example"]; ok && ex != nil {
		return ex
	}
	if def, ok := schema["default"]; ok && def != nil {
		return def
	}
	if enum := asSlice(schema["enum"]); len(enum) > 0 {
		return enum[0]
	}
	typ := strings.ToLower(asString(schema["type"]))
	if typ == "" && schema["properties"] != nil {
		typ = "object"
	}
	switch typ {
	case "object":
		props := asMap(schema["properties"])
		obj := make(map[string]any, len(props))
		for k, rawProp := range props {
			obj[k] = sampleValueFromSchema(root, asMap(rawProp), depth+1)
		}
		return obj
	case "array":
		item := sampleValueFromSchema(root, asMap(schema["items"]), depth+1)
		if item == nil {
			return []any{}
		}
		return []any{item}
	case "integer", "number":
		return 0
	case "boolean":
		return true
	case "string":
		switch strings.ToLower(asString(schema["format"])) {
		case "email":
			return "user@example.com"
		case "uuid":
			return "00000000-0000-0000-0000-000000000000"
		case "date-time":
			return "2026-01-01T00:00:00Z"
		default:
			return "string"
		}
	default:
		return map[string]any{}
	}
}

func resolveRefMap(root, m map[string]any, depth int) map[string]any {
	if m == nil || depth > 6 {
		return m
	}
	ref := asString(m["$ref"])
	if !strings.HasPrefix(ref, "#/") {
		return m
	}
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	var cur any = root
	for _, p := range parts {
		p = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
		cm := asMap(cur)
		if cm == nil {
			return m
		}
		cur = cm[p]
	}
	if target := asMap(cur); target != nil {
		return resolveRefMap(root, target, depth+1)
	}
	return m
}

func nestedMap(m map[string]any, key string) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	if v := asMap(m[key]); v != nil {
		return v
	}
	return map[string]any{}
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asSlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return nil
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func asBool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func slugID(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return "collection"
	}
	var b strings.Builder
	prevDash := false
	for _, r := range name {
		isAZ := r >= 'a' && r <= 'z'
		is09 := r >= '0' && r <= '9'
		if isAZ || is09 {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "collection"
	}
	return res
}
