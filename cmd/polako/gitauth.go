package main

// Signing git in with gh's token for the length of a shift. An unattended
// shift can't wait on a person, and an SSH key held by an agent that locks or
// asks — a password manager's agent, Secretive, a hardware key, an `ssh-add
// -t` lifetime — waits on one sooner or later. On 2026-12-19 a 1Password lock
// stopped #934's run between its last commit and its push, then refused three
// pickups in a row and ended the shift, while every gh call kept working.
//
// gh's token is the one credential a shift already holds that never asks:
// preflight proves it, and every GitHub read and write leans on it. So when
// origin is an SSH remote, a shift points git at origin's HTTPS address and
// makes gh git's credential helper for that host. All of it rides in
// GIT_CONFIG_* variables (git 2.31+) appended to each git and claude child's
// environment, the way `git -c` would but reaching the skill's own git too.
// Nothing is written to any git config: the operator's git is untouched, and
// the setting ends with the process. gh hands git the token over a pipe, so
// it never lands in an environment, an argv or the shift log, and gh's own
// refresh keeps an expiring token working.
//
// Rejected: retrying over HTTPS only after SSH fails. polako's own fetch could
// fall back, but a run's git can't, and #934's lock came mid-run. Also
// rejected: writing the HTTPS URL into the checkout's config, which is a
// change to the operator's repository that outlives the shift.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// -git-auth's values.
const (
	gitAuthAuto = "auto" // gh's token, when origin is SSH and the token can do what the key does
	gitAuthGh   = "gh"   // gh's token whenever origin is SSH, its scopes unread
	gitAuthSSH  = "ssh"  // git as the operator set it up, as before -git-auth
)

func validateGitAuth(mode string) error {
	switch mode {
	case gitAuthAuto, gitAuthGh, gitAuthSSH:
		return nil
	}
	return fmt.Errorf("-git-auth %q is not one of %s, %s or %s", mode, gitAuthAuto, gitAuthGh, gitAuthSSH)
}

// gitChildEnv is what a child that may run git gets on top of the operator's
// environment: the suite's own seam, then the shift's git sign-in. Last,
// because os/exec lets a later entry win and its GIT_CONFIG_COUNT already
// counts any the operator exported (gitConfigCount).
func (c config) gitChildEnv() []string {
	if len(c.gitEnv) == 0 {
		return c.env
	}
	return append(slices.Clip(c.env), c.gitEnv...)
}

// signGitInWithGh settles cfg.gitEnv at preflight. repoURL is gh's own
// address for the repository (`gh repo view`'s url); public is its
// visibility. It never fails the shift: whatever stops it leaves git as the
// operator set it up, which is what every shift did before -git-auth, and
// says why once when origin is SSH.
func signGitInWithGh(ctx context.Context, cfg *config, repoURL string, public bool) {
	if cfg.gitAuth != gitAuthAuto && cfg.gitAuth != gitAuthGh {
		// ssh, or a config built by hand rather than by the flags: git as
		// the operator set it up.
		return
	}
	fetch, push, err := originURLs(ctx, *cfg)
	if err != nil || !slices.ContainsFunc(append(slices.Clip(fetch), push...), isSSHURL) {
		// No origin is syncDefaultBranch's to report, at pickup. An HTTPS
		// origin already signs in through the operator's own helper.
		return
	}
	keep := func(why string) {
		cfg.narrate(sevWarning, "Git keeps your SSH key, so an agent that locks or asks can stop this shift: %s "+
			"(-git-auth ssh keeps it without this line)", why)
	}
	target, why := httpsTarget(cfg.repo, repoURL, fetch, push)
	if why != "" {
		keep(why)
		return
	}
	if cfg.gitAuth == gitAuthAuto {
		if why := tokenGap(ctx, *cfg, target, public); why != "" {
			keep(why)
			return
		}
	}
	base, err := gitConfigCount(*cfg)
	if err != nil {
		keep(err.Error())
		return
	}
	// The full path, as `gh auth setup-git` writes it: a run's shell may not
	// have the PATH this process found gh on.
	bin, err := exec.LookPath(cfg.ghBin)
	if err != nil {
		keep(fmt.Sprintf("polako can't find %s's full path (%v)", cfg.ghBin, err))
		return
	}
	helper := "!" + shellQuote(bin) + " auth git-credential"
	raw, _ := gitLines(ctx, *cfg, "config", "--get-all", "remote.origin.url")
	rawPush, _ := gitLines(ctx, *cfg, "config", "--get-all", "remote.origin.pushurl")
	env := gitRouteEnv(base, target, helper, raw, rawPush)
	// Proved on this git before any run leans on it: a git older than 2.31
	// ignores GIT_CONFIG_COUNT without a word, and a rule of the operator's
	// own could still win somewhere this doesn't foresee.
	trial := *cfg
	trial.gitEnv = env
	gotFetch, gotPush, err := originURLs(ctx, trial)
	if err != nil || !slices.Equal(gotFetch, []string{target}) || !slices.Equal(gotPush, []string{target}) {
		keep("this git didn't take the HTTPS rewrite (GIT_CONFIG_COUNT needs git 2.31 or later)")
		return
	}
	cfg.gitEnv = env
	if u, err := url.Parse(target); err == nil {
		cfg.gitHost = u.Host
	}
}

