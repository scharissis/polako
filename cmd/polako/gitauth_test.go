package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeGitCredentialEnv makes the fake CLI answer git's credential helper
// call, `<gh> auth git-credential get`, with fakeGitCredentialPassword.
const fakeGitCredentialEnv = "POLAKO_FAKE_GIT_CREDENTIAL"

const fakeGitCredentialPassword = "token-from-fake-gh"

// fakeGitCredential is gh's helper half of git's credential protocol: read
// the request, answer a get, ignore store and erase.
func fakeGitCredential(args []string) int {
	if len(args) == 0 || args[0] != "get" {
		return 0
	}
	var host string
	b, _ := readAllStdin()
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "host="); ok {
			host = v
		}
	}
	fmt.Printf("protocol=https\nhost=%s\nusername=x-access-token\npassword=%s\n", host, fakeGitCredentialPassword)
	return 0
}

func readAllStdin() ([]byte, error) {
	var out []byte
	buf := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			return out, nil
		}
	}
}

// tokenReply is a canned `gh api -i repos/{owner}/{repo}` answer: the status
// line and scopes header gh prints, then the body. An empty scopes means no
// X-OAuth-Scopes header at all, as a fine-grained token gets.
func tokenReply(t *testing.T, scopes string, push bool) map[string]string {
	t.Helper()
	header := "HTTP/2.0 200 OK\nContent-Type: application/json; charset=utf-8\n"
	if scopes != "" {
		header += "X-Oauth-Scopes: " + scopes + "\n"
	}
	body := fmt.Sprintf(`{"full_name":"repo","permissions":{"admin":false,"push":%v,"pull":true}}`, push)
	path := filepath.Join(t.TempDir(), "token-reply")
	if err := os.WriteFile(path, []byte(header+"\n"+body+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{"api repos/{owner}/{repo} -i": path}
}

// lockedAgentCheckout is a checkout whose origin is an SSH remote behind an
// agent that refuses every signature, the way a locked 1Password does, and a
// gh whose address for the repository reaches the same commits. Under test
// that address is the bare repository's own path, so a fetch that takes it
// needs no network. calls is the file the fake ssh counts its calls in: it
// exists only if something reached for the key.
func lockedAgentCheckout(t *testing.T, mode, scopes string) (cfg config, work, checkout, calls string) {
	t.Helper()
	work, checkout = upstream(t)
	origin := gitAt(t, checkout, "config", "--get", "remote.origin.url")
	// gh's url has no .git; the address git is pointed at does.
	if err := os.Rename(filepath.FromSlash(origin), filepath.FromSlash(origin)+".git"); err != nil {
		t.Fatal(err)
	}
	gitAt(t, work, "remote", "set-url", "origin", origin+".git")
	// denyGitAuth's URL names "repo", so that is the repository gh resolves.
	cfg, _ = drainConfig(t, mode, &ghState{Repo: "repo", URL: origin, Canned: tokenReply(t, scopes, true)})
	cfg.dir, cfg.gitAuth = checkout, gitAuthAuto
	denyGitAuth(t, &cfg, checkout)
	calls = filepath.Join(t.TempDir(), "ssh-calls")
	setFakeEnv(&cfg, "GIT_SSH_VARIANT", "simple", "POLAKO_FAKE_SSH_COUNTER", calls, "POLAKO_FAKE_SSH_FAILS", "1000000")
	return cfg, work, checkout, calls
}

// The whole point (issue: an unattended shift stopped by a locked agent):
// with origin an SSH remote and the agent refusing, a shift whose gh token
// can push still fetches, and a run's own git pushes to the same HTTPS
// address — no ssh call at all.
func TestALockedAgentCannotStopAShiftThatSignsGitInWithGh(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, work, checkout, calls := lockedAgentCheckout(t, "gitorigin", "gist, read:org, repo, workflow")
	theirs := commit(t, work, "theirs")
	gitAt(t, work, "push", "origin", "main")

	if err := preflight(context.Background(), &cfg); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer cfg.queueLock.Close() // as run would
	if !cfg.signsGitInWithGh() {
		t.Fatalf("git still signs in with the SSH key, want gh's token:\n%s", buf)
	}
	if !strings.Contains(buf.String(), "gh's token, not your SSH key") {
		t.Errorf("the startup recap does not say how git signs in:\n%s", buf)
	}

	st := &issueState{}
	if err := syncDefaultBranch(context.Background(), cfg, st); err != nil {
		t.Fatalf("syncDefaultBranch: %v", err)
	}
	if st.fetchAuthFailed {
		t.Errorf("the fetch failed on auth, so the next pickup would be held:\n%s", buf)
	}
	if got := gitAt(t, checkout, "rev-parse", "HEAD"); got != theirs {
		t.Errorf("HEAD = %s, want %s: the fetch did not reach origin's commits", got, theirs)
	}

	if _, err := execClaude(context.Background(), cfg, "/implement-issue 7", "", "implement-issue", 0); err != nil {
		t.Fatalf("execClaude: %v", err)
	}
	target := gitAt(t, work, "config", "--get", "remote.origin.url")
	if want := "origin=" + target + " err=<nil>"; !strings.Contains(buf.String(), want) {
		t.Errorf("a run's own git would not push to %s:\n%s", target, buf)
	}
	if _, err := os.Stat(calls); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something still reached for the SSH key (stat %s: %v)", calls, err)
	}
	if got := gitAt(t, checkout, "config", "--get", "remote.origin.url"); got != "ssh://git@example.invalid/repo.git" {
		t.Errorf("origin's URL is now %q: the checkout's own config must not change", got)
	}
}

// The control for the test above: the same checkout with git left alone
// fails its fetch on auth, as #934's shift did, so the fixture really is a
// locked agent and not an origin that would have worked anyway.
func TestALockedAgentStopsAShiftThatKeepsTheSSHKey(t *testing.T) {
	t.Parallel()
	cfg, _, _, calls := lockedAgentCheckout(t, "stream", "repo, workflow")
	cfg.gitAuth = gitAuthSSH
	if err := preflight(context.Background(), &cfg); err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer cfg.queueLock.Close() // as run would
	st := &issueState{}
	if err := syncDefaultBranch(context.Background(), cfg, st); err != nil {
		t.Fatalf("syncDefaultBranch: %v", err)
	}
	if !st.fetchAuthFailed {
		t.Error("the fetch got through a locked agent, so the fixture proves nothing")
	}
	if _, err := os.Stat(calls); err != nil {
		t.Errorf("git never asked ssh: %v", err)
	}
}

// A token GitHub would refuse a workflow push from can't stand in for the
// key: git keeps it, and the warning names the one command that fixes that.
func TestATokenWithoutWorkflowKeepsTheSSHKey(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, _, _, _ := lockedAgentCheckout(t, "stream", "gist, read:org, repo")

	signGitInWithGh(context.Background(), &cfg, "https://github.com/repo", false)
	if cfg.signsGitInWithGh() {
		t.Fatal("git signs in with a token that can't push a workflow change")
	}
	for _, want := range []string{"Git keeps your SSH key", "lacks the workflow scope",
		"`gh auth refresh -h github.com -s workflow` adds it"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("warning is missing %q:\n%s", want, buf)
		}
	}
}

