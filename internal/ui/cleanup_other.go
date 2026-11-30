//go:build !darwin

package ui

// cleanupHasProtectedFolders reports whether the current OS guards user folders
// behind TCC privacy prompts.
var cleanupHasProtectedFolders = false