// originURLs is origin's fetch and push URLs as git will use them, every
// insteadOf and pushInsteadOf rule applied.
func originURLs(ctx context.Context, cfg config) (fetch, push []string, err error) {
	if fetch, err = gitLines(ctx, cfg, "remote", "get-url", "--all", "origin"); err != nil {
		return nil, nil, err
	}
	if push, err = gitLines(ctx, cfg, "remote", "get-url", "--push", "--all", "origin"); err != nil {
		return nil, nil, err
	}
	return fetch, push, nil
}

// gitLines is git's stdout as its non-empty lines. Lines, not fields: a
// local path can hold a space.
func gitLines(ctx context.Context, cfg config, args ...string) ([]string, error) {
	out, err := git(ctx, cfg, args...)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// isSSHURL reports whether git would reach u over SSH: an ssh:// URL, or the
// scp-like user@host:path form — a colon before the first slash, with a host
// longer than one letter, which git reads as a Windows drive.
func isSSHURL(u string) bool {
	for _, scheme := range []string{"ssh://", "git+ssh://", "ssh+git://"} {
		if strings.HasPrefix(u, scheme) {
			return true
		}
	}
	if strings.Contains(u, "://") {
		return false
	}
	head, _, ok := strings.Cut(u, ":")
	if !ok || strings.Contains(head, "/") {
		return false
	}
	_, host, _ := strings.Cut(head, "@")
	if host == "" {
		host = head
	}
	return len(host) > 1
}

// sshRepoPath is the owner/name an SSH URL names, its .git and slashes
// trimmed. The host is ignored: an ~/.ssh/config alias or ssh.github.com on
// port 443 still reaches the repository gh knows by another name.
func sshRepoPath(u string) string {
	var path string
	if i := strings.Index(u, "://"); i >= 0 {
		rest := u[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			path = rest[j:]
		}
	} else {
		_, path, _ = strings.Cut(u, ":")
	}
	return strings.TrimSuffix(strings.Trim(path, "/"), ".git")
}

// httpsTarget is the URL git should reach origin by, or why there is none.
// Only one fetch and one push URL qualifies: a remote that mirrors to several
// can't be pointed at one address without dropping the rest. Each SSH URL
// must name the repository gh resolved, so a fork whose gh resolves upstream
// never has its pushes redirected there.
func httpsTarget(repo, repoURL string, fetch, push []string) (target, why string) {
	if len(fetch) != 1 || len(push) != 1 {
		return "", "origin has more than one URL"
	}
	for _, u := range []string{fetch[0], push[0]} {
		if isSSHURL(u) && !strings.EqualFold(sshRepoPath(u), repo) {
			return "", fmt.Sprintf("origin's SSH URL names %s, but gh works on %s", sshRepoPath(u), repo)
		}
	}
	if repoURL == "" {
		return "", "gh didn't give the repository's HTTPS address"
	}
	return strings.TrimSuffix(strings.TrimSuffix(repoURL, "/"), ".git") + ".git", ""
}

// siteOf is target's scheme and host, the part of a URL git matches a
// credential.<url>.helper against, or "" for an address with no host.
func siteOf(target string) string {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// gitConfigCount is where this shift's GIT_CONFIG_* entries start: after any
// the operator exported, which a child inherits and git reads first.
func gitConfigCount(cfg config) (int, error) {
	v := lookupEnv(cfg, "GIT_CONFIG_COUNT")
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("GIT_CONFIG_COUNT=%q is exported and isn't a count", v)
	}
	return n, nil
}

// gitRouteEnv is the shift's git sign-in as environment entries, numbered
// from base. Each rule names a whole URL origin is configured with, so it is
// the longest match git can find and beats any prefix rule of the
// operator's: insteadOf for fetches, pushInsteadOf so a rule that turns
// pushes back to SSH can't win, and insteadOf on a pushurl, which git
// rewrites with insteadOf alone. The empty helper drops whatever helpers the
// operator's config gave the host, so gh's is the only one asked. With no
// prompt allowed, a helper that comes back empty fails the command at once
// instead of waiting on a terminal nobody is watching.
func gitRouteEnv(base int, target, helper string, raw, rawPush []string) []string {
	var pairs [][2]string
	for _, u := range raw {
		pairs = append(pairs,
			[2]string{"url." + target + ".insteadOf", u},
			[2]string{"url." + target + ".pushInsteadOf", u})
	}
	for _, u := range rawPush {
		pairs = append(pairs, [2]string{"url." + target + ".insteadOf", u})
	}
	if site := siteOf(target); site != "" && helper != "" {
		key := "credential." + site + ".helper"
		pairs = append(pairs, [2]string{key, ""}, [2]string{key, helper})
	}
	env := make([]string, 0, 2*len(pairs)+2)
	for i, p := range pairs {
		n := strconv.Itoa(base + i)
		env = append(env, "GIT_CONFIG_KEY_"+n+"="+p[0], "GIT_CONFIG_VALUE_"+n+"="+p[1])
	}
	return append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(base+len(pairs)), "GIT_TERMINAL_PROMPT=0")
}

