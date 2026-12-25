package desktop

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/host"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Execute only the exact packaged start request, inside an isolated account.
// Neither SSH commands from the client nor the user's environment are run.
func sshAgentSession(ctx context.Context, home string, env []string, incoming ssh.NewChannel) {
	ch, requests, err := incoming.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	req := <-requests
	var input struct{ Command string }
	if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &input) != nil || input.Command != agentCommand {
		return
	}
	req.Reply(true, nil)
	body, err := io.ReadAll(io.LimitReader(ch, int64(len(agentStart)+1)))
	if err != nil || string(body) != agentStart {
		return
	}
	io.WriteString(ch, "SSH test account\n")
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-")
	cmd.Dir, cmd.Env = home, env
	cmd.Stdin, cmd.Stdout = strings.NewReader(agentStart), ch
	status := uint32(0)
	if cmd.Run() != nil {
		status = 1
	}
	ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
}

func TestManagedSSHEngine(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("DSH_PREFIX") == "" {
		t.Skip("requires the Linux engine fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	home := t.TempDir()
	t.Setenv("HOME", home)
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	env := []string{
		"HOME=" + home, "XDG_CONFIG_HOME=" + home, "DSH_HOME=" + filepath.Join(home, ".dsh"),
		"PATH=" + filepath.Dir(node) + ":" + filepath.Join(os.Getenv("DSH_PREFIX"), "node_modules/.bin") + ":/usr/bin:/bin",
		"DSH_GO_GATEWAY_HOST=127.0.0.1",
	}
	cli, err := filepath.Abs("../../runtime/agent-host/bin/dsh-go-agents.js")
	if err != nil {
		t.Fatal(err)
	}
	run := func(action string) error {
		command := exec.CommandContext(ctx, node, cli, action)
		command.Dir, command.Env = home, env
		return command.Run()
	}
	key := sshTestKey(t)
	config := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
		if m.User() == "demo" && string(password) == "test" {
			return nil, nil
		}
		return nil, io.EOF
	}}
	config.AddHostKey(key)
	agents := filepath.Join(home, ".dsh-go", "agents")
	portPattern := regexp.MustCompile(`http://127\.0\.0\.1:([0-9]+)`)
	fixture := sshFixture{config: config, session: func(ch ssh.NewChannel) {
		sshAgentSession(ctx, home, env, ch)
	}, allow: func(target string) bool {
		for _, source := range []string{"host.json", "dsh/web.log"} {
			raw, err := os.ReadFile(filepath.Join(agents, source))
			if err != nil {
				continue
			}
			match := portPattern.FindSubmatch(raw)
			if len(match) > 0 && target == net.JoinHostPort("127.0.0.1", string(match[1])) {
				return true
			}
		}
		return false
	}}
	addr := fixture.listen(t)
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh/known_hosts"), []byte(knownhosts.Line([]string{addr}, key.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s := New(nil)
	defer s.ServiceShutdown()
	connect := func() error {
		_, err := s.ConnectManagedSSH(ctx, addr, "demo", "test")
		return err
	}
	if err := connect(); err != host.ErrSSHHost || fixture.count.Load() != 0 {
		t.Fatal("uninstalled host should not be bootstrapped or forwarded")
	}
	if err := run("update"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := run("stop"); err != nil {
			t.Errorf("isolated host shutdown: %v", err)
		}
	}()
	var pid string
	for range 2 {
		if err := connect(); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Sessions(ctx); err != nil {
			t.Fatal(err)
		}
		s.Disconnect()
		data, err := os.ReadFile(filepath.Join(agents, "dsh/web.pid"))
		if err != nil || len(data) == 0 || pid != "" && pid != string(data) {
			t.Fatal("reconnecting did not preserve the managed process")
		}
		pid = string(data)
	}
}
