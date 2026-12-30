package companionlight

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

var direct = http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Stream uses a single request. A partial reply or missing usage cannot
// authorize a resend. The owner receives only visible text and token counts.
func Stream(ctx context.Context, mind Mind, system string, history []Line, emit func(string)) (Usage, error) {
	return stream(ctx, mind, system, history, emit, 30*time.Second, 45*time.Second, 2*time.Second)
}

func stream(ctx context.Context, mind Mind, system string, history []Line, emit func(string), headers, idle, note time.Duration) (Usage, error) {
	if err := ctx.Err(); err != nil {
		return Usage{}, err
	}
	call, abort := context.WithCancel(ctx)
	defer abort()
	req, err := request(call, mind, system, history)
	if err != nil {
		return Usage{}, err
	}
	answer := reply{openAI: mind.API == OpenAICompletions, emit: emit}
	timer := time.AfterFunc(headers, abort)
	defer timer.Stop()
	res, err := direct.Do(req)
	timer.Stop()
	if err == nil {
		defer res.Body.Close()
		answer.HTTPStatus = res.StatusCode
		if res.StatusCode != http.StatusOK {
			timer.Reset(note)
			data, _ := io.ReadAll(io.LimitReader(res.Body, 512))
			answer.Terminal = "http_error"
			err = refusal(res.StatusCode, string(data))
		} else {
			err = answer.read(call, res.Body, func() { timer.Reset(idle) })
		}
	} else {
		err = ErrNetwork
	}
	switch {
	case ctx.Err() != nil:
		answer.Terminal, answer.Complete = "cancelled", false
		err = ctx.Err()
	case err != nil && answer.Terminal == "":
		answer.Terminal = "network_error"
	}
	return answer.Usage, err
}

const maxEventBytes = 192 * 1024

// Count UTF-8 wire bytes before allocating an unbounded line. Field endings
// count, including both bytes of a CRLF. Comments have a separate line cap.
type eventReader struct {
	*bufio.Reader
	size        int
	cr, fieldCR bool
}

func (r *eventReader) line() (string, error) {
	var line []byte
	for {
		b, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		if r.cr {
			r.cr = false
			if b == '\n' {
				if r.fieldCR {
					r.size++
					if r.size > maxEventBytes {
						return "", ErrServer
					}
				}
				continue
			}
		}
		if b == '\r' || b == '\n' {
			field := len(line) > 0 && line[0] != ':'
			r.cr, r.fieldCR = b == '\r', field
			if len(line) == 0 {
				r.size = 0
			} else if field {
				r.size++
				if r.size > maxEventBytes {
					return "", ErrServer
				}
			}
			if !utf8.Valid(line) {
				return "", ErrNetwork
			}
			return string(line), nil
		}
		line = append(line, b)
		if line[0] != ':' {
			r.size++
		}
		if len(line) > maxEventBytes || r.size > maxEventBytes {
			return "", ErrServer
		}
	}
}

func (s *reply) read(ctx context.Context, body io.Reader, renew func()) error {
	r := eventReader{Reader: bufio.NewReader(body)}
	var data []string
	for first := true; !s.Complete; first = false {
		renew()
		line, err := r.line()
		if ctx.Err() != nil {
			return ErrNetwork
		}
		switch err {
		case nil:
		case io.EOF:
			// EOF cannot seal a trailing SSE event. A previous OpenAI
			// finish_reason, however, already ended the reply.
			if s.openAI && s.finished {
				s.closeOpenAI()
				return nil
			}
			s.Terminal = "incomplete"
			return ErrNetwork
		case ErrServer:
			s.Terminal = "provider_error"
			return ErrServer
		default:
			return ErrNetwork
		}
		if first {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		switch {
		case line == "data":
			data = append(data, "")
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(line[5:], " "))
		case line == "" && len(data) > 0:
			if err := s.consume(strings.Join(data, "\n")); err != nil {
				s.Terminal = "provider_error"
				return err
			}
			data = nil
		}
	}
	return nil
}
