package desktop

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"oes/client/core"
	"oes/modules"
	"oes/utils"

	"github.com/kataras/golog"
	"github.com/kbinani/screenshot"
	"github.com/kirides/screencapture/d3d"
	kscreenshot "github.com/kirides/screencapture/screenshot"
	"github.com/kirides/screencapture/win"
)

// ============================================================================
// Configuration / protocol constants
// ============================================================================

const (
	defaultFPS      = 10
	maxFPS          = 30
	defaultCompress = true
	blockSize       = 64
	frameBuffer     = 3
	defaultDisplay  = 0
	defaultQuality  = 70
	maxBlockWidth   = 512 // max width of a merged dirty rect row

	displayRefreshInterval = 3 * time.Second
	sessionTimeoutSeconds  = 30
)

var ErrNoImage = errors.New(`DESKTOP.NO_IMAGE_YET`)

// ============================================================================
// Session / display state
// ============================================================================

type message struct {
	t     int // 0 frame, 1 quit/error, 2 resolution
	info  string
	img   *image.RGBA
	rects []image.Rectangle // nil => full frame
}

type session struct {
	uuid      string
	conn      *core.Conn
	rawEvent  []byte
	event     string
	display   int
	bounds    image.Rectangle
	fps       float64
	quality   int
	compress  bool
	lastPack  int64
	escape    bool
	channel   chan message
	done      chan struct{}
	closeOnce sync.Once
	lock      sync.Mutex
}

func (s *session) touch() {
	atomic.StoreInt64(&s.lastPack, int64(utils.Unix))
}

func (s *session) close() {
	s.closeOnce.Do(func() { close(s.done) })
}

func (s *session) enqueue(msg message) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.escape {
		return
	}
	select {
	case s.channel <- msg:
	default:
		select {
		case <-s.channel:
		default:
		}
		select {
		case s.channel <- msg:
		default:
		}
	}
}

type displayState struct {
	index      int
	bounds     image.Rectangle
	screen     *screen
	prev       *image.RGBA
	lastImg    *image.RGBA
	mu         sync.Mutex
	nextDue    time.Time
	active     bool
	errCount   int
	lastBounds time.Time
}

var (
	stateMu   sync.Mutex
	sessions  = map[string]*session{}
	displays  = map[int]*displayState{}
	working   bool
	inputLock sync.Mutex
)

func init() {
	go healthCheck()
}

// ============================================================================
// Capture worker
// ============================================================================

