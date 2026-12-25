package handler

import (
	"net/http"
	"time"

	"oes/modules"
	"oes/server/common"
	"oes/utils"
	"oes/utils/melody"

	"github.com/gin-gonic/gin"
)

// GetScreenshot will call client to screenshot.
func GetScreenshot(ctx *gin.Context) {
	target, ok := CheckForm(ctx, nil)
	if !ok {
		return
	}
	bridgeID := utils.GetStrUUID()
	trigger := utils.GetStrUUID()
	wait := make(chan bool)
	called := false
	common.SendPackByUUID(modules.Packet{Act: `SCREENSHOT`, Data: gin.H{`bridge`: bridgeID}, Event: trigger}, target)
	common.AddEvent(func(p modules.Packet, _ *melody.Session) {
		called = true
		RemoveBridge(bridgeID)
		common.RemoveEvent(trigger)
		ctx.AbortWithStatusJSON(http.StatusInternalServerError, modules.Packet{Code: 1, Msg: p.Msg})
		common.Warn(ctx, `SCREENSHOT`, `fail`, p.Msg, nil)
		wait <- false
	}, target, trigger)
	instance := AddBridgeWithDst(nil, bridgeID, ctx)
	instance.OnPush = func(b *Bridge) {
		called = true
		common.RemoveEvent(trigger)
		ctx.Header(`Content-Type`, `image/png`)
	}
	instance.OnFinish = func(b *Bridge) {
		if called {
			common.Info(ctx, `SCREENSHOT`, `success`, ``, nil)
		}
		wait <- false
	}
	select {
	case <-wait:
	case <-time.After(5 * time.Second):
		if !called {
			RemoveBridge(bridgeID)
			common.RemoveEvent(trigger)
			ctx.AbortWithStatusJSON(http.StatusGatewayTimeout, modules.Packet{Code: 1, Msg: `${i18n|COMMON.RESPONSE_TIMEOUT}`})
			common.Warn(ctx, `SCREENSHOT`, `fail`, `timeout`, nil)
		} else {
			<-wait
		}
	}
	close(wait)
}