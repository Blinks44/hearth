package ops

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

var kubeKVKeyPattern = regexp.MustCompile(`^[-._a-zA-Z0-9]+$`)

// KubeKVKeyValid reports whether key is a valid Kubernetes ConfigMap or Secret data key.
func KubeKVKeyValid(key string) bool {
	return len(key) > 0 && len(key) <= 253 && kubeKVKeyPattern.MatchString(key)
}

// KubeKVChanges describes key-value edits to apply to a ConfigMap or Secret.
// For Secrets, Set values are raw plaintext bytes which PlanKubeKVUpdate
// base64-encodes when building the cluster manifest and zeroes afterward.
type KubeKVChanges struct {
	Set    map[string][]byte
	Delete []string
}

type kvChange struct {
	path   string
	secret bool
	input  []byte
}

func (c *kvChange) command() []string {
	return []string{"replace", "--raw", c.path, "-f", "-"}
}

func (c *kvChange) apply(ctx context.Context, k resourceClient, ref KubeResource) (string, error) {
	defer func() {
		if c.secret {
			clear(c.input)
		}
	}()
	if _, err := k.run(ctx, c.input, "replace", "--raw", c.path+"?fieldValidation=Strict", "-f", "-"); err != nil {
		return "", err
	}
	return locales.KubeKvVerified(ref.Kind, ref.Name), nil
}

func kvResourcePath(ref KubeResource) (string, bool, error) {
	if ref.Kubectl == "" || ref.Context == "" || ref.UID == "" ||
		!KubeNamespaceValid(ref.Namespace) || !kubeResourceName.MatchString(ref.Name) {
		return "", false, errors.New(locales.KubeResourceTarget())
	}
	switch ref.Kind {
	case "ConfigMap":
		return "/api/v1/namespaces/" + ref.Namespace + "/configmaps/" + ref.Name, false, nil
	case "Secret":
		return "/api/v1/namespaces/" + ref.Namespace + "/secrets/" + ref.Name, true, nil
	default:
		return "", false, errors.New(locales.KubeResourceTarget())
	}
}

