package host

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

func (s *agentAttachment) submit(ctx context.Context, ch *Channel, args fields) (fields, error) {
	count := len(s.files)
	text, ok := args["text"].(string)
	placement, _ := args["placement"].(string)
	if !ok || count == 0 || fileNumber(args["count"]) != count || (placement != "turn" && placement != "followup") {
		return nil, errFileInvalid
	}
	total := 0
	lines := []string{}
	if text = strings.TrimSpace(text); text != "" {
		lines = append(lines, text, "")
	}
	for _, part := range s.files {
		if part.path == "" {
			return nil, errFileInvalid
		}
		total += part.size
		lines = append(lines, "Attached file: "+part.path)
	}
	input := fields{"text": strings.Join(lines, "\n"), "clientMessageId": s.id}
	if args["images"] != nil {
		images, ok := args["images"].([]any)
		if !ok || len(images)+count > 9 {
			return nil, errFileInvalid
		}
		shots := make([]fields, len(images))
		for i, image := range images {
			shots[i] = pick(image, "name", "mediaType", "base64")
			encoded, _ := shots[i]["base64"].(string)
			if len(encoded) == 0 || len(encoded) > base64.StdEncoding.EncodedLen(2<<20) {
				return nil, errFileInvalid
			}
			data, err := base64.StdEncoding.Strict().DecodeString(encoded)
			if err != nil {
				return nil, errFileInvalid
			}
			total += len(data)
		}
		if total > 400<<20 {
			return nil, errFileInvalid
		}
		input["images"] = shots
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, errFileInvalid
	}
	digest := sha256.Sum256(raw)
	cmd := s.command()
	var answer fields
	if s.sent {
		// A lost response is not permission to send the message again. The
		// original turn might have ended, so use its placement for the lookup.
		if s.input != digest {
			return nil, errFileInvalid
		}
		cmd["clientMessageId"] = s.id
		receipt, err := ch.request(ctx, "submission", cmd)
		if err != nil || receipt["type"] != "input.delivery" || receipt["clientMessageId"] != s.id ||
			receipt["placement"] != s.placement {
			return nil, errFileUnknown
		}
		answer, _ = receipt["result"].(fields)
		if !(receipt["state"] == "accepted" && answer["accepted"] == true || receipt["state"] == "refused" && answer["accepted"] == false) {
			return nil, errFileUnknown
		}
	} else {
		s.sent, s.input, s.placement = true, digest, placement
		cmd["placement"], cmd["input"] = placement, input
		answer, err = ch.request(ctx, "submit", cmd)
		if err != nil {
			switch err.Error() {
			case "bad-image", "unsupported", "image-too-large", "image-limit", "bad-request", "agent-request-too-large":
				s.sent = false
				return nil, errFileInvalid
			case "not-live", "attachment-cancelled":
				return nil, errFileStale
			}
			return nil, errFileUnknown
		}
	}
	accepted, ok := answer["accepted"].(bool)
	if ok && accepted && (answer["dropped"] == nil || answer["dropped"] == false) {
		return fields{"accepted": true}, nil
	}
	if ok && !accepted && answer["dropped"] == true {
		return nil, errors.New("agent-file/refused")
	}
	return nil, errFileUnknown
}
