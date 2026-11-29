package analiz

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// AyarDegisim, dilimleyici ayarında yapılan tek değişiklik (arayüzde ve raporda gösterilir).
type AyarDegisim struct {
	Anahtar string `json:"anahtar"`
	Ad      string `json:"ad"`
	Eski    string `json:"eski"`
	Yeni    string `json:"yeni"`
}

// FilamentAnahtari, filament (malzeme) profiline ait ayarlar; geri kalanlar işlem (process) ayarıdır.
var FilamentAnahtari = map[string]bool{
	"nozzle_temperature": true, "nozzle_temperature_initial_layer": true,
	"hot_plate_temp": true, "hot_plate_temp_initial_layer": true,
	"textured_plate_temp": true, "textured_plate_temp_initial_layer": true,
	"fan_min_speed": true, "fan_max_speed": true, "close_fan_the_first_x_layers": true,
	"additional_cooling_fan_speed": true, "filament_max_volumetric_speed": true, "during_print_exhaust_fan_speed": true,
}

// malzemeHedef: dayanım için nozul (ilk katman), fan min/maks. Sıcaklık yalnız yükseltilir, fan yalnız düşürülür.
type malzemeHedef struct{ nozul, ilk, fanMin, fanMax, tabla float64 }

var malzemeHedefleri = []struct {
	onek string
	h    malzemeHedef
}{
	{"PLA", malzemeHedef{225, 230, 30, 40, 60}},
	{"PETG", malzemeHedef{245, 250, 20, 40, 75}},
	{"ABS", malzemeHedef{255, 260, 0, 15, 0}},
	{"ASA", malzemeHedef{260, 265, 0, 15, 0}},
}

// DayanimAyarlari, mevcut dilimleyici ayarlarını (a, düz anahtar→değer) dayanım için düzeltir.
// Yalnız parçayı zayıflatan değerler değişir; zaten iyi olanlara dokunulmaz.
// Dönüş: yeni değerler ve değişiklik listesi.
// DilimSecenek, dışa aktarma seçenekleri.
type DilimSecenek struct {
	Malzeme     string // basılan filament ("" = proje ayarındaki filament_type)
	HizOptimize bool   // genel hız yüksek kalır, kritik bölgeler ayar kutusuyla yavaş basılır
	KolayDestek bool   // destek ile parça arası boşluk artar, destek kolay sökülür
}

// kapaliKasa, yazıcı kapalı kasalı mı (PLA'da kasa ısınır, nozul boğazında ısı birikip tıkanır).
func kapaliKasa(model string) bool {
	m := strings.ToUpper(model)
	for _, k := range []string{"K1", "K2", "X1", "P1S", "P2S", "H2D", "CR-K", "VORON", "X-MAX", "X-PLUS"} {
		if strings.Contains(m, k) {
			return true
		}
	}
	return false
}

