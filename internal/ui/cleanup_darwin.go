//go:build darwin

package ui

// cleanupHasProtectedFolders reports whether the current OS guards user folders
// (Desktop, Documents, Downloads) behind TCC privacy prompts.
var cleanupHasProtectedFolders = true
