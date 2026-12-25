package wire

import (
	"bytes"
	"encoding/binary"
	"time"
)

// DSHF wraps plaintext before Noise. RTCH wraps ciphertext on DataChannels.
type chunkFormat struct {
	magic         string
	header, chunk int
}

var (
	dshf = chunkFormat{"DSHF\x01", 17, 48 << 10}
	rtch = chunkFormat{"RTCH", 12, 8 << 10}
	be   = binary.BigEndian
)

type splitter struct {
	format chunkFormat
	next   uint32
}

func (s *splitter) each(b []byte, send func([]byte) error) error {
	f := s.format
	if len(b) <= f.chunk {
		return send(b)
	}
	s.next++
	if s.next == 0 {
		s.next = 1
	}
	total := (len(b) + f.chunk - 1) / f.chunk
	for i := 0; i < total; i++ {
		chunk := b[i*f.chunk : min((i+1)*f.chunk, len(b))]
		buf := make([]byte, f.header+len(chunk))
		h := buf[copy(buf, f.magic):]
		be.PutUint32(h, s.next)
		be.PutUint16(h[4:], uint16(i))
		be.PutUint16(h[6:], uint16(total))
		if f == dshf {
			be.PutUint32(h[8:], uint32(len(b)))
		}
		copy(buf[f.header:], chunk)
		if err := send(buf); err != nil {
			return err
		}
	}
	return nil
}

type assembly struct {
	total, size int
	data        []byte
	updated     time.Time
}

type joiner struct {
	format chunkFormat
	active map[uint32]*assembly
}

func (j *joiner) add(b []byte, limit int) ([]byte, error) {
	f := j.format
	if !bytes.HasPrefix(b, []byte(f.magic[:4])) {
		if len(b) > limit {
			return nil, invalid()
		}
		return b, nil
	}
	if len(b) < f.header || !bytes.HasPrefix(b, []byte(f.magic)) {
		return nil, invalid()
	}
	h := b[len(f.magic):]
	id := be.Uint32(h)
	index, total := int(be.Uint16(h[4:])), int(be.Uint16(h[6:]))
	data := b[f.header:]
	if id == 0 || total < 2 || index >= total || len(data) == 0 || len(data) > f.chunk || index+1 < total && len(data) != f.chunk {
		return nil, invalid()
	}
	size := total * f.chunk
	if f == dshf {
		size = int(be.Uint32(h[8:]))
		if size <= f.chunk || size > limit || (size+f.chunk-1)/f.chunk != total || index+1 == total && index*f.chunk+len(data) != size {
			return nil, invalid()
		}
	} else if size > limit {
		return nil, invalid()
	}
	reserved := size
	now := time.Now()
	for k, a := range j.active {
		if f == rtch && now.Sub(a.updated) > 30*time.Second {
			delete(j.active, k)
			continue
		}
		reserved += a.size
	}
	if j.active == nil {
		j.active = map[uint32]*assembly{}
	}
	a := j.active[id]
	if a == nil {
		if index != 0 || len(j.active) >= 8 || reserved > 32<<20 {
			return nil, invalid()
		}
		a = &assembly{total: total, size: size, data: make([]byte, 0, size)}
		j.active[id] = a
	}
	if a.total != total || a.size != size || index*f.chunk != len(a.data) {
		return nil, invalid()
	}
	a.data = append(a.data, data...)
	a.updated = now
	if index+1 < total {
		return nil, nil
	}
	delete(j.active, id)
	return a.data, nil
}
