package dsh

import (
	"context"
	"encoding/json"
	"net/http"
)

// Direct and SSH connections both use the plugin's HTTP API. Its response
// has an ok discriminant but no Typert envelope. Decode only requested fields.
func (c *Client) BotCall(ctx context.Context, endpoint string, payload map[string]any, out any) error {
	if c.tunnel != nil {
		answer, err := c.Call(ctx, "dsBot/call", object{"endpoint": endpoint, "payload": payload})
		if err != nil {
			return err
		}
		res := obj(answer)
		if res["ok"] == false {
			return remoteError(res["error"])
		}
		if res["ok"] != true {
			return errProtocol
		}
		if out == nil {
			return nil
		}
		raw, err := json.Marshal(res["value"])
		if err != nil || json.Unmarshal(raw, out) != nil {
			return errProtocol
		}
		return nil
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	res, err := c.request(ctx, http.MethodPost, "/api/bot", object{"endpoint": endpoint, "payload": payload})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &HTTPError{res.StatusCode}
	}
	var result struct {
		OK    *bool           `json:"ok"`
		Value json.RawMessage `json:"value"`
		Error object          `json:"error"`
	}
	if json.NewDecoder(res.Body).Decode(&result) != nil || result.OK == nil {
		return errProtocol
	}
	if !*result.OK {
		return remoteError(result.Error)
	}
	if out != nil && json.Unmarshal(result.Value, out) != nil {
		return errProtocol
	}
	return nil
}
