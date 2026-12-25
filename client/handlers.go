package main

import (
	"os"
	"os/exec"
	"reflect"
	"strings"

	"oes/client/core"
	"oes/client/service"
	"oes/modules"

	"github.com/kataras/golog"
)

// simplified type of map used in packet payloads
type smap map[string]any

var handlers = map[string]func(modules.Packet, *core.Conn){
	`PING`:             ping,
	`OFFLINE`:          offline,
	`LOCK`:             lock,
	`LOGOFF`:           logoff,
	`HIBERNATE`:        hibernate,
	`SUSPEND`:          suspend,
	`RESTART`:          restart,
	`SHUTDOWN`:         shutdown,
	`SCREENSHOT`:       screenshot,
	`TERMINAL_INIT`:    initTerminal,
	`TERMINAL_INPUT`:   inputTerminal,
	`TERMINAL_RESIZE`:  resizeTerminal,
	`TERMINAL_PING`:    pingTerminal,
	`TERMINAL_KILL`:    killTerminal,
	`FILES_LIST`:       listFiles,
	`FILES_FETCH`:      fetchFile,
	`FILES_REMOVE`:     removeFiles,
	`FILES_UPLOAD`:     uploadFiles,
	`FILE_UPLOAD_TEXT`: uploadTextFile,
	`PROCESSES_LIST`:   listProcesses,
	`PROCESS_KILL`:     killProcess,
	`DESKTOP_INIT`:     initDesktop,
	`DESKTOP_PING`:     pingDesktop,
	`DESKTOP_KILL`:     killDesktop,
	`DESKTOP_SHOT`:     getDesktop,
	`DESKTOP_INPUT`:    inputDesktop,
	`COMMAND_EXEC`:     execCommand,
}

func init() {
	core.RegisterHandlers(handlers)
	core.SetRawTerminalHandler(service.InputRawTerminal)
}

func ping(pack modules.Packet, wsConn *core.Conn) {
	wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	device, err := core.GetPartialInfo()
	if err != nil {
		golog.Error(err)
		return
	}
	wsConn.SendPack(modules.CommonPack{Act: `DEVICE_UPDATE`, Data: *device})
}

func offline(pack modules.Packet, wsConn *core.Conn) {
	wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	core.Stop()
	wsConn.Close()
	os.Exit(0)
}

func lock(pack modules.Packet, wsConn *core.Conn) {
	if err := service.Lock(); err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	}
}

func logoff(pack modules.Packet, wsConn *core.Conn) {
	if err := service.Logoff(); err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	}
}

func hibernate(pack modules.Packet, wsConn *core.Conn) {
	if err := service.Hibernate(); err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	}
}

func suspend(pack modules.Packet, wsConn *core.Conn) {
	if err := service.Suspend(); err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	}
}

func restart(pack modules.Packet, wsConn *core.Conn) {
	if err := service.Restart(); err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	}
}

func shutdown(pack modules.Packet, wsConn *core.Conn) {
	if err := service.Shutdown(); err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	}
}

func screenshot(pack modules.Packet, wsConn *core.Conn) {
	bridgeVal, ok := pack.GetData(`bridge`, reflect.String)
	if !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	}
	bridge := bridgeVal.(string)

	display := 0
	if v, ok := pack.GetData(`display`, reflect.Float64); ok {
		display = int(v.(float64))
	}
	quality := 0
	if v, ok := pack.GetData(`quality`, reflect.Float64); ok {
		quality = int(v.(float64))
	}

	var err error
	if display == 0 && quality == 0 {
		err = service.GetScreenshot(bridge)
	} else {
		err = service.GetScreenshotDisplay(bridge, display, quality)
	}
	if err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
		return
	}
	wsConn.SendCallback(modules.Packet{Code: 0}, pack)
}

func initTerminal(pack modules.Packet, wsConn *core.Conn) {
	if err := service.InitTerminal(pack); err != nil {
		wsConn.SendCallback(modules.Packet{Act: `TERMINAL_INIT`, Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Act: `TERMINAL_INIT`, Code: 0}, pack)
	}
}

func inputTerminal(pack modules.Packet, wsConn *core.Conn)  { service.InputTerminal(pack) }
func resizeTerminal(pack modules.Packet, wsConn *core.Conn) { _ = service.ResizeTerminal(pack) }
func pingTerminal(pack modules.Packet, wsConn *core.Conn)   { service.PingTerminal(pack) }
func killTerminal(pack modules.Packet, wsConn *core.Conn)   { service.KillTerminal(pack) }

func listFiles(pack modules.Packet, wsConn *core.Conn) {
	path := `/`
	if val, ok := pack.GetData(`path`, reflect.String); ok {
		path = val.(string)
	}
	files, err := service.ListFiles(path)
	if err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0, Data: smap{`files`: files}}, pack)
	}
}

