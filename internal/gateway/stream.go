package gateway

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"sync"
	"time"
)

// Wire constants match runtime/agent-host/lib/gateway/wire.js. Credit belongs
// to each stream separately, so an unread response cannot stall the others.
const (
	open byte = iota
	data
	end
	reset
	credit
	ping
	pong

	window = 256 << 10
	chunk  = 16 << 10
)

type stream struct {
	session         *Session
	id              uint32
	cond            *sync.Cond
	input           bytes.Buffer
	sendCredit      int
	remoteEnd       bool
	err             error
	readBy, writeBy time.Time
}

func (s *Session) Dial(service string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.mu.Lock()
		if s.streams == nil {
			s.mu.Unlock()
			return nil, net.ErrClosed
		}
		st := &stream{session: s, id: s.next, cond: sync.NewCond(new(sync.Mutex)), sendCredit: window}
		s.next += 2
		s.streams[st.id] = st
		s.mu.Unlock()
		content, _ := json.Marshal(map[string]string{"service": service})
		if err := s.send(open, st.id, content); err != nil {
			return nil, err
		}
		return st, nil
	}
}

func (st *stream) handle(kind byte, body []byte) {
	st.cond.L.Lock()
	switch {
	case kind == data && !st.remoteEnd && len(body)+st.input.Len() <= window:
		st.input.Write(body)
	case kind == credit && len(body) == 4:
		st.sendCredit += int(binary.BigEndian.Uint32(body))
	case kind == end:
		st.remoteEnd = true
	default:
		st.cond.L.Unlock()
		if kind == reset {
			st.shutdown(io.ErrUnexpectedEOF)
		} else {
			st.Close()
		}
		return
	}
	st.cond.Broadcast()
	st.cond.L.Unlock()
}

func (st *stream) wait(deadline time.Time) error {
	if !deadline.IsZero() {
		if time.Until(deadline) <= 0 {
			return os.ErrDeadlineExceeded
		}
		timer := time.AfterFunc(time.Until(deadline), func() {
			st.cond.L.Lock()
			st.cond.Broadcast()
			st.cond.L.Unlock()
		})
		defer timer.Stop()
	}
	st.cond.Wait()
	return nil
}

func (st *stream) Read(buf []byte) (int, error) {
	st.cond.L.Lock()
	for st.input.Len() == 0 && st.err == nil && !st.remoteEnd {
		if err := st.wait(st.readBy); err != nil {
			st.cond.L.Unlock()
			return 0, err
		}
	}
	n, err := st.input.Read(buf)
	if n == 0 && st.err != nil {
		err = st.err
	}
	st.cond.L.Unlock()
	if n > 0 {
		st.session.send(credit, st.id, binary.BigEndian.AppendUint32(nil, uint32(n)))
	}
	return n, err
}

func (st *stream) Write(buf []byte) (int, error) {
	written := 0
	for written < len(buf) {
		st.cond.L.Lock()
		for st.sendCredit == 0 && st.err == nil {
			if err := st.wait(st.writeBy); err != nil {
				st.cond.L.Unlock()
				return written, err
			}
		}
		if err := st.err; err != nil {
			st.cond.L.Unlock()
			return written, err
		}
		n := min(chunk, st.sendCredit, len(buf)-written)
		st.sendCredit -= n
		st.cond.L.Unlock()
		if err := st.session.send(data, st.id, buf[written:written+n]); err != nil {
			return written, err
		}
		written += n
	}
	return written, nil
}

func (st *stream) shutdown(err error) bool {
	st.cond.L.Lock()
	if st.err != nil {
		st.cond.L.Unlock()
		return false
	}
	st.err = err
	st.cond.Broadcast()
	st.cond.L.Unlock()
	st.session.mu.Lock()
	delete(st.session.streams, st.id)
	st.session.mu.Unlock()
	return true
}

func (st *stream) Close() error {
	if st.shutdown(net.ErrClosed) {
		return st.session.send(reset, st.id, nil)
	}
	return nil
}

func (st *stream) LocalAddr() net.Addr                { return st.session.socket.LocalAddr() }
func (st *stream) RemoteAddr() net.Addr               { return st.session.socket.RemoteAddr() }
func (st *stream) SetDeadline(t time.Time) error      { return st.deadlines(&t, &t) }
func (st *stream) SetReadDeadline(t time.Time) error  { return st.deadlines(&t, nil) }
func (st *stream) SetWriteDeadline(t time.Time) error { return st.deadlines(nil, &t) }
func (st *stream) deadlines(read, write *time.Time) error {
	st.cond.L.Lock()
	defer st.cond.L.Unlock()
	if read != nil {
		st.readBy = *read
	}
	if write != nil {
		st.writeBy = *write
	}
	st.cond.Broadcast()
	return st.err
}