// tokenGap is why gh's token can't stand in for the SSH key on this
// repository, or "" when it can. The key could push anything the account
// may, so the token has to as well: repo (public_repo will do on a public
// repository) and workflow, without which GitHub refuses any push that
// touches .github/workflows. gh asks for workflow only when someone picks
// HTTPS at `gh auth login`, so an SSH user's token usually lacks it.
func tokenGap(ctx context.Context, cfg config, target string, public bool) string {
	out, err := gh(ctx, cfg, "api", "repos/{owner}/{repo}", "-i")
	status, header, body := splitInclude(out)
	if err != nil || status != 200 {
		return "polako couldn't read what gh's token may do (-git-auth gh uses it unread)"
	}
	scopes := strings.TrimSpace(header["x-oauth-scopes"])
	if scopes == "" {
		return "gh's token doesn't list its scopes, the way a fine-grained or app token doesn't " +
			"(-git-auth gh uses it unread)"
	}
	var repo struct {
		Permissions struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	if json.Unmarshal(body, &repo) == nil && !repo.Permissions.Push {
		return fmt.Sprintf("gh's account can't push to %s", cfg.repo)
	}
	have := map[string]bool{}
	for _, s := range strings.Split(scopes, ",") {
		have[strings.TrimSpace(s)] = true
	}
	var missing []string
	if !have["repo"] && !(public && have["public_repo"]) {
		missing = append(missing, "repo")
	}
	if !have["workflow"] {
		missing = append(missing, "workflow")
	}
	if len(missing) == 0 {
		return ""
	}
	scope, it := "scope", "it"
	if len(missing) > 1 {
		scope, it = "scopes", "them"
	}
	refresh := "gh auth refresh -s " + strings.Join(missing, ",")
	if u, err := url.Parse(target); err == nil && u.Host != "" {
		refresh = "gh auth refresh -h " + u.Host + " -s " + strings.Join(missing, ",")
	}
	return fmt.Sprintf("gh's token lacks the %s %s — `%s` adds %s", strings.Join(missing, " and "), scope, refresh, it)
}

// signsGitInWithGh reports whether this shift's git signs in with gh's token.
func (c config) signsGitInWithGh() bool { return len(c.gitEnv) > 0 }

// ghAuthStatus is the command that checks gh's token for this shift's git.
func ghAuthStatus(cfg config) string {
	if cfg.gitHost == "" {
		return "gh auth status"
	}
	return "gh auth status -h " + cfg.gitHost
}

// gitAccessFix is what to check when git's sign-in is refused, said in the
// words of whichever credential this shift's git signs in with.
func gitAccessFix(cfg config) string {
	if cfg.signsGitInWithGh() {
		return fmt.Sprintf("check gh's token (`%s`), which git signs in with during a shift", ghAuthStatus(cfg))
	}
	return "fix git access in -dir (`ssh-add -l`, or an https remote)"
}