func worker() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	type task struct {
		st       *displayState
		maxFPS   float64
		sessions []*session
	}

	for {
		stateMu.Lock()
		if len(sessions) == 0 {
			working = false
			toRelease := make([]*displayState, 0, len(displays))
			for idx, st := range displays {
				toRelease = append(toRelease, st)
				delete(displays, idx)
			}
			stateMu.Unlock()
			for _, st := range toRelease {
				if st.screen != nil {
					st.screen.release()
				}
				st.prev = nil
				st.lastImg = nil
				st.active = false
			}
			return
		}
		byDisp := map[int][]*session{}
		for _, s := range sessions {
			byDisp[s.display] = append(byDisp[s.display], s)
		}
		tasks := make([]task, 0, len(byDisp))
		for idx, ss := range byDisp {
			st := displays[idx]
			if st == nil {
				continue
			}
			maxF := 1.0
			for _, s := range ss {
				if s.fps > maxF {
					maxF = s.fps
				}
			}
			tasks = append(tasks, task{st: st, maxFPS: maxF, sessions: ss})
		}
		stateMu.Unlock()

		now := time.Now()
		minWait := 50 * time.Millisecond
		for _, t := range tasks {
			st := t.st
			if !st.active {
				st.screen = newScreen(st.index)
				if st.screen != nil {
					if err := st.screen.init(st.index, st.bounds); err != nil {
						golog.Error(`desktop screen init: `, err)
					}
				}
				st.prev = nil
				st.active = true
				st.errCount = 0
				st.nextDue = now
				st.lastBounds = now
			}

			// Periodically re-check display bounds (resolution change).
			if now.Sub(st.lastBounds) >= displayRefreshInterval {
				st.lastBounds = now
				if n := screenshot.NumActiveDisplays(); n > 0 && st.index < n {
					newBounds := screenshot.GetDisplayBounds(st.index)
					if newBounds.Dx() > 0 && newBounds.Dy() > 0 && newBounds != st.bounds {
						st.bounds = newBounds
						st.prev = nil
						st.mu.Lock()
						st.lastImg = nil
						st.mu.Unlock()
						if st.screen != nil {
							st.screen.release()
							st.screen = newScreen(st.index)
							_ = st.screen.init(st.index, st.bounds)
						}
						// Notify sessions of new resolution.
						for _, s := range t.sessions {
							s.bounds = newBounds
							s.enqueue(message{t: 2})
						}
					}
				}
			}

			if now.Before(st.nextDue) {
				if wait := st.nextDue.Sub(now); wait < minWait {
					minWait = wait
				}
				continue
			}
			interval := time.Second / time.Duration(t.maxFPS)
			if interval < time.Second/maxFPS {
				interval = time.Second / maxFPS
			}
			st.nextDue = now.Add(interval)

			if st.screen == nil {
				continue
			}

			w, h := st.bounds.Dx(), st.bounds.Dy()
			if w <= 0 || h <= 0 {
				continue
			}
			img := image.NewRGBA(image.Rect(0, 0, w, h))
			err := st.screen.capture(img, st.bounds)
			if err != nil {
				if err != ErrNoImage {
					st.errCount++
					if st.errCount == 1 || st.errCount%50 == 0 {
						golog.Error(`desktop capture: `, err)
					}
				}
				continue
			}
			st.errCount = 0

			var rects []image.Rectangle
			if st.prev == nil {
				rects = nil // full frame
			} else {
				rects = getDiff(img, st.prev)
				if len(rects) == 0 {
					continue
				}
			}
			st.prev = img
			st.mu.Lock()
			st.lastImg = img
			st.mu.Unlock()

			msg := message{t: 0, img: img, rects: rects}
			for _, s := range t.sessions {
				s.enqueue(msg)
			}
		}
		if minWait < 2*time.Millisecond {
			minWait = 2 * time.Millisecond
		}
		time.Sleep(minWait)
	}
}

// ============================================================================
// Framing / diff
// ============================================================================

func sendRawQuit(conn *core.Conn, rawEvent []byte, info string) {
	if conn == nil || len(rawEvent) == 0 {
		return
	}
	data, err := utils.JSON.Marshal(modules.Packet{Act: `DESKTOP_QUIT`, Msg: info})
	if err != nil {
		return
	}
	data = utils.XOR(data, conn.GetSecret())
	_ = conn.SendRawData(rawEvent, data, 20, 3)
}

func sendQuit(s *session, info string) {
	if s == nil || s.conn == nil {
		return
	}
	sendRawQuit(s.conn, s.rawEvent, info)
}

func sendResolution(s *session) bool {
	if s == nil || s.conn == nil || len(s.rawEvent) == 0 {
		return false
	}
	buf := make([]byte, 22+6)
	copy(buf[0:5], []byte{34, 22, 19, 17, 20})
	buf[5] = 2
	copy(buf[6:22], s.rawEvent)
	binary.BigEndian.PutUint16(buf[22:24], 4)
	binary.BigEndian.PutUint16(buf[24:26], uint16(s.bounds.Dx()))
	binary.BigEndian.PutUint16(buf[26:28], uint16(s.bounds.Dy()))
	return s.conn.SendData(buf) == nil
}

