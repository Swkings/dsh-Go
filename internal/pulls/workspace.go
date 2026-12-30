// Package pulls reads the current checkout through the Host's session files.
// No local git process, credential helpers, global config or included files.
package pulls

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

type Checkout struct {
	Branch, Head, SHA string
	Bases             []string
	PinnedRepo        string
	Pinned            int
}

var (
	repository = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)
	sha        = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)
	header     = regexp.MustCompile(`^\[\s*([A-Za-z0-9.-]+)(?:\s+"((?:[^"\\]|\\.)*)")?\s*\]`)
	pullRef    = regexp.MustCompile(`^refs/pull/(\d+)/head$`)
)

func validRepo(name string) bool {
	return repository.MatchString(name) && !strings.HasSuffix(name, "/.") && !strings.HasSuffix(name, "/..") && !privacy.Sensitive(name)
}

func githubRepo(raw string) string {
	var host, name string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		switch u.Scheme {
		case "https", "http", "git", "ssh", "git+ssh":
		default:
			return ""
		}
		host, name = u.Hostname(), strings.Trim(u.Path, "/")
	} else {
		host, name, _ = strings.Cut(raw, ":")
		if user, h, ok := strings.Cut(host, "@"); ok && !strings.ContainsAny(user, "/ \t") {
			host = h
		}
	}
	switch strings.ToLower(host) {
	case "github.com", "ssh.github.com", "www.github.com":
		name = strings.TrimSuffix(name, ".git")
		if validRepo(name) {
			return name
		}
	}
	return ""
}

func remoteConfig(text, branch string) Checkout {
	values := map[string]string{}
	var bases []string
	prefixes := map[string][]string{}
	var section string
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		if match := header.FindStringSubmatch(line); match != nil {
			section = strings.ToLower(match[1])
			if match[2] != "" {
				section += "." + strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(match[2])
			}
			line = strings.TrimSpace(line[len(match[0]):])
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, `"`) {
			value, _, _ = strings.Cut(value[1:], `"`)
		} else if n := strings.IndexAny(value, ";#"); n >= 0 {
			value = strings.TrimSpace(value[:n])
		}
		if key == "insteadof" && strings.HasPrefix(section, "url.") {
			base := section[4:]
			if prefixes[base] == nil {
				bases = append(bases, base)
			}
			prefixes[base] = append(prefixes[base], value)
		}
		field := section + "." + key
		if _, exists := values[field]; exists && strings.HasPrefix(section, "remote.") && strings.HasSuffix(key, "url") {
			continue
		}
		values[field] = value
	}
	remote := func(name string) string {
		if repo := githubRepo(values["remote."+name+".url"]); repo != "" {
			return repo
		}
		return githubRepo(name)
	}
	local := "branch." + branch + "."
	track, merge := values[local+"remote"], values[local+"merge"]
	push := values[local+"pushremote"]
	if push == "" {
		push = values["remote.pushdefault"]
	}
	if push == "" && merge == "refs/heads/"+branch {
		push = track
	}
	if push == "" {
		push = "origin"
	}
	head := remote(push)
	if target, ok := values["remote."+push+".pushurl"]; ok {
		// Explicit pushurl uses the longest insteadOf once. Ties belong
		// to the earliest base, even if that section was later reopened.
		best, rewritten := -1, target
		for _, base := range bases {
			for _, prefix := range prefixes[base] {
				if len(prefix) > best && strings.HasPrefix(target, prefix) {
					best, rewritten = len(prefix), base+target[len(prefix):]
				}
			}
		}
		head = githubRepo(rewritten)
	}
	git := Checkout{Branch: branch, Head: head}
	for _, repo := range []string{remote("upstream"), remote("origin"), remote(track), head} {
		if repo != "" && !slices.ContainsFunc(git.Bases, func(r string) bool { return strings.EqualFold(repo, r) }) {
			git.Bases = append(git.Bases, repo)
		}
	}
	if m := pullRef.FindStringSubmatch(merge); m != nil && remote(track) != "" {
		git.PinnedRepo = remote(track)
		git.Pinned, _ = strconv.Atoi(m[1])
	}
	return git
}

func resolve(dir, name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	if path.IsAbs(name) || len(name) > 2 && name[1:3] == ":/" {
		return name
	}
	return path.Join(dir, name)
}

// Read returns a zero checkout when no GitHub branch is selected. A missing
// file reads as "", whereas a disconnected host must abort the lookup.
func Read(cwd string, read func(string) (string, error)) (Checkout, error) {
	var git Checkout
	dir := strings.ReplaceAll(cwd, `\`, "/")
	var root, common, head string
	var err error
	for depth := 0; depth < 24 && dir != ""; depth++ {
		root = path.Join(dir, ".git")
		common = root
		head, err = read(root + "/HEAD")
		if err != nil {
			return git, err
		}
		if head != "" {
			break
		}
		link, err := read(root)
		if err != nil {
			return git, err
		}
		if target, ok := strings.CutPrefix(link, "gitdir:"); ok {
			root = resolve(dir, target)
			head, err = read(root + "/HEAD")
			if err != nil {
				return git, err
			}
			other, err := read(root + "/commondir")
			if err != nil {
				return git, err
			}
			common = resolve(root, other)
			break
		}
		parent := path.Dir(dir)
		if parent == dir || parent == "." {
			return git, nil
		}
		dir = parent
	}
	if head == "" {
		return git, nil
	}
	ref, _ := strings.CutPrefix(strings.TrimSpace(head), "ref:")
	branch, matched := strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/")
	if !matched {
		branch = ""
		for _, rebase := range []string{"rebase-merge", "rebase-apply"} {
			name, err := read(root + "/" + rebase + "/head-name")
			if err != nil {
				return git, err
			}
			if b, ok := strings.CutPrefix(strings.TrimSpace(name), "refs/heads/"); ok {
				branch = b
				break
			}
		}
	}
	if branch == "" || strings.ContainsAny(branch, `\ `) || strings.Contains(branch, "..") || path.Clean(branch) != branch || path.IsAbs(branch) || privacy.UnsafeLabel(branch) {
		return git, nil
	}
	config, err := read(common + "/config")
	if err != nil {
		return git, err
	}
	git = remoteConfig(config, branch)
	if git.Head == "" {
		return Checkout{}, nil
	}
	ref = "refs/heads/" + branch
	loose, err := read(common + "/" + ref)
	if err != nil {
		return git, err
	}
	if value := strings.TrimSpace(loose); sha.MatchString(value) {
		git.SHA = value
	} else {
		packed, err := read(common + "/packed-refs")
		if err != nil {
			return git, err
		}
		for line := range strings.SplitSeq(packed, "\n") {
			value, name, _ := strings.Cut(strings.TrimSpace(line), " ")
			if name == ref && sha.MatchString(value) {
				git.SHA = value
				break
			}
		}
	}
	return git, nil
}