// -git-auth gh is the operator vouching for a token polako can't read, such
// as a fine-grained one: no scopes header, and it still takes. -git-auth ssh
// leaves git alone and asks gh nothing.
func TestGitAuthModes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode, scopes string
		signs        bool
		warning      string
	}{
		{gitAuthAuto, "", false, "doesn't list its scopes"},
		{gitAuthGh, "", true, ""},
		{gitAuthSSH, "repo, workflow", false, ""},
		{"", "repo, workflow", false, ""}, // a config built by hand
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, _, _, _ := lockedAgentCheckout(t, "stream", tc.scopes)
			cfg.gitAuth = tc.mode
			ghLog := filepath.Join(t.TempDir(), "gh.log")
			setFakeEnv(&cfg, fakeGhLogEnv, ghLog)

			signGitInWithGh(context.Background(), &cfg, "https://github.com/repo", false)
			if cfg.signsGitInWithGh() != tc.signs {
				t.Errorf("signsGitInWithGh = %v, want %v:\n%s", cfg.signsGitInWithGh(), tc.signs, buf)
			}
			if tc.warning != "" && !strings.Contains(buf.String(), tc.warning) {
				t.Errorf("warning is missing %q:\n%s", tc.warning, buf)
			}
			if tc.warning == "" && strings.Contains(buf.String(), "Git keeps") {
				t.Errorf("warned with nothing to warn about:\n%s", buf)
			}
			if b, _ := os.ReadFile(ghLog); tc.mode != gitAuthAuto && len(b) > 0 {
				t.Errorf("-git-auth %s asked gh: %s", tc.mode, b)
			}
		})
	}
}

