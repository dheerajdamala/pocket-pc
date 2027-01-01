package rtc

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/pocketpc/windows-agent/internal/apps"
	"github.com/pocketpc/windows-agent/internal/audio"
	"github.com/pocketpc/windows-agent/internal/camera"
	"github.com/pocketpc/windows-agent/internal/capture"
	"github.com/pocketpc/windows-agent/internal/clipboard"
	"github.com/pocketpc/windows-agent/internal/encoder"
	"github.com/pocketpc/windows-agent/internal/files"
	"github.com/pocketpc/windows-agent/internal/input"
	"github.com/pocketpc/windows-agent/internal/monitoring"
	"github.com/pocketpc/windows-agent/internal/privacy"
	"github.com/pocketpc/windows-agent/internal/signaling"
	"github.com/pocketpc/windows-agent/internal/terminal"
)

type SessionStats struct {
	Type         string  `json:"type"`
	CaptureFPS   float64 `json:"capture_fps"`
	EncodeFPS    float64 `json:"encode_fps"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	Codec        string  `json:"codec"`
	ICEType      string  `json:"ice_type"`
	MonitorCount int     `json:"monitor_count"`
	MonitorIndex int     `json:"monitor_index"`
	VideoSource  string  `json:"video_source,omitempty"`
	PrivacyMode  bool    `json:"privacy_mode,omitempty"`
}

type Session struct {
	ID         string
	PeerID     string
	pc         *webrtc.PeerConnection
	videoTrack *webrtc.TrackLocalStaticSample
	audioTrack *webrtc.TrackLocalStaticSample
	controlDC  *webrtc.DataChannel
	filesDC    *webrtc.DataChannel
	termDC     *webrtc.DataChannel
	appsDC     *webrtc.DataChannel
	systemDC   *webrtc.DataChannel
	filesSvc   *files.Service
	termMgr    *terminal.Manager
	appsSvc    *apps.Service
	monSvc     *monitoring.Service
	clipSvc    *clipboard.Service
	audioSvc   *audio.Service
	logger     *slog.Logger
	injector   *input.Injector
	limiter    *input.RateLimiter

	cancel     context.CancelFunc
	streamDone chan struct{}
	mu         sync.Mutex
	closed     bool

	captureFrames atomic.Uint64
	encodeFrames  atomic.Uint64
	iceType       atomic.Value
	targetMonitor atomic.Int32
	activeMonitor atomic.Int32
	monitorCount  atomic.Int32
	targetMaxW    atomic.Int32
	targetBitrate atomic.Int32
	videoSource   atomic.Value // "desktop" or "camera"
	cameraDevice  atomic.Value // selected DirectShow webcam name
	camStream     *camera.Stream
	privacyOv     *privacy.Overlay
}

func NewSession(
	sessionID string,
	peerID string,
	iceServers []signaling.ICEServer,
	filesSvc *files.Service,
	termMgr *terminal.Manager,
	appsSvc *apps.Service,
	monSvc *monitoring.Service,
	clipSvc *clipboard.Service,
	logger *slog.Logger,
	onICECandidate func(cand webrtc.ICECandidateInit),
	onClosed func(reason string),
) (*Session, error) {
	if logger == nil {
		logger = slog.Default()
	}

	var rtcICEServers []webrtc.ICEServer
	for _, s := range iceServers {
		rtcICEServers = append(rtcICEServers, webrtc.ICEServer{
			URLs:       s.URLs,
			Username:   s.Username,
			Credential: s.Credential,
		})
	}
	if len(rtcICEServers) == 0 {
		rtcICEServers = append(rtcICEServers, webrtc.ICEServer{
			URLs: []string{"stun:stun.l.google.com:19302"},
		})
	}

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{
		ICEServers: rtcICEServers,
	})
	if err != nil {
		return nil, fmt.Errorf("NewPeerConnection: %w", err)
	}

	videoTrack, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264},
		"video",
		"pocketpc-desktop",
	)
	if err != nil {
		_ = pc.Close()
		return nil, fmt.Errorf("NewTrackLocalStaticSample: %w", err)
	}

	if _, err := pc.AddTrack(videoTrack); err != nil {
		_ = pc.Close()
		return nil, fmt.Errorf("AddTrack: %w", err)
	}

	audioTrack, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2},
		"audio",
		"pocketpc-audio",
	)
	if err != nil {
		_ = pc.Close()
		return nil, fmt.Errorf("NewTrackLocalStaticSample(audio): %w", err)
	}
	if _, err := pc.AddTrack(audioTrack); err != nil {
		_ = pc.Close()
		return nil, fmt.Errorf("AddTrack(audio): %w", err)
	}

	s := &Session{
		ID:         sessionID,
		PeerID:     peerID,
		pc:         pc,
		videoTrack: videoTrack,
		audioTrack: audioTrack,
		filesSvc:   filesSvc,
		termMgr:    termMgr,
		appsSvc:    appsSvc,
		monSvc:     monSvc,
		clipSvc:    clipSvc,
		logger:     logger,
		injector:   input.NewInjector(),
		limiter:    input.NewRateLimiter(180, 360),
		privacyOv:  privacy.New(),
	}
	s.iceType.Store("unknown")
	s.videoSource.Store("desktop")
	s.cameraDevice.Store("")

	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil && onICECandidate != nil {
			onICECandidate(c.ToJSON())
		}
	})

	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		logger.Info("ICE connection state changed", "session_id", sessionID, "state", state.String())
		if state == webrtc.ICEConnectionStateConnected || state == webrtc.ICEConnectionStateCompleted {
			if pair, err := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair(); err == nil && pair != nil {
				s.iceType.Store(pair.Local.Typ.String() + "/" + pair.Remote.Typ.String())
			}
		}
		if state == webrtc.ICEConnectionStateFailed || state == webrtc.ICEConnectionStateClosed {
			s.Close()
			if onClosed != nil {
				onClosed(state.String())
			}
		}
	})

	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		switch dc.Label() {
		case "control":
			s.mu.Lock()
			s.controlDC = dc
			s.mu.Unlock()

			dc.OnOpen(func() {
				logger.Info("control DataChannel opened", "session_id", sessionID)
			})
			dc.OnMessage(func(msg webrtc.DataChannelMessage) {
				if !s.limiter.Allow() {
					return
				}
				ctrl, err := input.ParseAndValidate(msg.Data)
				if err != nil {
					logger.Warn("rejected invalid control message", "err", err)
					return
				}
				if ctrl.Type == "select_monitor" {
					s.targetMonitor.Store(int32(ctrl.Monitor))
					return
				}
				if ctrl.Type == "quality_hint" {
					if ctrl.Width >= 320 && ctrl.Width <= 3840 {
						s.targetMaxW.Store(int32(ctrl.Width))
					}
					if ctrl.Bitrate >= 300 && ctrl.Bitrate <= 20000 {
						s.targetBitrate.Store(int32(ctrl.Bitrate))
					}
					return
				}
				if ctrl.Type == "list_cameras" {
					devs := camera.ListDevices()
					resp := map[string]any{
						"type":          "cameras_list",
						"devices":       devs,
						"active_source": s.videoSource.Load().(string),
						"active_camera": s.cameraDevice.Load().(string),
					}
					if b, err := json.Marshal(resp); err == nil {
						_ = dc.SendText(string(b))
					}
					return
				}
				if ctrl.Type == "set_video_source" {
					s.switchVideoSource(ctrl.Source, ctrl.Device)
					return
				}
				if ctrl.Type == "set_privacy_mode" {
					if err := s.privacyOv.SetEnabled(ctrl.Enabled); err != nil {
						logger.Warn("privacy mode toggle failed", "enabled", ctrl.Enabled, "err", err)
					}
					if b, mErr := json.Marshal(map[string]any{
						"type":    "privacy_mode_changed",
						"enabled": s.privacyOv.IsEnabled(),
					}); mErr == nil {
						_ = dc.SendText(string(b))
					}
					return
				}
				if err := s.injector.Execute(ctrl); err != nil {
					logger.Warn("SendInput failed", "type", ctrl.Type, "err", err)
				}
			})

		case "files":
			s.mu.Lock()
			s.filesDC = dc
			s.mu.Unlock()

			dc.OnOpen(func() {
				logger.Info("files DataChannel opened", "session_id", sessionID)
			})
			dc.OnMessage(func(msg webrtc.DataChannelMessage) {
				if s.filesSvc == nil {
					return
				}
				resp := s.filesSvc.HandleMessage(context.Background(), s.PeerID, s.ID, msg.Data)
				// Backpressure guard before sending response
				for dc.BufferedAmount() > 1024*1024 {
					time.Sleep(5 * time.Millisecond)
				}
				_ = dc.SendText(string(resp))
			})

		case "terminal":
			s.mu.Lock()
			s.termDC = dc
			s.mu.Unlock()

			dc.OnOpen(func() {
				logger.Info("terminal DataChannel opened", "session_id", sessionID)
			})
			dc.OnMessage(func(msg webrtc.DataChannelMessage) {
				if s.termMgr == nil {
					return
				}
				resp := s.termMgr.HandleMessage(s.PeerID, s.ID, msg.Data, func(ev terminal.OutputEvent) {
					if dc.ReadyState() != webrtc.DataChannelStateOpen {
						return
					}
					if b, err := json.Marshal(ev); err == nil {
						for dc.BufferedAmount() > 1024*1024 {
							time.Sleep(5 * time.Millisecond)
						}
						_ = dc.SendText(string(b))
					}
				})
				_ = dc.SendText(string(resp))
			})

		case "apps":
			s.mu.Lock()
			s.appsDC = dc
			s.mu.Unlock()

			dc.OnOpen(func() {
				logger.Info("apps DataChannel opened", "session_id", sessionID)
			})
			dc.OnMessage(func(msg webrtc.DataChannelMessage) {
				if s.appsSvc == nil {
					return
				}
				resp := s.appsSvc.HandleMessage(s.PeerID, s.ID, msg.Data)
				_ = dc.SendText(string(resp))
			})

		case "system":
			s.mu.Lock()
			s.systemDC = dc
			s.mu.Unlock()

			dc.OnOpen(func() {
				logger.Info("system DataChannel opened", "session_id", sessionID)
			})
			dc.OnMessage(func(msg webrtc.DataChannelMessage) {
				var peek struct {
					Op string `json:"op"`
				}
				_ = json.Unmarshal(msg.Data, &peek)
				if len(peek.Op) >= 10 && peek.Op[:10] == "clipboard_" {
					if s.clipSvc != nil {
						_ = dc.SendText(string(s.clipSvc.HandleMessage(s.PeerID, s.ID, msg.Data)))
					}
					return
				}
				if len(peek.Op) >= 6 && peek.Op[:6] == "audio_" {
					if s.audioSvc != nil {
						resp := s.audioSvc.HandleMessage(s.PeerID, s.ID, msg.Data)
						if peek.Op == "audio_set_enabled" {
							if s.audioSvc.Status().Enabled {
								if err := s.audioSvc.StartLoopbackCapture(func(pkt []byte) {
									_ = s.audioTrack.WriteSample(media.Sample{
										Data:     pkt,
										Duration: 20 * time.Millisecond,
									})
								}); err != nil {
									s.logger.Warn("failed to start WASAPI loopback audio", "err", err)
									if b, mErr := json.Marshal(map[string]any{
										"op":    "audio_set_enabled",
										"ok":    false,
										"error": err.Error(),
										"data":  s.audioSvc.Status(),
									}); mErr == nil {
										resp = b
									}
								} else {
									resp = s.audioSvc.HandleMessage(s.PeerID, s.ID, []byte(`{"op":"audio_status","session_id":"`+s.ID+`"}`))
								}
							}
						}
						_ = dc.SendText(string(resp))
					}
					return
				}
				if s.monSvc != nil {
					_ = dc.SendText(string(s.monSvc.HandleMessage(s.PeerID, s.ID, msg.Data)))
				}
			})
		}
	})

	return s, nil
}

func (s *Session) AcceptOffer(offerSDP string) (string, error) {
	if err := s.pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  offerSDP,
	}); err != nil {
		return "", fmt.Errorf("SetRemoteDescription: %w", err)
	}

	answer, err := s.pc.CreateAnswer(nil)
	if err != nil {
		return "", fmt.Errorf("CreateAnswer: %w", err)
	}

	if err := s.pc.SetLocalDescription(answer); err != nil {
		return "", fmt.Errorf("SetLocalDescription: %w", err)
	}

	return answer.SDP, nil
}

func (s *Session) AddICECandidate(cand webrtc.ICECandidateInit) error {
	return s.pc.AddICECandidate(cand)
}

func (s *Session) StartStreaming(parent context.Context, targetFPS int) error {
	if targetFPS <= 0 {
		targetFPS = 30
	}
	ctx, cancel := context.WithCancel(parent)
	capBackend, err := capture.NewCapturer(s.logger)
	if err != nil {
		cancel()
		return err
	}

	done := make(chan struct{})
	s.mu.Lock()
	s.cancel = cancel
	s.streamDone = done
	s.mu.Unlock()

	go func() {
		defer close(done)
		s.streamLoop(ctx, capBackend, targetFPS)
	}()
	return nil
}

func (s *Session) streamLoop(ctx context.Context, capBackend capture.Capturer, targetFPS int) {
	defer capBackend.Close()

	var (
		buf        []byte
		enc        *encoder.H264Encoder
		curW       int
		curH       int
		curMaxW    int
		curBitrate int
		lastLog    = time.Now()
	)
	defer func() {
		if enc != nil {
			_ = enc.Close()
		}
	}()

	frameDur := time.Second / time.Duration(targetFPS)
	ticker := time.NewTicker(frameDur)
	defer ticker.Stop()

	s.monitorCount.Store(int32(capBackend.MonitorCount()))
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s.videoSource.Load().(string) == "camera" {
				if enc != nil {
					_ = enc.Close()
					enc = nil
				}
				if time.Since(lastLog) >= 2*time.Second {
					elapsed := time.Since(lastLog).Seconds()
					encFPS := float64(s.encodeFrames.Swap(0)) / elapsed
					s.captureFrames.Store(0)
					lastLog = time.Now()
					s.sendStats(SessionStats{
						Type:         "session_stats",
						CaptureFPS:   encFPS,
						EncodeFPS:    encFPS,
						Width:        1280,
						Height:       720,
						Codec:        "libx264",
						ICEType:      s.iceType.Load().(string),
						MonitorCount: int(s.monitorCount.Load()),
						MonitorIndex: int(s.activeMonitor.Load()),
						VideoSource:  "camera",
						PrivacyMode:  s.privacyOv.IsEnabled(),
					})
				}
				continue
			}
			wantMon := int(s.targetMonitor.Load())
			curMon := int(s.activeMonitor.Load())
			if wantMon != curMon {
				if err := capBackend.SelectMonitor(wantMon); err == nil {
					s.activeMonitor.Store(int32(wantMon))
				} else {
					s.targetMonitor.Store(int32(curMon))
				}
			}
			w, h, changed, newBuf, err := capBackend.CaptureBGRA(buf)
			buf = newBuf
			if err != nil {
				s.logger.Warn("capture error", "err", err)
				continue
			}
			if w <= 0 || h <= 0 {
				continue
			}
			if changed {
				s.captureFrames.Add(1)
			}

			wantMaxW := int(s.targetMaxW.Load())
			if wantMaxW <= 0 {
				wantMaxW = 1920
			}
			wantBitrate := int(s.targetBitrate.Load())
			if wantBitrate <= 0 {
				wantBitrate = 3500
			}
			if enc == nil || curW != w || curH != h || curMaxW != wantMaxW || curBitrate != wantBitrate {
				if enc != nil {
					_ = enc.Close()
				}
				outW, outH := w, h
				if outW > wantMaxW {
					outH = (outH * wantMaxW) / outW
					outW = wantMaxW
				}
				enc, err = encoder.NewH264Encoder(encoder.Config{
					InWidth:     w,
					InHeight:    h,
					OutWidth:    outW,
					OutHeight:   outH,
					FPS:         targetFPS,
					BitrateKbps: wantBitrate,
				}, s.logger, func(au []byte) {
					s.encodeFrames.Add(1)
					_ = s.videoTrack.WriteSample(media.Sample{
						Data:     au,
						Duration: frameDur,
					})
				})
				if err != nil {
					s.logger.Error("encoder init failed", "err", err)
					return
				}
				curW, curH = w, h
				curMaxW, curBitrate = wantMaxW, wantBitrate
			}

			if len(buf) >= w*h*4 {
				_ = enc.WriteFrame(buf)
			}

			if time.Since(lastLog) >= 2*time.Second {
				elapsed := time.Since(lastLog).Seconds()
				capFPS := float64(s.captureFrames.Swap(0)) / elapsed
				encFPS := float64(s.encodeFrames.Swap(0)) / elapsed
				lastLog = time.Now()

				s.sendStats(SessionStats{
					Type:         "session_stats",
					CaptureFPS:   capFPS,
					EncodeFPS:    encFPS,
					Width:        curW,
					Height:       curH,
					Codec:        enc.Codec(),
					ICEType:      s.iceType.Load().(string),
					MonitorCount: int(s.monitorCount.Load()),
					MonitorIndex: int(s.activeMonitor.Load()),
					VideoSource:  "desktop",
					PrivacyMode:  s.privacyOv.IsEnabled(),
				})
			}
		}
	}
}

func (s *Session) sendStats(st SessionStats) {
	s.mu.Lock()
	dc := s.controlDC
	s.mu.Unlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return
	}
	if b, err := json.Marshal(st); err == nil {
		_ = dc.SendText(string(b))
	}
}

func (s *Session) switchVideoSource(source, device string) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if s.camStream != nil {
		_ = s.camStream.Close()
		s.camStream = nil
	}
	if source == "desktop" {
		s.videoSource.Store("desktop")
		dc := s.controlDC
		s.mu.Unlock()
		if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen {
			if b, err := json.Marshal(map[string]any{
				"type":          "video_source_changed",
				"active_source": "desktop",
			}); err == nil {
				_ = dc.SendText(string(b))
			}
		}
		return
	}
	s.mu.Unlock()

	camFPS := 20
	camFrameDur := time.Second / time.Duration(camFPS)
	cs, err := camera.StartStream(camera.Config{
		Device:      device,
		Width:       1280,
		FPS:         camFPS,
		BitrateKbps: 1500,
	}, s.logger, func(au []byte) {
		s.encodeFrames.Add(1)
		_ = s.videoTrack.WriteSample(media.Sample{
			Data:     au,
			Duration: camFrameDur,
		})
	})

	s.mu.Lock()
	dc := s.controlDC
	if err != nil || s.closed {
		if cs != nil {
			_ = cs.Close()
		}
		s.videoSource.Store("desktop")
		s.mu.Unlock()
		if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen && err != nil {
			if b, mErr := json.Marshal(map[string]any{
				"type":          "camera_error",
				"error":         err.Error(),
				"active_source": "desktop",
			}); mErr == nil {
				_ = dc.SendText(string(b))
			}
		}
		return
	}
	s.camStream = cs
	s.videoSource.Store("camera")
	s.cameraDevice.Store(cs.Device())
	s.mu.Unlock()

	if dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen {
		if b, mErr := json.Marshal(map[string]any{
			"type":          "video_source_changed",
			"active_source": "camera",
			"active_camera": cs.Device(),
		}); mErr == nil {
			_ = dc.SendText(string(b))
		}
	}
}

// SetAudioService attaches the permission-gated WASAPI loopback audio service to the session.
func (s *Session) SetAudioService(svc *audio.Service) {
	s.mu.Lock()
	s.audioSvc = svc
	s.mu.Unlock()
}

func (s *Session) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cam := s.camStream
	s.camStream = nil
	s.mu.Unlock()

	if cam != nil {
		_ = cam.Close()
	}
	if s.audioSvc != nil {
		s.audioSvc.Stop()
	}
	if s.privacyOv != nil {
		s.privacyOv.Close()
	}

	if s.termMgr != nil {
		s.termMgr.CloseBySession(s.ID)
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.streamDone != nil {
		select {
		case <-s.streamDone:
		case <-time.After(2 * time.Second):
		}
	}
	if s.pc != nil {
		_ = s.pc.Close()
	}
}
