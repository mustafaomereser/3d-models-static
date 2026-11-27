//go:build windows

package main

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/jchv/go-webview2"
)

func init() {
	// Pencere ve mesaj döngüsü ana iş parçacığında çalışmalı.
	runtime.LockOSThread()
}

// pencereAc, arayüzü tarayıcı çubuğu olmayan yerel bir uygulama penceresinde açar
// (Windows'un gömülü web motoru WebView2). Pencere kapanınca döner.
// WebView2 çalışma zamanı yoksa false döner; çağıran tarayıcıya düşer.
func pencereAc(url string) bool {
	veriYolu := ""
	if d, err := os.UserCacheDir(); err == nil {
		veriYolu = filepath.Join(d, "FDMAnalizor")
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  veriYolu,
		WindowOptions: webview2.WindowOptions{
			Title:  "FDM Dayanım Analizörü",
			Width:  1500,
			Height: 920,
			Center: true,
		},
	})
	if w == nil {
		return false
	}
	defer w.Destroy()
	w.Navigate(url)
	w.Run()
	return true
}