// An HTTPS origin already signs in through the operator's own helper, and
// one that names another repository than gh's is a fork polako must not
// redirect: neither is touched, and only the second is worth a word.
func TestGitAuthLeavesOtherOriginsAlone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, url, warning string
	}{
		{"https", "https://github.com/repo.git", ""},
		// Not github.com: a rule in the machine's own git config could already
		// rewrite that host to HTTPS, and then there is nothing to do.
		{"fork", "git@example.invalid:someone/else.git", "names someone/else, but gh works on repo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			buf := captureLog(t)
			cfg, _, checkout, _ := lockedAgentCheckout(t, "stream", "repo, workflow")
			gitAt(t, checkout, "remote", "set-url", "origin", tc.url)

			signGitInWithGh(context.Background(), &cfg, "https://github.com/repo", false)
			if cfg.signsGitInWithGh() {
				t.Errorf("git signs in with gh's token for origin %s", tc.url)
			}
			if tc.warning == "" && buf.Len() > 0 {
				t.Errorf("said something about an origin that needs nothing:\n%s", buf)
			}
			if tc.warning != "" && !strings.Contains(buf.String(), tc.warning) {
				t.Errorf("warning is missing %q:\n%s", tc.warning, buf)
			}
		})
	}
}

// What git itself does with the entries, against a real git: gh is the only
// helper asked for the host (the operator's own is dropped), an operator
// rule turning pushes back to SSH loses, and entries the operator already
// exported keep their numbers.
func TestGitRouteEnvOnARealGit(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	gitAt(t, checkout, "remote", "set-url", "origin", "https://github.com/o/r")
	gitAt(t, checkout, "config", "url.git@github.com:.pushInsteadOf", "https://github.com/")
	gitAt(t, checkout, "config", "credential.helper", "!echo password=from-the-operators-helper; :")
	cfg := config{dir: checkout, ui: testUI(t), env: fakeEnv(fakeGitCredentialEnv, "1",
		"GIT_CONFIG_COUNT", "1", "GIT_CONFIG_KEY_0", "user.name", "GIT_CONFIG_VALUE_0", "Exported Earlier")}

	base, err := gitConfigCount(cfg)
	if err != nil || base != 1 {
		t.Fatalf("gitConfigCount = %d, %v; want 1", base, err)
	}
	const target = "https://github.com/o/r.git"
	cfg.gitEnv = gitRouteEnv(base, target, "!"+shellQuote(fakeCLI(t))+" auth git-credential",
		[]string{"https://github.com/o/r"}, nil)

	fetch, push, err := originURLs(context.Background(), cfg)
	if err != nil || !slices.Equal(fetch, []string{target}) || !slices.Equal(push, []string{target}) {
		t.Errorf("origin resolves to fetch %v, push %v (%v); want both %s", fetch, push, err, target)
	}
	if got, _ := git(context.Background(), cfg, "config", "user.name"); strings.TrimSpace(string(got)) != "Exported Earlier" {
		t.Errorf("user.name = %q: the operator's own GIT_CONFIG_0 was overwritten", got)
	}
	cmd := exec.Command("git", "credential", "fill")
	cmd.Dir, cmd.Env = checkout, childEnv(cfg.gitChildEnv())
	cmd.Stdin = strings.NewReader("protocol=https\nhost=github.com\n\n")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "password="+fakeGitCredentialPassword) {
		t.Errorf("git credential fill = %v:\n%s\nwant gh's helper's answer", err, out)
	}
	if strings.Contains(string(out), "from-the-operators-helper") {
		t.Errorf("the operator's own helper was still asked:\n%s", out)
	}
}