func sendFrame(s *session, img *image.RGBA, rects []image.Rectangle) error {
	blocks := buildBlocks(img, rects, s.compress, s.quality)
	if len(blocks) == 0 {
		return nil
	}
	headerFirst := make([]byte, 22)
	copy(headerFirst[0:5], []byte{34, 22, 19, 17, 20})
	headerFirst[5] = 0
	copy(headerFirst[6:22], s.rawEvent)

	headerRest := make([]byte, 22)
	copy(headerRest[0:5], []byte{34, 22, 19, 17, 20})
	headerRest[5] = 1
	copy(headerRest[6:22], s.rawEvent)

	buf := make([]byte, 0, core.MaxMessageSize)
	buf = append(buf, headerFirst...)
	for _, b := range blocks {
		if b == nil || len(*b) == 0 {
			continue
		}
		if len(buf) > 22 && len(buf)+len(*b) > core.MaxMessageSize {
			if err := s.conn.SendData(buf); err != nil {
				return err
			}
			buf = append(buf[:0], headerRest...)
		}
		buf = append(buf, *b...)
	}
	if len(buf) > 22 {
		if err := s.conn.SendData(buf); err != nil {
			return err
		}
	}
	return nil
}

func tileRects(w, h int) []image.Rectangle {
	rects := make([]image.Rectangle, 0, (w/blockSize+1)*(h/blockSize+1))
	for y := 0; y < h; y += blockSize {
		bh := blockSize
		if y+bh > h {
			bh = h - y
		}
		for x := 0; x < w; x += blockSize {
			bw := blockSize
			if x+bw > w {
				bw = w - x
			}
			rects = append(rects, image.Rect(x, y, x+bw, y+bh))
		}
	}
	return rects
}

func buildBlocks(img *image.RGBA, rects []image.Rectangle, compress bool, quality int) []*[]byte {
	if img == nil {
		return nil
	}
	if rects == nil {
		rects = tileRects(img.Rect.Dx(), img.Rect.Dy())
	}
	result := make([]*[]byte, 0, len(rects))
	for _, rect := range rects {
		rect = rect.Intersect(img.Rect)
		if rect.Empty() {
			continue
		}
		block, imgType := getImageBlock(img, rect, compress, quality)
		if len(block) == 0 {
			continue
		}
		buf := make([]byte, 12+len(block))
		binary.BigEndian.PutUint16(buf[0:2], uint16(len(block)+10))
		binary.BigEndian.PutUint16(buf[2:4], imgType)
		binary.BigEndian.PutUint16(buf[4:6], uint16(rect.Min.X))
		binary.BigEndian.PutUint16(buf[6:8], uint16(rect.Min.Y))
		binary.BigEndian.PutUint16(buf[8:10], uint16(rect.Dx()))
		binary.BigEndian.PutUint16(buf[10:12], uint16(rect.Dy()))
		copy(buf[12:], block)
		result = append(result, &buf)
	}
	return result
}

func getImageBlock(img *image.RGBA, rect image.Rectangle, compress bool, quality int) ([]byte, uint16) {
	width, height := rect.Dx(), rect.Dy()
	if width <= 0 || height <= 0 {
		return nil, 0
	}
	if compress {
		sub := img.SubImage(rect)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, sub, &jpeg.Options{Quality: quality}); err == nil {
			return buf.Bytes(), 1
		}
	}
	buf := make([]byte, width*height*4)
	bufPos := 0
	imgPos := img.PixOffset(rect.Min.X, rect.Min.Y)
	for y := 0; y < height; y++ {
		copy(buf[bufPos:bufPos+width*4], img.Pix[imgPos:imgPos+width*4])
		bufPos += width * 4
		imgPos += img.Stride
	}
	return buf, 0
}

