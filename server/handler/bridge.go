package handler

import (
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"oes/modules"
	"oes/utils"
	"oes/utils/cmap"

	"github.com/gin-gonic/gin"
)

// Bridge is a utility that handles the binary flow from the client
// to the browser or flow from the browser to the client.

type Bridge struct {
	creation int64
	using    bool
	uuid     string
	lock     *sync.Mutex
	Dst      *gin.Context
	Src      *gin.Context
	ext      any
	OnPull   func(bridge *Bridge)
	OnPush   func(bridge *Bridge)
	OnFinish func(bridge *Bridge)
}

var bridges = cmap.New()

const (
	bridgeIdleTimeout = 60 * time.Second
	bridgeCopyBufSize = 2 << 14
)

func init() {
	go bridgeCleanup()
}

func bridgeCleanup() {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for now := range ticker.C {
		ts := now.Unix()
		stale := make([]string, 0)
		bridges.IterCb(func(k string, v any) bool {
			b, ok := v.(*Bridge)
			if !ok || b == nil {
				stale = append(stale, k)
				return true
			}
			if ts-b.creation > int64(bridgeIdleTimeout/time.Second) {
				// Drop both idle and stuck (using=true) bridges after 60s.
				stale = append(stale, b.uuid)
			}
			return true
		})
		for _, uuid := range stale {
			RemoveBridge(uuid)
		}
	}
}

func bridgeIDFromRequest(ctx *gin.Context) string {
	if v := ctx.Query(`bridge`); v != `` {
		return v
	}
	if v := ctx.PostForm(`bridge`); v != `` {
		return v
	}
	ct := strings.ToLower(ctx.GetHeader(`Content-Type`))
	if strings.Contains(ct, `application/json`) {
		var form struct {
			Bridge string `json:"bridge" form:"bridge" binding:"required"`
		}
		if err := ctx.ShouldBindJSON(&form); err == nil {
			return form.Bridge
		}
	}
	return ``
}

func CheckBridge(ctx *gin.Context) *Bridge {
	bridgeID := bridgeIDFromRequest(ctx)
	if bridgeID == `` {
		ctx.AbortWithStatusJSON(http.StatusBadRequest, modules.Packet{Code: -1, Msg: `${i18n|COMMON.INVALID_PARAMETER}`})
		return nil
	}
	val, ok := bridges.Get(bridgeID)
	if !ok {
		ctx.AbortWithStatusJSON(http.StatusBadRequest, modules.Packet{Code: -1, Msg: `${i18n|COMMON.INVALID_BRIDGE_ID}`})
		return nil
	}
	b, ok := val.(*Bridge)
	if !ok || b == nil {
		ctx.AbortWithStatusJSON(http.StatusBadRequest, modules.Packet{Code: -1, Msg: `${i18n|COMMON.INVALID_BRIDGE_ID}`})
		return nil
	}
	return b
}

