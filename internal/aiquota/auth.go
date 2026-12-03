package aiquota

// AuthAction describes how a user can sign in or re-authenticate a provider.
// Either Argv (an interactive CLI command to run in the user's terminal) or
// URL (a browser sign-in/dashboard link) is populated, or neither when no
// direct sign-in action is known.
type AuthAction struct {
	Argv []string
	URL  string
}

// ProviderAuthAction returns the sign-in command or URL for id, if known.
func ProviderAuthAction(id ProviderID) AuthAction {
	switch id {
	case ProviderClaude:
		return AuthAction{Argv: []string{"claude", "login"}}
	case ProviderCodex:
		return AuthAction{Argv: []string{"codex", "login"}}
	case ProviderAntigravity:
		return AuthAction{Argv: []string{"agy", "auth", "login"}}
	case ProviderGemini:
		return AuthAction{Argv: []string{"gemini"}}
	case ProviderCopilot:
		return AuthAction{Argv: []string{"gh", "auth", "login"}}
	case ProviderOpenCode:
		return AuthAction{Argv: []string{"opencode", "auth", "login"}}
	case ProviderKimi:
		return AuthAction{Argv: []string{"kimi", "login"}}
	case ProviderGrok:
		return AuthAction{Argv: []string{"grok", "login"}}
	case ProviderAmp:
		return AuthAction{Argv: []string{"amp", "login"}}
	case ProviderHuggingFace:
		return AuthAction{Argv: []string{"hf", "auth", "login"}}
	case ProviderCursor:
		return AuthAction{URL: "https://cursor.com/dashboard"}
	case ProviderWindsurf:
		return AuthAction{URL: "https://windsurf.com"}
	case ProviderKiro:
		return AuthAction{URL: "https://kiro.dev"}
	case ProviderJetBrains:
		return AuthAction{URL: "https://account.jetbrains.com"}
	case ProviderCodeRabbit:
		return AuthAction{URL: "https://app.coderabbit.ai"}
	}
	return AuthAction{}
}
