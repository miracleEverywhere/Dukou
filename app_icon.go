package main

import (
	"sync"

	"github.com/egoist/mygo/ui"

	brand "dukou/resources"
)

var (
	appLogoOnce sync.Once
	appLogo     *ui.Bitmap
)

// appLogoBitmap decodes the same generated artwork that is embedded in the
// executable and served as the browser favicon. The pointer is shared by every
// render, so navigating between workspaces does not decode it again.
func appLogoBitmap() *ui.Bitmap {
	appLogoOnce.Do(func() {
		var err error
		appLogo, err = ui.DecodeBitmap(brand.IconPNG)
		if err != nil {
			panic("decode embedded app icon: " + err.Error())
		}
	})
	return appLogo
}
