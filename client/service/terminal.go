package service

import (
	"encoding/hex"
	"errors"
	"io"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"

	"oes/client/core"
	"oes/modules"
	"oes/utils"
	"oes/utils/cmap"

	"github.com/kataras/golog"
)

// packet explanation:

// +---------+---------+----------+-------------+------+
// | magic   | op code | event id | data length | data |
// +---------+---------+----------+-------------+------+
// | 5 bytes | 1 byte  | 16 bytes | 2 bytes     | -    |
// +---------+---------+----------+-------------+------+

// magic:
// []byte{34, 22, 19, 17, 21}

// op code:
// 00: binary packet
// 01: JSON packet

var (
	errDataNotFound = errors.New(`no input found in packet`)
	errDataInvalid  = errors.New(`can not parse data in packet`)
	errUUIDNotFound = errors.New(`can not find terminal identifier`)
)

type termSession struct {
	uuid      string
	lastPack  int64
	rawEvent  []byte
	event     string
	escape    bool
	cmd       *exec.Cmd
	stdout    io.ReadCloser
	stderr    io.ReadCloser
	stdin     io.WriteCloser
	conn      *core.Conn
	writeMu   sync.Mutex
	quitOnce  sync.Once
	closeOnce sync.Once
}

var (
	termSessions   = cmap.New()
	termDefaultCmd = ``
)

const termHealthMaxInterval = 300

func init() {
	func() {
		defer func() {
			_ = recover()
		}()
		kernel32 := syscall.NewLazyDLL(`kernel32.dll`)
		kernel32.NewProc(`SetConsoleCP`).Call(65001)
		kernel32.NewProc(`SetConsoleOutputCP`).Call(65001)
	}()
	go terminalHealthCheck()
}

func (s *termSession) touch() {
	s.lastPack = utils.Unix
}

func termConn(s *termSession) *core.Conn {
	if s != nil && s.conn != nil {
		return s.conn
	}
	return core.WSConn
}

func termSendRaw(s *termSession, data []byte, service byte, op byte) bool {
	if s == nil || len(s.rawEvent) == 0 {
		return false
	}
	conn := termConn(s)
	if conn == nil {
		return false
	}
	if err := conn.SendRawData(s.rawEvent, data, service, op); err != nil {
		golog.Error(`terminal send: `, err)
		return false
	}
	return true
}

func termSecret(s *termSession) []byte {
	conn := termConn(s)
	if conn == nil {
		return nil
	}
	return conn.GetSecret()
}

func termNotifyQuit(s *termSession, msg string) {
	if s == nil {
		return
	}
	s.quitOnce.Do(func() {
		data, err := utils.JSON.Marshal(modules.Packet{Act: `TERMINAL_QUIT`, Msg: msg})
		if err != nil {
			return
		}
		if secret := termSecret(s); secret != nil {
			data = utils.XOR(data, secret)
		}
		termSendRaw(s, data, 21, 1)
	})
}

func InitTerminal(pack modules.Packet) error {
	uuidVal, ok := pack.GetData(`terminal`, reflect.String)
	if !ok || strings.TrimSpace(uuidVal.(string)) == `` {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}
	uuid := uuidVal.(string)

	rawEvent, err := hex.DecodeString(pack.Event)
	if err != nil || len(rawEvent) == 0 {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}

	cmd := exec.Command(getTerminalCmd())

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdout.Close()
		return err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = stdout.Close()
		_ = stderr.Close()
		return err
	}

	sess := &termSession{
		uuid:     uuid,
		cmd:      cmd,
		event:    pack.Event,
		escape:   false,
		stdout:   stdout,
		stderr:   stderr,
		stdin:    stdin,
		rawEvent: rawEvent,
		lastPack: utils.Unix,
		conn:     core.WSConn,
	}

	if err := cmd.Start(); err != nil {
		_ = stdout.Close()
		_ = stderr.Close()
		_ = stdin.Close()
		return err
	}

	// Replace any existing session with the same UUID.
	if old, ok := termSessions.Get(uuid); ok {
		if prev, ok := old.(*termSession); ok {
			prev.escape = true
			termNotifyQuit(prev, `${i18n|TERMINAL.SESSION_CLOSED}`)
			termKillSession(prev)
		}
	}

	termSessions.Set(uuid, sess)

	go termReadSender(sess, stdout)
	go termReadSender(sess, stderr)
	go termWait(sess)

	return nil
}

func termReadSender(sess *termSession, rc io.ReadCloser) {
	if sess == nil || rc == nil {
		return
	}
	const maxBuf = 32 * 1024
	for !sess.escape {
		buffer := make([]byte, maxBuf)
		n, err := rc.Read(buffer)
		if n > 0 {
			chunk := buffer[:n]
			sess.touch()
			if n > 1024 {
				termSendRaw(sess, chunk, 21, 0)
			} else {
				payload, _ := utils.JSON.Marshal(modules.Packet{
					Act: `TERMINAL_OUTPUT`,
					Data: map[string]any{
						`output`: hex.EncodeToString(chunk),
					},
				})
				if secret := termSecret(sess); secret != nil {
					payload = utils.XOR(payload, secret)
				}
				termSendRaw(sess, payload, 21, 1)
			}
		}
		if err != nil {
			if err != io.EOF && !sess.escape {
				golog.Error(`terminal read: `, err)
			}
			sess.escape = true
			termNotifyQuit(sess, ``)
			return
		}
	}
}

