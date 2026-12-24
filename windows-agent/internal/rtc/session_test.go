package rtc

import (
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestWebRTCSessionOfferAnswerAndDataChannel(t *testing.T) {
	// Client PeerConnection (simulates Android)
	clientPC, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("client NewPeerConnection: %v", err)
	}
	defer clientPC.Close()

	if _, err := clientPC.AddTransceiverFromKind(
		webrtc.RTPCodecTypeVideo,
		webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly},
	); err != nil {
		t.Fatalf("AddTransceiver: %v", err)
	}

	dc, err := clientPC.CreateDataChannel("control", nil)
	if err != nil {
		t.Fatalf("CreateDataChannel: %v", err)
	}

	dcOpened := make(chan struct{})
	dc.OnOpen(func() {
		close(dcOpened)
	})

	var sess *Session
	clientPC.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil && sess != nil {
			_ = sess.AddICECandidate(c.ToJSON())
		}
	})

	sess, err = NewSession(
		"test-sess-1",
		"client-1",
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		func(cand webrtc.ICECandidateInit) {
			_ = clientPC.AddICECandidate(cand)
		},
		nil,
	)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	offer, err := clientPC.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	if err := clientPC.SetLocalDescription(offer); err != nil {
		t.Fatalf("SetLocalDescription: %v", err)
	}

	answerSDP, err := sess.AcceptOffer(offer.SDP)
	if err != nil {
		t.Fatalf("AcceptOffer: %v", err)
	}
	if err := clientPC.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  answerSDP,
	}); err != nil {
		t.Fatalf("client SetRemoteDescription: %v", err)
	}

	select {
	case <-dcOpened:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for WebRTC control DataChannel to open")
	}

	if err := dc.SendText(`{"type":"mouse_move","x":0.5,"y":0.5}`); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	t.Log("WebRTC PeerConnection + ICE + DTLS + control DataChannel established and verified")
}