func getDiff(img, prev *image.RGBA) []image.Rectangle {
	if img == nil || prev == nil || img.Rect != prev.Rect {
		return nil
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	result := make([]image.Rectangle, 0)
	for pass := 0; pass < 2; pass++ {
		for y := pass * blockSize; y < h; y += blockSize * 2 {
			bh := blockSize
			if y+bh > h {
				bh = h - y
			}
			rowStart := -1
			rowWidth := 0
			flush := func() {
				if rowStart >= 0 {
					result = append(result, image.Rect(rowStart, y, rowStart+rowWidth, y+bh))
					rowStart = -1
					rowWidth = 0
				}
			}
			for x := 0; x < w; x += blockSize {
				bw := blockSize
				if x+bw > w {
					bw = w - x
				}
				rect := image.Rect(x, y, x+bw, y+bh)
				if isDiff(img, prev, rect) {
					if rowStart < 0 {
						rowStart = x
						rowWidth = bw
					} else if x == rowStart+rowWidth && rowWidth+bw <= maxBlockWidth {
						rowWidth += bw
					} else {
						flush()
						rowStart = x
						rowWidth = bw
					}
				} else {
					flush()
				}
			}
			flush()
		}
	}
	return result
}

func isDiff(img, prev *image.RGBA, rect image.Rectangle) bool {
	if img == nil || prev == nil || img.Rect != prev.Rect {
		return true
	}
	width := rect.Dx() * 4
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		i := img.PixOffset(rect.Min.X, y)
		j := prev.PixOffset(rect.Min.X, y)
		if i < 0 || j < 0 || i+width > len(img.Pix) || j+width > len(prev.Pix) {
			return true
		}
		if !bytes.Equal(img.Pix[i:i+width], prev.Pix[j:j+width]) {
			return true
		}
	}
	return false
}

// ============================================================================
// Handlers (called from main package)
// ============================================================================

func InitDesktop(pack modules.Packet, wsConn *core.Conn) error {
	if wsConn == nil {
		return errors.New(`${i18n|COMMON.DISCONNECTED}`)
	}
	uuidVal, ok := pack.GetData(`desktop`, reflect.String)
	if !ok || uuidVal.(string) == `` {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}
	uuid := uuidVal.(string)

	rawEvent, err := hex.DecodeString(pack.Event)
	if err != nil || len(rawEvent) == 0 {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}

	dispIdx := defaultDisplay
	if v, ok := pack.GetData(`display`, reflect.Float64); ok {
		dispIdx = int(v.(float64))
	}
	n := screenshot.NumActiveDisplays()
	if n <= 0 || dispIdx < 0 || dispIdx >= n {
		sendRawQuit(wsConn, rawEvent, `${i18n|DESKTOP.NO_DISPLAY_FOUND}`)
		return errors.New(`${i18n|DESKTOP.NO_DISPLAY_FOUND}`)
	}
	bounds := screenshot.GetDisplayBounds(dispIdx)
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		sendRawQuit(wsConn, rawEvent, `${i18n|DESKTOP.NO_DISPLAY_FOUND}`)
		return errors.New(`${i18n|DESKTOP.NO_DISPLAY_FOUND}`)
	}

	fps := float64(defaultFPS)
	if v, ok := pack.GetData(`fps`, reflect.Float64); ok && v.(float64) > 0 {
		fps = v.(float64)
		if fps < 1 {
			fps = 1
		}
		if fps > maxFPS {
			fps = maxFPS
		}
	}
	quality := defaultQuality
	if v, ok := pack.GetData(`quality`, reflect.Float64); ok {
		if q := int(v.(float64)); q >= 10 && q <= 100 {
			quality = q
		}
	}
	compress := defaultCompress
	if v, ok := pack.Data[`compress`]; ok {
		if b, ok := v.(bool); ok {
			compress = b
		}
	}

	s := &session{
		uuid:     uuid,
		conn:     wsConn,
		rawEvent: rawEvent,
		event:    pack.Event,
		display:  dispIdx,
		bounds:   bounds,
		fps:      fps,
		quality:  quality,
		compress: compress,
		channel:  make(chan message, frameBuffer),
		done:     make(chan struct{}),
	}
	s.touch()

	var replaced *session
	startWorker := false
	stateMu.Lock()
	if old, ok := sessions[uuid]; ok {
		replaced = old
	}
	sessions[uuid] = s
	if st, ok := displays[dispIdx]; !ok || st == nil {
		displays[dispIdx] = &displayState{
			index:      dispIdx,
			bounds:     bounds,
			nextDue:    time.Now(),
			lastBounds: time.Now(),
		}
	}
	if !working {
		working = true
		startWorker = true
	}
	stateMu.Unlock()

	if replaced != nil {
		replaced.escape = true
		replaced.close()
		sendQuit(replaced, `${i18n|DESKTOP.SESSION_CLOSED}`)
	}
	if startWorker {
		go worker()
	}
	go handleDesktop(s)
	return nil
}

