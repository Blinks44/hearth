//go:build darwin

package projects

// protectedHomeFolders are macOS user folders guarded by TCC privacy prompts.
// Automatic home walks skip them unless the user explicitly opts in.
var protectedHomeFolders = []string{"Desktop", "Documents", "Downloads"}