func DayanimAyarlari(a map[string]string, o BaskiAyari, sec DilimSecenek) (map[string]string, []AyarDegisim) {
	yeni := map[string]string{}
	var deg []AyarDegisim
	koy := func(k, ad, v string) {
		eski, ok := a[k]
		eski = strings.TrimSpace(strings.Split(eski, ",")[0])
		if ok && eski == v {
			return
		}
		if !ok {
			eski = "—"
		}
		yeni[k] = v
		deg = append(deg, AyarDegisim{k, ad, eski, v})
	}
	sayi := func(k string) (float64, bool) { return ayarSayi(a, k) }
	enAz := func(k, ad string, v float64, birim string) { // en az v olsun
		if c, ok := sayi(k); !ok || c < v {
			koy(k, ad, bicim(v)+birim)
		}
	}
	enCok := func(k, ad string, v float64, birim string) { // en çok v olsun
		if c, ok := sayi(k); !ok || c > v {
			koy(k, ad, bicim(v)+birim)
		}
	}
	// aralik: değer [alt, ust] dışındaysa hedef yazılır. Hem fazlası hem azı zararlı olan
	// ayarlar için (ör. çok yavaş duvar + yüksek sıcaklık kapalı kasada nozulu tıkar).
	aralik := func(k, ad string, alt, ust, hedef float64) {
		if c, ok := sayi(k); !ok || c < alt || c > ust {
			koy(k, ad, bicim(hedef))
		}
	}

	// Malzeme: sıcaklık ve soğutma (katmanlar arası bağın asıl belirleyicisi)
	malzeme := strings.ToUpper(ayarMetin(a, "filament_type"))
	if sec.Malzeme != "" {
		malzeme = strings.ToUpper(sec.Malzeme)
	}
	if malzeme == "" {
		malzeme = "PLA"
	}
	for _, m := range malzemeHedefleri {
		if !strings.HasPrefix(malzeme, m.onek) {
			continue
		}
		h := m.h
		// Katman bağı için yeterince sıcak, ısı birikmesi (tıkanma) için fazla değil: hedef ±3 °C
		aralik("nozzle_temperature", "Nozul sıcaklığı (°C)", h.nozul-3, h.nozul+3, h.nozul)
		aralik("nozzle_temperature_initial_layer", "İlk katman nozul sıcaklığı (°C)", h.ilk-3, h.ilk+3, h.ilk)
		// Kapalı kasada tabla ısısı kasayı da ısıtır (heat creep); dayanıma etkisi küçük olduğu için
		// orada yükseltilmez, yapışma zaten kullanıcının mevcut değeriyle sağlanıyor.
		kapali := kapaliKasa(ayarMetin(a, "printer_model") + " " + ayarMetin(a, "printer_settings_id"))
		if h.tabla > 0 && !kapali {
			for _, t := range [][2]string{{"hot_plate_temp", "Tabla sıcaklığı (°C)"}, {"hot_plate_temp_initial_layer", "İlk katman tabla sıcaklığı (°C)"},
				{"textured_plate_temp", "Dokulu tabla sıcaklığı (°C)"}, {"textured_plate_temp_initial_layer", "İlk katman dokulu tabla (°C)"}} {
				if c, ok := sayi(t[0]); ok && c < h.tabla-5 {
					koy(t[0], t[1], bicim(h.tabla))
				}
			}
		}
		enCok("fan_min_speed", "Parça fanı en az (%)", h.fanMin, "")
		enCok("fan_max_speed", "Parça fanı en çok (%)", h.fanMax, "")
		enAz("close_fan_the_first_x_layers", "İlk katmanlarda fan kapalı", 3, "")
		break
	}
	enCok("additional_cooling_fan_speed", "Yan (yardımcı) fan (%)", 0, "")
	// Kapalı kasada PLA/PETG: kasa ısınırsa filament nozul boğazında erken yumuşar ve tıkar
	// (heat creep). Kasa havalandırması tam açılır; PLA'da kapağın da açılması önerilir.
	if kasa := ayarMetin(a, "printer_model") + " " + ayarMetin(a, "printer_settings_id"); kapaliKasa(kasa) && (strings.HasPrefix(malzeme, "PLA") || strings.HasPrefix(malzeme, "PETG")) {
		if _, ok := a["during_print_exhaust_fan_speed"]; ok {
			enAz("during_print_exhaust_fan_speed", "Kasa havalandırma fanı (%)", 100, "")
		}
		if strings.HasPrefix(malzeme, "PLA") {
			deg = append(deg, AyarDegisim{"", "Kapalı kasa + PLA: tıkanmayı önlemek için", "kapak kapalı", "üst kapağı aç"})
		}
	}
	if sec.HizOptimize {
		enCok("filament_max_volumetric_speed", "Hacimsel akış sınırı (mm³/s)", 16, "")
	} else {
		enCok("filament_max_volumetric_speed", "Hacimsel akış sınırı (mm³/s)", 12, "")
	}

	// İşlem: duvar, dolgu, kapak, hız, dikiş
	enAz("wall_loops", "Duvar döngüsü", float64(max(o.DuvarSayisi, 4)), "")
	enAz("top_shell_layers", "Üst katman sayısı", float64(max(o.UstKatman, 5)), "")
	enAz("bottom_shell_layers", "Alt katman sayısı", float64(max(o.AltKatman, 4)), "")
	enAz("sparse_infill_density", "Dolgu yoğunluğu", float64(max(o.Dolgu, 30)), "%")
	switch ayarMetin(a, "sparse_infill_pattern") {
	case "gyroid", "cubic", "adaptivecubic", "3dhoneycomb", "honeycomb":
	default:
		koy("sparse_infill_pattern", "Dolgu deseni", "gyroid")
	}
	if c, ok := sayi("infill_wall_overlap"); ok && c < 15 {
		koy("infill_wall_overlap", "Dolgu–duvar örtüşmesi", "25%")
	}
	if ayarMetin(a, "wall_generator") == "classic" {
		koy("wall_generator", "Duvar üreteci", "arachne")
	}
	if sec.HizOptimize {
		// Genel parça hızlı; yavaşlık yalnız kritik bölgelerin ayar kutularında (KritikBolgeAyari)
		aralik("outer_wall_speed", "Dış duvar hızı (mm/s)", 100, 150, 120)
		aralik("inner_wall_speed", "İç duvar hızı (mm/s)", 150, 200, 180)
	} else {
		// Çok yavaş duvar filamenti sıcak bölgede bekletir (kapalı kasada tıkanma); çok hızlısı
		// katman bağını zayıflatır: dış 70–100, iç 120–180 mm/s
		aralik("outer_wall_speed", "Dış duvar hızı (mm/s)", 70, 100, 80)
		aralik("inner_wall_speed", "İç duvar hızı (mm/s)", 120, 180, 150)
	}
	if s := ayarMetin(a, "seam_position"); s == "aligned" || s == "" {
		koy("seam_position", "Dikiş konumu", "random")
	}
	if o.KatmanYuksekligi > 0 && o.KatmanYuksekligi < 0.2 {
		enCok("layer_height", "Katman yüksekliği (mm)", o.KatmanYuksekligi, "")
	}
	// Kolay sökülen destek: destek–parça arası boşluk ve arayüz seyrek; PETG desteğe daha çok yapışır
	if sec.KolayDestek {
		z := 0.25
		if strings.HasPrefix(malzeme, "PETG") {
			z = 0.3
		}
		enAz("support_top_z_distance", "Destek üst boşluğu (mm)", z, "")
		enAz("support_bottom_z_distance", "Destek alt boşluğu (mm)", z, "")
		enAz("support_object_xy_distance", "Destek yan boşluğu (mm)", 0.5, "")
		enAz("support_interface_spacing", "Destek arayüz aralığı (mm)", 0.5, "")
		if p := ayarMetin(a, "support_interface_pattern"); p != "rectilinear" {
			koy("support_interface_pattern", "Destek arayüz deseni", "rectilinear")
		}
		enCok("support_interface_top_layers", "Destek arayüz katmanı", 2, "")
	}
	// Parçalar dayanım için yatırıldığında çıkıntılar oluşur: destek kapalıysa ağaç destek (yalnız gereken yere)
	if v := ayarMetin(a, "enable_support"); v != "1" && v != "true" {
		koy("enable_support", "Destek", "1")
		if !strings.HasPrefix(ayarMetin(a, "support_type"), "tree") {
			koy("support_type", "Destek türü", "tree(auto)")
		}
	}
	return yeni, deg
}

