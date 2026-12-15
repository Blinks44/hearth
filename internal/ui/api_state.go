package ui

import (
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/store"
)

const (
	apiPage          = "/tools/api"
	apiWorkspacePage = apiPage + "/workspace"
	apiInspectorPage = apiPage + "/inspector"
)

type apiSourceKind int

const (
	apiSourceHTTPFile apiSourceKind = iota
	apiSourceOpenAPI
	apiSourceCollection
)

type apiSourceItem struct {
	id           string
	kind         apiSourceKind
	name         string
	subtitle     string
	projectDir   string
	filePath     string
	collectionID string
	envID        string
	requestCount int
}

type apiOpenTab struct {
	id            string
	sourceID      string
	requestID     string
	req           apiclient.Request
	dirty         bool
	reqSubTab     int // 0=Params, 1=Headers, 2=Auth, 3=Body, 4=Settings
	respSubTab    int // 0=Pretty, 1=Raw, 2=Headers, 3=Cookies, 4=Diff
	methodSel     string
	authTypeSel   string
	apiKeyInSel   string
	bodyTypeSel   string
	timeoutStr    string
	running       bool
	startedAt     time.Time
	lastErr       string
	lastResp      *apiclient.Response
	prevResp      *apiclient.Response
	diffBaseIdx   int // -1 = previous run, >=0 = history index
	respSearch    string
	bodyEditor    *editor.State
	respEditor    *editor.State
	respEditorKey string
	kvRev         uint64

	// Live stream state (WebSocket / SSE).
	streamConnected bool
	streamPaused    bool
	streamFilter    string
	streamInput     string
	streamMessages  []apiclient.StreamMessage

	// OAuth2 token fetch state.
	oauthFetching bool
	oauthNotice   string

	// Transient copy feedback.
	copiedNote string
	copiedAt   time.Time
}

func (tab *apiOpenTab) syncDraftFromRequest() {
	tab.methodSel = apiMethodLabel(tab.req)
	if tab.req.Auth.Type == "" {
		tab.authTypeSel = apiclient.AuthNone
	} else {
		tab.authTypeSel = tab.req.Auth.Type
	}
	if tab.req.Auth.APIKeyIn == "" {
		tab.apiKeyInSel = "header"
	} else {
		tab.apiKeyInSel = tab.req.Auth.APIKeyIn
	}
	tab.bodyTypeSel = apiclient.NormalizeBodyType(tab.req.BodyType)
	if tab.req.TimeoutSec > 0 {
		tab.timeoutStr = fmt.Sprintf("%d", tab.req.TimeoutSec)
	} else {
		tab.timeoutStr = "30"
	}
}

func apiMethodLabel(req apiclient.Request) string {
	switch apiclient.NormalizeProtocol(req.Protocol) {
	case apiclient.ProtocolWS:
		return "WS"
	case apiclient.ProtocolSSE:
		return "SSE"
	default:
		m := strings.ToUpper(strings.TrimSpace(req.Method))
		if m == "" {
			return http.MethodGet
		}
		return m
	}
}

func (tab *apiOpenTab) ensureBodyEditor() *editor.State {
	if tab.bodyEditor == nil {
		buf := editor.NewBuffer(tab.req.Body)
		buf.SetLanguage(editor.LanguageFor(bodyLangFile(tab.req.BodyType)))
		tab.bodyEditor = &editor.State{
			Buffer:          buf,
			Font:            editor.Font{Family: FontMono, Size: 12},
			LineHeight:      1.45,
			GutterDigits:    2,
			SoftWrap:        true,
			NoScrollPastEnd: true,
			Label:           "Request body",
		}
	}
	return tab.bodyEditor
}

func (tab *apiOpenTab) syncBodyFromEditor() {
	if tab.bodyEditor != nil && tab.bodyEditor.Buffer != nil {
		cur := tab.bodyEditor.Buffer.String()
		if cur != tab.req.Body {
			tab.req.Body = cur
			tab.dirty = true
		}
	}
}