// PlanKubeKVUpdate validates and dry-runs key-value edits on a ConfigMap or Secret.
// For Secrets, diffs and change summaries never contain plaintext or base64 values.
func PlanKubeKVUpdate(ctx context.Context, r run.Runner, env sysenv.Env, ref KubeResource, changes KubeKVChanges) (Plan, error) {
	path, isSecret, err := kvResourcePath(ref)
	if err != nil {
		return Plan{}, err
	}
	if len(changes.Set) == 0 && len(changes.Delete) == 0 {
		return Plan{}, errors.New(locales.KubeResourceNoChanges())
	}
	for k := range changes.Set {
		if !KubeKVKeyValid(k) {
			return Plan{}, errors.New(locales.KubeKvInvalidKey())
		}
	}
	for _, k := range changes.Delete {
		if !KubeKVKeyValid(k) {
			return Plan{}, errors.New(locales.KubeKvInvalidKey())
		}
	}

	k, configHash, closeConfig, err := (resourceClient{cli: ref.Kubectl, context: ref.Context, env: env, runner: r}).pin(ctx, [32]byte{})
	if err != nil {
		return Plan{}, err
	}
	defer closeConfig()

	raw, err := k.run(ctx, nil, "get", "--raw", path)
	if resourceNotFound(err) {
		return Plan{}, &resourceGone{ref, err}
	}
	if err != nil {
		return Plan{}, err
	}
	if isSecret {
		defer clear(raw)
	}
	obj, err := decodeResource(raw)
	if err != nil {
		return Plan{}, err
	}
	meta := obj.metadata()
	rv := obj.version()
	if obj["kind"] != ref.Kind || meta["name"] != ref.Name || meta["namespace"] != ref.Namespace || meta["uid"] != ref.UID || rv == "" {
		return Plan{}, errors.New(locales.KubeResourceIdentity())
	}
	if immutable, _ := obj["immutable"].(bool); immutable {
		return Plan{}, errors.New(locales.KubeKvImmutable())
	}

	existingData := make(map[string]string)
	if dm, ok := obj["data"].(map[string]any); ok {
		for dk, dv := range dm {
			if s, ok := dv.(string); ok {
				existingData[dk] = s
			}
		}
	}

	updatedData := maps.Clone(existingData)
	for _, dk := range changes.Delete {
		delete(updatedData, dk)
	}
	for sk, sv := range changes.Set {
		if isSecret {
			updatedData[sk] = base64.StdEncoding.EncodeToString(sv)
		} else {
			updatedData[sk] = string(sv)
		}
	}

	if maps.Equal(existingData, updatedData) {
		return Plan{}, errors.New(locales.KubeResourceNoChanges())
	}

	// Build summary lines and diff (strictly redacted for Secrets).
	var changeLines []string
	allKeys := make([]string, 0, len(existingData)+len(updatedData))
	seen := make(map[string]bool)
	for dk := range existingData {
		seen[dk] = true
		allKeys = append(allKeys, dk)
	}
	for dk := range updatedData {
		if !seen[dk] {
			seen[dk] = true
			allKeys = append(allKeys, dk)
		}
	}
	slices.Sort(allKeys)

	var beforeLines, afterLines []string
	for _, dk := range allKeys {
		oldVal, hadOld := existingData[dk]
		newVal, hasNew := updatedData[dk]
		switch {
		case !hadOld && hasNew:
			changeLines = append(changeLines, locales.KubeKvChangeAdded(dk))
			if isSecret {
				afterLines = append(afterLines, dk+": [redacted]")
			} else {
				afterLines = append(afterLines, formatKVPreviewLine(dk, newVal))
			}
		case hadOld && !hasNew:
			changeLines = append(changeLines, locales.KubeKvChangeRemoved(dk))
			if isSecret {
				beforeLines = append(beforeLines, dk+": [redacted]")
			} else {
				beforeLines = append(beforeLines, formatKVPreviewLine(dk, oldVal))
			}
		case oldVal != newVal:
			changeLines = append(changeLines, locales.KubeKvChangeUpdated(dk))
			if isSecret {
				beforeLines = append(beforeLines, dk+": [redacted (previous)]")
				afterLines = append(afterLines, dk+": [redacted (updated)]")
			} else {
				beforeLines = append(beforeLines, formatKVPreviewLine(dk, oldVal))
				afterLines = append(afterLines, formatKVPreviewLine(dk, newVal))
			}
		default:
			if isSecret {
				line := dk + ": [redacted]"
				beforeLines = append(beforeLines, line)
				afterLines = append(afterLines, line)
			} else {
				line := formatKVPreviewLine(dk, oldVal)
				beforeLines = append(beforeLines, line)
				afterLines = append(afterLines, line)
			}
		}
	}

	// Assemble updated manifest keeping resourceVersion for optimistic concurrency.
	obj.clean()
	if len(updatedData) == 0 {
		delete(obj, "data")
	} else {
		obj["data"] = updatedData
	}
	input, err := json.Marshal(obj)
	if err != nil {
		return Plan{}, fmt.Errorf("encode %s: %w", ref.Kind, err)
	}

	// Server-side dry-run check before offering confirmation.
	dryOut, err := k.run(ctx, input, "replace", "--raw", path+"?fieldValidation=Strict&dryRun=All", "-f", "-")
	if isSecret {
		clear(dryOut)
	}
	if err != nil {
		if isSecret {
			clear(input)
		}
		return Plan{}, err
	}

	kv := &kvChange{path: path, secret: isSecret, input: input}
	change := &KubeChange{
		draft: KubeDraft{Ref: ref, Version: rv, config: configHash},
		kv:    kv,
		Diff:  Diff(strings.Join(beforeLines, "\n"), strings.Join(afterLines, "\n")),
	}
	var notes []Note
	if isSecret {
		notes = append(notes, Note{Title: locales.KubeSecretKeys(), Text: locales.KubeKvSecretMasked()})
	}
	return Plan{
		Title:   locales.KubeKvPlanTitle(ref.Kind, ref.Name),
		Why:     locales.KubeKvPlanWhy(ref.Kind, cmp.Or(ref.Namespace, "default"), ref.Name),
		Action:  locales.KubeKvPlanAction(),
		Env:     slices.Clone(env),
		Notes:   notes,
		Changes: changeLines,
		Steps: []Step{{
			Kube: change,
			Argv: append([]string{ref.Kubectl, "--context=" + ref.Context}, kv.command()...),
		}},
	}, nil
}

func formatKVPreviewLine(key, val string) string {
	clean := strings.ReplaceAll(val, "\n", `\n`)
	if len(clean) > 120 {
		clean = clean[:120] + "…"
	}
	return key + ": " + clean
}