func bicim(f float64) string {
	if f == math.Trunc(f) {
		return strconv.Itoa(int(f))
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// AyarUygula, düz yeni değerleri dilimleyici proje ayarına (türü korunarak) yazar:
// dizi değerlerde her eleman (ekstrüder/filament başına) değişir. Değişen anahtarlar
// different_settings_to_system listesine eklenir ki dilimleyici onları "değiştirilmiş" göstersin.
func AyarUygula(proje map[string]any, yeni map[string]string) {
	var islem, filament []string
	for k, v := range yeni {
		switch e := proje[k].(type) {
		case []any:
			n := max(len(e), 1)
			d := make([]any, n)
			for i := range d {
				d[i] = v
			}
			proje[k] = d
		default:
			if FilamentAnahtari[k] {
				// Filament ayarı bilinmiyorsa en az bir filament için dizi
				n := 1
				if f, ok := proje["filament_settings_id"].([]any); ok && len(f) > 0 {
					n = len(f)
				}
				d := make([]any, n)
				for i := range d {
					d[i] = v
				}
				proje[k] = d
			} else {
				proje[k] = v
			}
		}
		if FilamentAnahtari[k] {
			filament = append(filament, k)
		} else {
			islem = append(islem, k)
		}
	}
	fark, ok := proje["different_settings_to_system"].([]any)
	if !ok {
		return
	}
	ekle := func(i int, ks []string) {
		if i >= len(fark) {
			return
		}
		s, _ := fark[i].(string)
		var var_ []string
		if s != "" {
			var_ = strings.Split(s, ";")
		}
		for _, k := range ks {
			bulundu := false
			for _, x := range var_ {
				if x == k {
					bulundu = true
					break
				}
			}
			if !bulundu {
				var_ = append(var_, k)
			}
		}
		fark[i] = strings.Join(var_, ";")
	}
	ekle(0, islem)
	for i := 1; i < len(fark)-1; i++ { // son eleman yazıcı profili
		ekle(i, filament)
	}
	if len(fark) == 2 { // [işlem, filament] biçimi
		ekle(1, filament)
	}
}

// AyarMetni, değişiklikleri okunur satırlara çevirir.
func AyarMetni(d []AyarDegisim) []string {
	out := make([]string, len(d))
	for i, x := range d {
		out[i] = fmt.Sprintf("%s: %s → %s", x.Ad, x.Eski, x.Yeni)
	}
	return out
}

// KritikBolgeAyari, kırılan / yük alan bölgeyi saran ayar kutusunun (modifier) ayarları:
// bölge dolu ve fazla duvarla, yavaş basılır; parçanın geri kalanı genel ayarla kalır.
func KritikBolgeAyari(a map[string]string, o BaskiAyari) map[string]string {
	duvar := max(o.DuvarSayisi, 4) + 2
	if c, ok := ayarSayi(a, "wall_loops"); ok && int(c)+2 > duvar {
		duvar = int(c) + 2
	}
	return map[string]string{
		"wall_loops":            strconv.Itoa(min(duvar, 10)),
		"sparse_infill_density": "100%",
		"sparse_infill_pattern": "gyroid",
		"outer_wall_speed":      "70",
		"inner_wall_speed":      "100",
		"sparse_infill_speed":   "100",
	}
}