func (tab *apiOpenTab) ensureRespEditor(text, langFile string) *editor.State {
	key := fmt.Sprintf("%s:%d:%s", langFile, len(text), text[:min(len(text), 48)])
	if tab.respEditor == nil {
		buf := editor.NewBuffer(text)
		if langFile != "" {
			if lang := editor.LanguageFor(langFile); lang != nil {
				buf.SetLanguage(lang)
			}
		}
		tab.respEditor = &editor.State{
			Buffer:          buf,
			Font:            editor.Font{Family: FontMono, Size: 12},
			LineHeight:      1.45,
			GutterDigits:    2,
			SoftWrap:        true,
			ReadOnly:        true,
			NoScrollPastEnd: true,
			Label:           "Response body",
		}
		tab.respEditorKey = key
		return tab.respEditor
	}
	if tab.respEditorKey != key {
		tab.respEditor.Buffer.Reset(text)
		if langFile != "" {
			tab.respEditor.Buffer.SetLanguage(editor.LanguageFor(langFile))
		} else {
			tab.respEditor.Buffer.SetLanguage(nil)
		}
		tab.respEditor.ReadOnly = true
		tab.respEditor.Refresh()
		tab.respEditorKey = key
	}
	return tab.respEditor
}

func responseLangFile(contentType string, isJSON bool) string {
	if isJSON {
		return "response.json"
	}
	ct := strings.ToLower(contentType)
	switch {
	case strings.Contains(ct, "json"):
		return "response.json"
	case strings.Contains(ct, "html"):
		return "response.html"
	case strings.Contains(ct, "xml"):
		return "response.xml"
	case strings.Contains(ct, "yaml") || strings.Contains(ct, "yml"):
		return "response.yaml"
	case strings.Contains(ct, "css"):
		return "response.css"
	case strings.Contains(ct, "javascript"):
		return "response.js"
	default:
		return ""
	}
}

func bodyLangFile(bodyType string) string {
	switch apiclient.NormalizeBodyType(bodyType) {
	case apiclient.BodyJSON:
		return "body.json"
	default:
		return "body.txt"
	}
}

type apiEnvVarDraft struct {
	Name       string
	Value      string
	Secret     bool
	Remember   bool
	HasStored  bool
	DirtyValue bool
	Reveal     bool
}

type apiEnvDlgState struct {
	open      bool
	envID     string
	name      string
	kind      string
	autoLocal bool
	confirm   bool
	vars      []apiEnvVarDraft
	addingEnv bool
	newName   string
	err       string
}

type apiImportDlgState struct {
	open  bool
	tab   int // 0=curl, 1=OpenAPI, 2=Postman
	input string
	err   string
}

type apiNewColDlgState struct {
	open bool
	name string
}

type apiDeleteColDlgState struct {
	open  bool
	colID string
	name  string
}

type apiExtractDlgState struct {
	open     bool
	tabID    string
	jsonPath string
	varName  string
	asSecret bool
	preview  string
	err      string
}

type apiProdConfirmState struct {
	open   bool
	tabID  string
	method string
	url    string
}

type apiInspectorState struct {
	filterTab     int // 0=All, 1=Localhost, 2=Tunnels, 3=Proxy, 4=4xx/5xx
	search        string
	selectedID    string
	detailTab     int // 0=Request, 1=Response
	revealSecrets bool
	paused        bool
	allowlistText string
	portText      string
	copiedNote    string
	copiedAt      time.Time
}

type apiUIState struct {
	// Hub state.
	hubSection       int // 0=Requests & collections, 1=Traffic inspector
	hubTab           int // 0=All, 1=Projects (.http), 2=OpenAPI, 3=Collections
	hubSearch        string
	trafficTapActive bool

	// Active workspace source.
	activeSourceID   string
	activeSourceKind apiSourceKind
	activeSourceName string
	activeFilePath   string
	activeProjectDir string
	activeColID      string
	activeHTTPFile   apiclient.HTTPFile
	activeRequests   []apiclient.Request
	sourceLoadErr    string

	// Popovers & menus in workspace.
	sourcePickerOpen *ui.Signal[bool]
	envPickerOpen    *ui.Signal[bool]
	reqPickerOpen    *ui.Signal[bool]
	moreMenuOpen     *ui.Signal[bool]
	saveColOpen      *ui.Signal[bool]

	// Open request tabs.
	tabs        []*apiOpenTab
	activeTabID string
	nextTabSeq  int

	// Session state.
	prodUnlocked bool
	sessionVars  map[string]map[string]string // envID -> varName -> value
	history      []apiclient.HistoryEntry

	// Modals.
	envDlg       apiEnvDlgState
	importDlg    apiImportDlgState
	newColDlg    apiNewColDlgState
	deleteColDlg apiDeleteColDlgState
	extractDlg   apiExtractDlgState
	prodConfirm  apiProdConfirmState

	// Live HTTP & Webhook Inspector state.
	inspector apiInspectorState
}

