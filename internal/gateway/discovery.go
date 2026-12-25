package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"
)

var discovery = &net.UDPAddr{IP: net.IPv4bcast, Port: 47115}

// A discovery response is only an address hint. It cannot change the pinned
// host key or select a different relay.
func findAddress(ctx context.Context, key string, target *net.UDPAddr) (string, error) {
	unavailable := errors.New("gateway/discovery-unavailable")
	socket, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return "", unavailable
	}
	defer socket.Close()
	stop := context.AfterFunc(ctx, func() { socket.Close() })
	defer stop()
	request, _ := json.Marshal(map[string]any{"dshgo": 1, "find": key})
	var packet [1024]byte
	// The Dart client asks twice to allow for a dropped broadcast.
	for range 2 {
		socket.SetDeadline(time.Now().Add(time.Second))
		if _, err := socket.WriteToUDP(request, target); err != nil {
			return "", unavailable
		}
		for {
			n, from, err := socket.ReadFromUDP(packet[:])
			if err != nil {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
					break
				}
				return "", unavailable
			}
			var reply struct {
				DSHGo int
				Here  string
				Port  uint16
			}
			if json.Unmarshal(packet[:n], &reply) == nil && reply.DSHGo == 1 && reply.Here == key && reply.Port != 0 {
				return (&net.TCPAddr{IP: from.IP, Port: int(reply.Port)}).String(), nil
			}
		}
	}
	return "", errors.New("gateway/not-found")
}