// copyBridge streams bytes from src body to dst writer.
func copyBridge(src, dst *gin.Context) {
	if src == nil || dst == nil || src.Request == nil || dst.Writer == nil {
		return
	}
	var srcConn, dstConn net.Conn
	if c, ok := src.Request.Context().Value(`Conn`).(net.Conn); ok {
		srcConn = c
	}
	if c, ok := dst.Request.Context().Value(`Conn`).(net.Conn); ok {
		dstConn = c
	}

	flusher, _ := dst.Writer.(http.Flusher)
	buf := make([]byte, bridgeCopyBufSize)
	for {
		if srcConn != nil {
			_ = srcConn.SetReadDeadline(utils.Now.Add(5 * time.Second))
		}
		n, err := src.Request.Body.Read(buf)
		if n > 0 {
			if dstConn != nil {
				_ = dstConn.SetWriteDeadline(utils.Now.Add(10 * time.Second))
			}
			if _, werr := dst.Writer.Write(buf[:n]); werr != nil {
				break
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			break
		}
		if n == 0 {
			break
		}
	}
	if srcConn != nil {
		_ = srcConn.SetReadDeadline(time.Time{})
	}
	if dstConn != nil {
		_ = dstConn.SetWriteDeadline(time.Time{})
	}
}

func BridgePush(ctx *gin.Context) {
	bridge := CheckBridge(ctx)
	if bridge == nil {
		return
	}

	bridge.lock.Lock()
	if bridge.using || (bridge.Src != nil && bridge.Dst != nil) {
		bridge.lock.Unlock()
		ctx.AbortWithStatusJSON(http.StatusBadRequest, modules.Packet{Code: 1, Msg: `${i18n|COMMON.BRIDGE_IN_USE}`})
		return
	}
	bridge.Src = ctx
	bridge.using = true
	bridge.lock.Unlock()

	if bridge.OnPush != nil {
		bridge.OnPush(bridge)
	}

	if bridge.Dst != nil && bridge.Dst.Writer != nil {
		copyBridge(bridge.Src, bridge.Dst)
		if bridge.OnFinish != nil {
			bridge.OnFinish(bridge)
		}
		RemoveBridge(bridge.uuid)
		return
	}

	// Peer not connected yet; keep bridge alive until peer pulls (or timeout).
	ctx.Status(http.StatusOK)
}

func BridgePull(ctx *gin.Context) {
	bridge := CheckBridge(ctx)
	if bridge == nil {
		return
	}

	bridge.lock.Lock()
	if bridge.using || (bridge.Src != nil && bridge.Dst != nil) {
		bridge.lock.Unlock()
		ctx.AbortWithStatusJSON(http.StatusBadRequest, modules.Packet{Code: 1, Msg: `${i18n|COMMON.BRIDGE_IN_USE}`})
		return
	}
	bridge.Dst = ctx
	bridge.using = true
	bridge.lock.Unlock()

	if bridge.OnPull != nil {
		bridge.OnPull(bridge)
	}

	if bridge.Src != nil && bridge.Src.Request != nil && bridge.Src.Request.Body != nil {
		copyBridge(bridge.Src, bridge.Dst)
		if bridge.OnFinish != nil {
			bridge.OnFinish(bridge)
		}
		RemoveBridge(bridge.uuid)
		return
	}

	// Source not pushing yet; return OK, later Push will stream into this ctx?
	// If Push happens after Pull, the response is still open via Dst ctx, so
	// streaming would happen in BridgePush. To support that, keep using=true
	// only when streaming actually starts; here reset using so Push can claim.
	// Mark as waiting for src without blocking the bridge.
	bridge.lock.Lock()
	bridge.using = false
	bridge.lock.Unlock()
	ctx.Status(http.StatusOK)
}

func AddBridge(ext any, uuid string) *Bridge {
	bridge := &Bridge{
		creation: utils.Unix,
		uuid:     uuid,
		using:    false,
		lock:     &sync.Mutex{},
		ext:      ext,
	}
	bridges.Set(uuid, bridge)
	return bridge
}

func AddBridgeWithSrc(ext any, uuid string, Src *gin.Context) *Bridge {
	bridge := &Bridge{
		creation: utils.Unix,
		uuid:     uuid,
		using:    false,
		lock:     &sync.Mutex{},
		ext:      ext,
		Src:      Src,
	}
	bridges.Set(uuid, bridge)
	return bridge
}

func AddBridgeWithDst(ext any, uuid string, Dst *gin.Context) *Bridge {
	bridge := &Bridge{
		creation: utils.Unix,
		uuid:     uuid,
		using:    false,
		lock:     &sync.Mutex{},
		ext:      ext,
		Dst:      Dst,
	}
	bridges.Set(uuid, bridge)
	return bridge
}

func RemoveBridge(uuid string) {
	val, ok := bridges.Get(uuid)
	if !ok {
		return
	}
	bridges.Remove(uuid)
	b, ok := val.(*Bridge)
	if !ok || b == nil {
		return
	}
	if b.lock != nil {
		b.lock.Lock()
		defer b.lock.Unlock()
	}
	if b.Src != nil && b.Src.Request != nil && b.Src.Request.Body != nil {
		_ = b.Src.Request.Body.Close()
	}
	b.Src = nil
	b.Dst = nil
}