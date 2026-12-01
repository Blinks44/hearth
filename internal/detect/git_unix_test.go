//go:build !windows

package detect

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// sshBlob is a public key's blob: its fields as SSH strings.
func sshBlob(fields ...[]byte) []byte {
	var out []byte
	for _, f := range fields {
		out = binary.BigEndian.AppendUint32(out, uint32(len(f)))
		out = append(out, f...)
	}
	return out
}

// Git's settings come only from the ones shown, never a token in a URL;
// helpers from every level; gh's hosts without their tokens; SSH keys by
// their public halves, with the hosts the config gives them to and
// whether the agent holds them.
func TestGit(t *testing.T) {
	dir := root(t)
	bin := filepath.Join(dir, "bin")
	git := fakeExe(t, filepath.Join(bin, "git"))
	gh := fakeExe(t, filepath.Join(bin, "gh"))
	ed := sshBlob([]byte("ssh-ed25519"), make([]byte, 32))
	modulus := append([]byte{0}, make([]byte, 256)...)
	modulus[1] = 0x80 // 2048 bits
	rsa := sshBlob([]byte("ssh-rsa"), []byte{1, 0, 1}, modulus)
	ssh := filepath.Join(dir, ".ssh")
	writeFile(t, filepath.Join(ssh, "id_ed25519.pub"), "ssh-ed25519 "+base64.StdEncoding.EncodeToString(ed)+" ann@laptop\n")
	writeFile(t, filepath.Join(ssh, "id_rsa.pub"), "ssh-rsa "+base64.StdEncoding.EncodeToString(rsa)+"\n")
	writeFile(t, filepath.Join(ssh, "id_ed25519"), "PRIVATE, NEVER READ")
	writeFile(t, filepath.Join(ssh, "config"), "Host github.com gitlab.com\n  IdentityFile ~/.ssh/id_ed25519\nHost *\n  IdentityFile ~/.ssh/id_rsa\n")
	writeFile(t, filepath.Join(dir, ".gitconfig"), "")
	writeFile(t, filepath.Join(dir, ".config", "gh", "hosts.yml"), "github.com:\n    user: ann\n    oauth_token: gho_secret\n    git_protocol: ssh\n")
	sum := sha256.Sum256(ed)
	r := &run.Fake{}
	r.Stdout("git version 2.47.1\n", git, "--version")
	r.Stdout("user.name=Ann\nuser.email=ann@example.com\nurl.https://tok@github.com/.insteadof=https://github.com/\nhttp.extraheader=AUTHORIZATION: bearer x\ncore.editor=vim\ncore.editor=code --wait\n", git, "config", "--global", "--list")
	r.Stdout("osxkeychain\n\n/usr/local/bin/git-credential-manager --flag\n", git, "config", "--get-all", "credential.helper")
	r.Stdout("gh version 2.63.2 (2024-12-05)\nhttps://github.com/cli/cli/releases/tag/v2.63.2\n", gh, "--version")
	r.Stdout("256 SHA256:"+base64.RawStdEncoding.EncodeToString(sum[:])+" ann@laptop (ED25519)\n", "ssh-add", "-l")
	env := sysenv.Env{"HOME=" + dir, "PATH=" + bin, "SSH_AUTH_SOCK=/tmp/agent"}
	st, err := Git(t.Context(), r, env, sysenv.Env{"PATH=" + bin})
	if err != nil {
		t.Fatal(err)
	}
	if ins := copiesIn(st.Installations, dir); len(ins) != 1 || ins[0].Version != "2.47.1" {
		t.Fatalf("copies: %+v", st.Installations)
	}
	want := &inventory.GitState{
		ConfigFile:    filepath.Join(dir, ".gitconfig"),
		SSHConfigFile: filepath.Join(ssh, "config"),
		Config:        []inventory.Setting{{Name: "user.name", Value: "Ann"}, {Name: "user.email", Value: "ann@example.com"}, {Name: "core.editor", Value: "code --wait"}},
		// The empty value resets the list, as git does.
		Helpers: []string{"manager"},
		GitHub:  &inventory.GitHubCLI{Path: gh, Version: "2.63.2", Hosts: []inventory.GitHubHost{{Host: "github.com", User: "ann"}}},
		Hosts: []inventory.SSHHost{
			{Alias: "github.com", IdentityFile: filepath.Join(ssh, "id_ed25519")},
			{Alias: "gitlab.com", IdentityFile: filepath.Join(ssh, "id_ed25519")},
		},
		Keys: []inventory.SSHKey{
			{Name: "id_ed25519", Type: "ED25519", Hosts: []string{"github.com", "gitlab.com"}, InAgent: true, PublicKey: "ssh-ed25519 " + base64.StdEncoding.EncodeToString(ed) + " ann@laptop"},
			{Name: "id_rsa", Type: "RSA", Bits: 2048, PublicKey: "ssh-rsa " + base64.StdEncoding.EncodeToString(rsa)},
		},
	}
	if !reflect.DeepEqual(st.Git, want) {
		t.Fatalf("got  %+v\nwant %+v", st.Git, want)
	}
}

