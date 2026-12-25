package desktop

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"slices"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type Bot struct {
	ID           string `json:"id"`
	SessionID    string `json:"sessionId"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	Instructions string `json:"instructions"`
	Model        string `json:"model"`
	WorkDir      string `json:"workDir"`
	Working      bool   `json:"working"`
	Waiting      bool   `json:"waiting"`
	Main         bool   `json:"main"`
}

type BotModel struct {
	Ref          string `json:"ref"`
	Name         string `json:"name"`
	ProviderName string `json:"providerName"`
	NeedsKey     bool   `json:"needsKey"`
}

type BotTeam struct {
	Availability string     `json:"availability"`
	Boot         string     `json:"boot"`
	Version      string     `json:"version"`
	ReadOnly     bool       `json:"readOnly"`
	Bots         []Bot      `json:"bots"`
	Models       []BotModel `json:"models"`
}

func (s *Service) Bots(ctx context.Context) (BotTeam, error) {
	c, err := s.active()
	if err != nil {
		return BotTeam{}, err
	}
	return botTeam(ctx, c)
}

func botTeam(ctx context.Context, c *dsh.Client) (BotTeam, error) {
	var hello struct {
		API      int
		Plugin   struct{ Version string }
		Boot     string
		ReadOnly string
	}
	err := c.BotCall(ctx, "hello", map[string]any{
		"client": map[string]string{"name": "dsh-go", "platform": runtime.GOOS}, "api": []int{1},
	}, &hello)
	if status, ok := errors.AsType[*dsh.HTTPError](err); ok && status.Status == http.StatusNotFound {
		return BotTeam{Availability: "missing"}, nil
	}
	if remote, ok := errors.AsType[*dsh.RemoteError](err); ok && (remote.Code == "bot/not-found" || remote.Code == "bot/read-only") {
		return BotTeam{Availability: "outdated"}, nil
	}
	if err != nil {
		return BotTeam{}, publicFailure(err)
	}
	if hello.API != 1 {
		return BotTeam{Availability: "outdated", Version: hello.Plugin.Version}, nil
	}
	// The full state also contains credentials, capabilities and other private
	// host state. Do not bind that wire response directly to the WebView.
	var team struct {
		Bots       []Bot
		Models     []BotModel
		MainBotIDs []string
		ReadOnly   string
		Work       struct {
			Bots map[string]struct{ RoomID string }
		}
	}
	if err = c.BotCall(ctx, "state", map[string]any{"locale": "zh-CN", "avatars": "ref"}, &team); err != nil {
		return BotTeam{}, publicFailure(err)
	}
	if team.Bots == nil {
		return BotTeam{}, errors.New("bot/invalid-state")
	}
	for i := range team.Bots {
		bot := &team.Bots[i]
		if bot.SessionID == "" {
			bot.SessionID = bot.ID
		}
		job, present := team.Work.Bots[bot.ID]
		bot.Working = present && job.RoomID == ""
		bot.Main = slices.Contains(team.MainBotIDs, bot.ID)
	}
	return BotTeam{
		Availability: "ready", Version: hello.Plugin.Version, Boot: hello.Boot,
		ReadOnly: hello.ReadOnly != "" || team.ReadOnly != "", Bots: team.Bots, Models: team.Models,
	}, nil
}

type BotCommand struct {
	Action       string `json:"action"`
	Boot         string `json:"boot"`
	ID           string `json:"id,omitempty"`
	SessionID    string `json:"sessionId,omitempty"`
	Name         string `json:"name,omitempty"`
	Role         string `json:"role,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	Model        string `json:"model,omitempty"`
	WorkDir      string `json:"workDir,omitempty"`
	Text         string `json:"text,omitempty"`
}

func (s *Service) ChangeBot(ctx context.Context, cmd BotCommand) error {
	c, err := s.active()
	if err != nil {
		return err
	}
	team, err := botTeam(ctx, c)
	if err != nil {
		return err
	}
	if team.Availability != "ready" || team.Boot != cmd.Boot {
		return errors.New("bot/stale-host")
	}
	if team.ReadOnly {
		return errors.New("bot/read-only")
	}
	payload := map[string]any{}
	endpoint := cmd.Action
	if cmd.Action != "create-bot" {
		// A bot may rotate its backing Session between observation and Stop.
		if !slices.ContainsFunc(team.Bots, func(bot Bot) bool { return bot.ID == cmd.ID && bot.SessionID == cmd.SessionID }) {
			return errors.New("bot/stale-session")
		}
		payload["id"] = cmd.ID
	}
	switch cmd.Action {
	case "create-bot", "update-bot":
		payload["name"] = cmd.Name
		payload["role"] = cmd.Role
		payload["instructions"] = cmd.Instructions
		if cmd.Model != "" || cmd.Action == "update-bot" {
			payload["model"] = cmd.Model
		}
	case "folder":
		endpoint = "update-bot"
		payload["workDir"] = cmd.WorkDir
	case "main", "unmain":
		endpoint = "set-main"
		payload["main"] = cmd.Action == "main"
	case "send":
		payload = map[string]any{"sessionId": cmd.ID, "text": cmd.Text}
	case "stop":
		return publicFailure(c.Cancel(ctx, cmd.SessionID))
	case "delete-bot", "duplicate-bot":
	default:
		return errors.New("bot/unsupported-operation")
	}
	return publicFailure(c.BotCall(ctx, endpoint, payload, nil))
}
