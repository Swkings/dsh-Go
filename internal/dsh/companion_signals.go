package dsh

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const signalPath = companionPath + "/signals"

var (
	signalGeneration     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	errSignalCapacity    = errors.New("companion/signals-capacity")
	errSignalUnavailable = errors.New("companion/unavailable")
	errSignalFailure     = errors.New("companion/request-failed")
)

func (c *Client) signalMux() *mux {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.mux; m != nil {
		select {
		case <-m.ready:
			return m
		default:
		}
	}
	return nil
}

func signalReason(reason any) bool {
	return reason == "engine-unavailable" || reason == "producer-unavailable"
}

func parseSignalCapability(raw []byte) (object, error) {
	doc := signalDocument(raw)
	available, ok := doc["available"].(bool)
	generation := str(doc["generation"])
	kinds := list(doc["kinds"])
	if !signalFields(doc, "v", "generation", "available", "reason", "kinds", "maxEventBytes", "replay", "counts", "devicePower", "notifications") ||
		!signalGeneration.MatchString(generation) || !ok || doc["maxEventBytes"] != json.Number("1024") ||
		doc["replay"] != false || doc["counts"] != false || kinds == nil ||
		(available && (len(kinds) != 1 || kinds[0] != "run.result" || doc["reason"] != nil)) ||
		(!available && (len(kinds) != 0 || !signalReason(doc["reason"]))) {
		return nil, errProtocol
	}
	for _, name := range []string{"devicePower", "notifications"} {
		field := obj(doc[name])
		if len(field) != 1 || field["available"] != false {
			return nil, errProtocol
		}
	}
	return object{"available": available, "generation": generation, "reason": str(doc["reason"])}, nil
}

func readSignalBody(res *http.Response) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil || len(data) > 4096 {
		return nil, errProtocol
	}
	return data, nil
}

// Probing never creates a mux or a server-side observer.
func (c *Client) companionSignals(ctx context.Context) (map[string]any, error) {
	unavailable := object{"available": false, "generation": "", "reason": "unsupported"}
	if c.paired || c.tunnel != nil {
		return unavailable, nil
	}
	ctx, stop := c.scoped(ctx)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	res, err := c.request(ctx, http.MethodGet, signalPath, nil)
	if err != nil {
		return nil, errSignalFailure
	}
	defer res.Body.Close()
	data, err := readSignalBody(res)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound {
		var problem object
		message := strings.TrimSuffix(string(data), "\n")
		if message == "Not Found" || message == "Not found" ||
			(json.Unmarshal(data, &problem) == nil && obj(problem["error"])["code"] == "companion/not-found") {
			return unavailable, nil
		}
		return nil, errSignalFailure
	}
	if res.StatusCode != http.StatusOK {
		return nil, companionFailure(&HTTPError{res.StatusCode})
	}
	cap, err := parseSignalCapability(data)
	if err == nil && cap["available"] == true && c.signalMux() == nil {
		cap["available"], cap["reason"] = false, "mux-unavailable"
	}
	return cap, err
}

