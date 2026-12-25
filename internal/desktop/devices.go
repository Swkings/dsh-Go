package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type LoginDevice struct {
	ID              string `json:"id"`
	Kind            string `json:"kind"`
	Platform        string `json:"platform"`
	PlatformVersion string `json:"platformVersion"`
	Model           string `json:"model"`
	BrowserName     string `json:"browserName"`
	LastLoginAt     int64  `json:"lastLoginAt"`
	Current         bool   `json:"current"`
	Secure          bool   `json:"secure"`
	Live            bool   `json:"live"`
}

type LoginDirectory struct {
	HostID         string        `json:"hostId"`
	PollIntervalMs int           `json:"pollIntervalMs"`
	Devices        []LoginDevice `json:"devices"`
}

type LogoutReceipt struct {
	Status  string        `json:"status"`
	Reason  string        `json:"reason"`
	Issuers []IssuerState `json:"issuers"`
}

type IssuerState struct {
	Issuer string `json:"issuer"`
	State  string `json:"state"`
}

var errDeviceReply = errors.New("deviceHub/invalid-response")

func (s *Service) Logins(ctx context.Context) (*LoginDirectory, error) {
	c, err := s.active()
	if err != nil {
		return nil, err
	}
	return loginDevices(ctx, c)
}

func loginDevices(ctx context.Context, c *dsh.Client) (*LoginDirectory, error) {
	const endpoint = "deviceHub/list"
	value, err := c.Call(ctx, endpoint, nil)
	if dsh.EndpointAbsent(err, endpoint) {
		return nil, nil
	}
	if err != nil {
		return nil, publicFailure(err)
	}
	// Attributes, stream IDs and issuer-specific details are deliberately
	// outside the view model.
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, errDeviceReply
	}
	var response struct {
		HostID, CurrentDeviceID string
		PollIntervalMs          int
		Devices                 []struct {
			ID, Kind, Platform, PlatformVersion, Model string
			Browser                                    struct{ Name string }
			LastLoginAt                                int64
			Secure                                     *bool
			States                                     []struct{ Source, Status string }
		}
	}
	if json.Unmarshal(raw, &response) != nil || response.HostID == "" || response.Devices == nil || response.PollIntervalMs <= 0 {
		return nil, errDeviceReply
	}
	directory := &LoginDirectory{HostID: response.HostID, PollIntervalMs: response.PollIntervalMs, Devices: []LoginDevice{}}
	for _, item := range response.Devices {
		if item.ID == "" || item.Kind == "" || item.Secure == nil || item.States == nil {
			return nil, errDeviceReply
		}
		device := LoginDevice{ID: item.ID, Kind: item.Kind, Platform: item.Platform, PlatformVersion: item.PlatformVersion,
			Model: item.Model, BrowserName: item.Browser.Name, LastLoginAt: item.LastLoginAt,
			Current: item.ID == response.CurrentDeviceID, Secure: *item.Secure}
		for _, state := range item.States {
			if state.Source == "dsh/gateway" && state.Status == "live" {
				device.Live = true
			}
		}
		directory.Devices = append(directory.Devices, device)
	}
	return directory, nil
}

// A failed issuer can have revoked part of the requested credentials. Do not
// retry requestLogout or infer a logout from a disappearing connection.
func (s *Service) LogoutDevice(ctx context.Context, hostID, deviceID string) (LogoutReceipt, error) {
	c, err := s.active()
	if err != nil {
		return LogoutReceipt{}, err
	}
	directory, err := loginDevices(ctx, c)
	if err != nil {
		return LogoutReceipt{}, err
	}
	if directory == nil || directory.HostID != hostID || !slices.ContainsFunc(directory.Devices, func(d LoginDevice) bool {
		return d.ID == deviceID && !d.Current
	}) {
		return LogoutReceipt{}, errors.New("deviceHub/stale-device")
	}
	value, err := c.Call(ctx, "deviceHub/requestLogout", map[string]any{"deviceId": deviceID})
	if err != nil {
		return LogoutReceipt{}, publicFailure(err)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return LogoutReceipt{}, errDeviceReply
	}
	var result struct {
		LogoutReceipt
		DeviceID string
	}
	if json.Unmarshal(raw, &result) != nil {
		return LogoutReceipt{}, errDeviceReply
	}
	switch result.Status {
	case "rejected":
		if result.Reason == "" {
			return LogoutReceipt{}, errDeviceReply
		}
	case "completed", "failed":
		if result.DeviceID != deviceID || result.Issuers == nil {
			return LogoutReceipt{}, errDeviceReply
		}
		for _, issuer := range result.Issuers {
			if issuer.Issuer == "" || issuer.State == "" {
				return LogoutReceipt{}, errDeviceReply
			}
		}
	default:
		return LogoutReceipt{}, errDeviceReply
	}
	return result.LogoutReceipt, nil
}

func publicFailure(err error) error {
	if problem, ok := errors.AsType[*dsh.RemoteError](err); ok {
		return errors.New(problem.Code)
	}
	return err
}