func (a *App) ensureAPIEnvironments() []store.APIEnvironment {
	if len(a.APIEnvironments) == 0 {
		a.APIEnvironments = apiclient.DefaultEnvironments()
	}
	return a.APIEnvironments
}

func (a *App) activeAPIEnv() store.APIEnvironment {
	envs := a.ensureAPIEnvironments()
	return apiclient.FindEnvironment(envs, a.APIActiveEnvID)
}

func (a *App) apiLocalAutoVars() map[string]string {
	var localDomainURL string
	var devPorts []int
	var kubePorts []int

	projectDir := a.apiState.activeProjectDir
	if projectDir == "" && len(a.Projects) > 0 {
		projectDir = a.Projects[0].Dir
	}

	// Local domain URL for the active project if enabled.
	for _, r := range a.LocalDomainRoutes {
		if !r.Enabled {
			continue
		}
		if projectDir == "" || store.PathKey(r.ProjectPath) == store.PathKey(projectDir) {
			localDomainURL = a.localDomainDisplayURL(r)
			if localDomainURL != "" {
				break
			}
		}
	}

	// Detected dev ports for the active project (or first active dev server) and K8s port-forwards.
	for _, fwd := range a.activeForwards() {
		if fwd.target.Local > 0 {
			kubePorts = append(kubePorts, fwd.target.Local)
		}
	}
	for _, row := range a.portRows() {
		p, err := strconv.Atoi(row.Port)
		if err != nil || p <= 0 {
			continue
		}
		if projectDir != "" && row.Project != "" && store.PathKey(row.Project) == store.PathKey(projectDir) {
			devPorts = append(devPorts, p)
		}
	}
	if len(devPorts) == 0 {
		for _, row := range a.portRows() {
			p, err := strconv.Atoi(row.Port)
			if err != nil || p <= 0 {
				continue
			}
			if row.Project != "" {
				devPorts = append(devPorts, p)
				break
			}
		}
	}

	return apiclient.BuildLocalAutoVars(localDomainURL, devPorts, kubePorts)
}

func (a *App) localDomainDisplayURL(r store.LocalDomainRoute) string {
	slug := localproxy.Slugify(r.Slug)
	if slug == "" {
		return ""
	}
	zone := localproxy.NormalizeZone(a.LocalDomainZone)
	host := slug + "." + zone
	st := a.LocalProxyStatus
	if st.DisplayStandard || st.HTTPSPort == 443 || st.HTTPSPort == 0 {
		if st.HTTPSPort > 0 || a.LocalCATrust.Trusted {
			return "https://" + host
		}
		if st.HTTPPort > 0 && st.HTTPPort != 80 {
			return fmt.Sprintf("http://%s:%d", host, st.HTTPPort)
		}
		return "http://" + host
	}
	return fmt.Sprintf("https://%s:%d", host, st.HTTPSPort)
}

func (a *App) apiSources() []apiSourceItem {
	var out []apiSourceItem
	for _, pr := range a.Projects {
		projName := filepath.Base(pr.Dir)
		for _, rel := range pr.HTTPFiles {
			full := filepath.Join(pr.Dir, filepath.FromSlash(rel))
			out = append(out, apiSourceItem{
				id:         "http:" + full,
				kind:       apiSourceHTTPFile,
				name:       projName + " · " + filepath.Base(rel),
				subtitle:   tilde(full, a.Home),
				projectDir: pr.Dir,
				filePath:   full,
				envID:      "local",
			})
		}
		for _, rel := range pr.OpenAPIFiles {
			full := filepath.Join(pr.Dir, filepath.FromSlash(rel))
			out = append(out, apiSourceItem{
				id:         "openapi:" + full,
				kind:       apiSourceOpenAPI,
				name:       projName + " · " + filepath.Base(rel),
				subtitle:   tilde(full, a.Home),
				projectDir: pr.Dir,
				filePath:   full,
				envID:      "local",
			})
		}
	}
	for _, col := range a.APICollections {
		envID := col.EnvID
		if envID == "" {
			envID = "local"
		}
		out = append(out, apiSourceItem{
			id:           "col:" + col.ID,
			kind:         apiSourceCollection,
			name:         col.Name,
			subtitle:     col.Description,
			collectionID: col.ID,
			envID:        envID,
			requestCount: len(col.Requests),
		})
	}
	return out
}

func (a *App) activeAPITab() *apiOpenTab {
	s := &a.apiState
	for _, tab := range s.tabs {
		if tab.id == s.activeTabID {
			return tab
		}
	}
	if len(s.tabs) > 0 {
		s.activeTabID = s.tabs[0].id
		return s.tabs[0]
	}
	return nil
}

