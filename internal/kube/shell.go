package kube

import "cmp"

// Shell identifies the container the user selected in the cluster view.
type Shell struct {
	Kubectl, Context, Namespace, Pod, Container string
	// Shell is the shell executable inside the container ("sh", "bash", "zsh").
	// Defaults to "sh" when empty.
	Shell string
}

// Args returns the interactive kubectl command for that container.
func (s Shell) Args() []string {
	sh := cmp.Or(s.Shell, "sh")
	return []string{s.Kubectl, "--context=" + s.Context, "-n", s.Namespace, "exec", "-it", s.Pod, "-c", s.Container, "--", sh}
}
