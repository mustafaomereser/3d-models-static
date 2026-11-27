package analiz

import (
	"fmt"
	"strconv"
	"strings"
)

// Bulgu, dilimleyici profilindeki tek bir dayanım sorunu.
type Bulgu struct {
	Seviye   string `json:"seviye"` // "kritik" | "uyari" | "bilgi"
	Baslik   string `json:"baslik"`
	Deger    string `json:"deger"`
	Aciklama string `json:"aciklama"`
	Oneri    string `json:"oneri"`
}

// ayarSayi, virgüllü/dizi/yüzdeli ayarın ilk sayısal değerini döndürür.
func ayarSayi(a map[string]string, k string) (float64, bool) {
	v, ok := a[k]
	if !ok {
		return 0, false
	}
	v = strings.TrimSpace(strings.Split(v, ",")[0])
	v = strings.Trim(v, `"[] %`)
	f, err := strconv.ParseFloat(v, 64)
	return f, err == nil
}

func ayarMetin(a map[string]string, k string) string {
	return strings.Trim(strings.TrimSpace(strings.Split(a[k], ";")[0]), `"`)
}

// ProfilDenetle, dilimleyici ayarlarını parça dayanımı açısından denetler.
// Duvar/dolgu artırmak katmanlar arası bağı düzeltmez: FDM kırılmalarının
// çoğu fan, sıcaklık, hız ve dikiş ayarlarından gelir; bunlar önce kontrol edilir.
func ProfilDenetle(a map[string]string) []Bulgu {
	var b []Bulgu
	ekle := func(sev, baslik, deger, acik, oneri string) {
		b = append(b, Bulgu{sev, baslik, deger, acik, oneri})
	}
	malzeme := strings.ToUpper(ayarMetin(a, "filament_type"))

	// 1) Soğutma: katman bağının bir numaralı düşmanı
	if fmin, ok := ayarSayi(a, "fan_min_speed"); ok && fmin >= 70 {
		fmax, _ := ayarSayi(a, "fan_max_speed")
		ekle("kritik", "Parça fanı sürekli yüksek",
			fmt.Sprintf("min %%%.0f / maks %%%.0f", fmin, fmax),
			"Yeni katman alttakine yapışmadan soğuyor; katmanlar arası dayanım %30–50 düşer. Katman çizgisinden kırılan parçaların en sık sebebi budur.",
			"Fonksiyonel parça: fan_min %20–30, fan_max %40–60. Sarkma/köprü için overhang_fan_speed %100 kalabilir.")
	}
	if ek, ok := ayarSayi(a, "additional_cooling_fan_speed"); ok && ek > 30 {
		ekle("kritik", "Yardımcı (yan) fan açık", fmt.Sprintf("%%%.0f", ek),
			"Yan fan tüm parçayı sürekli soğutur; özellikle dikey ince duvarlarda katman bağını zayıflatır.",
			"Dayanım gereken parçada additional_cooling_fan_speed = 0 (en çok %20).")
	}
	// 2) Sıcaklık
	if t, ok := ayarSayi(a, "nozzle_temperature"); ok {
		hedef := map[string]float64{"PLA": 225, "PETG": 240, "ABS": 250, "ASA": 255, "PA": 270, "PA-CF": 270, "PC": 270}
		for m, h := range hedef {
			if strings.HasPrefix(malzeme, m) && t < h {
				ekle("uyari", "Nozul sıcaklığı düşük", fmt.Sprintf("%.0f °C (%s)", t, malzeme),
					"Düşük sıcaklıkta erimiş plastik alttaki katmana yeterince difüze olamaz.",
					fmt.Sprintf("%s için dayanım parçasında %.0f–%.0f °C (yüksek hızlı filamentlerde üst sınır).", m, h+5, h+15))
				break
			}
		}
	}
	// 3) Hız / hacimsel akış
	vol, okv := ayarSayi(a, "filament_max_volumetric_speed")
	dis, _ := ayarSayi(a, "outer_wall_speed")
	ic, _ := ayarSayi(a, "inner_wall_speed")
	if (okv && vol > 14) || dis > 150 || ic > 200 {
		ekle("uyari", "Baskı hızı yüksek", fmt.Sprintf("dış %.0f / iç %.0f mm/s, akış %.0f mm³/s", dis, ic, vol),
			"Hızlı baskıda plastik nozulda daha kısa süre ısınır ve katman daha az kaynaşır.",
			"Dayanım parçası için hacimsel akış 8–12 mm³/s, dış duvar ≤ 120, iç duvar ≤ 150 mm/s.")
	}
	// 4) Dikiş
	if s := ayarMetin(a, "seam_position"); s == "aligned" {
		ekle("uyari", "Dikiş hizalı", s,
			"Her katmanın başlangıç/bitiş noktası aynı dikey hatta toplanır; bu hat çentik etkisi yapar ve çatlak çoğu zaman buradan başlar.",
			"seam_position = random ya da back (yük almayan, görünmeyen kenar).")
	}
	// 5) Akış
	if f, ok := ayarSayi(a, "filament_flow_ratio"); ok && f < 0.97 {
		ekle("uyari", "Akış oranı düşük", fmt.Sprintf("%.2f", f),
			"Hafif yetersiz ekstrüzyon çizgiler ve katmanlar arasında boşluk bırakır; kesit gerçekte daha incedir.",
			"Akış kalibrasyonu yapın; çoğu filament için 0.98–1.00.")
	}
	// 6) Duvar / dolgu
	if w, ok := ayarSayi(a, "wall_loops"); ok && w < 4 {
		ekle("uyari", "Duvar sayısı az", fmt.Sprintf("%.0f", w),
			"FDM'de eğilme ve çekme yükünü büyük ölçüde duvarlar taşır.",
			"Fonksiyonel parçada 4–6 duvar (0.4 nozulda 1.7–2.6 mm).")
	}
	if d, ok := ayarSayi(a, "sparse_infill_density"); ok && d < 25 {
		ekle("bilgi", "Dolgu düşük", fmt.Sprintf("%%%.0f", d), "Düşük dolgu duvarları içten desteklemez; ince kesitlerde burkulma ve ezilme olur.", "Klips/kilit bölgesinde %40+ gyroid ya da bölgesel %100 (modifier).")
	}
	if p := ayarMetin(a, "sparse_infill_pattern"); p == "grid" {
		ekle("bilgi", "Dolgu deseni grid", p, "Grid her katmanda kendini keser; kesişimlerde çift kat, aralarda zayıf bölge oluşur.", "gyroid ya da cubic (her yönde dengeli).")
	}
	if alt, ok := ayarSayi(a, "bottom_shell_layers"); ok && alt < 4 {
		ekle("bilgi", "Alt kapak ince", fmt.Sprintf("%.0f katman", alt), "İnce alt kapak tabla yüzeyindeki gerilmede ilk çatlayan yerdir.", "4–6 katman.")
	}
	if o, ok := ayarSayi(a, "infill_wall_overlap"); ok && o < 15 {
		ekle("bilgi", "Dolgu–duvar örtüşmesi az", fmt.Sprintf("%%%.0f", o), "Dolgu duvara iyi bağlanmazsa duvar tek başına çalışır.", "infill_wall_overlap %15–30.")
	}
	if g := ayarMetin(a, "wall_generator"); g == "classic" {
		ekle("bilgi", "Duvar üreteci classic", g, "İnce detaylarda classic boşluk bırakabilir.", "İnce kızak/klips detayları için Arachne.")
	}
	// 7) Malzeme
	if strings.HasPrefix(malzeme, "PLA") {
		ekle("uyari", "Malzeme PLA", malzeme,
			"PLA sert ama kırılgandır (≈%4 uzama), 55 °C civarında yumuşar ve sürekli yükte sünme yapar. Takılıp çıkarılan klips ve alet gövdesine giren kızaklarda tekrarlı yükte çatlar.",
			"Klips/kızak için PETG (tok) ya da ASA/ABS (ısı); PLA zorunluysa PLA+ ve yukarıdaki fan/sıcaklık ayarları.")
	}
	if lh, ok := ayarSayi(a, "layer_height"); ok {
		if nd, ok2 := ayarSayi(a, "nozzle_diameter"); ok2 && lh > 0.6*nd {
			ekle("uyari", "Katman kalın", fmt.Sprintf("%.2f mm (nozul %.1f)", lh, nd), "Nozul çapına göre kalın katmanda temas alanı azalır.", "Nozulun %50'si civarı (0.4 → 0.2 mm), dayanım için 0.16–0.2.")
		}
	}
	return b
}
