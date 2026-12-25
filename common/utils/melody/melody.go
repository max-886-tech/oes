package melody

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"oes/utils/cmap"

	ws "github.com/gorilla/websocket"
)

// Close codes defined in RFC 6455, section 11.7.
// Duplicate of codes from gorilla/websocket for convenience.
const (
	CloseNormalClosure           = 1000
	CloseGoingAway               = 1001
	CloseProtocolError           = 1002
	CloseUnsupportedData         = 1003
	CloseNoStatusReceived        = 1005
	CloseAbnormalClosure         = 1006
	CloseInvalidFramePayloadData = 1007
	ClosePolicyViolation         = 1008
	CloseMessageTooBig           = 1009
	CloseMandatoryExtension      = 1010
	CloseInternalServerErr       = 1011
	CloseServiceRestart          = 1012
	CloseTryAgainLater           = 1013
	CloseTLSHandshake            = 1015
)

// Duplicate of codes from gorilla/websocket for convenience.
var validReceivedCloseCodes = map[int]bool{
	CloseNormalClosure:           true,
	CloseGoingAway:               true,
	CloseProtocolError:           true,
	CloseUnsupportedData:         true,
	CloseNoStatusReceived:        false,
	CloseAbnormalClosure:         false,
	CloseInvalidFramePayloadData: true,
	ClosePolicyViolation:         true,
	CloseMessageTooBig:           true,
	CloseMandatoryExtension:      true,
	CloseInternalServerErr:       true,
	CloseServiceRestart:          true,
	CloseTryAgainLater:           true,
	CloseTLSHandshake:            false,
}

// ============================================================================
// utilities.go
// ============================================================================

func generateUUID() string {
	buf := make([]byte, 16)
	_, _ = rand.Reader.Read(buf)
	return fmt.Sprintf(`%x-%x-%x-%x-%x`, buf[0:4], buf[4:6], buf[6:8], buf[8:10], buf[10:16])
}

// ============================================================================
// config.go
// ============================================================================

// Config melody configuration struct.
type Config struct {
	WriteWait         time.Duration // Milliseconds until write times out.
	PongWait          time.Duration // Timeout for waiting on pong.
	PingPeriod        time.Duration // Milliseconds between pings.
	MaxMessageSize    int64         // Maximum size in bytes of a message.
	MessageBufferSize int           // The max amount of messages that can be in a sessions buffer before it starts dropping them.
}

func newConfig() *Config {
	return &Config{
		WriteWait:         10 * time.Second,
		PongWait:          60 * time.Second,
		PingPeriod:        (60 * time.Second * 9) / 10,
		MaxMessageSize:    512,
		MessageBufferSize: 256,
	}
}

// ============================================================================
// envelope.go
// ============================================================================

type handleMessageFunc func(*Session, []byte)
type handleErrorFunc func(*Session, error)
type handleCloseFunc func(*Session, int, string) error
type handleSessionFunc func(*Session)
type filterFunc func(*Session) bool

type envelope struct {
	t      int
	msg    []byte
	list   []string
	filter filterFunc
}

// ============================================================================
// hub.go
// ============================================================================

type hub struct {
	sessions   cmap.ConcurrentMap
	queue      chan *envelope
	register   chan *Session
	unregister chan *Session
	exit       chan *envelope
	open       bool
}

func newHub() *hub {
	return &hub{
		sessions:   cmap.New(),
		queue:      make(chan *envelope),
		register:   make(chan *Session),
		unregister: make(chan *Session),
		exit:       make(chan *envelope),
		open:       true,
	}
}

