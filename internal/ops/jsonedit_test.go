package ops

import (
	"encoding/json"
	"testing"
)

func TestJSONSet(t *testing.T) {
	const cfg = `{
  "theme": "dark",
  "mcpServers": {
    "github": {
      "command": "npx"
    }
  }
}
`
	tests := []struct {
		name, text string
		path       []string
		raw        string
		want       string
	}{
		{"a new member at the end", cfg, []string{"mcpServers", "linear"}, `{"url":"https://mcp.linear.app/mcp"}`, `{
  "theme": "dark",
  "mcpServers": {
    "github": {
      "command": "npx"
    },
    "linear": {
      "url": "https://mcp.linear.app/mcp"
    }
  }
}
`},
		{"a member in place", cfg, []string{"mcpServers", "github", "command"}, `"docker"`, `{
  "theme": "dark",
  "mcpServers": {
    "github": {
      "command": "docker"
    }
  }
}
`},
		{"the objects on the way", "{\n  \"theme\": \"dark\"\n}\n", []string{"mcpServers", "github"}, `{"command":"npx"}`, `{
  "theme": "dark",
  "mcpServers": {
    "github": {
      "command": "npx"
    }
  }
}
`},
		{"an empty file's object", "{}\n", []string{"mcpServers", "github"}, `{"command":"npx"}`, `{
  "mcpServers": {
    "github": {
      "command": "npx"
    }
  }
}
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := JSONSet(tt.text, tt.path, json.RawMessage(tt.raw))
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
			if !json.Valid([]byte(got)) {
				t.Error("not valid JSON")
			}
		})
	}
}

func TestJSONDelete(t *testing.T) {
	const cfg = `{
  "mcpServers": {
    "a": {"command": "x"},
    "b": {"command": "y"},
    "c": {"command": "z"}
  },
  "theme": "dark"
}`
	tests := []struct {
		name string
		path []string
		want string
	}{
		{"the first", []string{"mcpServers", "a"}, `{
  "mcpServers": {
    "b": {"command": "y"},
    "c": {"command": "z"}
  },
  "theme": "dark"
}`},
		{"the last", []string{"mcpServers", "c"}, `{
  "mcpServers": {
    "a": {"command": "x"},
    "b": {"command": "y"}
  },
  "theme": "dark"
}`},
		{"one not there", []string{"mcpServers", "d"}, cfg},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := JSONDelete(cfg, tt.path)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
	got, err := JSONDelete("{\n  \"mcpServers\": {\n    \"a\": {}\n  }\n}", []string{"mcpServers", "a"})
	if err != nil || got != "{\n  \"mcpServers\": {}\n}" {
		t.Errorf("the only member: %q, %v", got, err)
	}
}

func TestJSONCEditing(t *testing.T) {
	t.Run("preserves comments and trailing commas on set", func(t *testing.T) {
		const in = `{
  // User settings
  "theme": "dark",
  "mcpServers": {
    /* Existing server */
    "github": {
      "command": "npx",
    }, // inline note
  },
}
`
		got, err := JSONSet(in, []string{"mcpServers", "linear"}, json.RawMessage(`{"url":"https://mcp.linear.app/mcp"}`))
		if err != nil {
			t.Fatal(err)
		}
		const want = `{
  // User settings
  "theme": "dark",
  "mcpServers": {
    /* Existing server */
    "github": {
      "command": "npx",
    }, // inline note
    "linear": {
      "url": "https://mcp.linear.app/mcp"
    },
  },
}
`
		if got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("replaces escaped unicode and special-character keys", func(t *testing.T) {
		const in = "{\n  \"mcpServers\": {\n    \"\\u0067ithub\": {\"command\": \"npx\"},\n    \"a/b~c\": {\"command\": \"old\"}\n  }\n}\n"
		got, err := JSONSet(in, []string{"mcpServers", "github", "command"}, json.RawMessage(`"docker"`))
		if err != nil {
			t.Fatal(err)
		}
		got, err = JSONSet(got, []string{"mcpServers", "a/b~c", "command"}, json.RawMessage(`"new"`))
		if err != nil {
			t.Fatal(err)
		}
		const want = "{\n  \"mcpServers\": {\n    \"\\u0067ithub\": {\"command\": \"docker\"},\n    \"a/b~c\": {\"command\": \"new\"}\n  }\n}\n"
		if got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("preserves comments and trailing commas on delete", func(t *testing.T) {
		const in = `{
  // keep this comment
  "mcpServers": {
    "a": {"command": "x"},
    "b": {"command": "y"},
  },
}
`
		got, err := JSONDelete(in, []string{"mcpServers", "b"})
		if err != nil {
			t.Fatal(err)
		}
		const want = `{
  // keep this comment
  "mcpServers": {
    "a": {"command": "x"},
  },
}
`
		if got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	})

	t.Run("deletes first key in single-line object cleanly", func(t *testing.T) {
		got, err := JSONDelete(`{"a": 1, "b": 2}`, []string{"a"})
		if err != nil {
			t.Fatal(err)
		}
		if got != `{"b": 2}` {
			t.Errorf("got %q, want %q", got, `{"b": 2}`)
		}
	})
}
