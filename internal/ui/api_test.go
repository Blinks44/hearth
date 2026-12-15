package ui

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func newAPITestApp() *App {
	a := NewApp()
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0)}
	a.Projects = []projects.Project{{
		Dir:          "/Users/dev/moduix",
		HTTPFiles:    []string{"api.http"},
		OpenAPIFiles: []string{"openapi.yaml"},
	}}
	a.APICollections = []store.APICollection{{
		ID:   "col-1",
		Name: "Stripe Webhooks",
		Requests: []store.APISavedRequest{{
			ID:       "req-1",
			Name:     "POST /api/checkout",
			Protocol: apiclient.ProtocolHTTP,
			Method:   http.MethodPost,
			URL:      "{{baseUrl}}/api/checkout",
			BodyType: apiclient.BodyJSON,
			Body:     `{"plan":"pro"}`,
		}},
	}}
	a.ReadAPIFile = func(string) ([]byte, error) {
		return []byte("### List orders\nGET {{baseUrl}}/api/orders?status=paid\nAuthorization: Bearer {{token}}\n"), nil
	}
	a.APITrafficRecords = []localproxy.TrafficRecord{{
		ID:         "tr-1",
		Timestamp:  time.Unix(1_000_000, 0),
		Source:     localproxy.TrafficSourceTunnel,
		Method:     http.MethodPost,
		Scheme:     "https",
		Host:       "amber-brook.trycloudflare.com",
		Path:       "/api/webhooks/stripe",
		StatusCode: 200,
		DurationMs: 38,
		RequestHeaders: http.Header{
			"Authorization":    {"Bearer top-secret-value"},
			"Stripe-Signature": {"t=1,v1=sigsecret"},
			"Content-Type":     {"application/json"},
		},
		RequestBody:  []byte(`{"type":"payment_intent.succeeded"}`),
		ResponseBody: []byte(`{"received":true}`),
	}}
	return a
}

func TestAPIHubWorkspaceInspectorGeometryAndLocales(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	sizes := [][2]int{{1280, 820}, {1000, 680}}
	allLocales := []string{"en", "ru", "de", "es", "fr", "zh-Hans"}

	for _, loc := range allLocales {
		i18n.SetLocaleFunc(func() string { return loc })
		for _, sz := range sizes {
			a := newAPITestApp()
			a.Locale = loc
			a.router.Push(apiPage)

			tester := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
			tester.Frame()
			if !tester.HasText(locales.ApiTitle()) {
				t.Fatalf("locale=%s size=%v: API hub title missing", loc, sz)
			}

			// Open project .http source -> Live Workspace.
			a.openAPISource(a.apiSources()[0])
			tester.Frame()
			if a.router.Path() != apiWorkspacePage {
				t.Fatalf("expected route %s, got %s", apiWorkspacePage, a.router.Path())
			}

			// Switch to HTTP Inspector.
			a.router.Push(apiInspectorPage)
			tester.Frame()
			if !tester.HasText("/api/webhooks/stripe") {
				t.Fatalf("locale=%s size=%v: inspector missing captured webhook row", loc, sz)
			}
			// Secrets must be masked by default in inspector detail.
			if tester.HasText("top-secret-value") || tester.HasText("sigsecret") {
				t.Fatalf("locale=%s: inspector leaked secret header value before reveal", loc)
			}
		}
	}
}

