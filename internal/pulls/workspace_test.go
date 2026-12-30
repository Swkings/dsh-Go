package pulls

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestWorkspaceGit(t *testing.T) {
	for _, raw := range []string{"git@github.com:octo/app.git", "ssh://git@ssh.github.com:443/octo/app.git", "https://github.com/octo/app/", "https://fixture:test@github.com/octo/app.git", "git://github.com/octo/app"} {
		if githubRepo(raw) != "octo/app" {
			t.Fatal("missed GitHub URL")
		}
	}
	for _, raw := range []string{"git@gitlab.com:octo/app", "ssh://github.com.example/octo/app.git", "https://github.com@other.test/octo/app", "https://github.com/octo/app/tree/main", "https://github.com/octo/..", "C:/repos/app", "/local/path"} {
		if githubRepo(raw) != "" {
			t.Fatal("not a GitHub remote")
		}
	}
	const config = `[remote "origin"]
    URL = git@github.com:octo/app.git # fetch
    url = git@github.com:other/app.git
[remote "mine"]
    url = https://github.com/me/app
[branch "feat/x"]
    remote = mine
    merge = refs/heads/feat/x
`
	for _, tc := range []struct{ setting, want string }{
		{"", "me/app"},
		{"merge=refs/heads/develop", "octo/app"},
		{"pushRemote=origin\npushRemote=mine", "me/app"},
		{"pushRemote=https://gitlab.com/other/app", ""},
		{"[remote \"mine\"]\n pushurl = https://github.com/special/app\n[url \"https://gitlab.com/\"]\ninsteadOf=https://github.com/\n[url \"https://github.com/team/\"] insteadOf=https://github.com/special/", "team/app"},
		{"[remote \"mine\"] pushurl = work:app\n[url \"https://github.com/first/\"] insteadOf = other:\n[url \"https://github.com/last/\"] insteadOf = work:\n[url \"https://github.com/first/\"] ; comment\ninsteadOf = work:", "first/app"},
		{"[remote \"mine\"] pushurl = work:app\n[url \"nested:\"] insteadOf=work:\n[url \"https://github.com/fork/\"] insteadOf=nested:", ""},
	} {
		if got := remoteConfig(config+tc.setting, "feat/x"); got.Head != tc.want {
			t.Errorf("push remote %q, want %q", got.Head, tc.want)
		}
	}
	git := remoteConfig(config+"merge = refs/pull/42/head\n[remote \"upstream\"] url = git@github.com:OCTO/APP.git", "feat/x")
	if git.Pinned != 42 || git.PinnedRepo != "me/app" || !slices.Equal(git.Bases, []string{"OCTO/APP", "me/app"}) {
		t.Fatal("pinned checkout or case-insensitive bases")
	}
	const commit = "0123456789abcdef0123456789abcdef01234567"
	files := map[string]string{
		"D:/p/work/.git":                               "gitdir: D:/p/.git/worktrees/x",
		"D:/p/.git/worktrees/x/HEAD":                   commit,
		"D:/p/.git/worktrees/x/commondir":              "../..",
		"D:/p/.git/worktrees/x/rebase-apply/head-name": "refs/heads/feat/x",
		"D:/p/.git/config":                             config,
		"D:/p/.git/packed-refs":                        strings.Repeat("0", 40) + " refs/heads/feat/xy\n" + commit + " refs/heads/feat/x",
	}
	read := func() (Checkout, error) {
		return Read(`D:\p\work\folder`, func(path string) (string, error) { return files[path], nil })
	}
	if git, err := read(); err != nil || git.SHA != commit || git.Branch != "feat/x" || git.Head != "me/app" {
		t.Fatal("rebase or packed ref not resolved", err)
	}
	delete(files, "D:/p/.git/worktrees/x/rebase-apply/head-name")
	if git, err := read(); err != nil || git.Head != "" {
		t.Fatal("detached HEAD treated as branch")
	}
	files["D:/p/.git/worktrees/x/HEAD"] = "ref: refs/heads/../../other"
	if git, err := read(); err != nil || git.Head != "" {
		t.Fatal("invalid branch path")
	}
	disconnected := errors.New("disconnected")
	if _, err := Read("/w", func(string) (string, error) { return "", disconnected }); err != disconnected {
		t.Fatal("host failure hidden")
	}
}
