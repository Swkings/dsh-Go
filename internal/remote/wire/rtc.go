package wire

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/pion/logging"
	"github.com/pion/webrtc/v4"
)

type rtcChannel struct {
	peer *webrtc.PeerConnection
	data *webrtc.DataChannel
	out  splitter
	low  chan struct{}
	done <-chan struct{}
}

func (r *rtcChannel) close() { _ = r.peer.Close() }

func (r *rtcChannel) send(ctx context.Context, b []byte) error {
	return r.out.each(b, func(chunk []byte) error {
		for r.data.BufferedAmount() > 1<<20 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-r.done:
				return failed()
			case <-r.low:
			}
		}
		if r.data.Send(chunk) != nil {
			return failed()
		}
		return nil
	})
}

func (l *link) openRTC(ctx context.Context, cfg Config, preferred []string, ack, accepted object) error {
	iceCtx, stop := context.WithTimeout(ctx, 4*time.Second)
	servers, _ := cfg.ICE(iceCtx, l.id)
	stop()
	opts := webrtc.Configuration{}
	allowTurn := slices.Contains(preferred, "turn")
	for _, server := range servers {
		var urls []string
		for _, u := range server.URLs {
			if allowTurn || strings.HasPrefix(strings.ToLower(u), "stun") {
				urls = append(urls, u)
			}
		}
		if len(urls) > 0 {
			opts.ICEServers = append(opts.ICEServers, webrtc.ICEServer{URLs: urls, Username: server.Username, Credential: server.Credential})
		}
	}
	if preferred[0] == "turn" {
		opts.ICETransportPolicy = webrtc.ICETransportPolicyRelay
	}
	ms := positive(accepted["webrtcFallbackTimeoutMs"], 1<<31-1)
	if ms == 0 {
		ms = positive(ack["webrtcFallbackTimeoutMs"], 1<<31-1)
	}
	if ms == 0 {
		ms = 5000
	}
	attempt, cancel := context.WithTimeout(ctx, time.Duration(min(ms, 15000))*time.Millisecond)
	defer cancel()
	// ICE diagnostics include candidate addresses and may include credentials.
	settings := webrtc.SettingEngine{LoggerFactory: &logging.DefaultLoggerFactory{Writer: io.Discard}}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(settings)).NewPeerConnection(opts)
	if err != nil {
		return nil
	}
	defer func() {
		if l.direct == nil {
			pc.Close()
		}
	}()
	dc, err := pc.CreateDataChannel("dsh", nil)
	if err != nil {
		return nil
	}
	r := &rtcChannel{peer: pc, data: dc, out: splitter{format: rtch}, low: make(chan struct{}, 1), done: l.client.Done()}
	dc.SetBufferedAmountLowThreshold(512 << 10)
	dc.OnBufferedAmountLow(func() {
		select {
		case r.low <- struct{}{}:
		default:
		}
	})
	open, closed := make(chan struct{}, 1), make(chan struct{}, 1)
	lost := func() {
		select {
		case closed <- struct{}{}:
		default:
		}
	}
	dc.OnOpen(func() { open <- struct{}{} })
	dc.OnClose(lost)
	dc.OnError(func(error) { lost() })
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		if m.IsString {
			lost()
			return
		}
		l.push(packet{data: m.Data})
	})
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateFailed || s == webrtc.PeerConnectionStateClosed {
			lost()
		}
	})
	local := make(chan webrtc.ICECandidateInit, 16)
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		select {
		case local <- c.ToJSON():
		case <-attempt.Done():
		}
	})
	offer, err := pc.CreateOffer(nil)
	if err != nil || pc.SetLocalDescription(offer) != nil {
		return nil
	}
	if err = l.signal(ctx, "signal.offer", object{"sdp": offer.SDP}); err != nil {
		return err
	}
	var early []webrtc.ICECandidateInit
	for {
		select {
		case <-attempt.Done():
			return ctx.Err()
		case <-closed:
			return nil
		case <-open:
			mode := path(pc, preferred)
			if !slices.Contains(preferred, mode) {
				return nil
			}
			l.direct = r
			l.client.transport = mode
			go func() {
				select {
				case <-closed:
					l.push(packet{err: failed()})
				case <-r.done:
				}
			}()
			return nil
		case candidate := <-local:
			if err = l.signal(ctx, "signal.ice", object{"candidate": candidate}); err != nil {
				return err
			}
		case m := <-l.in:
			ok, err := l.check(ctx, m)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			switch m.Type {
			case "signal.answer":
				answer := webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: str(m.Payload["sdp"])}
				if pc.SetRemoteDescription(answer) != nil {
					return nil
				}
				for _, candidate := range early {
					_ = pc.AddICECandidate(candidate)
				}
				early = nil
			case "signal.ice":
				b, _ := json.Marshal(m.Payload["candidate"])
				var candidate webrtc.ICECandidateInit
				if json.Unmarshal(b, &candidate) != nil || candidate.Candidate == "" {
					continue
				}
				if pc.RemoteDescription() == nil {
					early = append(early, candidate)
				} else {
					_ = pc.AddICECandidate(candidate)
				}
			default:
				return invalid()
			}
		}
	}
}

func path(pc *webrtc.PeerConnection, preferred []string) string {
	pair, err := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
	if err == nil && pair != nil {
		if pair.Local.Typ == webrtc.ICECandidateTypeRelay || pair.Remote.Typ == webrtc.ICECandidateTypeRelay {
			return "turn"
		}
		if pair.Local.Typ == webrtc.ICECandidateTypeHost && pair.Remote.Typ == webrtc.ICECandidateTypeHost && slices.Contains(preferred, "lan") {
			return "lan"
		}
	}
	return "p2p"
}
