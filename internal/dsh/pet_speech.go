package dsh

import "context"

const senseVoice = "sensevoice-local"

// Pet dictation pins the phone's offline provider for this one request.
// The normal selection may be a cloud provider and is never reconfigured.
func (c *Client) PetSpeechCatalog(ctx context.Context) (*SpeechCatalog, error) {
	cat, err := c.SpeechCatalog(ctx)
	if err != nil || cat == nil {
		return nil, err
	}
	found := false
	for _, p := range cat.Providers {
		if p.ID != senseVoice {
			continue
		}
		if found || p.Location != "host-local" {
			return nil, ErrSpeechChanged
		}
		switch p.Preparation.Phase {
		case "ready", "waking", "standby":
			found = true
		default:
			return nil, ErrSpeechChanged
		}
	}
	if !found {
		return nil, ErrSpeechChanged
	}
	cat.Selection.ProviderID = senseVoice
	return cat, nil
}

func (c *Client) PetSpeechTranscribe(ctx context.Context, language, encoded string) (string, error) {
	cat, err := c.PetSpeechCatalog(ctx)
	if err != nil {
		return "", err
	}
	return c.transcribe(ctx, cat, senseVoice, "host-local", language, encoded)
}