func TestGitRouteEnv(t *testing.T) {
	t.Parallel()
	got := gitRouteEnv(2, "https://ghe.example.com/o/r.git", "!gh auth git-credential",
		[]string{"git@ghe.example.com:o/r.git"}, []string{"ssh://git@ghe.example.com/o/r.git"})
	want := []string{
		"GIT_CONFIG_KEY_2=url.https://ghe.example.com/o/r.git.insteadOf", "GIT_CONFIG_VALUE_2=git@ghe.example.com:o/r.git",
		"GIT_CONFIG_KEY_3=url.https://ghe.example.com/o/r.git.pushInsteadOf", "GIT_CONFIG_VALUE_3=git@ghe.example.com:o/r.git",
		"GIT_CONFIG_KEY_4=url.https://ghe.example.com/o/r.git.insteadOf", "GIT_CONFIG_VALUE_4=ssh://git@ghe.example.com/o/r.git",
		"GIT_CONFIG_KEY_5=credential.https://ghe.example.com.helper", "GIT_CONFIG_VALUE_5=",
		"GIT_CONFIG_KEY_6=credential.https://ghe.example.com.helper", "GIT_CONFIG_VALUE_6=!gh auth git-credential",
		"GIT_CONFIG_COUNT=7", "GIT_TERMINAL_PROMPT=0",
	}
	if !slices.Equal(got, want) {
		t.Errorf("gitRouteEnv =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestIsSSHURL(t *testing.T) {
	t.Parallel()
	for u, want := range map[string]bool{
		"git@github.com:o/r.git":                   true,
		"github-work:o/r.git":                      true, // an ~/.ssh/config alias
		"ssh://git@github.com/o/r.git":             true,
		"ssh://git@ssh.github.com:443/o/r.git":     true,
		"git+ssh://git@github.com/o/r.git":         true,
		"https://github.com/o/r.git":               false,
		"file:///tmp/r.git":                        false,
		"/tmp/r.git":                               false,
		"../r.git":                                 false,
		`C:\Users\me\r.git`:                        false, // a drive letter, not a host
		"C:/Users/me/r.git":                        false,
		"./dir:with/colon":                         false,
		"git@github.com:scharissis/polako.git\n":   true,
		"https://user@github.com:8443/o/r.git":     false,
		"git@ghe.example.com:org/team/project.git": true,
	} {
		if got := isSSHURL(strings.TrimSpace(u)); got != want {
			t.Errorf("isSSHURL(%q) = %v, want %v", u, got, want)
		}
	}
}

func TestSSHRepoPath(t *testing.T) {
	t.Parallel()
	for u, want := range map[string]string{
		"git@github.com:o/r.git":               "o/r",
		"git@github.com:/o/r.git":              "o/r",
		"github-work:o/r":                      "o/r",
		"ssh://git@ssh.github.com:443/o/r.git": "o/r",
		"ssh://git@github.com/o/r/":            "o/r",
	} {
		if got := sshRepoPath(u); got != want {
			t.Errorf("sshRepoPath(%q) = %q, want %q", u, got, want)
		}
	}
}

func TestHTTPSTarget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, repoURL, target, why string
		fetch, push                []string
	}{
		{"scp", "https://github.com/O/R", "https://github.com/O/R.git", "",
			[]string{"git@github.com:o/r.git"}, []string{"git@github.com:o/r.git"}},
		{"push only", "https://github.com/o/r/", "https://github.com/o/r.git", "",
			[]string{"https://github.com/o/r"}, []string{"git@github.com:o/r.git"}},
		{"mirror", "https://github.com/o/r", "", "more than one URL",
			[]string{"git@github.com:o/r.git"}, []string{"git@github.com:o/r.git", "git@gitlab.com:o/r.git"}},
		{"fork", "https://github.com/up/r", "", "names o/r, but gh works on up/r",
			[]string{"git@github.com:o/r.git"}, []string{"git@github.com:o/r.git"}},
		{"no url", "", "", "HTTPS address",
			[]string{"git@github.com:o/r.git"}, []string{"git@github.com:o/r.git"}},
	} {
		repo := strings.TrimPrefix(strings.TrimSuffix(tc.repoURL, "/"), "https://github.com/")
		if repo == "" {
			repo = "o/r"
		}
		target, why := httpsTarget(repo, tc.repoURL, tc.fetch, tc.push)
		if target != tc.target || (tc.why == "") != (why == "") || !strings.Contains(why, tc.why) {
			t.Errorf("%s: httpsTarget = %q, %q; want %q, %q", tc.name, target, why, tc.target, tc.why)
		}
	}
}

