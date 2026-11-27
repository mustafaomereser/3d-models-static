// Komut analizor, FDM baskı dayanım analizörüdür. Varsayılan olarak kendi
// uygulama penceresinde açılır (Windows: gömülü WebView2); -pencere=false ile
// yalnız yerel sunucu olarak çalışır ve tarayıcıdan kullanılır.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

func main() {
	port := flag.Int("port", 8080, "dinlenecek port (doluysa pencere kipinde boş bir port seçilir)")
	pencere := flag.Bool("pencere", true, "kendi uygulama penceresinde aç")
	tarayici := flag.Bool("tarayici", false, "pencere yerine varsayılan tarayıcıda aç")
	yalnizSunucu := flag.Bool("yalniz-sunucu", false, "pencere ya da tarayıcı açmadan yalnız sunucuyu çalıştır")
	malzeme := flag.String("malzeme", "malzemeler.json", "düzenlenebilir malzeme tablosu (göreli yol exe klasörüne göredir)")
	flag.Parse()

	// Göreli malzeme yolu exe'nin yanına: çift tıklayınca da aynı dosya kullanılır
	if !filepath.IsAbs(*malzeme) {
		if exe, err := os.Executable(); err == nil {
			*malzeme = filepath.Join(filepath.Dir(exe), *malzeme)
		}
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil && *pencere && !*tarayici {
		ln, err = net.Listen("tcp", "127.0.0.1:0") // ikinci pencere: rastgele boş port
	}
	if err != nil {
		log.Fatalf("port açılamadı: %v", err)
	}
	url := fmt.Sprintf("http://localhost:%d", ln.Addr().(*net.TCPAddr).Port)
	log.Printf("FDM Dayanım Analizörü: %s", url)

	srv := &http.Server{
		Handler:           yeniSunucu(*malzeme).yonlendirici(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	if *yalnizSunucu {
		select {}
	}
	if *pencere && !*tarayici {
		if pencereAc(url) {
			return // pencere kapandı: uygulama biter
		}
		log.Printf("WebView2 bulunamadı; tarayıcıda açılıyor")
	}
	tarayiciAc(url)
	select {} // tarayıcı kipinde sunucu Ctrl+C'ye kadar çalışır
}

// tarayiciAc, varsayılan tarayıcıda adresi açmayı dener; olmazsa sessizce geçer.
func tarayiciAc(url string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	_ = c.Start()
}
