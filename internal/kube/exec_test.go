package kube

import (
	"net/url"
	"slices"
	"testing"
)

func TestExecURL(t *testing.T) {
	t.Parallel()
	base, err := url.Parse("https://api.example.com:6443/k8s")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name      string
		spec      ExecSpec
		wantPath  string
		wantCmd   []string
		wantCtr   string
		wantError bool
	}{
		{
			name:     "default shell",
			spec:     ExecSpec{Namespace: "prod", Pod: "api-1", Container: "app"},
			wantPath: "/k8s/api/v1/namespaces/prod/pods/api-1/exec",
			wantCmd:  []string{"sh"},
			wantCtr:  "app",
		},
		{
			name:     "custom shell bash",
			spec:     ExecSpec{Namespace: "default", Pod: "web-0", Container: "web", Shell: "bash"},
			wantPath: "/k8s/api/v1/namespaces/default/pods/web-0/exec",
			wantCmd:  []string{"bash"},
			wantCtr:  "web",
		},
		{
			name:     "explicit command overrides shell",
			spec:     ExecSpec{Namespace: "default", Pod: "web-0", Container: "web", Shell: "zsh", Command: []string{"/bin/sh", "-l"}},
			wantPath: "/k8s/api/v1/namespaces/default/pods/web-0/exec",
			wantCmd:  []string{"/bin/sh", "-l"},
			wantCtr:  "web",
		},
		{
			name:      "missing pod fails",
			spec:      ExecSpec{Namespace: "default"},
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ExecURL(base, tt.spec)
			if tt.wantError {
				if err == nil {
					t.Fatalf("ExecURL() expected error, got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExecURL() error = %v", err)
			}
			if got.Path != tt.wantPath {
				t.Errorf("Path = %q, want %q", got.Path, tt.wantPath)
			}
			q := got.Query()
			if !slices.Equal(q["command"], tt.wantCmd) {
				t.Errorf("command = %v, want %v", q["command"], tt.wantCmd)
			}
			if q.Get("container") != tt.wantCtr {
				t.Errorf("container = %q, want %q", q.Get("container"), tt.wantCtr)
			}
			if q.Get("tty") != "true" || q.Get("stdin") != "true" || q.Get("stdout") != "true" {
				t.Errorf("unexpected stream flags: %v", q)
			}
		})
	}
}