func (h *hub) run() {
loop:
	for {
		select {
		case s := <-h.register:
			if h.open {
				h.sessions.Set(s.UUID, s)
			}
		case s := <-h.unregister:
			h.sessions.Remove(s.UUID)
		case m := <-h.queue:
			if len(m.list) > 0 {
				for _, uuid := range m.list {
					if s, ok := h.sessions.Get(uuid); ok {
						s := s.(*Session)
						s.writeMessage(m)
					}
				}
			} else if m.filter == nil {
				h.sessions.IterCb(func(uuid string, v interface{}) bool {
					s := v.(*Session)
					s.writeMessage(m)
					return true
				})
			} else {
				h.sessions.IterCb(func(uuid string, v interface{}) bool {
					s := v.(*Session)
					if m.filter(s) {
						s.writeMessage(m)
					}
					return true
				})
			}
		case m := <-h.exit:
			var keys []string
			h.open = false
			h.sessions.IterCb(func(uuid string, v interface{}) bool {
				s := v.(*Session)
				s.writeMessage(m)
				s.Close()
				keys = append(keys, uuid)
				return true
			})
			for i := range keys {
				h.sessions.Remove(keys[i])
			}
			break loop
		}
	}
}

func (h *hub) closed() bool {
	return !h.open
}

func (h *hub) len() int {
	return h.sessions.Count()
}

func (h *hub) list() []string {
	return h.sessions.Keys()
}

// ============================================================================
// session.go
// ============================================================================

// Session wrapper around websocket connections.
type Session struct {
	Request *http.Request
	Keys    map[string]interface{}
	UUID    string
	conn    *ws.Conn
	output  chan *envelope
	melody  *Melody
	open    bool
	rwmutex *sync.RWMutex
	keysMu  sync.RWMutex
}

func (s *Session) writeMessage(message *envelope) {
	s.rwmutex.RLock()
	if !s.open {
		s.rwmutex.RUnlock()
		s.melody.errorHandler(s, errors.New("tried to write to closed a session"))
		return
	}
	select {
	case s.output <- message:
	default:
		s.rwmutex.RUnlock()
		s.melody.errorHandler(s, errors.New("session message buffer is full"))
		return
	}
	s.rwmutex.RUnlock()
}

func (s *Session) writeRaw(message *envelope) error {
	if s.closed() {
		return errors.New("tried to write to a closed session")
	}

	s.conn.SetWriteDeadline(time.Now().Add(s.melody.Config.WriteWait))
	err := s.conn.WriteMessage(message.t, message.msg)

	if err != nil {
		return err
	}

	return nil
}

func (s *Session) closed() bool {
	s.rwmutex.RLock()
	defer s.rwmutex.RUnlock()

	return !s.open
}

func (s *Session) close() {
	s.rwmutex.Lock()
	defer s.rwmutex.Unlock()

	if !s.open {
		return
	}
	s.open = false
	if s.conn != nil {
		_ = s.conn.Close()
	}
	close(s.output)
}

func (s *Session) ping() error {
	return s.writeRaw(&envelope{t: ws.PingMessage, msg: []byte{}})
}

func (s *Session) writePump() {
	ticker := time.NewTicker(s.melody.Config.PingPeriod)
	defer ticker.Stop()

loop:
	for {
		select {
		case msg, ok := <-s.output:
			if !ok {
				break loop
			}

			err := s.writeRaw(msg)

			if err != nil {
				s.melody.errorHandler(s, err)
				break loop
			}

			if msg.t == ws.CloseMessage {
				break loop
			}

			if msg.t == ws.TextMessage {
				s.melody.messageSentHandler(s, msg.msg)
			}

			if msg.t == ws.BinaryMessage {
				s.melody.messageSentHandlerBinary(s, msg.msg)
			}
		case <-ticker.C:
			if err := s.ping(); err != nil {
				s.melody.errorHandler(s, err)
				break loop
			}
		}
	}
	s.close()
}