func TestAPIProdMutationGuardAndTrafficRecordingLifecycle(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })
	a := newAPITestApp()

	var recordedStates []bool
	a.SetAPITrafficRecording = func(on bool) {
		recordedStates = append(recordedStates, on)
	}
	var executed int
	a.RunAPIRequest = func(tabID string, req apiclient.Request, opts apiclient.RunOptions, done func(*apiclient.Response, []apiclient.HistoryEntry, error)) {
		executed++
		done(&apiclient.Response{StatusCode: 200, Status: "200 OK", Body: []byte(`{"ok":true}`)}, nil, nil)
	}

	tester := ui.NewTester(a.View, 1280, 820)

	// Entering inspector turns recording on; leaving turns it back off (zero idle overhead).
	a.router.Push(apiInspectorPage)
	tester.Frame()
	a.router.Push(apiPage)
	tester.Frame()
	if len(recordedStates) != 2 || !recordedStates[0] || recordedStates[1] {
		t.Fatalf("unexpected traffic recording lifecycle: %+v", recordedStates)
	}

	// Open collection POST request in Prod environment -> must prompt confirmation, not execute immediately.
	a.APIActiveEnvID = "prod"
	a.openAPISource(apiSourceItem{
		id:           "col:col-1",
		kind:         apiSourceCollection,
		name:         "Stripe Webhooks",
		collectionID: "col-1",
		envID:        "prod",
	})
	tester.Frame()
	tab := a.activeAPITab()
	if tab == nil {
		t.Fatal("expected active API tab")
	}

	a.triggerAPISend(tab)
	tester.Frame()
	if executed != 0 {
		t.Fatalf("Prod POST executed without confirmation!")
	}
	if !a.apiState.prodConfirm.open {
		t.Fatalf("expected Prod confirmation dialog to open")
	}

	// Confirming executes the request.
	a.apiState.prodConfirm.open = false
	a.executeAPITab(tab, a.activeAPIEnv())
	tester.Frame()
	if executed != 1 || tab.lastResp == nil || tab.lastResp.StatusCode != http.StatusOK {
		t.Fatalf("expected request to execute after confirmation: executed=%d resp=%+v", executed, tab.lastResp)
	}
}

func TestAPIWorkspaceAllTabsAndDialogsNoPanic(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "ru" })
	a := newAPITestApp()
	tester := ui.NewTester(a.View, 1280, 820)

	// Open workspace with a populated response so every request & response sub-tab renders.
	a.openBlankAPITab()
	a.router.Push(apiWorkspacePage)
	tab := a.activeAPITab()
	tab.lastResp = &apiclient.Response{
		StatusCode:  http.StatusOK,
		Status:      "200 OK",
		ContentType: "application/json",
		Headers:     http.Header{"Content-Type": {"application/json"}},
		Body:        []byte(`{"token":"abc"}`),
	}
	tab.prevResp = &apiclient.Response{
		StatusCode:  http.StatusOK,
		Status:      "200 OK",
		ContentType: "application/json",
		Body:        []byte(`{"token":"old"}`),
	}

	// Render every request sub-tab (Params, Headers, Auth, Body, Settings).
	for sub := range 5 {
		tab.reqSubTab = sub
		tester.Frame()
	}
	// Render every Auth type.
	tab.reqSubTab = 2
	for _, at := range []string{apiclient.AuthNone, apiclient.AuthBearer, apiclient.AuthBasic, apiclient.AuthAPIKey, apiclient.AuthOAuth2} {
		tab.req.Auth.Type = at
		tab.authTypeSel = at
		tester.Frame()
	}
	// Render every Body type.
	tab.reqSubTab = 3
	for _, bt := range []string{apiclient.BodyNone, apiclient.BodyJSON, apiclient.BodyGraphQL, apiclient.BodyText, apiclient.BodyForm} {
		tab.req.BodyType = bt
		tab.bodyTypeSel = bt
		tester.Frame()
	}
	// Render every response sub-tab (Pretty, Raw, Headers, Cookies, Diff).
	for sub := range 5 {
		tab.respSubTab = sub
		tester.Frame()
	}

	// Render Environments, Import, New Collection, and Delete Collection dialogs.
	a.openAPIEnvDialog("local")
	a.NotifyAll()
	tester.Frame()
	a.apiState.envDlg.open = false

	a.apiState.importDlg = apiImportDlgState{open: true, tab: 0}
	a.NotifyAll()
	tester.Frame()
	a.apiState.importDlg.open = false

	a.apiState.deleteColDlg = apiDeleteColDlgState{open: true, colID: "col-1", name: "Stripe Webhooks"}
	a.NotifyAll()
	tester.Frame()
	if !tester.HasText("Stripe Webhooks") {
		t.Fatal("delete collection dialog did not render collection name")
	}
}