func TestSplitInclude(t *testing.T) {
	t.Parallel()
	for _, out := range []string{
		"HTTP/2.0 200 OK\nX-Oauth-Scopes: repo, workflow\nEtag: W/\"x\"\n\n{\"a\":1}\n",
		"HTTP/2.0 200 OK\r\nX-Oauth-Scopes: repo, workflow\r\nEtag: W/\"x\"\r\n\r\n{\"a\":1}\n",
	} {
		status, header, body := splitInclude([]byte(out))
		if status != 200 || header["x-oauth-scopes"] != "repo, workflow" || header["etag"] != `W/"x"` ||
			strings.TrimSpace(string(body)) != `{"a":1}` {
			t.Errorf("splitInclude(%q) = %d, %v, %q", out, status, header, body)
		}
	}
	if status, _, _ := splitInclude([]byte("not a reply")); status != 0 {
		t.Errorf("status = %d for output that isn't a reply, want 0", status)
	}
}

// Whatever git signs in with, a refused sign-in names that credential's fix,
// never the other one's.
func TestGitAccessFixNamesTheCredentialInUse(t *testing.T) {
	t.Parallel()
	ssh := config{dir: "/src/app"}
	token := config{dir: "/src/app", gitEnv: []string{"GIT_CONFIG_COUNT=0"}, gitHost: "github.com"}
	for _, tc := range []struct {
		got, want, not string
	}{
		{gitAccessFix(ssh), "`ssh-add -l`", "gh auth status"},
		{gitAccessFix(token), "`gh auth status -h github.com`", "ssh-add"},
		{fetchOriginError(ssh, errors.New("x")).Error(), "is the ssh-agent unlocked", "gh auth status"},
		{fetchOriginError(token, errors.New("x")).Error(), "does `gh auth status -h github.com` pass", "ssh-agent"},
		{fetchAuthParkReason(token), "check gh's token", "ssh-add"},
		{fetchAuthHeld(ssh).Error(), "`ssh-add -l`", "gh auth status"},
	} {
		if !strings.Contains(tc.got, tc.want) || strings.Contains(tc.got, tc.not) {
			t.Errorf("%q: want %q in it and no %q", tc.got, tc.want, tc.not)
		}
	}
	if !errors.Is(fetchAuthHeld(token), errFetchAuthHeld) {
		t.Error("fetchAuthHeld no longer wraps errFetchAuthHeld, so the drain would not hold the pickup")
	}
}

func TestValidateGitAuth(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{gitAuthAuto, gitAuthGh, gitAuthSSH} {
		if err := validateGitAuth(ok); err != nil {
			t.Errorf("validateGitAuth(%q) = %v", ok, err)
		}
	}
	if err := validateGitAuth("https"); err == nil || !strings.Contains(err.Error(), "auto, gh or ssh") {
		t.Errorf("validateGitAuth(https) = %v, want it to name the three values", err)
	}
}
