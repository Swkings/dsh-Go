package dsh

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
)

// Only durable metadata belongs in the transcript. Inline bytes and arbitrary
// properties on an image or file part never become WebView resources.
type Attachment struct {
	Kind         string `json:"kind"`
	AttachmentID string `json:"attachmentId"`
	MediaType    string `json:"mediaType,omitempty"`
	Name         string `json:"name,omitempty"`
	Bytes        int64  `json:"bytes,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	Offloaded    bool   `json:"offloaded,omitempty"`
}

func attachmentPart(part object) Attachment {
	ref := obj(part["attachment"])
	size, _ := integer(ref["bytes"])
	width, _ := integer(ref["width"])
	height, _ := integer(ref["height"])
	return Attachment{
		Kind: str(part["type"]), AttachmentID: str(ref["attachmentId"]), MediaType: str(ref["mediaType"]),
		Name: str(ref["name"]), Bytes: size, Width: int(width), Height: int(height), Offloaded: part["offloaded"] == true,
	}
}

func (a Attachment) reference() object {
	ref := object{"attachmentId": a.AttachmentID, "mediaType": a.MediaType}
	if a.Name != "" {
		ref["name"] = a.Name
	}
	if a.Bytes != 0 {
		ref["bytes"] = a.Bytes
	}
	if a.Width != 0 {
		ref["width"] = a.Width
	}
	if a.Height != 0 {
		ref["height"] = a.Height
	}
	return ref
}

// session/attachment treats the session ID as a permission scope only. Resolve
// the reference from the durable message, not an arbitrary ID from the viewer.
func (c *Client) MessageAt(ctx context.Context, id string, seq int64) (Message, error) {
	page, err := c.Call(ctx, "session/page", object{"request": object{
		"address": c.address(id), "throughSeq": seq, "maxMessages": 1,
	}})
	if err != nil {
		return Message{}, err
	}
	rows := list(obj(page)["records"])
	if len(rows) > 0 {
		event := obj(obj(rows[len(rows)-1])["event"])
		if n, ok := integer(event["seq"]); ok && n == seq {
			if msg := durableMessage(event, seq); msg != nil {
				return *msg, nil
			}
		}
	}
	return Message{}, errors.New("session/message-unavailable")
}

// HTTP-only clients have no ready generation to remember Host capabilities for.
func (c *Client) attachmentProtocol() (*mux, *bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.mux; m != nil {
		select {
		case <-m.ready:
			return m, m.fullAttachment, m.noRawUpload
		default:
		}
	}
	return nil, nil, false
}

func (c *Client) Attachment(ctx context.Context, sessionID string, ref Attachment) (Image, error) {
	if ref.Kind != "image" || ref.AttachmentID == "" {
		return Image{}, errors.New("session/attachment-invalid")
	}
	m, known, _ := c.attachmentProtocol()
	full := known == nil || *known
	read := func() (any, error) {
		req := object{"sessionId": sessionID}
		if full {
			req["attachment"] = ref.reference()
		} else {
			req["attachmentId"] = ref.AttachmentID
		}
		return c.Call(ctx, "session/attachment", object{"request": req})
	}
	value, err := read()
	// Only a gateway signature mismatch means the pre-reference endpoint.
	if problem, ok := errors.AsType[*RemoteError](err); ok && known == nil && (problem.Code == "gateway/arguments-invalid" || problem.Code == "gateway/input-invalid") {
		full = false
		value, err = read()
	}
	if err != nil {
		return Image{}, err
	}
	image, err := ref.image(obj(value))
	if err == nil && m != nil && known == nil {
		c.mu.Lock()
		if m == c.mux && m.fullAttachment == nil {
			m.fullAttachment = &full
		}
		c.mu.Unlock()
	}
	return image, err
}

func (a Attachment) image(value object) (Image, error) {
	ref := obj(value["attachment"])
	data := str(value["data"])
	raw, err := base64.StdEncoding.Strict().DecodeString(data)
	if err != nil || ref["attachmentId"] != a.AttachmentID {
		return Image{}, errProtocol
	}
	if size, ok := integer(ref["bytes"]); ok && size != int64(len(raw)) || a.Bytes != 0 && a.Bytes != int64(len(raw)) {
		return Image{}, errProtocol
	}
	media := http.DetectContentType(raw)
	switch media {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return Image{}, errProtocol
	}
	if ref["mediaType"] != media || a.MediaType != "" && a.MediaType != media {
		return Image{}, errProtocol
	}
	return Image{Data: data, Name: a.Name, MediaType: media}, nil
}