func TestGitStubOnMacOnly(t *testing.T) {
	if gitStub("/opt/homebrew/bin/git") {
		t.Error("brew's git is a stub")
	}
}

func TestGitMissingConfigs(t *testing.T) {
	dir := root(t)
	bin := filepath.Join(dir, "bin")
	git := fakeExe(t, filepath.Join(bin, "git"))
	r := &run.Fake{}
	r.Stdout("git version 2.47.1\n", git, "--version")
	env := sysenv.Env{"HOME=" + dir, "PATH=" + bin}
	st, err := Git(t.Context(), r, env, env)
	if err != nil {
		t.Fatal(err)
	}
	if st.Git == nil || !st.Git.ConfigMissing || !st.Git.SSHConfigMissing {
		t.Fatalf("expected ConfigMissing and SSHConfigMissing, got %+v", st.Git)
	}
}

func TestParseSSHConfigInclude(t *testing.T) {
	dir := root(t)
	ssh := filepath.Join(dir, ".ssh")
	writeFile(t, filepath.Join(ssh, "config.d", "work.conf"), "Host work-git\n  HostName gitlab.company.internal\n  User git\n  Port 2222\n  IdentityFile ~/.ssh/id_work\n  IdentitiesOnly yes\n")
	writeFile(t, filepath.Join(ssh, "config"), "Include config.d/*.conf\n\nHost github.com\n  HostName github.com\n  User git\n  IdentityFile ~/.ssh/id_ed25519\n\nHost *\n  AddKeysToAgent yes\n")

	hosts, keyHosts := parseSSHConfig(filepath.Join(ssh, "config"), dir)
	want := []inventory.SSHHost{
		{Alias: "github.com", HostName: "github.com", User: "git", IdentityFile: filepath.Join(ssh, "id_ed25519")},
		{Alias: "work-git", HostName: "gitlab.company.internal", User: "git", Port: "2222", IdentityFile: filepath.Join(ssh, "id_work"), IdentitiesOnly: true},
	}
	if !reflect.DeepEqual(hosts, want) {
		t.Fatalf("hosts = %+v\nwant  = %+v", hosts, want)
	}
	if got := keyHosts[filepath.Join(ssh, "id_work")]; !reflect.DeepEqual(got, []string{"work-git"}) {
		t.Fatalf("keyHosts[id_work] = %v, want [work-git]", got)
	}
}

func TestParseSSHConfigBOMAndCRLF(t *testing.T) {
	dir := root(t)
	ssh := filepath.Join(dir, ".ssh")
	writeFile(t, filepath.Join(ssh, "config"), "\xEF\xBB\xBFHost github-work\r\n  HostName github.com\r\n  User git\r\n  IdentityFile ~/.ssh/id_ed25519\r\n\r\nHost staging-box\r\n  HostName 127.0.0.1\r\n  Port 2222\r\n  User deploy\r\n")

	hosts, _ := parseSSHConfig(filepath.Join(ssh, "config"), dir)
	want := []inventory.SSHHost{
		{Alias: "github-work", HostName: "github.com", User: "git", IdentityFile: filepath.Join(ssh, "id_ed25519")},
		{Alias: "staging-box", HostName: "127.0.0.1", User: "deploy", Port: "2222"},
	}
	if !reflect.DeepEqual(hosts, want) {
		t.Fatalf("hosts = %+v\nwant  = %+v", hosts, want)
	}
}

func TestCheckSSHHost(t *testing.T) {
	cases := []struct {
		name     string
		alias    string
		res      run.Result
		wantOK   bool
		wantUser string
		wantErr  string
	}{
		{
			name:     "github auth success with exit 1",
			alias:    "github.com",
			res:      run.Result{ExitCode: 1, Stderr: []byte("Hi devuser! You've successfully authenticated, but GitHub does not provide shell access.\n")},
			wantOK:   true,
			wantUser: "devuser",
		},
		{
			name:     "gitlab auth success",
			alias:    "gitlab.com",
			res:      run.Result{ExitCode: 0, Stdout: []byte("Welcome to GitLab, @devuser!\n")},
			wantOK:   true,
			wantUser: "devuser",
		},
		{
			name:    "permission denied",
			alias:   "work-git",
			res:     run.Result{ExitCode: 255, Stderr: []byte("git@work: Permission denied (publickey).\n")},
			wantOK:  false,
			wantErr: "git@work: Permission denied (publickey).",
		},
		{
			name:    "rejects flag injection",
			alias:   "-oProxyCommand=evil",
			wantOK:  false,
			wantErr: "invalid SSH host alias",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &run.Fake{}
			if tc.alias != "" && tc.alias[0] != '-' {
				r.Set(tc.res, nil, "ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "--", tc.alias)
			}
			got := CheckSSHHost(t.Context(), r, tc.alias, nil)
			if got.OK != tc.wantOK || got.User != tc.wantUser || got.Err != tc.wantErr {
				t.Fatalf("got %+v, want ok=%v user=%q err=%q", got, tc.wantOK, tc.wantUser, tc.wantErr)
			}
		})
	}
}