func fetchFile(pack modules.Packet, wsConn *core.Conn) {
	var path, filename, bridge string
	if val, ok := pack.GetData(`path`, reflect.String); !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|EXPLORER.FILE_OR_DIR_NOT_EXIST}`}, pack)
		return
	} else {
		path = val.(string)
	}
	if val, ok := pack.GetData(`file`, reflect.String); !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	} else {
		filename = val.(string)
	}
	if val, ok := pack.GetData(`bridge`, reflect.String); !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	} else {
		bridge = val.(string)
	}
	if err := service.FetchFile(path, filename, bridge); err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	}
}

func removeFiles(pack modules.Packet, wsConn *core.Conn) {
	val, ok := pack.Data[`files`]
	if !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|EXPLORER.FILE_OR_DIR_NOT_EXIST}`}, pack)
		return
	}
	slice, ok := val.([]any)
	if !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	}
	files := make([]string, 0, len(slice))
	for i := 0; i < len(slice); i++ {
		if file, ok := slice[i].(string); ok {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|EXPLORER.FILE_OR_DIR_NOT_EXIST}`}, pack)
		return
	}
	if err := service.RemoveFiles(files); err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	}
}

func uploadFiles(pack modules.Packet, wsConn *core.Conn) {
	var (
		start, end int64
		files      []string
		bridge     string
	)
	val, ok := pack.Data[`files`]
	if !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|EXPLORER.FILE_OR_DIR_NOT_EXIST}`}, pack)
		return
	}
	slice, ok := val.([]any)
	if !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	}
	for i := 0; i < len(slice); i++ {
		if file, ok := slice[i].(string); ok {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|EXPLORER.FILE_OR_DIR_NOT_EXIST}`}, pack)
		return
	}
	if val, ok := pack.GetData(`bridge`, reflect.String); !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	} else {
		bridge = val.(string)
	}
	if val, ok := pack.GetData(`start`, reflect.Float64); ok {
		start = int64(val.(float64))
	}
	if val, ok := pack.GetData(`end`, reflect.Float64); ok {
		end = int64(val.(float64))
		if end > 0 {
			end++
		}
	}
	if end > 0 && end < start {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	}
	if err := service.UploadFiles(files, bridge, start, end); err != nil {
		golog.Error(err)
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	}
}

func uploadTextFile(pack modules.Packet, wsConn *core.Conn) {
	var path, bridge string
	if val, ok := pack.GetData(`file`, reflect.String); !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|EXPLORER.FILE_OR_DIR_NOT_EXIST}`}, pack)
		return
	} else {
		path = val.(string)
	}
	if val, ok := pack.GetData(`bridge`, reflect.String); !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	} else {
		bridge = val.(string)
	}
	if err := service.UploadTextFile(path, bridge); err != nil {
		golog.Error(err)
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	}
}

func listProcesses(pack modules.Packet, wsConn *core.Conn) {
	processes, err := service.ListProcesses()
	if err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0, Data: map[string]any{`processes`: processes}}, pack)
	}
}

func killProcess(pack modules.Packet, wsConn *core.Conn) {
	val, ok := pack.GetData(`pid`, reflect.Float64)
	if !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	}
	pid := int32(val.(float64))

	tree := false
	if t, ok := pack.Data[`tree`]; ok {
		if b, ok := t.(bool); ok {
			tree = b
		}
	}

	var err error
	if tree {
		err = service.KillProcessTree(pid)
	} else {
		err = service.KillProcess(pid)
	}

	if err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Code: 0}, pack)
	}
}

func initDesktop(pack modules.Packet, wsConn *core.Conn) {
	if err := service.InitDesktop(pack, wsConn); err != nil {
		wsConn.SendCallback(modules.Packet{Act: `DESKTOP_INIT`, Code: 1, Msg: err.Error()}, pack)
	} else {
		wsConn.SendCallback(modules.Packet{Act: `DESKTOP_INIT`, Code: 0}, pack)
	}
}

func pingDesktop(pack modules.Packet, wsConn *core.Conn)  { service.PingDesktop(pack, wsConn) }
func killDesktop(pack modules.Packet, wsConn *core.Conn)  { service.KillDesktop(pack, wsConn) }
func getDesktop(pack modules.Packet, wsConn *core.Conn)   { service.GetDesktop(pack, wsConn) }
func inputDesktop(pack modules.Packet, wsConn *core.Conn) { service.InputDesktop(pack, wsConn) }

func execCommand(pack modules.Packet, wsConn *core.Conn) {
	cmdVal, ok := pack.Data[`cmd`]
	if !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	}
	cmd, ok := cmdVal.(string)
	if !ok || strings.TrimSpace(cmd) == `` {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	}

	argsVal, ok := pack.Data[`args`]
	if !ok {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`}, pack)
		return
	}
	args, _ := argsVal.(string)

	var proc *exec.Cmd
	if len(strings.TrimSpace(args)) == 0 {
		proc = exec.Command(cmd)
	} else {
		proc = exec.Command(cmd, strings.Fields(args)...)
	}

	if err := proc.Start(); err != nil {
		wsConn.SendCallback(modules.Packet{Code: 1, Msg: err.Error()}, pack)
		return
	}

	wsConn.SendCallback(modules.Packet{Code: 0, Data: map[string]any{
		`pid`: proc.Process.Pid,
	}}, pack)

	// Reap the child handle asynchronously so the OS does not leak handles.
	go func(p *os.Process) {
		_, _ = p.Wait()
	}(proc.Process)
}