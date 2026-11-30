package kube

import (
	"slices"
	"testing"
)

func TestShellArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		target Shell
		want   []string
	}{
		{
			name:   "container default sh with spaces in path and context",
			target: Shell{Kubectl: "/opt/dev tools/kubectl", Context: "team's dev", Namespace: "shop", Pod: "checkout", Container: "sidecar"},
			want:   []string{"/opt/dev tools/kubectl", "--context=team's dev", "-n", "shop", "exec", "-it", "checkout", "-c", "sidecar", "--", "sh"},
		},
		{
			name:   "container zsh",
			target: Shell{Kubectl: "kubectl", Context: "dev", Namespace: "app", Pod: "api-1", Container: "main", Shell: "zsh"},
			want:   []string{"kubectl", "--context=dev", "-n", "app", "exec", "-it", "api-1", "-c", "main", "--", "zsh"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.target.Args(); !slices.Equal(got, tt.want) {
				t.Fatalf("args = %q, want %q", got, tt.want)
			}
		})
	}
}