func PingDesktop(pack modules.Packet, wsConn *core.Conn) {
	val, ok := pack.GetData(`desktop`, reflect.String)
	if !ok {
		return
	}
	uuid := val.(string)
	stateMu.Lock()
	if s, ok := sessions[uuid]; ok && (wsConn == nil || s.conn == wsConn) {
		s.touch()
	}
	stateMu.Unlock()
}

func KillDesktop(pack modules.Packet, wsConn *core.Conn) {
	val, ok := pack.GetData(`desktop`, reflect.String)
	if !ok {
		return
	}
	uuid := val.(string)
	var s *session
	stateMu.Lock()
	if cur, ok := sessions[uuid]; ok && (wsConn == nil || cur.conn == wsConn) {
		s = cur
		delete(sessions, uuid)
	}
	stateMu.Unlock()
	if s == nil {
		return
	}
	s.escape = true
	s.close()
	sendQuit(s, `${i18n|DESKTOP.SESSION_CLOSED}`)
}

func GetDesktop(pack modules.Packet, wsConn *core.Conn) {
	val, ok := pack.GetData(`desktop`, reflect.String)
	if !ok {
		return
	}
	uuid := val.(string)
	var s *session
	var st *displayState
	stateMu.Lock()
	if cur, ok := sessions[uuid]; ok && (wsConn == nil || cur.conn == wsConn) {
		s = cur
		st = displays[cur.display]
		s.touch()
	}
	stateMu.Unlock()
	if s == nil || st == nil {
		return
	}
	st.mu.Lock()
	img := st.lastImg
	st.mu.Unlock()
	if img == nil {
		return
	}
	s.enqueue(message{t: 0, img: img, rects: nil})
}

func InputDesktop(pack modules.Packet, wsConn *core.Conn) {
	val, ok := pack.GetData(`desktop`, reflect.String)
	if !ok {
		return
	}
	uuid := val.(string)
	stateMu.Lock()
	s, ok := sessions[uuid]
	if ok && (wsConn == nil || s.conn == wsConn) {
		s.touch()
	} else {
		ok = false
	}
	stateMu.Unlock()
	if !ok {
		return
	}
	inputLock.Lock()
	defer inputLock.Unlock()
	applyInput(pack.Data)
}

func handleDesktop(s *session) {
	defer func() {
		if r := recover(); r != nil {
			golog.Error(`desktop panic: `, r)
		}
		s.escape = true
		s.close()
		stateMu.Lock()
		if cur, ok := sessions[s.uuid]; ok && cur == s {
			delete(sessions, s.uuid)
		}
		stateMu.Unlock()
	}()

	if !sendResolution(s) {
		return
	}
	for {
		select {
		case <-s.done:
			return
		case msg, ok := <-s.channel:
			if !ok {
				return
			}
			switch msg.t {
			case 1:
				sendQuit(s, msg.info)
				return
			case 2:
				if !sendResolution(s) {
					return
				}
			case 0:
				if msg.img == nil {
					continue
				}
				if err := sendFrame(s, msg.img, msg.rects); err != nil {
					golog.Error(`desktop send frame: `, err)
					return
				}
			}
		}
	}
}

func quitAll(info string) {
	stateMu.Lock()
	all := make([]*session, 0, len(sessions))
	for uuid, s := range sessions {
		all = append(all, s)
		delete(sessions, uuid)
	}
	stateMu.Unlock()
	for _, s := range all {
		s.escape = true
		s.close()
		sendQuit(s, info)
	}
}

func healthCheck() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for now := range ticker.C {
		ts := now.Unix()
		var expired []*session
		stateMu.Lock()
		for uuid, s := range sessions {
			if ts-atomic.LoadInt64(&s.lastPack) > sessionTimeoutSeconds {
				delete(sessions, uuid)
				expired = append(expired, s)
			}
		}
		stateMu.Unlock()
		for _, s := range expired {
			s.escape = true
			s.close()
			sendQuit(s, `${i18n|DESKTOP.SESSION_CLOSED}`)
		}
	}
}

