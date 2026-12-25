package host

import (
	"context"
	"errors"
	"os"
	"regexp"

	"github.com/Swkings/dsh-Go/internal/version"
)

type release struct {
	ID   string `json:"id"`
	Hash string `json:"hash"`
}

type installedHost struct {
	Current  release
	Previous *release
	Failed   string
}

var releaseID = regexp.MustCompile(`^\d+\.\d+\.\d+(\+\d+)?$`)

type installation struct {
	installedHost
	online, restarting, incomplete bool
	running                        string
}

func (s installation) available() bool {
	return !s.restarting && s.running == s.Current.Hash && s.running != packageHash() &&
		s.Failed != packageHash() && releaseID.MatchString(s.Current.ID) &&
		(version.HostRelease == s.Current.ID || newer(version.HostRelease, s.Current.ID))
}

func (s installation) repairable() bool {
	return s.incomplete && !s.online && s.Failed == "" &&
		s.Current.Hash == packageHash() && releaseID.MatchString(s.Current.ID)
}

// Inspect without starting a second supervisor during the automatic rollback
// window. Only the Host installer may publish state or schedule an idle restart.
func (p paths) inspect(ctx context.Context) (installation, error) {
	var s installation
	state, err := p.installed()
	if err != nil {
		return s, err
	}
	s.installedHost = state
	if state.Current.Hash != "" {
		s.incomplete, err = p.incomplete(state.Current.Hash)
		if err != nil {
			return s, err
		}
	}
	c, err := discover(ctx, p.file)
	if err == nil {
		defer c.Close()
		s.online, s.running, s.restarting = true, c.build, c.restarting
	} else if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errOffline) && err.Error() != "disposed" {
		return s, err
	}
	return s, nil
}

func Installation(ctx context.Context, op string, args map[string]any) (map[string]any, error) {
	p, err := localPaths()
	if err != nil {
		return nil, err
	}
	state, err := p.inspect(ctx)
	if err != nil {
		return nil, err
	}
	if op == "host-update" || op == "host-repair" {
		repair := op == "host-repair"
		if (repair && !state.repairable()) || (!repair && !state.available()) ||
			args["id"] != state.Current.ID || args["hash"] != state.Current.Hash {
			return nil, errors.New("host-update-unavailable")
		}
		node, err := nodeExecutable(ctx)
		if err != nil {
			return nil, err
		}
		id := version.HostRelease
		if repair {
			id = state.Current.ID
		}
		if err := p.install(ctx, node, id); err != nil {
			return nil, err
		}
		if repair {
			client, err := Ensure(ctx)
			if err != nil {
				return nil, err
			}
			client.Close()
		}
		state, err = p.inspect(ctx)
		if err != nil {
			return nil, err
		}
		if state.Current.Hash != packageHash() || state.incomplete {
			return nil, errors.New("host-update-not-published")
		}
	}
	return map[string]any{
		"current": state.Current, "previous": state.Previous, "failed": state.Failed,
		"bundled":    release{ID: version.HostRelease, Hash: packageHash()},
		"incomplete": state.incomplete, "repairable": state.repairable(),
		"online": state.online, "running": state.running, "restarting": state.restarting, "available": state.available(),
	}, nil
}