func (s *Session) readPump() {
	s.conn.SetReadLimit(s.melody.Config.MaxMessageSize)
	s.conn.SetReadDeadline(time.Now().Add(s.melody.Config.PongWait))

	s.conn.SetPongHandler(func(string) error {
		s.conn.SetReadDeadline(time.Now().Add(s.melody.Config.PongWait))
		s.melody.pongHandler(s)
		return nil
	})

	if s.melody.closeHandler != nil {
		s.conn.SetCloseHandler(func(code int, text string) error {
			return s.melody.closeHandler(s, code, text)
		})
	}

	for {
		t, message, err := s.conn.ReadMessage()

		if err != nil {
			s.melody.errorHandler(s, err)
			break
		}

		if t == ws.TextMessage {
			s.melody.messageHandler(s, message)
		}

		if t == ws.BinaryMessage {
			s.melody.messageHandlerBinary(s, message)
		}
	}
}

// Write writes message to session.
func (s *Session) Write(msg []byte) error {
	if s.closed() {
		return errors.New("session is closed")
	}

	s.writeMessage(&envelope{t: ws.TextMessage, msg: msg})

	return nil
}

// WriteBinary writes a binary message to session.
func (s *Session) WriteBinary(msg []byte) error {
	if s.closed() {
		return errors.New("session is closed")
	}

	s.writeMessage(&envelope{t: ws.BinaryMessage, msg: msg})

	return nil
}

// Close closes session.
func (s *Session) Close() error {
	if s.closed() {
		return errors.New("session is already closed")
	}

	s.writeMessage(&envelope{t: ws.CloseMessage, msg: []byte{}})

	return nil
}

// CloseWithMsg closes the session with the provided payload.
// Use the FormatCloseMessage function to format a proper close message payload.
func (s *Session) CloseWithMsg(msg []byte) error {
	if s.closed() {
		return errors.New("session is already closed")
	}

	s.writeMessage(&envelope{t: ws.CloseMessage, msg: msg})

	return nil
}

// Set is used to store a new key/value pair exclusively for this session.
func (s *Session) Set(key string, value interface{}) bool {
	if s.closed() {
		return false
	}
	s.keysMu.Lock()
	if s.Keys == nil {
		s.Keys = make(map[string]interface{})
	}
	s.Keys[key] = value
	s.keysMu.Unlock()
	return true
}

// Get returns the value for the given key, ie: (value, true).
// If the key does not exist, it returns (nil, false)
func (s *Session) Get(key string) (value interface{}, exists bool) {
	s.keysMu.RLock()
	if s.Keys != nil {
		value, exists = s.Keys[key]
	}
	s.keysMu.RUnlock()
	return
}

// MustGet returns the value for the given key if it exists, otherwise it panics.
func (s *Session) MustGet(key string) interface{} {
	if s.closed() {
		panic("session is closed")
	}
	if value, exists := s.Get(key); exists {
		return value
	}

	panic("Key \"" + key + "\" does not exist")
}

// IsClosed returns the status of the connection.
func (s *Session) IsClosed() bool {
	return s.closed()
}

// GetWSConn returns the original websocket connection.
func (s *Session) GetWSConn() *ws.Conn {
	return s.conn
}

// ============================================================================
// melody.go
// ============================================================================

// Melody implements a websocket manager.
type Melody struct {
	Config                   *Config
	Upgrader                 *ws.Upgrader
	messageHandler           handleMessageFunc
	messageHandlerBinary     handleMessageFunc
	messageSentHandler       handleMessageFunc
	messageSentHandlerBinary handleMessageFunc
	errorHandler             handleErrorFunc
	closeHandler             handleCloseFunc
	connectHandler           handleSessionFunc
	disconnectHandler        handleSessionFunc
	pongHandler              handleSessionFunc
	hub                      *hub
}

// New creates a new melody instance with default Upgrader and Config.
func New() *Melody {
	upgrader := &ws.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin:     func(r *http.Request) bool { return true },
	}

	hub := newHub()
	go hub.run()

	return &Melody{
		Config:                   newConfig(),
		Upgrader:                 upgrader,
		messageHandler:           func(*Session, []byte) {},
		messageHandlerBinary:     func(*Session, []byte) {},
		messageSentHandler:       func(*Session, []byte) {},
		messageSentHandlerBinary: func(*Session, []byte) {},
		errorHandler:             func(*Session, error) {},
		closeHandler:             nil,
		connectHandler:           func(*Session) {},
		disconnectHandler:        func(*Session) {},
		pongHandler:              func(*Session) {},
		hub:                      hub,
	}
}

