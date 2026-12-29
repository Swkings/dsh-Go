package mobile

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"unicode/utf8"
)

type PetAskRequest struct {
	Audio    string `json:"audio"`
	Action   string `json:"action"`
	Offer    string `json:"offer"`
	Text     string `json:"text"`
	EventID  string `json:"eventId"`
	Decision string `json:"decision"`
	Index    int    `json:"index"`
}

type PetPending struct {
	EventID string   `json:"eventId"`
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	Choices []string `json:"choices,omitempty"`
}

type PetAskReply struct {
	CanAppend    bool        `json:"canAppend,omitempty"`
	Dictation    bool        `json:"dictation,omitempty"`
	SpeechFrames int         `json:"speechFrames,omitempty"`
	Transcript   string      `json:"transcript,omitempty"`
	Computers    []string    `json:"computers,omitempty"`
	Preview      string      `json:"preview,omitempty"`
	Reply        string      `json:"reply,omitempty"`
	Offer        string      `json:"offer,omitempty"`
	Title        string      `json:"title,omitempty"`
	Host         string      `json:"host,omitempty"`
	Issue        string      `json:"issue,omitempty"`
	New          bool        `json:"new"`
	Pending      *PetPending `json:"pending,omitempty"`
}

type petEndpoint struct {
	ctx    context.Context
	handle func(context.Context, PetAskRequest) PetAskReply
}

var petWindow atomic.Pointer[petEndpoint]

// The process can outlive the Activity. A retired service cannot clear a
// newer binding, and outstanding RPCs follow the service that accepted them.
func BindPetAsk(handle func(context.Context, PetAskRequest) PetAskReply) func() {
	ctx, cancel := context.WithCancel(context.Background())
	endpoint := &petEndpoint{ctx, handle}
	petWindow.Store(endpoint)
	return func() {
		petWindow.CompareAndSwap(endpoint, nil)
		cancel()
	}
}

func petExchange(input []byte) []byte {
	// Absence or null must never choose the first answer or computer.
	req := PetAskRequest{Index: -1}
	if !utf8.Valid(input) || json.Unmarshal(input, &req) != nil || req.Action == "" ||
		(req.Decision == "answer" || req.Action == "chooseComputer") && req.Index < 0 {
		return []byte(`{"issue":"invalid"}`)
	}
	endpoint := petWindow.Load()
	if endpoint == nil {
		return []byte(`{"issue":"offline"}`)
	}
	result := endpoint.handle(endpoint.ctx, req)
	if endpoint.ctx.Err() != nil {
		return []byte(`{"issue":"stale"}`)
	}
	data, _ := json.Marshal(result)
	return data
}
