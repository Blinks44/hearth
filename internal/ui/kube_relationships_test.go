package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

func TestResourceRelationshipRow(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	const detail = "POSTGRES_PASSWORD"
	name := "postgres-auth-" + strings.Repeat("x", 120)
	a := kubeApp()
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(360)).Children(func() {
			a.resourceRelationships([]kube.Relationship{
				{Kind: "Secret", Namespace: "shop", Name: name, Detail: detail},
			}, nil)
		})
	}, 1000, 680)
	target, hasTarget := tt.Find("Secret " + name)
	action, hasAction := tt.Find(locales.KubeClusterOpen())
	desc, hasDesc := tt.Find(detail)
	if !hasTarget || !hasAction || !hasDesc || target.W < 180 || action.W != 24 || action.H != 24 || desc.X+desc.W > action.X ||
		target.Y >= action.Y+action.H || desc.Y >= action.Y+action.H {
		t.Fatalf("relationship at minimum width: name=%+v, detail=%+v, action=%+v", target, desc, action)
	}
	if err := tt.Click(locales.KubeClusterOpen()); err != nil {
		t.Fatal(err)
	}
	if link := a.cluster.resourceLink; link.kind != kindSecrets || link.namespace != "shop" || link.name != name {
		t.Fatalf("wrong link: %+v", link)
	}
}

func TestPodEnvMultipleEnvFromTooltips(t *testing.T) {
	a := kubeApp()
	longSecret := "info-back-content-production-secret-" + strings.Repeat("a", 40)
	pod := kube.Pod{
		UID:       "pod-env-1",
		Namespace: "digital",
		Name:      "api-0",
		Containers: []kube.Container{{
			Name: "app",
			EnvFrom: []kube.EnvSource{
				{Kind: "Secret", Name: longSecret},
				{Kind: "ConfigMap", Name: "short-cm"},
			},
		}},
	}
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(540)).Children(func() {
			a.podEnv(pod)
		})
	}, 1000, 680)
	tt.Advance(time.Second)

	// Hovering "*" must not render any tooltip (neither duplicate nor single), since "*" fits easily.
	star, ok := tt.Find("*")
	if !ok {
		t.Fatalf("missing '*' envFrom row: %q", tt.Texts())
	}
	beforeStar := countText(tt, "*")
	tt.MoveTo(ui.Point{X: star.X + star.W/2, Y: star.Y + star.H/2})
	tt.Advance(time.Second)
	if got := countText(tt, "*"); got != beforeStar {
		t.Fatalf("hovering visible '*' changed count from %d to %d (unexpected tooltip)", beforeStar, got)
	}

	// Hovering the truncated Secret source shows exactly one tooltip with the full text.
	wantSecret := locales.KubeEnvFromAll("Secret", longSecret)
	secBox, ok := tt.Find(wantSecret)
	if !ok {
		t.Fatalf("missing Secret envFrom text %q: %q", wantSecret, tt.Texts())
	}
	beforeSec := countText(tt, wantSecret)
	tt.MoveTo(ui.Point{X: secBox.X + 40, Y: secBox.Y + secBox.H/2})
	tt.Advance(time.Second)
	if got := countText(tt, wantSecret); got != beforeSec+1 {
		t.Fatalf("hovering truncated Secret source gave %d copies, want %d (cell + 1 tooltip)", got, beforeSec+1)
	}

	// Second prefixless envFrom row has its own unique open button.
	if err := tt.Click(locales.KubeOpenOwnerKind("ConfigMap", "short-cm")); err != nil {
		t.Fatalf("click second envFrom open button: %v", err)
	}
	if link := a.cluster.resourceLink; link.kind != kindConfigMaps || link.name != "short-cm" {
		t.Fatalf("wrong link for second envFrom: %+v", link)
	}
}

func TestMissingResourceLinkDoesNotOverrideSelection(t *testing.T) {
	s := kubeClusterState{kind: kindPods, resourceLink: resourceLink{kind: kindPods, namespace: "shop", name: "pending"}}
	s.followResourceLink(kube.Cluster{})
	s.pod = "manually-selected"
	s.followResourceLink(kube.Cluster{Pods: []kube.Pod{{Namespace: "shop", Name: "pending", UID: "appeared"}}})
	if s.pod != "manually-selected" || !s.resourceLink.missing {
		t.Fatalf("pod = %q, link = %+v", s.pod, s.resourceLink)
	}
}

func TestFollowResourceLink(t *testing.T) {
	for _, tc := range []struct {
		name string
		link resourceLink
		data kube.Cluster
	}{
		{"service namespace", resourceLink{kind: kindServices, namespace: "shop", name: "app"},
			kube.Cluster{Services: []kube.Service{
				{Namespace: "tools", Name: "app", UID: "other"},
				{Namespace: "shop", Name: "app", UID: "expected"},
			}}},
		{"pod UID and namespace", resourceLink{kind: kindPods, namespace: "shop", name: "app", uid: "expected"},
			kube.Cluster{Pods: []kube.Pod{
				{Namespace: "shop", Name: "app", UID: "recreated"},
				{Namespace: "shop", Name: "app", UID: "expected"},
			}}},
		{"secret namespace", resourceLink{kind: kindSecrets, namespace: "shop", name: "app"},
			kube.Cluster{Secrets: []kube.Secret{
				{Namespace: "tools", Name: "app", UID: "other"},
				{Namespace: "shop", Name: "app", UID: "expected"},
			}}},
		{"service account namespace", resourceLink{kind: kindServiceAccounts, namespace: "shop", name: "app"},
			kube.Cluster{Resources: &kube.ResourceList{Kind: kube.ServiceAccounts, Items: []kube.Resource{
				{Namespace: "tools", Name: "app", UID: "other"},
				{Namespace: "shop", Name: "app", UID: "expected"},
			}}}},
		{"job namespace", resourceLink{kind: kindJobs, namespace: "shop", name: "sync-1"},
			kube.Cluster{Batch: &kube.Batch{Jobs: []kube.Job{
				{Namespace: "tools", Name: "sync-1", UID: "other"},
				{Namespace: "shop", Name: "sync-1", UID: "expected"},
			}}}},
		{"cronjob namespace", resourceLink{kind: kindCronJobs, namespace: "shop", name: "sync"},
			kube.Cluster{Batch: &kube.Batch{CronJobs: []kube.CronJob{
				{Namespace: "tools", Name: "sync", UID: "other"},
				{Namespace: "shop", Name: "sync", UID: "expected"},
			}}}},
		{"pod replacement", resourceLink{kind: kindPods, namespace: "shop", name: "app", uid: "original"},
			kube.Cluster{Pods: []kube.Pod{{Namespace: "shop", Name: "app", UID: "recreated"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := kubeClusterState{kind: tc.link.kind, resourceLink: tc.link}
			s.followResourceLink(tc.data)
			if tc.name == "pod replacement" {
				if s.pod != "" || !s.resourceLink.missing {
					t.Fatalf("replaced target opened: %+v", s.resourceLink)
				}
				return
			}
			if s.revealWorkload != "expected" || s.resourceLink.name != "" {
				t.Fatalf("linked UID = %q, pending link = %+v", s.revealWorkload, s.resourceLink)
			}
		})
	}
}
