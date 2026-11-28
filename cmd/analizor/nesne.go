package main

import (
	"io"
	"log"
	"math"
	"net/http"
	"time"

	"fdm-analizor/internal/mesh"
	"fdm-analizor/internal/stl"
)

// Nesne işlemleri (dilimleyicideki gibi): parça silme, yalnız seçilenleri tutma, çoğaltma
// ve başka bir dosyadan obje ekleme. Hiçbiri diskteki dosyaya dokunmaz: sonuç bellekte yeni
// bir model sürümüdür (geri al önceki sürüme döner). Yanıttaki eşlemeyle arayüz parçaların
// yerleşimini, görünürlüğünü ve nesne ağacını yeni sürüme taşır.

type nesneIstek struct {
	Islem    string `json:"islem"`    // "sil" | "tut" | "cogalt"
	Parcalar []int  `json:"parcalar"` // işlem görecek gövdeler
}

// parcaUcgenleri, verilen gövdelerin üçgenlerini kayma kadar ötelenmiş ham üçgenler olarak
// ekler. hedef, KurEk ipucusudur: eski mesh'te gömülü ek (takviye kaburgası) olan kabuklar
// yeni mesh'te de aynı gövdeye bağlansın diye gövdenin ilk ham üçgenini gösterir.
func parcaUcgenleri(m *mesh.Mesh, parcalar []int, kayma mesh.Vec3, u []stl.Ucgen, hedef []int32) ([]stl.Ucgen, []int32) {
	for _, p := range parcalar {
		if p < 0 || p >= len(m.Parcalar) {
			continue
		}
		pr := m.Parcalar[p]
		ilk := int32(len(u))
		for t := pr.Bas; t < pr.Son; t++ {
			var h stl.Ucgen
			for k, v := range m.Ucgenler[t] {
				q := m.Tepeler[v].Add(kayma)
				h.V[k] = [3]float32{float32(q[0]), float32(q[1]), float32(q[2])}
			}
			n := m.Normaller[t]
			h.Normal = [3]float32{float32(n[0]), float32(n[1]), float32(n[2])}
			u = append(u, h)
			if m.EkKabukUcgeni(t) {
				hedef = append(hedef, ilk)
			} else {
				hedef = append(hedef, -1)
			}
		}
	}
	return u, hedef
}

// parcaEslemesi, yeni mesh'in her gövdesini eski gövdelerle eşler: aynı üçgen sayısı ve
// (kayma çıkarılmış) aynı sınır kutusu. eslem: tutulan gövde → eski indeks; kaynak:
// kopya → kopyalanan eski indeks. İkisi de -1 ise gövde dosyadan yeni eklenmiştir.
func parcaEslemesi(eski, yeni *mesh.Mesh, kopyaKayma *mesh.Vec3) (eslem, kaynak []int) {
	tol := math.Max(eski.Topo.WeldToleransi, yeni.Topo.WeldToleransi)*4 + 1e-3
	ayni := func(a, b mesh.Parca, k mesh.Vec3) bool {
		if a.UcgenSayisi != b.UcgenSayisi {
			return false
		}
		for i := 0; i < 3; i++ {
			if math.Abs(a.Min[i]+k[i]-b.Min[i]) > tol || math.Abs(a.Max[i]+k[i]-b.Max[i]) > tol {
				return false
			}
		}
		return true
	}
	eslem = make([]int, len(yeni.Parcalar))
	kaynak = make([]int, len(yeni.Parcalar))
	kullanildi := make([]bool, len(eski.Parcalar))
	kopyaKullanildi := make([]bool, len(eski.Parcalar))
	for j, b := range yeni.Parcalar {
		eslem[j], kaynak[j] = -1, -1
		for i, a := range eski.Parcalar {
			if !kullanildi[i] && ayni(a, b, mesh.Vec3{}) {
				eslem[j], kullanildi[i] = i, true
				break
			}
		}
		if eslem[j] >= 0 || kopyaKayma == nil {
			continue
		}
		for i, a := range eski.Parcalar {
			if !kopyaKullanildi[i] && ayni(a, b, *kopyaKayma) {
				kaynak[j], kopyaKullanildi[i] = i, true
				break
			}
		}
	}
	return eslem, kaynak
}

// nesneYanit, yeni sürümü kaydeder ve eşlemeli özeti yazar.
func (s *sunucu) nesneYanit(w http.ResponseWriter, md *model, u []stl.Ucgen, hedef []int32, kopyaKayma *mesh.Vec3, ekle func(yeni *mesh.Mesh, oz map[string]any, eslem, kaynak []int)) {
	bas := time.Now()
	ym := mesh.KurEk(u, 0, hedef)
	if len(ym.Ucgenler) == 0 {
		hataYaz(w, http.StatusBadRequest, "geçerli üçgen kalmadı")
		return
	}
	yeni := s.ekle(md.ad, md.bicim, ym)
	yeni.ayarlar, yeni.kaynak = md.ayarlar, md.kaynak
	eslem, kaynak := parcaEslemesi(md.m, ym, kopyaKayma)
	oz := ozet(yeni)
	oz["eslem"], oz["kaynak"] = eslem, kaynak
	if ekle != nil {
		ekle(ym, oz, eslem, kaynak)
	}
	log.Printf("nesne işlemi: %d → %d gövde, %d üçgen, %v", len(md.m.Parcalar), len(ym.Parcalar), len(ym.Ucgenler), time.Since(bas))
	jsonYaz(w, http.StatusOK, oz)
}