// EnableCompress sets whether to compress data. Should negotiate with peer.
func (m *Melody) EnableCompress(enabled bool) {
	m.Upgrader.EnableCompression = enabled
}

// HandleConnect fires fn when a session connects.
func (m *Melody) HandleConnect(fn func(*Session)) {
	m.connectHandler = fn
}

// HandleDisconnect fires fn when a session disconnects.
func (m *Melody) HandleDisconnect(fn func(*Session)) {
	m.disconnectHandler = fn
}

// HandlePong fires fn when a pong is received from a session.
func (m *Melody) HandlePong(fn func(*Session)) {
	m.pongHandler = fn
}

// HandleMessage fires fn when a text message comes in.
func (m *Melody) HandleMessage(fn func(*Session, []byte)) {
	m.messageHandler = fn
}

// HandleMessageBinary fires fn when a binary message comes in.
func (m *Melody) HandleMessageBinary(fn func(*Session, []byte)) {
	m.messageHandlerBinary = fn
}

// HandleSentMessage fires fn when a text message is successfully sent.
func (m *Melody) HandleSentMessage(fn func(*Session, []byte)) {
	m.messageSentHandler = fn
}

// HandleSentMessageBinary fires fn when a binary message is successfully sent.
func (m *Melody) HandleSentMessageBinary(fn func(*Session, []byte)) {
	m.messageSentHandlerBinary = fn
}

// HandleError fires fn when a session has an error.
func (m *Melody) HandleError(fn func(*Session, error)) {
	m.errorHandler = fn
}

// HandleClose sets the handler for close messages received from the session.
func (m *Melody) HandleClose(fn func(*Session, int, string) error) {
	if fn != nil {
		m.closeHandler = fn
	}
}

// HandleRequest upgrades http requests to websocket connections and dispatches them to be handled by the melody instance.
func (m *Melody) HandleRequest(w http.ResponseWriter, r *http.Request) error {
	return m.HandleRequestWithKeys(w, r, nil)
}

// HandleRequestWithKeys does the same as HandleRequest but populates session.Keys with keys.
func (m *Melody) HandleRequestWithKeys(w http.ResponseWriter, r *http.Request, keys map[string]interface{}) error {
	if m.hub.closed() {
		return errors.New("melody instance is closed")
	}

	conn, err := m.Upgrader.Upgrade(w, r, w.Header())

	if err != nil {
		return err
	}

	session := &Session{
		Request: r,
		Keys:    keys,
		UUID:    generateUUID(),
		conn:    conn,
		output:  make(chan *envelope, m.Config.MessageBufferSize),
		melody:  m,
		open:    true,
		rwmutex: &sync.RWMutex{},
	}

	m.hub.register <- session

	m.connectHandler(session)

	go session.writePump()

	session.readPump()

	if !m.hub.closed() {
		m.hub.unregister <- session
	}

	session.close()

	m.disconnectHandler(session)

	session.keysMu.Lock()
	session.Keys = nil
	session.keysMu.Unlock()

	return nil
}

// Broadcast broadcasts a text message to all sessions.
func (m *Melody) Broadcast(msg []byte) error {
	if m.hub.closed() {
		return errors.New("melody instance is closed")
	}

	message := &envelope{t: ws.TextMessage, msg: msg}
	m.hub.queue <- message

	return nil
}

// BroadcastFilter broadcasts a text message to all sessions that fn returns true for.
func (m *Melody) BroadcastFilter(msg []byte, fn func(*Session) bool) error {
	if m.hub.closed() {
		return errors.New("melody instance is closed")
	}

	message := &envelope{t: ws.TextMessage, msg: msg, filter: fn}
	m.hub.queue <- message

	return nil
}