// ============================================================================
// Screen capture (DXGI with GDI fallback)
// ============================================================================

type screen struct {
	dxgi         bool
	ddup         *d3d.OutputDuplicator
	device       *d3d.ID3D11Device
	deviceCtx    *d3d.ID3D11DeviceContext
	displayIndex int
	bounds       image.Rectangle
}

func newScreen(displayIndex int) *screen {
	return &screen{displayIndex: displayIndex}
}

func (s *screen) init(displayIndex int, bounds image.Rectangle) error {
	s.displayIndex = displayIndex
	s.bounds = bounds
	s.dxgi = false

	if os.Getenv(`OES_USE_DXGI`) != `1` {
		return nil
	}
	if win.IsValidDpiAwarenessContext(win.DpiAwarenessContextPerMonitorAwareV2) {
		if _, err := win.SetThreadDpiAwarenessContext(win.DpiAwarenessContextPerMonitorAwareV2); err != nil {
			return nil
		}
	}
	var err error
	s.device, s.deviceCtx, err = d3d.NewD3D11Device()
	if err != nil {
		return nil
	}
	s.ddup, err = d3d.NewIDXGIOutputDuplication(s.device, s.deviceCtx, uint(displayIndex))
	if err != nil {
		if s.device != nil {
			s.device.Release()
			s.device = nil
		}
		if s.deviceCtx != nil {
			s.deviceCtx.Release()
			s.deviceCtx = nil
		}
		return nil
	}
	s.dxgi = true
	return nil
}

func (s *screen) capture(img *image.RGBA, bounds image.Rectangle) error {
	if s.dxgi && s.ddup != nil {
		err := s.ddup.GetImage(img, 100)
		if err == nil {
			return nil
		}
		if err == d3d.ErrNoImageYet {
			return ErrNoImage
		}
		// DXGI failed - fall back to GDI.
		s.dxgi = false
		if s.ddup != nil {
			s.ddup.Release()
			s.ddup = nil
		}
		if s.device != nil {
			s.device.Release()
			s.device = nil
		}
		if s.deviceCtx != nil {
			s.deviceCtx.Release()
			s.deviceCtx = nil
		}
	}
	return kscreenshot.CaptureImg(img, bounds.Min.X, bounds.Min.Y, bounds.Dx(), bounds.Dy())
}

func (s *screen) release() {
	if s.ddup != nil {
		s.ddup.Release()
		s.ddup = nil
	}
	if s.device != nil {
		s.device.Release()
		s.device = nil
	}
	if s.deviceCtx != nil {
		s.deviceCtx.Release()
		s.deviceCtx = nil
	}
}

// ============================================================================
// Input (SendInput)
// ============================================================================

var sendInput = syscall.NewLazyDLL("user32.dll").NewProc("SendInput")

type mouseInput struct {
	dx, dy            int32
	data, flags, time uint32
	extra             uintptr
}

type keybdInput struct {
	vk, scan    uint16
	flags, time uint32
	extra       uintptr
}

const (
	inputMouse = 0
	inputKbd   = 1

	keyeventfExtendedKey = 0x0001
	keyeventfKeyUp       = 0x0002
	keyeventfUnicode     = 0x0004

	mouseeventfMove       = 0x0001
	mouseeventfLeftDown   = 0x0002
	mouseeventfLeftUp     = 0x0004
	mouseeventfRightDown  = 0x0008
	mouseeventfRightUp    = 0x0010
	mouseeventfMiddleDown = 0x0020
	mouseeventfMiddleUp   = 0x0040
	mouseeventfXDown      = 0x0080
	mouseeventfXUp        = 0x0100
	mouseeventfWheel      = 0x0800
	mouseeventfHWheel     = 0x01000
	mouseeventfAbsolute   = 0x8000
)

