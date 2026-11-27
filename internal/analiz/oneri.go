package analiz

import (
	"fmt"
	"math"
	"regexp"
	"sort"
)

// BaskiAyari, dilimleyici için önerilen ayarlar.
type BaskiAyari struct {
	Nozul            float64  `json:"nozulMM"`
	CizgiGenisligi   float64  `json:"cizgiGenisligiMM"`
	KatmanYuksekligi float64  `json:"katmanYuksekligiMM"`
	DuvarSayisi      int      `json:"duvarSayisi"`
	UstKatman        int      `json:"ustKatman"`
	AltKatman        int      `json:"altKatman"`
	Dolgu            int      `json:"dolguYuzde"`
	DolguDeseni      string   `json:"dolguDeseni"`
	Gerekce          []string `json:"gerekce"`
}

// MalzemeSkor, bir malzemenin yüklere göre en kötü güvenlik katsayısı.
type MalzemeSkor struct {
	Ad       string  `json:"ad"`
	EnKotuSF float64 `json:"enKotuSF"` // yük yoksa 0
	IsiC     float64 `json:"isiC"`
	Zorluk   int     `json:"zorluk"`
	Uygun    bool    `json:"uygun"`
	Aciklama string  `json:"aciklama"`
}

// AyarGirdi, öneri motorunun girdileri.
type AyarGirdi struct {
	MinKalinlik  float64    // modeldeki en ince ölçülen duvar (mm)
	Esik         float64    // kullanıcı eşiği
	InceOran     float64    // eşik altı alan oranı (0–1)
	KoseSayisi   int        // keskin iç köşe bölgesi sayısı
	YukSonuclari []YukSonuc // seçili malzeme ile
	MinIsiC      float64    // kullanım sıcaklığı (ör. batarya/araç için 60)
}

// AyarOner, ölçülen geometri ve yüklere göre duvar/dolgu önerisi üretir.
// FDM'de dayanımı en çok çevre (duvar) sayısı belirler; dolgu ikincildir.
func AyarOner(g AyarGirdi) BaskiAyari {
	a := BaskiAyari{Nozul: 0.4, CizgiGenisligi: 0.45, KatmanYuksekligi: 0.2, DuvarSayisi: 3, UstKatman: 5, AltKatman: 4, Dolgu: 20, DolguDeseni: "gyroid"}
	enKotu := math.Inf(1)
	yuksekRisk := false
	for _, y := range g.YukSonuclari {
		if y.Kiris != nil && y.Guvenlik > 0 {
			enKotu = math.Min(enKotu, y.Guvenlik)
		}
		if y.Risk >= 70 {
			yuksekRisk = true
		}
	}

	// Duvar: eşik kalınlığı tamamen çevreyle dolsun (iki taraftan çevre)
	hedef := math.Max(g.Esik, 1.2)
	d := int(math.Ceil(hedef / (2 * a.CizgiGenisligi)))
	if d > a.DuvarSayisi {
		a.DuvarSayisi = d
		a.Gerekce = append(a.Gerekce, fmt.Sprintf("%.1f mm'ye kadar olan duvarların tamamen çevreyle (dolgusuz) basılması için %d duvar.", hedef, d))
	}
	if g.MinKalinlik > 0 && g.MinKalinlik < 2*a.CizgiGenisligi {
		a.Gerekce = append(a.Gerekce, fmt.Sprintf("En ince duvar %.2f mm: iki çizgi genişliğinden (%.2f mm) ince; dilimleyicide boşluk/eksik basım olabilir. 'İnce duvarları algıla' (Arachne) açın veya kalınlaştırın.", g.MinKalinlik, 2*a.CizgiGenisligi))
	}
	switch {
	case enKotu < 1:
		a.DuvarSayisi = max(a.DuvarSayisi, 6)
		a.Dolgu, a.DolguDeseni = 50, "gyroid"
		a.UstKatman, a.AltKatman = 7, 6
		a.Gerekce = append(a.Gerekce, fmt.Sprintf("En kötü güvenlik katsayısı %.2f < 1: parça bu yükte kırılır. 6 duvar + %%50 gyroid önerilir; geometri veya malzeme de değişmeli.", enKotu))
	case enKotu < 2:
		a.DuvarSayisi = max(a.DuvarSayisi, 5)
		a.Dolgu, a.DolguDeseni = 35, "gyroid"
		a.UstKatman, a.AltKatman = 6, 5
		a.Gerekce = append(a.Gerekce, fmt.Sprintf("En kötü güvenlik katsayısı %.2f (< 2): 5 duvar + %%35 gyroid ile pay artırılır.", enKotu))
	case !math.IsInf(enKotu, 1):
		a.DuvarSayisi = max(a.DuvarSayisi, 4)
		a.Gerekce = append(a.Gerekce, fmt.Sprintf("Güvenlik katsayısı %.2f: yeterli; 4 duvar tekrarlı kullanımda pay bırakır.", enKotu))
	}
	if yuksekRisk {
		a.KatmanYuksekligi = 0.16
		a.Gerekce = append(a.Gerekce, "Katman ayrılma riski yüksek: daha ince katman (0.16 mm), yüksek nozul sıcaklığı (+5–10 °C) ve düşük fan katmanlar arası bağı güçlendirir.")
	}
	if g.KoseSayisi > 0 {
		a.Gerekce = append(a.Gerekce, fmt.Sprintf("%d keskin iç köşe bölgesi var: CAD'de en az 0.5–1 mm fillet ya da takviye kaburgası ekleyin.", g.KoseSayisi))
	}
	if g.InceOran > 0.05 {
		a.Gerekce = append(a.Gerekce, fmt.Sprintf("Yüzeyin %%%.0f kadarı eşikten ince: bu bölgeleri kalınlaştırmak duvar sayısından daha etkilidir.", g.InceOran*100))
	}
	if len(a.Gerekce) == 0 {
		a.Gerekce = append(a.Gerekce, "Belirgin sorun yok: genel amaçlı ayarlar.")
	}
	for i := range a.Gerekce {
		a.Gerekce[i] = Virgul(a.Gerekce[i])
	}
	return a
}

