package ops

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tailscale/hujson"
)

// lineIndent returns the leading spaces and tabs of the line containing pos.
func lineIndent(text string, pos int) string {
	line := text[strings.LastIndex(text[:pos], "\n")+1:]
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

// indentStep chooses a tab step for tab-indented lines and two spaces otherwise.
func indentStep(indent string) string {
	if strings.HasPrefix(indent, "\t") {
		return "\t"
	}
	return "  "
}

// parseIndented validates and formats raw with indent on continuation lines,
// returning it as a hujson.Value.
func parseIndented(raw json.RawMessage, indent string) (hujson.Value, error) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, indent, indentStep(indent)); err != nil {
		return hujson.Value{}, err
	}
	return hujson.Parse(buf.Bytes())
}

// memberIndex returns the index of the last member in obj with the given key,
// or -1 if absent.
func memberIndex(obj *hujson.Object, key string) int {
	idx := -1
	for i, m := range obj.Members {
		if lit, ok := m.Name.Value.(hujson.Literal); ok && lit.String() == key {
			idx = i
		}
	}
	return idx
}

// JSONSet returns text, a JSON or JSONC object, with the value at path set to
// raw: in place where it is, a new member at the end of its object where it is
// not, the objects on the way made where they are missing. Comments, trailing
// commas, and surrounding formatting stay intact.
func JSONSet(text string, path []string, raw json.RawMessage) (string, error) {
	if len(path) == 0 {
		return "", errors.New("empty path")
	}
	doc, err := hujson.Parse([]byte(text))
	if err != nil {
		return "", fmt.Errorf("read JSON: %w", err)
	}
	cur := &doc
	obj, ok := cur.Value.(*hujson.Object)
	if !ok {
		return "", errors.New("not a JSON object")
	}
	for i, key := range path {
		idx := memberIndex(obj, key)
		if idx >= 0 && i < len(path)-1 {
			next, ok := obj.Members[idx].Value.Value.(*hujson.Object)
			if !ok {
				return "", fmt.Errorf("%s is not an object", key)
			}
			cur = &obj.Members[idx].Value
			obj = next
			continue
		}
		// Wrap raw in intermediate objects for any remaining path segments.
		value := raw
		for k := len(path) - 1; k > i; k-- {
			name, _ := json.Marshal(path[k])
			value = json.RawMessage(`{` + string(name) + `:` + string(value) + `}`)
		}
		if idx >= 0 {
			val, err := parseIndented(value, lineIndent(text, obj.Members[idx].Name.StartOffset))
			if err != nil {
				return "", err
			}
			obj.Members[idx].Value.Value = val.Value
			return string(doc.Pack()), nil
		}
		if len(obj.Members) == 0 {
			outer := lineIndent(text, cur.StartOffset)
			indent := outer + indentStep(outer)
			val, err := parseIndented(value, indent)
			if err != nil {
				return "", err
			}
			val.BeforeExtra = hujson.Extra(" ")
			nameBefore := hujson.Extra("\n" + indent)
			if len(bytes.TrimSpace(obj.AfterExtra)) > 0 {
				nameBefore = append(slices.Clone(bytes.TrimRight(obj.AfterExtra, " \t\r\n")), nameBefore...)
			}
			obj.Members = []hujson.ObjectMember{{
				Name:  hujson.Value{BeforeExtra: nameBefore, Value: hujson.String(key)},
				Value: val,
			}}
			obj.AfterExtra = hujson.Extra("\n" + outer)
			return string(doc.Pack()), nil
		}
		last := &obj.Members[len(obj.Members)-1]
		lineStart := strings.LastIndex(text[:last.Name.StartOffset], "\n") + 1
		linePrefix := text[lineStart:last.Name.StartOffset]
		var indent, prefix string
		if strings.TrimSpace(linePrefix) != "" {
			prefix = " "
		} else {
			indent = linePrefix
			prefix = "\n" + indent
		}
		val, err := parseIndented(value, indent)
		if err != nil {
			return "", err
		}
		val.BeforeExtra = hujson.Extra(" ")
		if last.Value.AfterExtra != nil {
			// Preserve trailing-comma style when the object already uses it.
			val.AfterExtra = hujson.Extra{}
		}
		nameBefore := hujson.Extra(prefix)
		if strings.HasPrefix(prefix, "\n") {
			if beforeNL, afterNL, hasNL := bytes.Cut(obj.AfterExtra, []byte("\n")); hasNL && len(bytes.TrimSpace(beforeNL)) > 0 {
				// Keep an inline comment attached to the previous last member.
				nameBefore = append(slices.Clone(beforeNL), prefix...)
				obj.AfterExtra = append([]byte("\n"), afterNL...)
			}
		}
		obj.Members = append(obj.Members, hujson.ObjectMember{
			Name:  hujson.Value{BeforeExtra: nameBefore, Value: hujson.String(key)},
			Value: val,
		})
		return string(doc.Pack()), nil
	}
	return "", errors.New("empty path")
}

// JSONDelete returns text, a JSON or JSONC object, without the member at path,
// and with it the comma and line it took; text as it is when there is none.
func JSONDelete(text string, path []string) (string, error) {
	doc, err := hujson.Parse([]byte(text))
	if err != nil {
		return "", fmt.Errorf("read JSON: %w", err)
	}
	obj, ok := doc.Value.(*hujson.Object)
	if !ok {
		return "", errors.New("not a JSON object")
	}
	for i, key := range path {
		idx := memberIndex(obj, key)
		if idx < 0 {
			return text, nil
		}
		if i < len(path)-1 {
			next, ok := obj.Members[idx].Value.Value.(*hujson.Object)
			if !ok {
				return text, nil
			}
			obj = next
			continue
		}
		switch {
		case len(obj.Members) == 1:
			obj.Members = nil
			if len(bytes.TrimSpace(obj.AfterExtra)) == 0 {
				obj.AfterExtra = nil
			}
		case idx < len(obj.Members)-1:
			removed := obj.Members[idx]
			obj.Members = slices.Delete(obj.Members, idx, idx+1)
			if idx == 0 && !bytes.Contains(removed.Name.BeforeExtra, []byte("\n")) {
				obj.Members[0].Name.BeforeExtra = removed.Name.BeforeExtra
			}
		default:
			hadTrailing := obj.Members[idx].Value.AfterExtra != nil
			obj.Members = obj.Members[:idx]
			prev := &obj.Members[idx-1]
			if !hadTrailing {
				prev.Value.AfterExtra = nil
			} else if prev.Value.AfterExtra == nil {
				prev.Value.AfterExtra = hujson.Extra{}
			}
		}
		return string(doc.Pack()), nil
	}
	return text, nil
}
