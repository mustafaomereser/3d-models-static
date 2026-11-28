package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"fdm-analizor/internal/analiz"
	"fdm-analizor/internal/mesh"
	"fdm-analizor/internal/stl"
)

// Dilimleyici projesi (3MF) dışa aktarma: tabladaki yerleşim + dayanım için düzeltilmiş
// dilimleyici ayarları tek dosyada. Kullanıcı dosyayı açıp yalnız "Dilimle" der.

// sablonYolu, son açılan dilimleyici projesinin ayarlarının saklandığı dosya: STL ile
// açılan modellerde de yazıcı/filament profili bu şablondan alınır.
func (s *sunucu) sablonYolu() string {
	return filepath.Join(filepath.Dir(s.malzemeYolu), "dilimleyici_sablonu.json")
}

func (s *sunucu) sablonKaydet(proje map[string]any) {
	b, err := json.Marshal(proje)
	if err == nil {
		err = os.WriteFile(s.sablonYolu(), b, 0o644)
	}
	if err != nil {
		log.Printf("dilimleyici şablonu kaydedilemedi: %v", err)
	}
}

func (s *sunucu) sablonOku() map[string]any {
	b, err := os.ReadFile(s.sablonYolu())
	if err != nil {
		return nil
	}
	var p map[string]any
	if json.Unmarshal(b, &p) != nil {
		return nil
	}
	return p
}

// projeKopya, ayar haritasının derin kopyası (dizi değerler paylaşılmasın).
func projeKopya(p map[string]any) map[string]any {
	out := make(map[string]any, len(p))
	for k, v := range p {
		if d, ok := v.([]any); ok {
			v = append([]any(nil), d...)
		}
		out[k] = v
	}
	return out
}

// duzAyar, proje ayarlarını düz anahtar→değer haritasına çevirir (dizide ilk eleman).
func duzAyar(p map[string]any) map[string]string {
	out := make(map[string]string, len(p))
	for k, v := range p {
		switch x := v.(type) {
		case string:
			out[k] = x
		case []any:
			if len(x) > 0 {
				out[k] = fmt.Sprint(x[0])
			}
		case float64, bool:
			out[k] = fmt.Sprint(x)
		}
	}
	return out
}

type projeIstek struct {
	istek
	Plakalar [][]struct {
		Indeks int         `json:"indeks"`
		M      [16]float64 `json:"m"`
	} `json:"plakalar"`
	TablaW float64 `json:"tablaW"`
	TablaD float64 `json:"tablaD"`
	Ek     string  `json:"ek"`
	Ayarla *bool   `json:"ayarla"` // false: ayarlar olduğu gibi kalır
}