// nesne: sil / tut / cogalt
func (s *sunucu) nesne(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist nesneIstek
	if !jsonOku(w, r, &ist) {
		return
	}
	m := md.m
	sec := make([]bool, len(m.Parcalar))
	for _, p := range ist.Parcalar {
		if p >= 0 && p < len(sec) {
			sec[p] = true
		}
	}
	var tut, kopya []int
	for p := range m.Parcalar {
		switch ist.Islem {
		case "sil":
			if !sec[p] {
				tut = append(tut, p)
			}
		case "tut":
			if sec[p] {
				tut = append(tut, p)
			}
		case "cogalt":
			tut = append(tut, p)
			if sec[p] {
				kopya = append(kopya, p)
			}
		default:
			hataYaz(w, http.StatusBadRequest, "bilinmeyen işlem")
			return
		}
	}
	if len(tut) == 0 {
		hataYaz(w, http.StatusBadRequest, "en az bir parça kalmalı")
		return
	}
	if ist.Islem != "sil" && ist.Islem != "tut" && len(kopya) == 0 {
		hataYaz(w, http.StatusBadRequest, "çoğaltılacak parça seçilmedi")
		return
	}
	u, hedef := parcaUcgenleri(m, tut, mesh.Vec3{}, nil, nil)
	var kk *mesh.Vec3
	if len(kopya) > 0 {
		// Kopyalar model uzayında yana ötelenir: üst üste binen kopya kaynaşıp bozulmasın.
		// Tabladaki konumlarını arayüz ayrıca belirler.
		k := mesh.Vec3{m.Max[0] - m.Min[0] + 20, 0, 0}
		kk = &k
		u, hedef = parcaUcgenleri(m, kopya, k, u, hedef)
	}
	s.nesneYanit(w, md, u, hedef, kk, nil)
}

// nesneEkle: gövdedeki dosyayı (STL / 3MF / G-code) mevcut modelin yanına ekler.
func (s *sunucu) nesneEkle(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	veri, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maksYukleme))
	if err != nil {
		hataYaz(w, http.StatusRequestEntityTooLarge, "dosya okunamadı: "+err.Error())
		return
	}
	ad := r.URL.Query().Get("ad")
	var (
		ek   []stl.Ucgen
		yapi *stl.Yapi
	)
	if gcodeMu(ad, veri) {
		ek, _, err = gcodeHacim(veri, sayiParam(r, "cozunurluk", 0.1))
	} else {
		ek, _, yapi, err = stl.CozYapi(veri)
	}
	if err != nil {
		hataYaz(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(ek) == 0 {
		hataYaz(w, http.StatusBadRequest, "dosyada üçgen yok")
		return
	}
	// Eklenen dosya model uzayında mevcut modelin sağına ötelenir (kaynaşmasın)
	m := md.m
	emin := [3]float32{float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(1))}
	for i := range ek {
		for _, v := range ek[i].V {
			for k := 0; k < 3; k++ {
				emin[k] = min(emin[k], v[k])
			}
		}
	}
	dx := float32(m.Max[0]+20) - emin[0]
	dy := float32(m.Min[1]) - emin[1]
	for i := range ek {
		for j := range ek[i].V {
			ek[i].V[j][0] += dx
			ek[i].V[j][1] += dy
		}
	}
	tum := make([]int, len(m.Parcalar))
	for i := range tum {
		tum[i] = i
	}
	u, hedef := parcaUcgenleri(m, tum, mesh.Vec3{}, nil, nil)
	u = append(u, ek...)
	for range ek {
		hedef = append(hedef, -1)
	}
	s.nesneYanit(w, md, u, hedef, nil, func(yeni *mesh.Mesh, oz map[string]any, eslem, kaynak []int) {
		// Eklenen gövdelerin nesne ağacı (3MF'te nesne/alt parça adlarıyla)
		yeniMi := func(p int) bool { return eslem[p] < 0 && kaynak[p] < 0 }
		var nesneler []agacNesne
		if a := agacKur(ek, yeni, yapi); a != nil {
			for _, n := range a.Nesneler {
				n.Parcalar = suz(n.Parcalar, yeniMi)
				var altlar []agacAlt
				for _, alt := range n.Altlar {
					if alt.Parcalar = suz(alt.Parcalar, yeniMi); len(alt.Parcalar) > 0 {
						altlar = append(altlar, alt)
					}
				}
				n.Altlar = altlar
				if len(n.Parcalar) > 0 || len(n.Altlar) > 0 {
					nesneler = append(nesneler, n)
				}
			}
		}
		if len(nesneler) == 0 {
			var p []int
			for i := range yeni.Parcalar {
				if yeniMi(i) {
					p = append(p, i)
				}
			}
			nesneler = []agacNesne{{Ad: ad, Plaka: 1, Parcalar: p}}
		}
		oz["ekNesneler"] = nesneler
	})
}

func suz(a []int, f func(int) bool) []int {
	out := []int{}
	for _, x := range a {
		if f(x) {
			out = append(out, x)
		}
	}
	return out
}