// BroadcastOthers broadcasts a text message to all sessions except session s.
func (m *Melody) BroadcastOthers(msg []byte, s *Session) error {
	return m.BroadcastFilter(msg, func(q *Session) bool {
		return s != q
	})
}

// BroadcastMultiple broadcasts a text message to multiple sessions given in the sessions slice.
func (m *Melody) BroadcastMultiple(msg []byte, sessions []*Session) error {
	for _, sess := range sessions {
		if writeErr := sess.Write(msg); writeErr != nil {
			return writeErr
		}
	}
	return nil
}

// BroadcastBinary broadcasts a binary message to all sessions.
func (m *Melody) BroadcastBinary(msg []byte) error {
	if m.hub.closed() {
		return errors.New("melody instance is closed")
	}

	message := &envelope{t: ws.BinaryMessage, msg: msg}
	m.hub.queue <- message

	return nil
}

// BroadcastBinaryFilter broadcasts a binary message to all sessions that fn returns true for.
func (m *Melody) BroadcastBinaryFilter(msg []byte, fn func(*Session) bool) error {
	if m.hub.closed() {
		return errors.New("melody instance is closed")
	}

	message := &envelope{t: ws.BinaryMessage, msg: msg, filter: fn}
	m.hub.queue <- message

	return nil
}

// BroadcastBinaryOthers broadcasts a binary message to all sessions except session s.
func (m *Melody) BroadcastBinaryOthers(msg []byte, s *Session) error {
	return m.BroadcastBinaryFilter(msg, func(q *Session) bool {
		return s != q
	})
}

// SendToConn sends a binary message to the session with specified uuid.
func (m *Melody) SendToConn(msg []byte, uuid string) error {
	return m.SendMultiple(msg, []string{uuid})
}

// SendMultiple sends a binary message to the sessions with these specified uuid.
func (m *Melody) SendMultiple(msg []byte, list []string) error {
	if m.hub.closed() {
		return errors.New("melody instance is closed")
	}

	message := &envelope{t: ws.BinaryMessage, msg: msg, list: list}
	m.hub.queue <- message

	return nil
}

// GetSessionByUUID returns the session with specified uuid.
func (m *Melody) GetSessionByUUID(uuid string) (*Session, bool) {
	val, ok := m.hub.sessions.Get(uuid)
	if !ok {
		return nil, false
	}
	s, ok := val.(*Session)
	if !ok {
		m.hub.sessions.Remove(uuid)
	}
	return s, ok
}

// IterSessions iterates all sessions.
func (m *Melody) IterSessions(fn func(uuid string, s *Session) bool) {
	var invalid []string
	m.hub.sessions.IterCb(func(uuid string, v interface{}) bool {
		if s, ok := v.(*Session); !ok {
			invalid = append(invalid, uuid)
			return true
		} else {
			return fn(uuid, s)
		}
	})
	m.hub.sessions.Remove(invalid...)
}

// Close closes the melody instance and all connected sessions.
func (m *Melody) Close() error {
	if m.hub.closed() {
		return errors.New("melody instance is already closed")
	}

	m.hub.exit <- &envelope{t: ws.CloseMessage, msg: []byte{}}

	return nil
}

// CloseWithMsg closes the melody instance with the given close payload and all connected sessions.
func (m *Melody) CloseWithMsg(msg []byte) error {
	if m.hub.closed() {
		return errors.New("melody instance is already closed")
	}

	m.hub.exit <- &envelope{t: ws.CloseMessage, msg: msg}

	return nil
}

// Len return the number of connected sessions.
func (m *Melody) Len() int {
	return m.hub.len()
}

// IsClosed returns the status of the melody instance.
func (m *Melody) IsClosed() bool {
	return m.hub.closed()
}

// FormatCloseMessage formats closeCode and text as a WebSocket close message.
func FormatCloseMessage(closeCode int, text string) []byte {
	return ws.FormatCloseMessage(closeCode, text)
}