var named = map[string]uint16{
	"Backspace": 0x08, "Tab": 0x09, "Enter": 0x0D, "NumpadEnter": 0x0D, "Pause": 0x13, "CapsLock": 0x14,
	"Escape": 0x1B, "Space": 0x20, "PageUp": 0x21, "PageDown": 0x22, "End": 0x23, "Home": 0x24,
	"ArrowLeft": 0x25, "ArrowUp": 0x26, "ArrowRight": 0x27, "ArrowDown": 0x28, "PrintScreen": 0x2C,
	"Insert": 0x2D, "Delete": 0x2E, "MetaLeft": 0x5B, "MetaRight": 0x5C, "ContextMenu": 0x5D,
	"NumpadMultiply": 0x6A, "NumpadAdd": 0x6B, "NumpadSubtract": 0x6D, "NumpadDecimal": 0x6E,
	"NumpadDivide": 0x6F, "NumLock": 0x90, "ScrollLock": 0x91, "ShiftLeft": 0xA0, "ShiftRight": 0xA1,
	"ControlLeft": 0xA2, "ControlRight": 0xA3, "AltLeft": 0xA4, "AltRight": 0xA5,
	"Semicolon": 0xBA, "Equal": 0xBB, "Comma": 0xBC, "Minus": 0xBD, "Period": 0xBE, "Slash": 0xBF,
	"Backquote": 0xC0, "BracketLeft": 0xDB, "Backslash": 0xDC, "BracketRight": 0xDD, "Quote": 0xDE,
}

var extended = map[uint16]bool{
	0x21: true, 0x22: true, 0x23: true, 0x24: true, 0x25: true, 0x26: true, 0x27: true, 0x28: true,
	0x2D: true, 0x2E: true, 0x5B: true, 0x5C: true, 0x5D: true, 0x6F: true, 0xA3: true, 0xA5: true,
}

func virtualKey(code string) uint16 {
	if vk, ok := named[code]; ok {
		return vk
	}
	switch {
	case len(code) == 4 && strings.HasPrefix(code, "Key"):
		return uint16(strings.ToUpper(code[3:4])[0])
	case len(code) == 6 && strings.HasPrefix(code, "Digit"):
		return uint16(code[5])
	case len(code) == 7 && strings.HasPrefix(code, "Numpad") && code[6] >= '0' && code[6] <= '9':
		return 0x60 + uint16(code[6]-'0')
	case strings.HasPrefix(code, "F"):
		if n, err := strconv.Atoi(code[1:]); err == nil && n >= 1 && n <= 24 {
			return 0x6F + uint16(n)
		}
	}
	return 0
}

func virtualKeyFromKey(key string) uint16 {
	if vk, ok := named[key]; ok {
		return vk
	}
	if len(key) == 1 {
		r := strings.ToUpper(key)[0]
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return uint16(r)
		}
	}
	return 0
}

