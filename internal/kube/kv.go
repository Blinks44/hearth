package kube

import (
	"context"
	"fmt"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// ReadConfigMapData fetches the data key-value map of one ConfigMap.
// Secrets are intentionally never read through this function.
func ReadConfigMapData(ctx context.Context, r run.Runner, env sysenv.Env, t Target, namespace, name string) (map[string]string, error) {
	if t.Kubectl == "" || t.Context == "" || namespace == "" || name == "" {
		return nil, fmt.Errorf("missing configmap target")
	}
	var obj struct {
		Data map[string]string `json:"data"`
	}
	if err := get(ctx, r, env, t, []string{"get", "--raw", "/api/v1/namespaces/" + namespace + "/configmaps/" + name}, &obj); err != nil {
		return nil, err
	}
	if obj.Data == nil {
		return map[string]string{}, nil
	}
	return obj.Data, nil
}
