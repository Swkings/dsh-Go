package desktop

import (
	"bufio"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/host"
	"golang.org/x/crypto/ssh"
)

// Only the installed Agent Host may start DSH. No path, command or environment
// value from the WebView is interpolated into this SSH session.
const agentCommand = "node --input-type=module -"
const agentStart = `
import { readFileSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
const root = process.env.DSH_GO_HOST_HOME?.trim() || join(homedir(), '.dsh-go', 'host')
const { current } = JSON.parse(readFileSync(join(root, 'state.json'), 'utf8'))
if (!/^[0-9a-f]{16}$/.test(current.hash)) process.exit(1)
const { start } = await import(pathToFileURL(join(root, 'versions', current.hash, 'lib', 'service', 'install.js')))
console.log('DSHAPP host ' + JSON.stringify(await start()))
`

func runningSSHHost(tunnel *ssh.Client) ([]byte, error) {
	session, err := tunnel.NewSession()
	if err != nil {
		return nil, host.ErrSSHHost
	}
	defer session.Close()
	session.Stdin = strings.NewReader(agentStart)
	stdout, err := session.StdoutPipe()
	if err != nil || session.Start(agentCommand) != nil {
		return nil, host.ErrSSHHost
	}
	// Shell banners can precede the tagged reply. Discard all diagnostics.
	scanner := bufio.NewScanner(stdout)
	var result string
	for scanner.Scan() {
		if value, ok := strings.CutPrefix(scanner.Text(), "DSHAPP host "); ok {
			result = value
		}
	}
	if result == "" || scanner.Err() != nil || session.Wait() != nil {
		return nil, host.ErrSSHHost
	}
	return []byte(result), nil
}

func (s *Service) ConnectManagedSSH(ctx context.Context, address, user, password string) (string, error) {
	if !(SSHProfile{Address: address, User: user}).valid() {
		return "", invalidSSH
	}
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	tunnel, err := s.openSSH(ctx, address, user, password, mobilePlatform)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { tunnel.Close() })
	raw, err := runningSSHHost(tunnel)
	var state host.DSHStatus
	if err == nil {
		state, err = host.StartForwardedDSH(ctx, raw, tunnel.DialContext)
	}
	if !stop() || err != nil {
		tunnel.Close()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	return s.attachSSH(ctx, tunnel, address, user, fmt.Sprintf("http://127.0.0.1:%d/", state.Port), state.Token)
}