func (a *App) openAPISource(item apiSourceItem) {
	s := &a.apiState
	s.activeSourceID = item.id
	s.activeSourceKind = item.kind
	s.activeSourceName = item.name
	s.activeFilePath = item.filePath
	s.activeProjectDir = item.projectDir
	s.activeColID = item.collectionID
	s.sourceLoadErr = ""
	s.activeRequests = nil
	s.activeHTTPFile = apiclient.HTTPFile{}

	if item.envID != "" && a.APIActiveEnvID == "" {
		a.APIActiveEnvID = item.envID
	}

	switch item.kind {
	case apiSourceCollection:
		for _, col := range a.APICollections {
			if col.ID == item.collectionID {
				for _, sr := range col.Requests {
					s.activeRequests = append(s.activeRequests, apiclient.FromSaved(sr))
				}
				break
			}
		}
		if len(s.activeRequests) > 0 {
			a.openAPIRequestTab(s.activeRequests[0], item.id)
		} else {
			a.openBlankAPITab()
		}
	case apiSourceHTTPFile:
		if a.ReadAPIFile != nil {
			raw, err := a.ReadAPIFile(item.filePath)
			if err != nil {
				s.sourceLoadErr = err.Error()
			} else {
				parsed := apiclient.ParseHTTPFile(string(raw))
				parsed.Path = item.filePath
				s.activeHTTPFile = parsed
				s.activeRequests = parsed.Requests
			}
		}
		if len(s.activeRequests) > 0 {
			a.openAPIRequestTab(s.activeRequests[0], item.id)
		} else {
			a.openBlankAPITab()
		}
	case apiSourceOpenAPI:
		if a.ReadAPIFile != nil {
			raw, err := a.ReadAPIFile(item.filePath)
			if err != nil {
				s.sourceLoadErr = err.Error()
			} else {
				col, ierr := apiclient.ImportOpenAPI(raw)
				if ierr != nil {
					s.sourceLoadErr = ierr.Error()
				} else {
					for _, sr := range col.Requests {
						s.activeRequests = append(s.activeRequests, apiclient.FromSaved(sr))
					}
				}
			}
		}
		if len(s.activeRequests) > 0 {
			a.openAPIRequestTab(s.activeRequests[0], item.id)
		} else {
			a.openBlankAPITab()
		}
	}

	a.NotifyAPI()
	a.router.Push(apiWorkspacePage)
}

func (a *App) openAPIRequestTab(req apiclient.Request, sourceID string) *apiOpenTab {
	s := &a.apiState
	// Reuse open tab for the same source + request ID when available.
	if req.ID != "" {
		for _, tab := range s.tabs {
			if tab.sourceID == sourceID && tab.requestID == req.ID {
				s.activeTabID = tab.id
				a.NotifyAPI()
				return tab
			}
		}
	}
	s.nextTabSeq++
	tab := &apiOpenTab{
		id:          fmt.Sprintf("api-tab-%d", s.nextTabSeq),
		sourceID:    sourceID,
		requestID:   req.ID,
		req:         req,
		diffBaseIdx: -1,
	}
	tab.syncDraftFromRequest()
	s.tabs = append(s.tabs, tab)
	s.activeTabID = tab.id
	a.NotifyAPI()
	return tab
}

func (a *App) openBlankAPITab() *apiOpenTab {
	s := &a.apiState
	s.nextTabSeq++
	req := apiclient.Request{
		ID:       fmt.Sprintf("new-%d", s.nextTabSeq),
		Name:     "/",
		Protocol: apiclient.ProtocolHTTP,
		Method:   http.MethodGet,
		URL:      "{{baseUrl}}/",
		BodyType: apiclient.BodyNone,
	}
	tab := &apiOpenTab{
		id:          fmt.Sprintf("api-tab-%d", s.nextTabSeq),
		sourceID:    s.activeSourceID,
		requestID:   req.ID,
		req:         req,
		diffBaseIdx: -1,
	}
	tab.syncDraftFromRequest()
	s.tabs = append(s.tabs, tab)
	s.activeTabID = tab.id
	a.NotifyAPI()
	return tab
}

