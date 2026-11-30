//go:build !darwin

package projects

// protectedHomeFolders is empty on platforms without TCC folder prompts.
var protectedHomeFolders []string