// projeIndir, plakaları ve dayanım ayarlarını dilimleyici projesi (3MF) olarak indirir.
func (s *sunucu) projeIndir(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist projeIstek
	ist.Parca = -1
	if !jsonOku(w, r, &ist) {
		return
	}
	ist.varsayilan()
	bas := time.Now()

	// Öneri: ölçülen kalınlık, köşe ve yüklere göre duvar/dolgu (analiz yoksa genel dayanım ayarı)
	oneri := analiz.AyarOner(analiz.AyarGirdi{Esik: ist.Esik})
	md.mu.Lock()
	if d, err := s.degerlendir(r.Context(), md, ist.istek); err == nil {
		oneri = d.Ayar
	}
	m := md.m
	md.mu.Unlock()

	proje, kaynak := md.proje, "proje"
	if proje == nil {
		proje, kaynak = s.sablonOku(), "sablon"
	}
	var duz map[string]string
	if proje != nil {
		proje = projeKopya(proje)
		duz = duzAyar(proje)
	} else {
		kaynak, duz = "yok", md.ayarlar
		if duz == nil {
			duz = map[string]string{}
		}
	}
	var degisim []analiz.AyarDegisim
	var nesneAyar map[string]string
	if ist.Ayarla == nil || *ist.Ayarla {
		var yeni map[string]string
		yeni, degisim = analiz.DayanimAyarlari(duz, oneri)
		if proje != nil {
			analiz.AyarUygula(proje, yeni)
		} else {
			// Proje ayarı yoksa işlem ayarları nesne başına yazılır (filament ayarları elle girilmeli)
			nesneAyar = map[string]string{}
			for k, v := range yeni {
				if !analiz.FilamentAnahtari[k] {
					nesneAyar[k] = v
				}
			}
		}
	}

	uyg := ""
	if proje != nil {
		uyg, _ = proje[uygulamaAnahtari].(string)
		delete(proje, uygulamaAnahtari)
	}
	p := &stl.TMFProje{TablaW: ist.TablaW, TablaD: ist.TablaD, Ayarlar: proje, NesneAyar: nesneAyar, Uygulama: uyg}
	if p.TablaW <= 0 || p.TablaD <= 0 {
		p.TablaW, p.TablaD = 220, 220
	}
	adlar := parcaAdlari(md)
	toplam := 0
	for _, pl := range ist.Plakalar {
		var nesneler []stl.TMFNesne
		for _, x := range pl {
			if x.Indeks < 0 || x.Indeks >= len(m.Parcalar) {
				continue
			}
			nesneler = append(nesneler, govdeNesne(m, x.Indeks, x.M, adlar[x.Indeks]))
			toplam++
		}
		p.Plakalar = append(p.Plakalar, nesneler)
	}
	if toplam == 0 {
		hataYaz(w, http.StatusBadRequest, "dışa aktarılacak parça yok")
		return
	}
	ek := ist.Ek
	if ek == "" || len(ek) > 32 {
		ek = "dilimleyici"
	}
	ad := strings.TrimSuffix(yeniAd(md.ad, ek), ".stl") + ".3mf"
	ozet, _ := json.Marshal(degisim)
	w.Header().Set("Content-Type", "model/3mf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", asciiAd(ad), url.PathEscape(ad)))
	w.Header().Set("X-Ayar-Degisim", url.QueryEscape(string(ozet)))
	w.Header().Set("X-Ayar-Kaynak", kaynak)
	if err := stl.TMFProjeYaz(w, p); err != nil {
		log.Printf("3mf yazılamadı: %v", err)
		return
	}
	log.Printf("3mf projesi: %s, %d parça, %d plaka, %d ayar değişti (%s), %v", path.Base(ad), toplam, len(p.Plakalar), len(degisim), kaynak, time.Since(bas))
}

// uygulamaAnahtari, şablonda kaynak dilimleyicinin adını saklayan iç anahtar (dosyaya yazılmaz).
const uygulamaAnahtari = "__uygulama"

// govdeNesne, bir gövdeyi dönüşüm matrisiyle (sütun öncelikli 4×4) indeksli nesneye çevirir.
func govdeNesne(m *mesh.Mesh, i int, e [16]float64, ad string) stl.TMFNesne {
	pr := m.Parcalar[i]
	yerel := map[int32]int32{}
	n := stl.TMFNesne{Ad: ad}
	for t := pr.Bas; t < pr.Son; t++ {
		u := m.Ucgenler[t]
		var y [3]int32
		for k := 0; k < 3; k++ {
			j, ok := yerel[int32(u[k])]
			if !ok {
				v := m.Tepeler[u[k]]
				j = int32(len(n.Tepeler))
				yerel[int32(u[k])] = j
				n.Tepeler = append(n.Tepeler, [3]float32{
					float32(e[0]*v[0] + e[4]*v[1] + e[8]*v[2] + e[12]),
					float32(e[1]*v[0] + e[5]*v[1] + e[9]*v[2] + e[13]),
					float32(e[2]*v[0] + e[6]*v[1] + e[10]*v[2] + e[14]),
				})
			}
			y[k] = j
		}
		// Ayna dönüşümünde (det < 0) yüz yönü korunsun
		if det3(e) < 0 {
			y[1], y[2] = y[2], y[1]
		}
		n.Ucgenler = append(n.Ucgenler, y)
	}
	return n
}

func det3(e [16]float64) float64 {
	return e[0]*(e[5]*e[10]-e[9]*e[6]) - e[4]*(e[1]*e[10]-e[9]*e[2]) + e[8]*(e[1]*e[6]-e[5]*e[2])
}

// parcaAdlari, her gövdeye nesne ağacındaki adını verir (yoksa "Parça N").
func parcaAdlari(md *model) []string {
	ad := make([]string, len(md.m.Parcalar))
	for i := range ad {
		ad[i] = fmt.Sprintf("Parça %d", i+1)
	}
	if md.agac == nil {
		return ad
	}
	for _, n := range md.agac.Nesneler {
		for _, p := range n.Parcalar {
			if p >= 0 && p < len(ad) {
				ad[p] = n.Ad
			}
		}
		for _, a := range n.Altlar {
			for _, p := range a.Parcalar {
				if p >= 0 && p < len(ad) {
					ad[p] = a.Ad
				}
			}
		}
	}
	return ad
}