func mouse(mi mouseInput) {
	in := struct {
		typ uint32
		mi  mouseInput
	}{typ: inputMouse, mi: mi}
	sendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendKey(vk uint16, up bool, ext bool) {
	var flags uint32
	if ext {
		flags |= keyeventfExtendedKey
	}
	if up {
		flags |= keyeventfKeyUp
	}
	in := struct {
		typ uint32
		ki  keybdInput
		_   [8]byte
	}{typ: inputKbd, ki: keybdInput{vk: vk, flags: flags}}
	sendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendUnicodeUnit(unit uint16, up bool) {
	flags := uint32(keyeventfUnicode)
	if up {
		flags |= keyeventfKeyUp
	}
	in := struct {
		typ uint32
		ki  keybdInput
		_   [8]byte
	}{typ: inputKbd, ki: keybdInput{scan: unit, flags: flags}}
	sendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendText(text string) {
	for _, r := range text {
		if r > 0xFFFF {
			r -= 0x10000
			high := uint16(0xD800 + (r >> 10))
			low := uint16(0xDC00 + (r & 0x3FF))
			sendUnicodeUnit(high, false)
			sendUnicodeUnit(low, false)
			sendUnicodeUnit(low, true)
			sendUnicodeUnit(high, true)
		} else {
			u := uint16(r)
			sendUnicodeUnit(u, false)
			sendUnicodeUnit(u, true)
		}
	}
}

func buttonFromData(data map[string]any) (int, bool) {
	if b, ok := data["button"].(float64); ok {
		return int(b), true
	}
	if b, ok := data["button"].(string); ok {
		switch strings.ToLower(b) {
		case "left":
			return 0, true
		case "middle":
			return 1, true
		case "right":
			return 2, true
		case "x1", "back":
			return 3, true
		case "x2", "forward":
			return 4, true
		}
	}
	return -1, false
}

func mouseButtonFlags(btn int, up bool) (uint32, uint32) {
	switch btn {
	case 0:
		if up {
			return mouseeventfLeftUp, 0
		}
		return mouseeventfLeftDown, 0
	case 1:
		if up {
			return mouseeventfMiddleUp, 0
		}
		return mouseeventfMiddleDown, 0
	case 2:
		if up {
			return mouseeventfRightUp, 0
		}
		return mouseeventfRightDown, 0
	case 3:
		if up {
			return mouseeventfXUp, 1
		}
		return mouseeventfXDown, 1
	case 4:
		if up {
			return mouseeventfXUp, 2
		}
		return mouseeventfXDown, 2
	}
	return 0, 0
}

func applyInput(data map[string]any) {
	if data == nil {
		return
	}
	kind, _ := data["type"].(string)

	switch kind {
	case "text", "insertText", "commitText":
		if text, ok := data["text"].(string); ok && text != "" {
			sendText(text)
		}
		return
	case "key":
		if text, ok := data["text"].(string); ok && text != "" {
			sendText(text)
			return
		}
		code, _ := data["code"].(string)
		key, _ := data["key"].(string)
		vk := virtualKey(code)
		if vk == 0 {
			vk = virtualKeyFromKey(key)
		}
		down, _ := data["down"].(bool)
		if vk == 0 && len(key) == 1 {
			r := []rune(key)[0]
			if r >= 32 {
				sendUnicodeUnit(uint16(r), !down)
				return
			}
		}
		if vk == 0 {
			return
		}
		ext := extended[vk] || code == "NumpadEnter"
		sendKey(vk, !down, ext)
		return
	}

	// Mouse position (normalized 0..1 of the display, or absolute).
	if x, okX := data["x"].(float64); okX {
		if y, okY := data["y"].(float64); okY {
			if x < 0 {
				x = 0
			}
			if x > 1 {
				x = 1
			}
			if y < 0 {
				y = 0
			}
			if y > 1 {
				y = 1
			}
			mouse(mouseInput{
				dx:    int32(x * 65535),
				dy:    int32(y * 65535),
				flags: mouseeventfAbsolute | mouseeventfMove,
			})
		}
	} else if dx, ok := data["dx"].(float64); ok {
		dy, _ := data["dy"].(float64)
		mouse(mouseInput{dx: int32(dx), dy: int32(dy), flags: mouseeventfMove})
	}

	if kind == "down" || kind == "up" || kind == "mousedown" || kind == "mouseup" {
		up := kind == "up" || kind == "mouseup"
		if btn, ok := buttonFromData(data); ok {
			if flags, md := mouseButtonFlags(btn, up); flags != 0 {
				mouse(mouseInput{data: md, flags: flags})
			}
		}
	}

	if delta, ok := data["delta"].(float64); ok && delta != 0 {
		mouse(mouseInput{data: uint32(int32(delta)), flags: mouseeventfWheel})
	}
	if deltaY, ok := data["deltaY"].(float64); ok && deltaY != 0 {
		mouse(mouseInput{data: uint32(int32(deltaY * 120)), flags: mouseeventfWheel})
	}
	if deltaX, ok := data["deltaX"].(float64); ok && deltaX != 0 {
		mouse(mouseInput{data: uint32(int32(deltaX * 120)), flags: mouseeventfHWheel})
	}
}