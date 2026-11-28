package main

import (
	"net/http"
	"strconv"
	"time"

	"fdm-analizor/internal/analiz"
	"fdm-analizor/internal/mesh"
)

// zayifIstek: hangi parçalar ve her parçanın baskı yönü (katman normali, model koordinatı).
type zayifIstek struct {
	istek
	Parcalar []int                `json:"parcalar"` // boş: hepsi
	Yonler   map[string]mesh.Vec3 `json:"yonler"`   // parça indeksi → baskı yönü
	Maks     int                  `json:"maks"`
}

func (z *zayifIstek) yon(genel mesh.Vec3) func(int) mesh.Vec3 {
	return func(p int) mesh.Vec3 {
		if v, ok := z.Yonler[strconv.Itoa(p)]; ok && v.Len() > 0 {
			return v
		}
		if genel.Len() > 0 {
			return genel
		}
		return mesh.Vec3{0, 0, 1}
	}
}

func (s *sunucu) malzemeSec(ad string) (analiz.Malzeme, []analiz.Malzeme, error) {
	tablo, err := s.malzemeTablosu()
	if err != nil {
		return analiz.Malzeme{}, nil, err
	}
	mz, ok := tablo.Bul(ad)
	if !ok {
		mz = tablo.Malzemeler[0]
	}
	return mz, tablo.Malzemeler, nil
}

// zayifBul, kırılmaya aday çıkıntıları (tırnak, klips) otomatik bulur.
func (s *sunucu) zayifBul(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist zayifIstek
	ist.Parca = -1
	if !jsonOku(w, r, &ist) {
		return
	}
	ist.varsayilan()
	if ist.Maks <= 0 || ist.Maks > 30 {
		ist.Maks = 10
	}
	mz, _, err := s.malzemeSec(ist.Malzeme)
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	bas := time.Now()
	md.mu.Lock()
	bvh := md.bvhHazirla()
	noktalar := analiz.ZayifNoktalar(md.m, bvh, ist.Parcalar, ist.yon(ist.BaskiYonu), mz, ist.Maks)
	md.mu.Unlock()
	if noktalar == nil {
		noktalar = []analiz.ZayifNokta{}
	}
	jsonYaz(w, http.StatusOK, map[string]any{"noktalar": noktalar, "malzeme": mz.Ad, "sureMs": time.Since(bas).Milliseconds()})
}

type dusmeSimIstek struct {
	zayifIstek
	Hedef      int     `json:"hedef"` // düşürülen parça
	YukseklikM float64 `json:"yukseklikM"`
	EkKutleG   float64 `json:"ekKutleG"`
	TemasK     float64 `json:"temasK"`
	Sayi       int     `json:"sayi"`
}

// dusmeSim, parçayı rastgele açılarla N kez düşürür; zayıf noktaların kırılma oranını
// tüm malzemeler için karşılaştırır ve animasyon için örnek düşüşler döndürür.
func (s *sunucu) dusmeSim(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist dusmeSimIstek
	ist.Parca = -1
	if !jsonOku(w, r, &ist) {
		return
	}
	ist.varsayilan()
	if ist.Hedef < 0 || ist.Hedef >= len(md.m.Parcalar) {
		hataYaz(w, http.StatusBadRequest, "düşürülecek parça seçilmedi")
		return
	}
	if ist.YukseklikM <= 0 {
		ist.YukseklikM = 1
	}
	if ist.Sayi <= 0 || ist.Sayi > 5000 {
		ist.Sayi = 500
	}
	mz, hepsi, err := s.malzemeSec(ist.Malzeme)
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	bas := time.Now()
	yon := ist.yon(ist.BaskiYonu)(ist.Hedef)
	md.mu.Lock()
	bvh := md.bvhHazirla()
	noktalar := analiz.ZayifNoktalar(md.m, bvh, []int{ist.Hedef}, func(int) mesh.Vec3 { return yon }, mz, 8)
	p := md.m.Parcalar[ist.Hedef]
	md.mu.Unlock()

	duvar, dolgu, cizgi := 3.0, 0.2, 0.45
	if v, ok := ayarSayiAl(md.ayarlar, "wall_loops"); ok {
		duvar = v
	}
	if v, ok := ayarSayiAl(md.ayarlar, "sparse_infill_density"); ok {
		dolgu = v / 100
	}
	kutle := func(m analiz.Malzeme) float64 {
		yog := m.Yogunluk
		if yog <= 0 {
			yog = 1.24
		}
		return analiz.BaskiKutlesi(p.HacimMM3, p.AlanMM2, duvar*cizgi, dolgu, yog) + max(0, ist.EkKutleG)
	}
	sim := analiz.DusmeSimule(md.m, ist.Hedef, noktalar, yon, hepsi, mz.Ad, ist.YukseklikM, kutle(mz), ist.TemasK, ist.Sayi, kutle)
	jsonYaz(w, http.StatusOK, map[string]any{"sim": sim, "noktalar": noktalar, "malzeme": mz.Ad, "sureMs": time.Since(bas).Milliseconds()})
}
