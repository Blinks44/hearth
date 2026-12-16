package ui

import (
	"cmp"
	"strings"
	"unicode"

	"github.com/Blinks44/hearth/locales"
)

// page is a section of the app: its path in the router, the icon the
// sidebar shows, and the title and subtitle of its header. They are
// functions, which say them in the language the app shows as it changes.
type page struct {
	path, icon      string // icon: "lucide/<name>" or "brand/<slug>"
	title, subtitle func() string
}

// byTitle orders x and y by their titles as the language shown sorts
// words, Russian's before Latin ones in Russian, regardless of case: the
// sidebar's languages, the tools, servers and skills in their lists.
func (a *App) byTitle(x, y string) int {
	return compareTitles(a.Locale, x, y)
}

func compareTitles(locale, x, y string) int {
	if locale == "ru" || strings.HasPrefix(locale, "ru-") {
		if c := cmp.Compare(latin(x), latin(y)); c != 0 {
			return c
		}
	}
	if c := cmp.Compare(foldTitle(x), foldTitle(y)); c != 0 {
		return c
	}
	if c := cmp.Compare(strings.ToLower(x), strings.ToLower(y)); c != 0 {
		return c
	}
	return cmp.Compare(x, y)
}

// foldTitle normalizes case and common Latin/Cyrillic diacritics for
// sorting without pulling golang.org/x/text/collate's CLDR tables (~1.8 MB).
func foldTitle(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = unicode.ToLower(r)
		switch r {
		case 'ё':
			b.WriteRune('е')
		case 'ß':
			b.WriteString("ss")
		case 'æ':
			b.WriteString("ae")
		case 'œ':
			b.WriteString("oe")
		case 'á', 'à', 'â', 'ä', 'ã', 'å':
			b.WriteRune('a')
		case 'ç':
			b.WriteRune('c')
		case 'é', 'è', 'ê', 'ë':
			b.WriteRune('e')
		case 'í', 'ì', 'î', 'ï':
			b.WriteRune('i')
		case 'ñ':
			b.WriteRune('n')
		case 'ó', 'ò', 'ô', 'ö', 'õ', 'ø':
			b.WriteRune('o')
		case 'ú', 'ù', 'û', 'ü':
			b.WriteRune('u')
		case 'ý', 'ÿ':
			b.WriteRune('y')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// latin is 1 for a title whose first letter is not Cyrillic, 0 for one
// whose is: Cyrillic titles appear before Latin ones in Russian.
func latin(s string) int {
	for _, r := range s {
		if unicode.IsLetter(r) {
			if unicode.Is(unicode.Cyrillic, r) {
				return 0
			}
			return 1
		}
	}
	return 1
}

// name is a title that stays the same in every language, as a product's.
func name(s string) func() string { return func() string { return s } }

// language is a page under locales.SectionLanguages, named by its ID in
// Languages.
type language struct {
	id string
	page
}

// pathPage is the PATH's page, where its issues live.
const pathPage = "/system/path"

var (
	overview     = page{"/overview", "lucide/layout-dashboard", locales.OverviewTitle, locales.OverviewSubtitle}
	installNav   = page{setupPage, "lucide/download", locales.InstallTitle, locales.InstallSubtitle}
	problemsNav  = page{problemsPage, "lucide/triangle-alert", locales.ProblemsTitle, locales.ProblemsSubtitle}
	updatesNav   = page{updatesPage, "lucide/circle-arrow-up", locales.UpdatesTitle, locales.UpdatesSubtitle}
	projectsPage = page{"/projects", "lucide/folder-git-2", locales.ProjectsTitle, locales.ProjectsSubtitle}
	cleanupNav   = page{cleanupPage, "lucide/brush-cleaning", locales.CleanupTitle, locales.CleanupSubtitle}
	settings     = page{"/settings", "lucide/settings", locales.SettingsTitle, name("Hearth")}

	languages = []language{
		{"node", page{"/tools/node", "brand/nodedotjs", name("Node.js"), locales.SectionLanguagesJavaScript}},
		{"bun", page{"/tools/bun", "brand/bun", name("Bun"), locales.SectionLanguagesJavaScript}},
		{"python", page{"/tools/python", "brand/python", name("Python"), locales.SectionLanguages}},
		{"php", page{"/tools/php", "brand/php", name("PHP"), locales.SectionLanguages}},
		{"cpp", page{cppPage, "brand/cplusplus", name("C/C++"), locales.SectionLanguagesCpp}},
		{"rust", page{"/tools/rust", "brand/rust", name("Rust"), locales.SectionLanguages}},
		{"go", page{"/tools/go", "brand/go", name("Go"), locales.SectionLanguages}},
		{"java", page{"/tools/java", "brand/openjdk", name("Java"), locales.SectionLanguages}},
		{"ruby", page{"/tools/ruby", "brand/ruby", name("Ruby"), locales.SectionLanguages}},
		{"dotnet", page{"/tools/dotnet", "brand/dotnet", name(".NET"), locales.SectionLanguages}},
	}

	// sections are the sidebar's titled collapsible groups under the top
	// triage block (Overview, Projects, Needs attention, Updates), ordered by
	// daily workflow frequency: Infrastructure, AI, System, and Tools
	// (followed by detected Languages & runtimes).
	sections = []struct {
		id    string
		title func() string
		pages []page
	}{
		{"infra", locales.SectionInfrastructure, []page{
			{"/tools/docker", "brand/docker", name("Docker"), locales.SectionToolsContainers},
			{kubePage, "brand/kubernetes", name("Kubernetes"), locales.KubeSubtitle},
			{"/tools/databases", "lucide/database", locales.DatabasesTitle, locales.SectionInfrastructure},
			{portsPage, "lucide/ethernet-port", locales.ServicesPortsTitle, locales.ServicesPortsSubtitle},
			{apiPage, "lucide/globe", locales.ApiTitle, locales.ApiSubtitle},
			{serversPage, "lucide/server", locales.ServersTitle, locales.ServersSubtitle},
		}},
		{"ai", locales.SectionAI, []page{
			{"/ai/agents", "lucide/bot", locales.AgentsTitle, locales.AiAgentsText},
			{"/ai/skills", "lucide/puzzle", locales.SkillsTitle, locales.SkillsText},
			{"/ai/mcp", "lucide/plug", name("MCP"), locales.McpText},
			{instructionsPage, "lucide/file-text", locales.InstructionsTitle, locales.InstructionsSubtitle},
			{quotasPage, "lucide/gauge", locales.QuotasTitle, locales.QuotasSubtitle},
			{usagePage, "lucide/chart-column", locales.UsageTitle, locales.UsageSubtitle},
			{modelsPage, "lucide/brain", locales.ModelsTitle, locales.ModelsSubtitle},
		}},
		{"system", locales.SectionSystem, []page{
			{resourcesPage, "lucide/activity", locales.ResourcesTitle, locales.ResourcesSubtitle},
			cleanupNav,
			{pathPage, "lucide/terminal", locales.PathTitle, locales.SectionSystem},
			{"/system/packages", "lucide/package", locales.PackageManagersTitle, locales.SectionSystem},
		}},
		{"tools", locales.SectionTools, []page{
			installNav,
			{gitPage, "brand/git", name("Git"), locales.SectionToolsVcs},
			{editorsPage, "lucide/code-xml", locales.EditorsTitle, locales.SectionToolsEditors},
			{cliPage, "lucide/square-terminal", locales.CliTitle, locales.SectionToolsCli},
			{"/tools/jspm", "brand/pnpm", name("npm · pnpm · Yarn"), locales.SectionToolsJavaScript},
			{mobilePage, "lucide/smartphone", locales.MobileTitle, locales.SectionToolsMobile},
		}},
	}
)

// pages lists every page, for the router.
func pages() []page {
	all := []page{overview, projectsPage, problemsNav, updatesNav}
	for _, s := range sections {
		all = append(all, s.pages...)
	}
	for _, l := range languages {
		all = append(all, l.page)
	}
	return append(all, settings)
}

// within reports whether path is the page at base or one under it, so
// that /projects/x keeps Projects chosen in the sidebar.
func within(path, base string) bool {
	return path == base || strings.HasPrefix(path, base+"/")
}