// Confirm capability on the authenticated connection. The WebView can request
// consent for a generation, but cannot supply the capability or any event.
func (c *Client) WatchCompanionSignals(ctx context.Context, generation string, emit func(map[string]any)) error {
	m := c.signalMux()
	if m == nil || !signalGeneration.MatchString(generation) {
		return errSignalUnavailable
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	cap, err := c.companionSignals(ctx)
	if err != nil {
		return err
	}
	if cap["available"] != true || cap["generation"] != generation || c.signalMux() != m {
		return errSignalUnavailable
	}

	events := make(chan *signalRun)
	ended := make(chan error, 1)
	go func() {
		ended <- c.readSignalStream(ctx, generation, events)
	}()
	var feed signalFeed
	for {
		var expire <-chan time.Time
		if len(feed.slots) > 0 {
			expire = time.After(time.Until(feed.slots[0].expires))
		}
		select {
		case <-ctx.Done():
			return errSignalUnavailable
		case <-m.done:
			return errSignalUnavailable
		case err := <-ended:
			return err
		case <-expire:
			feed.prune(time.Now())
		case run := <-events:
			if c.signalMux() != m || ctx.Err() != nil {
				return errSignalUnavailable
			}
			if run == nil {
				emit(object{"type": "ready"})
				continue
			}
			changed, err := feed.add(time.Now(), run)
			if err != nil {
				return err
			}
			if !changed {
				continue
			}
		}
		if c.signalMux() == m && ctx.Err() == nil {
			emit(feed.snapshot())
		}
	}
}

func (c *Client) readSignalStream(ctx context.Context, generation string, events chan<- *signalRun) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	client := *c.http
	client.Timeout = 0
	// A stale pooled connection can cause net/http to retry a GET.
	client.Transport = client.Transport.(*http.Transport).Clone()
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+signalPath+"/stream", nil)
	if err != nil {
		return errSignalFailure
	}
	req.AddCookie(c.cookie)
	req.Header.Set("Accept", "text/event-stream")
	req.Close = true
	idle := time.AfterFunc(8*time.Second, cancel)
	defer idle.Stop()
	res, err := client.Do(req)
	if err != nil {
		return errSignalFailure
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		if data, err := readSignalBody(res); err == nil {
			var doc object
			if json.Unmarshal(data, &doc) == nil && obj(doc["error"])["code"] == "companion/signals-capacity" {
				return errSignalCapacity
			}
		}
		return companionFailure(&HTTPError{res.StatusCode})
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind != "text/event-stream" {
		return errProtocol
	}
	reader := bufio.NewReaderSize(res.Body, 2049)
	frame := signalFrame{generation: generation}
	for {
		idle.Reset(45 * time.Second)
		line, err := reader.ReadSlice('\n')
		if err != nil && (len(line) > 2048 || frame.size+len(line) > 4096) {
			return errProtocol
		}
		if err != nil {
			return errSignalFailure
		}
		run, complete, err := frame.line(line)
		if err != nil {
			return err
		}
		if complete {
			select {
			case events <- run:
			case <-ctx.Done():
				return errSignalUnavailable
			}
		}
	}
}

type signalFrame struct {
	generation string
	ready      bool
	size       int
	fields     map[string]string
}

// Accept only the bridge's single-line frames. A second ready, retry or id
// inherited from a previous event must not re-authorize the subscription.
func (f *signalFrame) line(raw []byte) (*signalRun, bool, error) {
	f.size += len(raw)
	if f.size > 4096 || !utf8.Valid(raw) {
		return nil, false, errProtocol
	}
	line := strings.TrimSuffix(string(raw[:len(raw)-1]), "\r")
	if strings.HasPrefix(line, ":") {
		return nil, false, nil
	}
	if line != "" {
		key, value, found := strings.Cut(line, ":")
		_, exists := f.fields[key]
		if !found || exists || (key != "event" && key != "id" && key != "data") {
			return nil, false, errProtocol
		}
		if f.fields == nil {
			f.fields = make(map[string]string, 3)
		}
		f.fields[key] = strings.TrimPrefix(value, " ")
		return nil, false, nil
	}
	fields := f.fields
	f.size, f.fields = 0, nil
	if len(fields) == 0 {
		return nil, false, nil
	}
	if len(fields["data"]) > 1024 {
		return nil, false, errProtocol
	}
	doc := signalDocument([]byte(fields["data"]))
	if doc["generation"] != f.generation {
		return nil, false, errProtocol
	}
	switch fields["event"] {
	case "companion/ready":
		if !f.ready && len(fields) == 2 && len(doc) == 2 {
			f.ready = true
			return nil, true, nil
		}
	case "companion/unavailable":
		if f.ready && len(doc) == 3 && signalReason(doc["reason"]) {
			return nil, false, errSignalUnavailable
		}
	case "companion/run-result":
		if f.ready {
			run, err := decodeRun(doc, fields["id"])
			return run, err == nil, err
		}
	}
	return nil, false, errProtocol
}
