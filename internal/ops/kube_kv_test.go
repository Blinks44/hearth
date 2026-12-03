package ops

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

type fakeKVRunner struct {
	liveJSON      string
	dryRunErr     string
	appliedBodies []string
}

func (f *fakeKVRunner) Run(_ context.Context, cmd run.Cmd) (run.Result, error) {
	args := strings.Join(cmd.Args, " ")
	var stdin string
	if cmd.Stdin != nil {
		b, _ := io.ReadAll(cmd.Stdin)
		stdin = string(b)
	}
	switch {
	case strings.Contains(args, "config view"):
		return run.Result{Stdout: []byte(`{"apiVersion":"v1","kind":"Config","current-context":"dev"}`)}, nil
	case strings.Contains(args, "get --raw"):
		return run.Result{Stdout: []byte(f.liveJSON)}, nil
	case strings.Contains(args, "replace --raw") && strings.Contains(args, "dryRun=All"):
		if f.dryRunErr != "" {
			return run.Result{ExitCode: 1, Stderr: []byte(f.dryRunErr)}, nil
		}
		return run.Result{Stdout: []byte(stdin)}, nil
	case strings.Contains(args, "replace --raw"):
		f.appliedBodies = append(f.appliedBodies, stdin)
		return run.Result{Stdout: []byte(stdin)}, nil
	default:
		return run.Result{ExitCode: 1, Stderr: []byte("unexpected command: " + args)}, nil
	}
}

func TestPlanKubeKVUpdateConfigMap(t *testing.T) {
	r := &fakeKVRunner{
		liveJSON: `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"app-cfg","namespace":"default","uid":"uid-cm","resourceVersion":"42"},"data":{"LOG_LEVEL":"info","OLD_KEY":"drop"}}`,
	}
	ref := KubeResource{Kubectl: "kubectl", Context: "dev", Kind: "ConfigMap", Namespace: "default", Name: "app-cfg", UID: "uid-cm"}
	plan, err := PlanKubeKVUpdate(context.Background(), r, sysenv.Env{}, ref, KubeKVChanges{
		Set:    map[string][]byte{"LOG_LEVEL": []byte("debug"), "NEW_KEY": []byte("hello")},
		Delete: []string{"OLD_KEY"},
	})
	if err != nil {
		t.Fatalf("PlanKubeKVUpdate(ConfigMap) error = %v", err)
	}
	if len(plan.Steps) != 1 || plan.Steps[0].Kube == nil {
		t.Fatalf("expected 1 Kube step, got %+v", plan.Steps)
	}
	if len(plan.Steps[0].Kube.Diff) == 0 {
		t.Fatal("expected non-empty diff for ConfigMap")
	}
	out, err := plan.Steps[0].Kube.apply(context.Background(), r, sysenv.Env{}, func() {})
	if err != nil {
		t.Fatalf("apply error = %v", err)
	}
	if !strings.Contains(out, "app-cfg") {
		t.Errorf("apply output = %q, want mention of app-cfg", out)
	}
	if len(r.appliedBodies) != 1 {
		t.Fatalf("applied bodies = %d, want 1", len(r.appliedBodies))
	}
	var applied map[string]any
	if err := json.Unmarshal([]byte(r.appliedBodies[0]), &applied); err != nil {
		t.Fatal(err)
	}
	data := applied["data"].(map[string]any)
	if data["LOG_LEVEL"] != "debug" || data["NEW_KEY"] != "hello" {
		t.Errorf("applied data = %+v", data)
	}
	if _, exists := data["OLD_KEY"]; exists {
		t.Errorf("OLD_KEY was not deleted: %+v", data)
	}
}

func TestPlanKubeKVUpdateSecretMasksDiffAndBase64Encodes(t *testing.T) {
	oldB64 := base64.StdEncoding.EncodeToString([]byte("super-old-secret"))
	r := &fakeKVRunner{
		liveJSON: `{"apiVersion":"v1","kind":"Secret","metadata":{"name":"api-keys","namespace":"default","uid":"uid-sec","resourceVersion":"99"},"type":"Opaque","data":{"API_TOKEN":"` + oldB64 + `"}}`,
	}
	ref := KubeResource{Kubectl: "kubectl", Context: "dev", Kind: "Secret", Namespace: "default", Name: "api-keys", UID: "uid-sec"}
	newPlain := "ultra-sensitive-token-999"
	newB64 := base64.StdEncoding.EncodeToString([]byte(newPlain))

	plan, err := PlanKubeKVUpdate(context.Background(), r, sysenv.Env{}, ref, KubeKVChanges{
		Set: map[string][]byte{"API_TOKEN": []byte(newPlain), "STRIPE_KEY": []byte("sk_live_secret")},
	})
	if err != nil {
		t.Fatalf("PlanKubeKVUpdate(Secret) error = %v", err)
	}
	// Verify NO plaintext or base64 secret values leak anywhere in plan preview.
	for _, dl := range plan.Steps[0].Kube.Diff {
		for _, forbidden := range []string{"super-old-secret", oldB64, newPlain, newB64, "sk_live_secret"} {
			if strings.Contains(dl.Text, forbidden) {
				t.Fatalf("secret value leaked in diff line: %q", dl.Text)
			}
		}
	}
	for _, ch := range plan.Changes {
		for _, forbidden := range []string{newPlain, newB64, "sk_live_secret"} {
			if strings.Contains(ch, forbidden) {
				t.Fatalf("secret value leaked in change summary: %q", ch)
			}
		}
	}
	if _, err := plan.Steps[0].Kube.apply(context.Background(), r, sysenv.Env{}, func() {}); err != nil {
		t.Fatalf("apply error = %v", err)
	}
	var applied map[string]any
	if err := json.Unmarshal([]byte(r.appliedBodies[0]), &applied); err != nil {
		t.Fatal(err)
	}
	data := applied["data"].(map[string]any)
	if data["API_TOKEN"] != newB64 {
		t.Errorf("API_TOKEN = %q, want base64 %q", data["API_TOKEN"], newB64)
	}
	if data["STRIPE_KEY"] != base64.StdEncoding.EncodeToString([]byte("sk_live_secret")) {
		t.Errorf("STRIPE_KEY not base64 encoded properly: %q", data["STRIPE_KEY"])
	}
}

func TestPlanKubeKVUpdateRejectsImmutableAndInvalidKey(t *testing.T) {
	r := &fakeKVRunner{
		liveJSON: `{"apiVersion":"v1","kind":"ConfigMap","immutable":true,"metadata":{"name":"locked","namespace":"default","uid":"uid-1","resourceVersion":"1"},"data":{"A":"1"}}`,
	}
	ref := KubeResource{Kubectl: "kubectl", Context: "dev", Kind: "ConfigMap", Namespace: "default", Name: "locked", UID: "uid-1"}
	if _, err := PlanKubeKVUpdate(context.Background(), r, sysenv.Env{}, ref, KubeKVChanges{Set: map[string][]byte{"A": []byte("2")}}); err == nil {
		t.Fatal("expected error for immutable ConfigMap")
	}
	if _, err := PlanKubeKVUpdate(context.Background(), r, sysenv.Env{}, ref, KubeKVChanges{Set: map[string][]byte{"bad key!": []byte("2")}}); err == nil {
		t.Fatal("expected error for invalid key name")
	}
}
