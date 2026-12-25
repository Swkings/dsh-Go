package host

import "net/http"

// The paired transport opens an encrypted "agents" stream. The address is a
// virtual HTTP authority and must never be used to dial the local computer.
func NewRemote(token string, transport *http.Transport) *Client {
	return &Client{endpoint: "http://127.0.0.1", token: token,
		http: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