func TestAPIWorkspaceResponseIslandStretchesAndScrollsInternally(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })

	hdrs := make(http.Header, 24)
	for i := range 24 {
		hdrs.Set(fmt.Sprintf("X-Custom-Header-%02d", i), fmt.Sprintf("value-%02d", i))
	}

	for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
		a := newAPITestApp()
		a.openBlankAPITab()
		a.router.Push(apiWorkspacePage)
		tab := a.activeAPITab()
		tab.lastResp = &apiclient.Response{
			StatusCode:  http.StatusOK,
			Status:      "200 OK",
			ContentType: "application/json",
			TLSVersion:  "TLS 1.3",
			Headers:     hdrs,
			Body:        []byte(`{"ok":true,"count":1182}`),
		}

		tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
		tt.Advance(time.Second)

		// Pretty tab: footer should be anchored near the bottom 24px margin.
		footerRect, ok := tt.Find("application/json · TLS 1.3")
		if !ok {
			t.Fatalf("size=%v: missing response footer in Pretty tab", sz)
		}
		bottomGap := float32(sz[1]) - (footerRect.Y + footerRect.H)
		if bottomGap < 20 || bottomGap > 48 {
			t.Fatalf("size=%v: expected Pretty response footer near 24px bottom margin, got gap=%.1f (rect=%+v)", sz, bottomGap, footerRect)
		}

		// Switch to Headers tab and verify inner scroll keeps Request + Response header/footer pinned.
		tab.respSubTab = 2
		a.NotifyAPI()
		tt.Frame()
		tt.Advance(200 * time.Millisecond)

		sendBefore, ok := tt.Find(locales.ApiSend())
		if !ok {
			t.Fatalf("size=%v: missing Send button", sz)
		}
		statusBefore, ok := tt.Find("200 OK")
		if !ok {
			t.Fatalf("size=%v: missing response status badge", sz)
		}
		footerBefore, ok := tt.Find("application/json · TLS 1.3")
		if !ok {
			t.Fatalf("size=%v: missing response footer in Headers tab", sz)
		}
		rowBefore, ok := tt.Find("X-Custom-Header-02")
		if !ok {
			t.Fatalf("size=%v: missing header row X-Custom-Header-02", sz)
		}

		tt.Scroll(ui.Point{X: rowBefore.X + 40, Y: rowBefore.Y + 20}, 0, 260)
		tt.Advance(500 * time.Millisecond)

		sendAfter, _ := tt.Find(locales.ApiSend())
		statusAfter, _ := tt.Find("200 OK")
		footerAfter, _ := tt.Find("application/json · TLS 1.3")
		rowAfter, _ := tt.Find("X-Custom-Header-02")

		assertPinnedY(t, "Request Send button", sendBefore, sendAfter)
		assertPinnedY(t, "Response status badge", statusBefore, statusAfter)
		assertPinnedY(t, "Response footer", footerBefore, footerAfter)
		assertScrolledUp(t, "Response header row", rowBefore, rowAfter)

		// Even with many params in the Request island, the Response island must keep usable height.
		tab.req.Params = make([]store.APIKeyValue, 12)
		for i := range tab.req.Params {
			tab.req.Params[i] = store.APIKeyValue{Enabled: true, Key: fmt.Sprintf("p%d", i), Value: "1"}
		}
		a.NotifyAPI()
		tt.Frame()
		tt.Advance(200 * time.Millisecond)
		statusMany, ok := tt.Find("200 OK")
		if !ok {
			t.Fatalf("size=%v: missing response status with 12 params", sz)
		}
		footerMany, ok := tt.Find("application/json · TLS 1.3")
		if !ok {
			t.Fatalf("size=%v: missing response footer with 12 params", sz)
		}
		if respHeight := (footerMany.Y + footerMany.H) - statusMany.Y; respHeight < 180 {
			t.Fatalf("size=%v: response island squeezed too small with 12 params: height=%.1f", sz, respHeight)
		}

		// Clicking a param row's delete icon must remove that param.
		if err := tt.Click(locales.KubeBulkDelete()); err != nil {
			t.Fatalf("size=%v: click param delete button: %v", sz, err)
		}
		tt.Frame()
		if len(tab.req.Params) != 11 {
			t.Fatalf("size=%v: clicking param delete did not remove row: got %d params, want 11", sz, len(tab.req.Params))
		}
	}
}
