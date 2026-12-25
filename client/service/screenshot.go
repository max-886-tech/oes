package service

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"strings"

	"oes/client/core"

	kscreenshot "github.com/kbinani/screenshot"
)

const screenshotJPEGQuality = 80

// GetScreenshot captures the primary display, encodes it as JPEG,
// and pushes it to the bridge endpoint.
func GetScreenshot(bridge string) error {
	if strings.TrimSpace(bridge) == `` {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}
	return captureScreenshotToBridge(bridge, 0, screenshotJPEGQuality)
}

// GetScreenshotDisplay captures a specific display index (optional future use).
func GetScreenshotDisplay(bridge string, displayIndex int, quality int) error {
	if strings.TrimSpace(bridge) == `` {
		return errors.New(`${i18n|COMMON.INVALID_PARAMETER}`)
	}
	if quality <= 0 || quality > 100 {
		quality = screenshotJPEGQuality
	}
	return captureScreenshotToBridge(bridge, displayIndex, quality)
}

func captureScreenshotToBridge(bridge string, displayIndex int, quality int) error {
	num := kscreenshot.NumActiveDisplays()
	if num <= 0 {
		return errors.New(`${i18n|DESKTOP.NO_DISPLAY_FOUND}`)
	}
	if displayIndex < 0 || displayIndex >= num {
		return errors.New(`${i18n|DESKTOP.NO_DISPLAY_FOUND}`)
	}

	img, err := kscreenshot.CaptureDisplay(displayIndex)
	if err != nil {
		return err
	}
	if img == nil || img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		return errors.New(`${i18n|DESKTOP.NO_IMAGE_YET}`)
	}

	writer := new(bytes.Buffer)
	if err := jpeg.Encode(writer, img, &jpeg.Options{Quality: quality}); err != nil {
		return err
	}

	url := core.GetBaseURL(false) + `/api/bridge/push`
	resp, err := core.HTTP.R().
		SetBody(writer.Bytes()).
		SetQueryParam(`bridge`, bridge).
		Put(url)
	if err != nil {
		return err
	}
	if resp == nil {
		return errors.New(`${i18n|COMMON.UNKNOWN_ERROR}`)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(resp.String())
		if len(msg) > 512 {
			msg = msg[:512]
		}
		if msg != `` {
			return fmt.Errorf(`screenshot upload failed: %s: %s`, resp.Status, msg)
		}
		return fmt.Errorf(`screenshot upload failed: %s`, resp.Status)
	}
	return nil
}