func (a *App) closeAPITab(tabID string) {
	s := &a.apiState
	if a.CancelAPIRequest != nil {
		a.CancelAPIRequest(tabID)
	}
	if a.CloseAPIWebSocket != nil {
		a.CloseAPIWebSocket(tabID)
	}
	idx := -1
	for i, tab := range s.tabs {
		if tab.id == tabID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	s.tabs = slices.Delete(s.tabs, idx, idx+1)
	if s.activeTabID == tabID {
		if len(s.tabs) == 0 {
			s.activeTabID = ""
		} else if idx >= len(s.tabs) {
			s.activeTabID = s.tabs[len(s.tabs)-1].id
		} else {
			s.activeTabID = s.tabs[idx].id
		}
	}
	a.NotifyAPI()
}

func (a *App) openTrafficRecordInAPI(rec localproxy.TrafficRecord) {
	headers := make([]store.APIKeyValue, 0, len(rec.RequestHeaders))
	for k, vals := range rec.RequestHeaders {
		if strings.EqualFold(k, "Content-Length") || strings.EqualFold(k, "Host") {
			continue
		}
		val := strings.Join(vals, ", ")
		if localproxy.IsSensitiveHeader(k) {
			val = "{{" + strings.ToLower(strings.ReplaceAll(k, "-", "_")) + "}}"
		}
		headers = append(headers, store.APIKeyValue{Key: k, Value: val, Enabled: true})
	}
	req := apiclient.Request{
		ID:       "insp-" + rec.ID,
		Name:     rec.Method + " " + rec.Path,
		Protocol: apiclient.ProtocolHTTP,
		Method:   rec.Method,
		URL:      rec.URL(),
		Headers:  headers,
		Body:     string(rec.RequestBody),
	}
	if len(rec.RequestBody) > 0 {
		if _, ok := apiclient.PrettyJSON(rec.RequestBody); ok {
			req.BodyType = apiclient.BodyJSON
		} else {
			req.BodyType = apiclient.BodyText
		}
	} else {
		req.BodyType = apiclient.BodyNone
	}
	a.openAPIRequestTab(req, "inspector")
	a.router.Push(apiWorkspacePage)
}

func (a *App) apiResolvedVarsForEnv(env store.APIEnvironment) (map[string]string, []string) {
	fileVars := a.apiState.activeHTTPFile.VarMap()
	autoVars := a.apiLocalAutoVars()
	sessionVars := a.apiState.sessionVars[env.ID]

	resolved := make(map[string]string, len(fileVars)+len(env.Variables)+len(autoVars)+len(sessionVars))
	maps.Copy(resolved, fileVars)
	var secretValues []string
	for _, v := range env.Variables {
		name := strings.TrimSpace(v.Name)
		if name == "" {
			continue
		}
		if v.Secret {
			if a.GetAPISecret != nil {
				if val, ok := a.GetAPISecret(env.ID, name, v.Remember); ok && val != "" {
					resolved[name] = val
					secretValues = append(secretValues, val)
				}
			}
			continue
		}
		resolved[name] = v.Value
	}
	if env.AutoLocal {
		for k, v := range autoVars {
			if v != "" {
				resolved[k] = v
			}
		}
	}
	maps.Copy(resolved, sessionVars)
	return resolved, secretValues
}

func apiMethodBadgeColors(method string) (bg, fg style.Color) {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodGet:
		return pal.SuccessSoft, pal.SuccessText
	case http.MethodPost:
		return pal.AccentSoft, pal.AccentInk
	case http.MethodPut, http.MethodPatch:
		return pal.WarningSoft, pal.WarningText
	case http.MethodDelete:
		return pal.DangerSoft, pal.DangerText
	case "WS":
		return pal.InfoSoft, pal.InfoText
	case "SSE":
		return pal.WarningSoft, pal.WarningText
	default:
		return pal.Muted, style.Palette.TextMuted
	}
}

func apiStatusColors(code int) (bg, fg style.Color) {
	switch {
	case code >= 200 && code < 300:
		return pal.SuccessSoft, pal.SuccessText
	case code >= 300 && code < 400:
		return pal.InfoSoft, pal.InfoText
	case code >= 400 && code < 500:
		return pal.WarningSoft, pal.WarningText
	case code >= 500:
		return pal.DangerSoft, pal.DangerText
	default:
		return pal.Muted, style.Palette.TextMuted
	}
}

func apiEnvColors(kind string) (bg, fg style.Color) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case store.APIEnvProd:
		return pal.DangerSoft, pal.DangerText
	case store.APIEnvStaging:
		return pal.InfoSoft, pal.InfoText
	default:
		return pal.SuccessSoft, pal.SuccessText
	}
}