func termWait(sess *termSession) {
	if sess == nil || sess.cmd == nil {
		return
	}
	err := sess.cmd.Wait()
	if err != nil && !sess.escape {
		golog.Error(`terminal wait: `, err)
	}
	sess.escape = true
	termNotifyQuit(sess, ``)
	termSessions.Remove(sess.uuid)
}

func termKillSession(sess *termSession) {
	if sess == nil {
		return
	}
	sess.escape = true
	sess.closeOnce.Do(func() {
		if sess.stdin != nil {
			_ = sess.stdin.Close()
		}
		if sess.stdout != nil {
			_ = sess.stdout.Close()
		}
		if sess.stderr != nil {
			_ = sess.stderr.Close()
		}
		if sess.cmd != nil && sess.cmd.Process != nil {
			_ = sess.cmd.Process.Kill()
		}
	})
}

func termWrite(sess *termSession, input []byte) {
	if sess == nil || sess.stdin == nil || len(input) == 0 {
		return
	}
	sess.writeMu.Lock()
	defer sess.writeMu.Unlock()
	if sess.escape {
		return
	}
	if _, err := sess.stdin.Write(input); err != nil {
		golog.Error(`terminal write: `, err)
		sess.escape = true
	}
	sess.touch()
}

func InputRawTerminal(input []byte, uuid string) {
	val, ok := termSessions.Get(uuid)
	if !ok {
		return
	}
	sess, ok := val.(*termSession)
	if !ok {
		return
	}
	termWrite(sess, input)
}

func InputTerminal(pack modules.Packet) {
	inputVal, ok := pack.GetData(`input`, reflect.String)
	if !ok {
		return
	}
	input, err := hex.DecodeString(inputVal.(string))
	if err != nil {
		return
	}

	uuidVal, ok := pack.GetData(`terminal`, reflect.String)
	if !ok {
		return
	}
	val, ok := termSessions.Get(uuidVal.(string))
	if !ok {
		return
	}
	sess, ok := val.(*termSession)
	if !ok {
		return
	}
	termWrite(sess, input)
}

func ResizeTerminal(pack modules.Packet) error {
	// Windows console resize is not implemented; keep the session alive.
	uuidVal, ok := pack.GetData(`terminal`, reflect.String)
	if !ok {
		return nil
	}
	if val, ok := termSessions.Get(uuidVal.(string)); ok {
		if sess, ok := val.(*termSession); ok {
			sess.touch()
		}
	}
	return nil
}

func KillTerminal(pack modules.Packet) {
	uuidVal, ok := pack.GetData(`terminal`, reflect.String)
	if !ok {
		return
	}
	uuid := uuidVal.(string)
	val, ok := termSessions.Get(uuid)
	if !ok {
		return
	}
	sess, ok := val.(*termSession)
	if !ok {
		return
	}
	termSessions.Remove(uuid)
	sess.escape = true
	termNotifyQuit(sess, `${i18n|TERMINAL.SESSION_CLOSED}`)
	termKillSession(sess)
	sess.rawEvent = nil
}

func PingTerminal(pack modules.Packet) {
	uuidVal, ok := pack.GetData(`terminal`, reflect.String)
	if !ok {
		return
	}
	val, ok := termSessions.Get(uuidVal.(string))
	if !ok {
		return
	}
	if sess, ok := val.(*termSession); ok {
		sess.touch()
	}
}

func getTerminalCmd() string {
	if termDefaultCmd != `` {
		return termDefaultCmd
	}
	cmdTable := []string{`powershell.exe`, `cmd.exe`}
	for _, cmd := range cmdTable {
		if _, err := exec.LookPath(cmd); err == nil {
			termDefaultCmd = cmd
			return cmd
		}
	}
	return `cmd.exe`
}

func terminalHealthCheck() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for now := range ticker.C {
		ts := now.Unix()
		expired := make([]string, 0)
		termSessions.IterCb(func(uuid string, t any) bool {
			sess, ok := t.(*termSession)
			if !ok || sess == nil {
				expired = append(expired, uuid)
				return true
			}
			if ts-sess.lastPack > termHealthMaxInterval {
				expired = append(expired, uuid)
			}
			return true
		})
		for _, uuid := range expired {
			val, ok := termSessions.Get(uuid)
			if !ok {
				continue
			}
			sess, _ := val.(*termSession)
			termSessions.Remove(uuid)
			if sess != nil {
				sess.escape = true
				termNotifyQuit(sess, `${i18n|TERMINAL.SESSION_CLOSED}`)
				termKillSession(sess)
			}
		}
	}
}