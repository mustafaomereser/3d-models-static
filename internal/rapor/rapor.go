// Package rapor, analiz sonuçlarından indirilebilir, yazdırılabilir (PDF)
// tek dosyalık HTML rapor üretir.
package rapor

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"math"
	"strings"

	"fdm-analizor/internal/analiz"
	"fdm-analizor/internal/mesh"
)

// KalinlikOzet, rapordaki duvar kalınlığı özeti.
type KalinlikOzet struct {
	MinMM      float64
	OrtalamaMM float64
	InceAlan   float64 // mm²
	InceOran   float64 // 0–1
	Olcmeyen   int
}

// Veri, raporun tüm içeriği.
type Veri struct {
	DosyaAdi      string
	Tarih         string
	Gorsel        string // istemciden gelen PNG data URL (isteğe bağlı)
	Topo          mesh.Topoloji
	Min, Max      mesh.Vec3
	Parcalar      []mesh.Parca
	BaskiYonu     mesh.Vec3
	YonAday       *analiz.YonAday
	Alternatifler []analiz.YonAday
	Esik          float64
	Kalinlik      *KalinlikOzet
	InceBolgeler  []analiz.Bolge
	InceToplam    int
	KoseAci       float64
	KoseBolgeleri []analiz.KoseBolge
	KoseToplam    int
	Malzeme       analiz.Malzeme
	KullanimIsi   float64
	YukSonuclari  []analiz.YukSonuc
	Ayar          analiz.BaskiAyari
	Malzemeler    []analiz.MalzemeSkor
	Duzenlemeler  []string
}

//go:embed sablon.html
var sablonMetni string

var sablon = template.Must(template.New("rapor").Funcs(template.FuncMap{
	"f1":    func(v float64) string { return trSayi(v, 1) },
	"f2":    func(v float64) string { return trSayi(v, 2) },
	"f0":    func(v float64) string { return trSayi(v, 0) },
	"cm3":   func(v float64) string { return trSayi(v/1000, 2) },
	"yuzde": func(v float64) string { return trSayi(v*100, 1) },
	"yon":   yonMetni,
	"inc":   func(i int) int { return i + 1 },
	"boyut": func(a, b mesh.Vec3) string {
		return trSayi(b[0]-a[0], 1) + " × " + trSayi(b[1]-a[1], 1) + " × " + trSayi(b[2]-a[2], 1) + " mm"
	},
	"vec": func(v mesh.Vec3) string {
		return "(" + trSayi(v[0], 1) + "; " + trSayi(v[1], 1) + "; " + trSayi(v[2], 1) + ")"
	},
	"derece": func(v float64) string { return trSayi(v, 0) + "°" },
	"img": func(s string) template.URL {
		if strings.HasPrefix(s, "data:image/png;base64,") || strings.HasPrefix(s, "data:image/jpeg;base64,") {
			return template.URL(s)
		}
		return ""
	},
	"sinif": func(s string) string {
		switch s {
		case "kırılır", "yüksek":
			return "kotu"
		case "riskli", "orta":
			return "orta"
		}
		return "iyi"
	},
}).Parse(sablonMetni))

// Yaz, raporu HTML olarak yazar.
func Yaz(w io.Writer, v *Veri) error { return sablon.Execute(w, v) }

// trSayi, Türkçe ondalık ayırıcıyla biçimler (1.234,5).
func trSayi(v float64, b int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "—"
	}
	s := fmt.Sprintf("%.*f", b, v)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	tam, ond, _ := strings.Cut(s, ".")
	var sb strings.Builder
	for i, c := range tam {
		if i > 0 && (len(tam)-i)%3 == 0 {
			sb.WriteByte('.')
		}
		sb.WriteRune(c)
	}
	out := sb.String()
	if ond != "" {
		out += "," + ond
	}
	if neg {
		out = "-" + out
	}
	return out
}

// yonMetni, baskı yönünü okunur hale getirir (ör. "+Z (varsayılan)").
func yonMetni(u mesh.Vec3) string {
	u = u.Norm()
	adlar := []string{"X", "Y", "Z"}
	for i := 0; i < 3; i++ {
		if math.Abs(u[i]) > 0.999 {
			isaret := "+"
			if u[i] < 0 {
				isaret = "−"
			}
			return isaret + adlar[i] + " yukarı"
		}
	}
	return fmt.Sprintf("(%s; %s; %s) yukarı", trSayi(u[0], 2), trSayi(u[1], 2), trSayi(u[2], 2))
}
