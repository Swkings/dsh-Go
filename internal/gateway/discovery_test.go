package gateway

import (
	"encoding/json"
	"net"
	"testing"
	"time"
)

func TestDiscoverSavedHost(t *testing.T) {
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	server.SetDeadline(time.Now().Add(4 * time.Second))
	key := computerID(make([]byte, 32))
	done := make(chan bool, 1)
	go func() {
		var buf [1024]byte
		n, address, err := server.ReadFromUDP(buf[:])
		var probe map[string]any
		if err != nil || json.Unmarshal(buf[:n], &probe) != nil || len(probe) != 2 || probe["dshgo"] != float64(1) || probe["find"] != key {
			done <- false
			return
		}
		for _, response := range []string{
			`{"dshgo":1,"here":"other","port":9977}`,
			`{"dshgo":1,"here":"` + key + `","port":65536}`,
			`{"dshgo":1,"here":"` + key + `","host":"ignored","port":37001}`,
		} {
			if _, err := server.WriteToUDP([]byte(response), address); err != nil {
				done <- false
				return
			}
		}
		done <- true
	}()
	got, err := findAddress(t.Context(), key, server.LocalAddr().(*net.UDPAddr))
	if !<-done || err != nil || got != "127.0.0.1:37001" {
		t.Fatal("discovery contract", err)
	}
}