// MalzemeSirala, her malzeme için yük analizini tekrarlayıp en kötü güvenlik
// katsayısına göre sıralar; kullanım sıcaklığının altında kalanları uygun dışı sayar.
func MalzemeSirala(tablo *MalzemeTablosu, sf func(Malzeme) float64, minIsiC float64) []MalzemeSkor {
	var out []MalzemeSkor
	for _, mz := range tablo.Malzemeler {
		s := MalzemeSkor{Ad: mz.Ad, IsiC: mz.IsiC, Uygun: true, Aciklama: mz.Not}
		if sf != nil {
			s.EnKotuSF = sf(mz)
		}
		if minIsiC > 0 && mz.IsiC < minIsiC+5 {
			s.Uygun = false
		}
		if s.EnKotuSF > 0 && s.EnKotuSF < 2 {
			s.Uygun = false
		}
		s.Zorluk = mz.Zorluk
		out = append(out, s)
	}
	// Uygun olanlar önce ve aralarında basması en kolay olan; uygun olmayanlar
	// en yüksek güvenlik katsayısına göre.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Uygun != out[j].Uygun {
			return out[i].Uygun
		}
		if out[i].Uygun && out[i].Zorluk != out[j].Zorluk {
			return out[i].Zorluk < out[j].Zorluk
		}
		if out[i].EnKotuSF != out[j].EnKotuSF {
			return out[i].EnKotuSF > out[j].EnKotuSF
		}
		return out[i].IsiC > out[j].IsiC
	})
	return out
}

var ondalikNokta = regexp.MustCompile(`(\d)\.(\d)`)

// Virgul, metindeki ondalık noktaları Türkçe ondalık virgüle çevirir ("1.82" → "1,82").
func Virgul(s string) string { return ondalikNokta.ReplaceAllString(s, "$1,$2") }
