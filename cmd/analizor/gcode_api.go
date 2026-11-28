package main

import (
	"bytes"
	"net/http"
	"path"
	"strconv"
	"strings"

	"fdm-analizor/internal/analiz"
	"fdm-analizor/internal/gcode"
	"fdm-analizor/internal/stl"
)

// gcodeMu, dosyanın G-code olup olmadığına ad ve içerikle karar verir.
func gcodeMu(ad string, veri []byte) bool {
	switch strings.ToLower(path.Ext(ad)) {
	case ".gcode", ".gco", ".g", ".nc":
		return true
	case ".stl", ".3mf":
		return false
	}
	bas := bytes.TrimLeft(veri[:min(len(veri), 4096)], " \t\r\n")
	return len(bas) > 0 && (bas[0] == ';' || bytes.HasPrefix(bas, []byte("G1 ")) || bytes.HasPrefix(bas, []byte("M1")))
}

// gcodeHacim, G-code'dan basılan hacmin kapalı yüzeyini üretir (cz: XY çözünürlüğü, mm).
func gcodeHacim(veri []byte, cz float64) ([]stl.Ucgen, map[string]string, error) {
	cz = max(0.05, min(cz, 0.5))
	s, err := gcode.Coz(veri)
	if err != nil {
		return nil, nil, err
	}
	g, err := gcode.Hacimlendir(s.Segmentler, cz)
	if err != nil {
		return nil, nil, err
	}
	g.KucukParcalariSil(0.002)
	// Manifold düzeltmesi yeni küçük kapalı cepler oluşturabilir: ikisi yakınsayana dek dönüşümlü
	for i := 0; i < 4; i++ {
		dolan := g.IcBosluklariDoldur()
		if g.ManifoldDuzelt() == 0 && (i > 0 || dolan == 0) {
			break
		}
	}
	return g.Yuzey(), s.Ayarlar, nil
}

// profil, modelle gelen dilimleyici ayarlarını denetler.
func (s *sunucu) profil(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	if len(md.ayarlar) == 0 {
		jsonYaz(w, http.StatusOK, map[string]any{"var": false})
		return
	}
	onemli := []string{"filament_type", "nozzle_temperature", "fan_min_speed", "fan_max_speed", "additional_cooling_fan_speed",
		"wall_loops", "sparse_infill_density", "sparse_infill_pattern", "layer_height", "outer_wall_speed", "inner_wall_speed",
		"filament_max_volumetric_speed", "seam_position", "filament_flow_ratio", "print_settings_id", "filament_settings_id",
		"nozzle_diameter", "inner_wall_line_width", "outer_wall_line_width", "line_width"}
	ozet := map[string]string{}
	for _, k := range onemli {
		if v, ok := md.ayarlar[k]; ok {
			ozet[k] = v
		}
	}
	jsonYaz(w, http.StatusOK, map[string]any{
		"var":      true,
		"kaynak":   md.kaynak,
		"bulgular": analiz.ProfilDenetle(md.ayarlar),
		"ozet":     ozet,
	})
}

// dusmeIstek, düşme testi girdileri.
type dusmeIstek struct {
	istek
	YukseklikM float64 `json:"yukseklikM"`
	EkKutleG   float64 `json:"ekKutleG"`
	TemasK     float64 `json:"temasK"` // N/mm; 0 = varsayılan 2000
}

// dusme, işaretli kritik noktalar için düşme (darbe) analizi yapar.
func (s *sunucu) dusme(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist dusmeIstek
	ist.Parca = -1
	if !jsonOku(w, r, &ist) {
		return
	}
	ist.varsayilan()
	if ist.YukseklikM <= 0 {
		ist.YukseklikM = 1
	}
	tablo, err := s.malzemeTablosu()
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	mz, ok := tablo.Bul(ist.Malzeme)
	if !ok {
		mz = tablo.Malzemeler[0]
	}
	// Kütle: seçili parça ya da tüm model; duvar ve dolgu profil ayarlarından (yoksa 3 duvar, %20)
	hacim, alan := md.m.Topo.HacimMM3, md.m.Topo.AlanMM2
	if ist.Parca >= 0 && ist.Parca < len(md.m.Parcalar) {
		p := md.m.Parcalar[ist.Parca]
		hacim, alan = p.HacimMM3, p.AlanMM2
	}
	duvar, dolgu, cizgi := 3.0, 0.2, 0.45
	if v, ok := ayarSayiAl(md.ayarlar, "wall_loops"); ok {
		duvar = v
	}
	if v, ok := ayarSayiAl(md.ayarlar, "sparse_infill_density"); ok {
		dolgu = v / 100
	}
	if v, ok := ayarSayiAl(md.ayarlar, "inner_wall_line_width"); ok && v > 0 {
		cizgi = v
	}
	yog := mz.Yogunluk
	if yog <= 0 {
		yog = 1.24
	}
	k := analiz.KutleTahmini{KabukMM: duvar * cizgi, DolguOr: dolgu, HacimCM3: hacim / 1000, EkG: max(0, ist.EkKutleG)}
	k.BaskiG = analiz.BaskiKutlesi(hacim, alan, k.KabukMM, dolgu, yog)
	k.ToplamG = k.BaskiG + k.EkG

	md.mu.Lock()
	yukler := yukleriEsle(md.m, ist.Yukler)
	if ist.TemasK <= 0 {
		ist.TemasK = 2000 // basılı plastik köşe + beton zemin için tipik
	}
	sonuc := analiz.Dusme(md.m, yukler, ist.BaskiYonu, mz, ist.YukseklikM, k, ist.TemasK)
	md.mu.Unlock()
	if len(sonuc.Noktalar) == 0 {
		sonuc.Notlar = append([]string{"Kökü işaretlenmiş yük ya da kırılma noktası yok: önce \"Kırıldığı yeri işaretle\" ile çıkıntının ucunu ve kökünü seçin."}, sonuc.Notlar...)
	}
	jsonYaz(w, http.StatusOK, sonuc)
}

// ayarSayiAl, ayar haritasından sayı okur ("%60", "6", "[0.45]" biçimleri).
func ayarSayiAl(a map[string]string, k string) (float64, bool) {
	v, ok := a[k]
	if !ok {
		return 0, false
	}
	v = strings.Trim(strings.TrimSpace(strings.Split(v, ",")[0]), `"[] %`)
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil
}
