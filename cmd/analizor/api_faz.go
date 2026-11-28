package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"fdm-analizor/internal/analiz"
	"fdm-analizor/internal/mesh"
	"fdm-analizor/internal/rapor"
	"fdm-analizor/internal/stl"
)

// --- model yardımcıları ---

// ekle, yeni modeli kaydeder; sınır aşılırsa en eskisini atar.
func (s *sunucu) ekle(ad string, bicim stl.Bicim, m *mesh.Mesh) *model {
	md := &model{id: yeniID(), ad: ad, bicim: bicim, m: m, yuklendi: time.Now()}
	s.mu.Lock()
	s.modeller[md.id] = md
	s.sira = append(s.sira, md.id)
	for len(s.sira) > maksModel {
		delete(s.modeller, s.sira[0])
		s.sira = s.sira[1:]
	}
	s.mu.Unlock()
	return md
}

// ozet, istemciye gönderilen model özeti.
func ozet(md *model) map[string]any {
	return map[string]any{
		"id":       md.id,
		"ad":       md.ad,
		"bicim":    md.bicim.String(),
		"topo":     md.m.Topo,
		"min":      md.m.Min,
		"max":      md.m.Max,
		"parcalar": md.m.Parcalar,
		"agac":     md.agac,
		"tabla":    tablaOlcusu(md.ayarlar),
	}
}

// bvhHazirla, BVH yoksa kurar (çağıran md.mu'yu tutmalı).
func (md *model) bvhHazirla() *mesh.BVH {
	if md.bvh == nil {
		bas := time.Now()
		md.bvh = mesh.BVHKur(md.m)
		md.bvhSure = time.Since(bas)
	}
	return md.bvh
}

// kalinlikHazirla, kalınlık sonucu yoksa hesaplar (çağıran md.mu'yu tutmalı).
func (md *model) kalinlikHazirla(ctx context.Context) (*analiz.KalinlikSonuc, error) {
	if md.kalinlik != nil {
		return md.kalinlik, nil
	}
	k, err := analiz.Kalinlik(ctx, md.m, md.bvhHazirla(), nil)
	if err != nil {
		return nil, err
	}
	md.kalinlik = k
	return k, nil
}

// istek, Faz 2–4 uç noktalarının ortak gövdesi.
type istek struct {
	Esik        float64      `json:"esik"`
	KoseAci     float64      `json:"koseAci"`
	Parca       int          `json:"parca"` // -1 = tümü
	Yukler      []analiz.Yuk `json:"yukler"`
	BaskiYonu   mesh.Vec3    `json:"baskiYonu"`
	Malzeme     string       `json:"malzeme"`
	KullanimIsi float64      `json:"kullanimIsi"`
}

func (i *istek) varsayilan() {
	if i.Esik <= 0 {
		i.Esik = 1.6
	}
	if i.KoseAci <= 0 {
		i.KoseAci = 150
	}
	if i.BaskiYonu.Len() < 1e-9 {
		i.BaskiYonu = mesh.Vec3{0, 0, 1}
	}
	i.BaskiYonu = i.BaskiYonu.Norm()
}

func jsonOku(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20))
	if err := dec.Decode(v); err != nil {
		hataYaz(w, http.StatusBadRequest, "istek okunamadı: "+err.Error())
		return false
	}
	return true
}

// yukleriEsle, yük noktalarını bu modeldeki en yakın üçgenle eşler
// (düzenleme sonrası indeksler değişir).
func yukleriEsle(m *mesh.Mesh, y []analiz.Yuk) []analiz.Yuk {
	out := make([]analiz.Yuk, len(y))
	for i, v := range y {
		v.UcUcgen = analiz.EnYakinUcgen(m, v.Uc)
		if v.Kuvvet <= 0 {
			v.Kuvvet = 1
		}
		if v.Ad == "" {
			v.Ad = fmt.Sprintf("Yük %d", i+1)
		}
		out[i] = v
	}
	return out
}

func (s *sunucu) malzemeTablosu() (*analiz.MalzemeTablosu, error) {
	s.malzemeMu.Lock()
	defer s.malzemeMu.Unlock()
	return analiz.MalzemeOku(s.malzemeYolu)
}

// degerlendirme, bir modelin seçili baskı yönü ve malzemeyle tüm değerlendirmesi.
type degerlendirme struct {
	Kalinlik     *rapor.KalinlikOzet  `json:"kalinlik"`
	Ince         []analiz.Bolge       `json:"-"`
	InceToplam   int                  `json:"inceToplam"`
	Kose         []analiz.KoseBolge   `json:"-"`
	KoseToplam   int                  `json:"koseToplam"`
	Malzeme      analiz.Malzeme       `json:"malzeme"`
	Sonuclar     []analiz.YukSonuc    `json:"sonuclar"`
	Malzemeler   []analiz.MalzemeSkor `json:"malzemeler"`
	Ayar         analiz.BaskiAyari    `json:"ayar"`
	EnKotuSF     float64              `json:"enKotuSF"` // kiriş yoksa 0
	EnYuksekRisk float64              `json:"enYuksekRisk"`
}

// degerlendir, kalınlık özetini, köşeleri, yük analizini, malzeme sıralamasını
// ve baskı ayarı önerisini üretir (çağıran md.mu'yu tutmalı).
func (s *sunucu) degerlendir(ctx context.Context, md *model, ist istek) (*degerlendirme, error) {
	k, err := md.kalinlikHazirla(ctx)
	if err != nil {
		return nil, err
	}
	tablo, err := s.malzemeTablosu()
	if err != nil {
		return nil, err
	}
	mz, ok := tablo.Bul(ist.Malzeme)
	if !ok {
		mz = tablo.Malzemeler[0]
	}
	d := &degerlendirme{Malzeme: mz}
	m := md.m

	// Kalınlık özeti
	var toplam, ince float64
	for t, v := range k.Degerler {
		if v == analiz.IcYuz {
			continue
		}
		toplam += m.Alanlar[t]
		if v >= 0 && float64(v) < ist.Esik {
			ince += m.Alanlar[t]
		}
	}
	d.Kalinlik = &rapor.KalinlikOzet{MinMM: k.MinMM, OrtalamaMM: k.OrtalamaMM, InceAlan: ince, Olcmeyen: k.Olcmeyen}
	if toplam > 0 {
		d.Kalinlik.InceOran = ince / toplam
	}
	// Bölge listeleri önbellekten (çağıran md.mu'yu tutar): seçim/yön değişiminde yeniden hesaplanmaz
	if md.inceBolgeOnb == nil || md.inceEsik != ist.Esik {
		md.inceEsik, md.inceBolgeOnb = ist.Esik, analiz.InceBolgeler(m, k.Degerler, ist.Esik)
	}
	d.Ince = md.inceBolgeOnb
	d.InceToplam = len(d.Ince)
	if md.koseBolgeOnb == nil || md.koseAci != ist.KoseAci {
		md.koseAci, md.koseBolgeOnb = ist.KoseAci, analiz.KoseBolgeleri(m, analiz.KeskinIcKoseler(m, ist.KoseAci, md.bvhHazirla()))
	}
	d.Kose = md.koseBolgeOnb
	d.KoseToplam = len(d.Kose)

	// Yükler
	yukler := yukleriEsle(m, ist.Yukler)
	d.Sonuclar = analiz.YukAnaliz(m, yukler, ist.BaskiYonu, mz)
	for _, r := range d.Sonuclar {
		if r.Kiris != nil && r.Guvenlik > 0 && (d.EnKotuSF == 0 || r.Guvenlik < d.EnKotuSF) {
			d.EnKotuSF = r.Guvenlik
		}
		d.EnYuksekRisk = math.Max(d.EnYuksekRisk, r.Risk)
	}
	d.Malzemeler = analiz.MalzemeSirala(tablo, func(x analiz.Malzeme) float64 {
		en := 0.0
		for _, r := range analiz.YukAnaliz(m, yukler, ist.BaskiYonu, x) {
			if r.Kiris != nil && r.Guvenlik > 0 && (en == 0 || r.Guvenlik < en) {
				en = r.Guvenlik
			}
		}
		return en
	}, ist.KullanimIsi)
	d.Ayar = analiz.AyarOner(analiz.AyarGirdi{
		MinKalinlik:  k.MinMM,
		Esik:         ist.Esik,
		InceOran:     d.Kalinlik.InceOran,
		KoseSayisi:   d.KoseToplam,
		YukSonuclari: d.Sonuclar,
		MinIsiC:      ist.KullanimIsi,
	})
	return d, nil
}

// --- uç noktalar ---

// yonOneri, en iyi 3 baskı yönünü döndürür.
func (s *sunucu) yonOneri(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist istek
	ist.Parca = -1
	if !jsonOku(w, r, &ist) {
		return
	}
	ist.varsayilan()
	md.mu.Lock()
	defer md.mu.Unlock()
	k, err := md.kalinlikHazirla(r.Context())
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	bas := time.Now()
	en, tum := analiz.YonOner(md.m, k.Degerler, analiz.YonGirdi{
		Esik: ist.Esik, KoseAci: ist.KoseAci, Parca: ist.Parca,
		Yukler: yukleriEsle(md.m, ist.Yukler), BVH: md.bvh,
	}, 3)
	jsonYaz(w, http.StatusOK, map[string]any{"enIyi": en, "adaySayisi": len(tum), "sureMs": time.Since(bas).Milliseconds()})
}

// yukAnaliz, yükleri seçili yön ve malzemeyle değerlendirir.
func (s *sunucu) yukAnaliz(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist istek
	if !jsonOku(w, r, &ist) {
		return
	}
	ist.varsayilan()
	md.mu.Lock()
	defer md.mu.Unlock()
	d, err := s.degerlendir(r.Context(), md, ist)
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonYaz(w, http.StatusOK, d)
}

// duzenleIstek, STL düzenleme isteği.
type duzenleIstek struct {
	Islem    string  `json:"islem"` // "kalinlastir" | "takviye"
	Esik     float64 `json:"esik"`
	Hedef    float64 `json:"hedef"`    // kalınlaştırmada hedef kalınlık (mm)
	Bolgeler []int   `json:"bolgeler"` // boşsa tüm bölgeler
	KoseAci  float64 `json:"koseAci"`
	Boyut    float64 `json:"boyut"` // takviye bacak boyu (mm)
	Koru     bool    `json:"koru"`  // dış ölçüyü koru (büyütme)
	// "kok-takviye": tek bir zayıf noktanın kökündeki keskin iç köşelere kaburga
	Parca   int       `json:"parca"`
	Kok     mesh.Vec3 `json:"kok"`
	Yaricap float64   `json:"yaricap"`
	// "zayif-dirsek": otomatik bulunan zayıf noktaların hepsinin köküne kaburga
	Parcalar []int                `json:"parcalar"`
	Yonler   map[string]mesh.Vec3 `json:"yonler"`
	Malzeme  string               `json:"malzeme"`
	MaksN    float64              `json:"maksN"` // bu kuvvetten önce kopan çıkıntılar (varsayılan 150 N)
}

// kalinlastirUygula, ince bölgeleri hedef kalınlığa getirir; yeni üçgenler ve açıklama döner.
// iki: seçim ince duvarların iki yüzünü de içeriyor (tüm bölgeler ya da bir parçanın tümü);
// o zaman her yüz farkın yarısı kadar itilir.
func kalinlastirUygula(m *mesh.Mesh, kal []float32, esik, hedef float64, sec []int, koru, iki bool) ([]stl.Ucgen, string, int) {
	bolgeler := analiz.InceBolgeler(m, kal, esik)
	secili := seciliIndeksler(len(bolgeler), sec)
	// Tüm bölgeler seçildiğinde ince duvarın iki yüzü de listededir: her yüz
	// farkın yarısı kadar itilir ki duvar hedefe ulaşsın (iki katına çıkmasın).
	bolen := 1.0
	if iki && !koru { // korumada dış yüz kıpırdamaz: iç yüz farkın tamamını alır
		bolen = 2
	}
	var istek []mesh.KalinlastirBolge
	for _, i := range secili {
		b := bolgeler[i]
		// 0.01 mm pay: kayan nokta nedeniyle hedefin hemen altında ölçülmesin
		miktar := math.Min((hedef+0.01-b.MinMM)/bolen, 5)
		if miktar > 0.01 {
			istek = append(istek, mesh.KalinlastirBolge{Ucgenler: b.Ucgenler, Miktar: miktar})
		}
	}
	if len(istek) == 0 {
		return nil, "", 0
	}
	gecis := math.Max(2, hedef*2)
	not := "Geçme/oturma yüzeylerinin ölçüsünü kontrol edin."
	if koru {
		not = "Dış ölçü korundu; malzeme içe eklendi (iç boşluk/yuva biraz küçülür)."
	}
	return mesh.Kalinlastir(m, istek, gecis, koru),
		fmt.Sprintf("%d ince bölge %.2f mm hedef kalınlığa getirildi (%.1f mm yumuşak geçiş). %s", len(istek), hedef, gecis, not),
		len(istek)
}

// takviyeUygula, keskin iç köşe bölgelerine üçgen kaburga ekler.
// takviyeUygula, seçili iç köşelere kaburga ekler; yeni üçgenler, KurEk için ek
// hedefleri (gövde üçgenleri -1, kaburga üçgenleri bağlandığı gövde üçgeni), açıklama ve sayı döner.
//
// sec boşsa yalnız "anlamlı" köşeler alınır: en az 120° kadar keskin ve en az iki
// bacak boyu uzunlukta (dokulu yüzeylerdeki sığ kıvrımlara kaburga eklenmez);
// parca >= 0 ise yalnız o parçanın köşeleri.
func takviyeUygula(m *mesh.Mesh, b *mesh.BVH, aci, boyut float64, sec []int, parca int) ([]stl.Ucgen, []int32, string, int) {
	bolgeler := analiz.KoseBolgeleri(m, analiz.KeskinIcKoseler(m, aci, b))
	var secili []int
	if len(sec) > 0 {
		secili = seciliIndeksler(len(bolgeler), sec)
	} else {
		for i, kb := range bolgeler {
			if kb.MinAci > 120 || kb.UzunlukMM < 2*boyut || len(kb.Kenarlar) == 0 {
				continue
			}
			// Açık / manifold olmayan gövdede iç köşe yönü güvenilmez: kaburga dışa düşebilir
			if pb := m.ParcaBul(m.Kenarlar[kb.Kenarlar[0]].U[0]); pb >= 0 && !m.Parcalar[pb].Kapali {
				continue
			}
			if parca >= 0 && m.ParcaBul(m.Kenarlar[kb.Kenarlar[0]].U[0]) != parca {
				continue
			}
			secili = append(secili, i)
		}
	}
	// Zaten kaburgası olan köşeler atlanır: güçlendirme tekrar çalıştırılınca kaburga
	// üstüne kaburga eklenmez (eskiden ikinci turda model şişip takılıyordu)
	takviyeli := takviyeIzgarasi(m, boyut)
	atlanan := 0
	var kenarlar []int32
	var sayi int
	for _, i := range secili {
		kb := bolgeler[i]
		if len(kb.Kenarlar) == 0 {
			continue
		}
		if e := m.Kenarlar[kb.Kenarlar[0]]; m.EkKabukUcgeni(e.U[0]) || takviyeli(m, kb.Kenarlar) {
			atlanan++
			continue
		}
		kenarlar = append(kenarlar, kb.Kenarlar...)
		sayi++
	}
	if len(kenarlar) == 0 {
		if atlanan > 0 {
			return nil, nil, fmt.Sprintf("Köşelerin hepsinde zaten takviye kaburgası var (%d köşe); yeniden eklenmedi.", atlanan), 0
		}
		return nil, nil, "", 0
	}
	govde := m.Corba(nil)
	ek, hedef := mesh.TakviyeHedefli(m, kenarlar, boyut)
	// Gövde üçgenleri mevcut kaburgalarıyla birlikte (ipuçları korunarak) aktarılır
	ipucu := append(ekIpuclari(m), hedef...)
	not := ""
	if atlanan > 0 {
		not = fmt.Sprintf(" %d köşede zaten kaburga vardı, atlandı.", atlanan)
	}
	return append(govde, ek...), ipucu, fmt.Sprintf("%d keskin iç köşe bölgesine (%d kenar) %.1f mm bacaklı üçgen takviye kaburgası eklendi.%s", sayi, len(kenarlar), boyut, not), sayi
}

// kokTakviye, bir zayıf noktanın (çıkıntının) kökündeki keskin iç köşe kenarlarına, kök
// noktasından yaricap içinde kalanlara, üçgen kaburga (dolgu yuvarlatma) ekler. Yalnız kapalı
// gövdede: açık mesh'te iç köşe yönü güvenilmez, kaburga dışa düşebilir.
func kokTakviye(m *mesh.Mesh, b *mesh.BVH, parca int, kok mesh.Vec3, yaricap, boyut float64) ([]stl.Ucgen, []int32, string, string) {
	if parca < 0 || parca >= len(m.Parcalar) {
		return nil, nil, "", "parça bulunamadı"
	}
	if !m.Parcalar[parca].Kapali {
		return nil, nil, "", "Bu parça kapalı (watertight) değil: kaburga yanlış tarafa düşebilir, şekle dokunulmadı. Bunun yerine \"Baskıda güçlendir\" kullanın."
	}
	if yaricap <= 0 {
		yaricap = 6
	}
	p := m.Parcalar[parca]
	var kenarlar []int32
	for _, kk := range analiz.KeskinIcKoseler(m, 120, b) {
		e := m.Kenarlar[kk.Kenar]
		if e.U[0] < p.Bas || e.U[0] >= p.Son || m.EkKabukUcgeni(e.U[0]) {
			continue
		}
		orta := m.Tepeler[e.A].Add(m.Tepeler[e.B]).Scale(0.5)
		if orta.Sub(kok).Len() <= yaricap {
			kenarlar = append(kenarlar, kk.Kenar)
		}
	}
	if len(kenarlar) == 0 {
		return nil, nil, "", "Bu noktanın kökünde keskin iç köşe bulunamadı."
	}
	if takviyeIzgarasi(m, boyut)(m, kenarlar) {
		return nil, nil, "", "Bu kökte zaten takviye kaburgası var."
	}
	govde := m.Corba(nil)
	ek, hedef := mesh.TakviyeHedefli(m, kenarlar, boyut)
	ipucu := append(ekIpuclari(m), hedef...)
	return append(govde, ek...), ipucu, fmt.Sprintf("Zayıf noktanın köküne %.1f mm bacaklı kaburga eklendi (%d kenar).", boyut, len(kenarlar)), ""
}

// zayifDirsek, verilen parçalardaki (boş: hepsi) zayıf çıkıntıları bulur ve maksN'den önce
// kopanların köküne kalınlığa göre 0,6–1,5 mm dirsek (üçgen kaburga) ekler. Açık gövdeler ve
// zaten kaburgalı kökler atlanır. Dirsek eklenen noktalar da döner (istemci baskıda güçlendirir).
func zayifDirsek(m *mesh.Mesh, b *mesh.BVH, parcalar []int, yon func(int) mesh.Vec3, mz analiz.Malzeme, maksN float64) ([]stl.Ucgen, []int32, string, []analiz.ZayifNokta, string) {
	noktalar := analiz.ZayifNoktalar(m, b, parcalar, yon, mz, 40)
	koseler := analiz.KeskinIcKoseler(m, 120, b)
	takviyeli := takviyeIzgarasi(m, 1)
	govde := m.Corba(nil)
	ipucu := ekIpuclari(m)
	var ekler []stl.Ucgen
	var secilen []analiz.ZayifNokta
	acik, zaten := 0, 0
	for _, z := range noktalar {
		if z.KuvvetN >= maksN {
			continue
		}
		if !m.Parcalar[z.Parca].Kapali {
			acik++
			continue
		}
		p := m.Parcalar[z.Parca]
		r := math.Max(3.5, z.KalinlikMM*1.5+2)
		var kenarlar []int32
		for _, kk := range koseler {
			e := m.Kenarlar[kk.Kenar]
			if e.U[0] < p.Bas || e.U[0] >= p.Son || m.EkKabukUcgeni(e.U[0]) {
				continue
			}
			if m.Tepeler[e.A].Add(m.Tepeler[e.B]).Scale(0.5).Sub(z.Kok).Len() <= r {
				kenarlar = append(kenarlar, kk.Kenar)
			}
		}
		if len(kenarlar) == 0 {
			continue
		}
		if takviyeli(m, kenarlar) {
			zaten++
			continue
		}
		boyut := math.Max(0.6, math.Min(1.5, z.KalinlikMM*0.6))
		ek, hedef := mesh.TakviyeHedefli(m, kenarlar, boyut)
		ekler = append(ekler, ek...)
		ipucu = append(ipucu, hedef...)
		secilen = append(secilen, z)
	}
	if len(secilen) == 0 {
		neden := fmt.Sprintf("%.0f N'den önce kopan zayıf nokta bulunamadı", maksN)
		if acik > 0 {
			neden += fmt.Sprintf("; %d nokta kapalı olmayan (watertight değil) parçada, şekle dokunulmadı", acik)
		}
		if zaten > 0 {
			neden += fmt.Sprintf("; %d noktada zaten dirsek var", zaten)
		}
		return nil, nil, "", nil, neden + "."
	}
	not := ""
	if acik > 0 {
		not += fmt.Sprintf(" %d nokta kapalı olmayan parçada olduğu için atlandı (baskıda güçlendirilir).", acik)
	}
	if zaten > 0 {
		not += fmt.Sprintf(" %d noktada zaten dirsek vardı.", zaten)
	}
	return append(govde, ekler...), ipucu, fmt.Sprintf("%d zayıf noktanın köküne dirsek eklendi.%s", len(secilen), not), secilen, ""
}

// takviyeIzgarasi, gömülü ek (kaburga) kabuklarının tepelerini ızgaraya koyar; dönen işlev
// köşe bölgesinin kenarlarına bir kaburga tepesi yakınsa (zaten takviyeliyse) true verir.
func takviyeIzgarasi(m *mesh.Mesh, boyut float64) func(*mesh.Mesh, []int32) bool {
	h := math.Max(boyut, 0.5)
	hucre := func(p mesh.Vec3) [3]int64 {
		return [3]int64{int64(math.Floor(p[0] / h)), int64(math.Floor(p[1] / h)), int64(math.Floor(p[2] / h))}
	}
	izgara := map[[3]int64][]mesh.Vec3{}
	for t := range m.Ucgenler {
		if !m.EkKabukUcgeni(int32(t)) {
			continue
		}
		for _, v := range m.Ucgenler[t] {
			p := m.Tepeler[v]
			k := hucre(p)
			izgara[k] = append(izgara[k], p)
		}
	}
	if len(izgara) == 0 {
		return func(*mesh.Mesh, []int32) bool { return false }
	}
	yakin := func(p mesh.Vec3) bool {
		c := hucre(p)
		for dx := int64(-1); dx <= 1; dx++ {
			for dy := int64(-1); dy <= 1; dy++ {
				for dz := int64(-1); dz <= 1; dz++ {
					for _, q := range izgara[[3]int64{c[0] + dx, c[1] + dy, c[2] + dz}] {
						if q.Sub(p).Len() < h*0.6 {
							return true
						}
					}
				}
			}
		}
		return false
	}
	return func(m *mesh.Mesh, kenarlar []int32) bool {
		// Bölgenin birkaç kenarının ortasına bak; yarısından çoğu takviyeliyse bölge takviyelidir
		adim := max(1, len(kenarlar)/8)
		var bak, var_ int
		for i := 0; i < len(kenarlar); i += adim {
			e := m.Kenarlar[kenarlar[i]]
			bak++
			if yakin(m.Tepeler[e.A].Add(m.Tepeler[e.B]).Scale(0.5)) {
				var_++
			}
		}
		return var_*2 > bak
	}
}

func seciliIndeksler(n int, sec []int) []int {
	if len(sec) == 0 {
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	}
	var out []int
	for _, i := range sec {
		if i >= 0 && i < n {
			out = append(out, i)
		}
	}
	return out
}

// duzenle, kalınlaştırma veya takviye uygular ve yeni bir model döndürür.
func (s *sunucu) duzenle(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist duzenleIstek
	if !jsonOku(w, r, &ist) {
		return
	}
	if ist.Esik <= 0 {
		ist.Esik = 1.6
	}
	if ist.Hedef <= 0 {
		ist.Hedef = ist.Esik
	}
	if ist.KoseAci <= 0 {
		ist.KoseAci = 150
	}
	if ist.Boyut <= 0 {
		ist.Boyut = 2.5
	}
	var mz analiz.Malzeme
	if ist.Islem == "zayif-dirsek" {
		var err error
		if mz, _, err = s.malzemeSec(ist.Malzeme); err != nil {
			hataYaz(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	md.mu.Lock()
	var (
		u        []stl.Ucgen
		ipucu    []int32
		aciklama string
		ad       string
		noktalar []analiz.ZayifNokta
	)
	switch ist.Islem {
	case "kalinlastir":
		k, err := md.kalinlikHazirla(r.Context())
		if err != nil {
			md.mu.Unlock()
			hataYaz(w, http.StatusInternalServerError, err.Error())
			return
		}
		u, aciklama, _ = kalinlastirUygula(md.m, k.Degerler, ist.Esik, ist.Hedef, ist.Bolgeler, ist.Koru, len(ist.Bolgeler) == 0)
		ad = "kalinlastirilmis"
	case "takviye":
		u, ipucu, aciklama, _ = takviyeUygula(md.m, md.bvhHazirla(), ist.KoseAci, ist.Boyut, ist.Bolgeler, -1)
		ad = "takviyeli"
	case "kok-takviye":
		var hata string
		u, ipucu, aciklama, hata = kokTakviye(md.m, md.bvhHazirla(), ist.Parca, ist.Kok, ist.Yaricap, ist.Boyut)
		if hata != "" {
			md.mu.Unlock()
			hataYaz(w, http.StatusBadRequest, hata)
			return
		}
		ad = "takviyeli"
	case "zayif-dirsek":
		if ist.MaksN <= 0 {
			ist.MaksN = 150
		}
		zi := zayifIstek{Yonler: ist.Yonler}
		var hata string
		u, ipucu, aciklama, noktalar, hata = zayifDirsek(md.m, md.bvhHazirla(), ist.Parcalar, zi.yon(mesh.Vec3{0, 0, 1}), mz, ist.MaksN)
		if hata != "" {
			md.mu.Unlock()
			hataYaz(w, http.StatusBadRequest, hata)
			return
		}
		ad = "dirsekli"
	default:
		md.mu.Unlock()
		hataYaz(w, http.StatusBadRequest, "bilinmeyen işlem")
		return
	}
	md.mu.Unlock()
	if u == nil {
		hataYaz(w, http.StatusBadRequest, "uygulanacak bölge yok")
		return
	}
	yeni := s.ekle(yeniAd(md.ad, ad), md.bicim, mesh.KurEk(u, 0, ipucu))
	yeni.devral(md)
	log.Printf("düzenleme (%s): %s", ist.Islem, aciklama)
	oz := ozet(yeni)
	oz["aciklama"] = analiz.Virgul(aciklama)
	if noktalar != nil {
		oz["noktalar"] = noktalar
	}
	jsonYaz(w, http.StatusOK, oz)
}

func yeniAd(ad, ek string) string {
	ad = strings.TrimSuffix(ad, path.Ext(ad))
	return ad + "_" + strings.ReplaceAll(ek, " ", "_") + ".stl"
}

// stlIndir, modeli ikili STL olarak indirir. ?yon=x,y,z verilirse model bu yön
// +Z olacak şekilde döndürülür ve tablaya (min z = 0) oturtulur.
func (s *sunucu) stlIndir(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var don func(mesh.Vec3) mesh.Vec3
	if y := r.URL.Query().Get("yon"); y != "" {
		p := strings.Split(y, ",")
		if len(p) == 3 {
			var u mesh.Vec3
			for i := range p {
				u[i], _ = strconv.ParseFloat(p[i], 64)
			}
			if u.Len() > 1e-9 {
				rot := mesh.Dondur(u)
				// Döndürülmüş sınır kutusu
				mn := mesh.Vec3{math.Inf(1), math.Inf(1), math.Inf(1)}
				mx := mesh.Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
				for _, t := range md.m.Tepeler {
					q := rot(t)
					mn, mx = mesh.MinV(mn, q), mesh.MaxV(mx, q)
				}
				kay := mesh.Vec3{-(mn[0] + mx[0]) / 2, -(mn[1] + mx[1]) / 2, -mn[2]}
				don = func(v mesh.Vec3) mesh.Vec3 { return rot(v).Add(kay) }
			}
		}
	}
	ad := md.ad
	if ad == "" {
		ad = "model.stl"
	}
	if don != nil {
		ad = yeniAd(ad, "yonlu")
	} else if !strings.EqualFold(path.Ext(ad), ".stl") {
		ad = strings.TrimSuffix(ad, path.Ext(ad)) + ".stl"
	}
	w.Header().Set("Content-Type", "model/stl")
	// ASCII yedek ad + RFC 5987 UTF-8 ad (Türkçe karakterli dosya adları için)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", asciiAd(ad), url.PathEscape(ad)))
	if err := stl.IkiliYaz(w, md.m.Corba(don), "fdm-analizor"); err != nil {
		log.Printf("stl yazılamadı: %v", err)
	}
}

// stlYerlesimIstek, tabladaki yerleşimle dışa aktarma: her parça için 4×4 dönüşüm
// (Three.js Matrix4.elements, sütun öncelikli; model → tabla koordinatı).
type stlYerlesimIstek struct {
	Parcalar []struct {
		Indeks int         `json:"indeks"`
		M      [16]float64 `json:"m"`
	} `json:"parcalar"`
}

// stlYerlesimli, arayüzdeki tabla düzenini (parça başına yön ve konum) STL olarak yazar.
// Yalnız istekte listelenen (görünür) parçalar dahil edilir.
func (s *sunucu) stlYerlesimli(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist stlYerlesimIstek
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&ist); err != nil {
		hataYaz(w, http.StatusBadRequest, "istek okunamadı: "+err.Error())
		return
	}
	m := md.m
	var out []stl.Ucgen
	for _, p := range ist.Parcalar {
		if p.Indeks < 0 || p.Indeks >= len(m.Parcalar) {
			continue
		}
		e := p.M
		don := func(v mesh.Vec3) mesh.Vec3 {
			return mesh.Vec3{
				e[0]*v[0] + e[4]*v[1] + e[8]*v[2] + e[12],
				e[1]*v[0] + e[5]*v[1] + e[9]*v[2] + e[13],
				e[2]*v[0] + e[6]*v[1] + e[10]*v[2] + e[14],
			}
		}
		pr := m.Parcalar[p.Indeks]
		for t := pr.Bas; t < pr.Son; t++ {
			u := m.Ucgenler[t]
			a, b, c := don(m.Tepeler[u[0]]), don(m.Tepeler[u[1]]), don(m.Tepeler[u[2]])
			n := b.Sub(a).Cross(c.Sub(a)).Norm()
			out = append(out, stl.Ucgen{
				Normal: [3]float32{float32(n[0]), float32(n[1]), float32(n[2])},
				V: [3][3]float32{
					{float32(a[0]), float32(a[1]), float32(a[2])},
					{float32(b[0]), float32(b[1]), float32(b[2])},
					{float32(c[0]), float32(c[1]), float32(c[2])},
				},
			})
		}
	}
	if len(out) == 0 {
		hataYaz(w, http.StatusBadRequest, "dışa aktarılacak parça yok")
		return
	}
	ek := r.URL.Query().Get("ek")
	if ek == "" || len(ek) > 24 {
		ek = "tabla"
	}
	ad := yeniAd(md.ad, ek)
	if !strings.EqualFold(path.Ext(ad), ".stl") {
		ad = strings.TrimSuffix(ad, path.Ext(ad)) + ".stl"
	}
	w.Header().Set("Content-Type", "model/stl")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", asciiAd(ad), url.PathEscape(ad)))
	if err := stl.IkiliYaz(w, out, "fdm-analizor"); err != nil {
		log.Printf("stl yazılamadı: %v", err)
	}
}

// raporIstek, rapor için istemci durumu.
type raporIstek struct {
	istek
	Gorsel        string           `json:"gorsel"`
	YonAday       *analiz.YonAday  `json:"yonAday"`
	Alternatifler []analiz.YonAday `json:"alternatifler"`
	Duzenlemeler  []string         `json:"duzenlemeler"`
}

// raporUret, indirilebilir HTML rapor üretir.
func (s *sunucu) raporUret(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist raporIstek
	if !jsonOku(w, r, &ist) {
		return
	}
	ist.varsayilan()
	md.mu.Lock()
	d, err := s.degerlendir(r.Context(), md, ist.istek)
	md.mu.Unlock()
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	v := &rapor.Veri{
		DosyaAdi: md.ad, Tarih: time.Now().Format("02.01.2006 15:04"), Gorsel: ist.Gorsel,
		Topo: md.m.Topo, Min: md.m.Min, Max: md.m.Max, Parcalar: md.m.Parcalar,
		BaskiYonu: ist.BaskiYonu, YonAday: ist.YonAday, Alternatifler: ist.Alternatifler,
		Esik: ist.Esik, Kalinlik: d.Kalinlik, InceBolgeler: ilk(d.Ince, 15), InceToplam: d.InceToplam,
		KoseAci: ist.KoseAci, KoseBolgeleri: ilk(d.Kose, 15), KoseToplam: d.KoseToplam,
		Malzeme: d.Malzeme, KullanimIsi: ist.KullanimIsi, YukSonuclari: d.Sonuclar,
		Ayar: d.Ayar, Malzemeler: d.Malzemeler, Duzenlemeler: ist.Duzenlemeler,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := rapor.Yaz(w, v); err != nil {
		log.Printf("rapor yazılamadı: %v", err)
	}
}

func ilk[T any](s []T, n int) []T {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// otomatikIstek, "en sağlam hale getir" seçenekleri.
type otomatikIstek struct {
	istek
	Parcalar    []int   `json:"parcalar"` // birden çok seçili gövde (boşsa Parca, o da -1 ise tümü)
	Kalinlastir bool    `json:"kalinlastir"`
	Takviye     bool    `json:"takviye"`
	Yon         bool    `json:"yon"`
	Hedef       float64 `json:"hedef"`
	Boyut       float64 `json:"boyut"`
	Koru        bool    `json:"koru"`
}

// otomatik, seçilen iyileştirmeleri sırayla uygular: ince bölgeleri
// kalınlaştırır, keskin iç köşelere takviye ekler, yükleri de hesaba katarak
// en iyi baskı yönünü seçer; önce/sonra karşılaştırmasıyla yeni modeli döndürür.
func (s *sunucu) otomatik(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	var ist otomatikIstek
	ist.Parca = -1
	if !jsonOku(w, r, &ist) {
		return
	}
	ist.varsayilan()
	if ist.Hedef <= 0 {
		ist.Hedef = ist.Esik
	}
	if ist.Boyut <= 0 {
		ist.Boyut = 2.5
	}
	ctx := r.Context()
	bas := time.Now()

	md.mu.Lock()
	once, err := s.degerlendir(ctx, md, ist.istek)
	if err != nil {
		md.mu.Unlock()
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	m := md.m
	kal := md.kalinlik.Degerler
	md.mu.Unlock()
	adim := func(ad string) { log.Printf("otomatik: %s %v", ad, time.Since(bas)) }
	adim("ilk değerlendirme")

	// Hedef gövdeler: seçili parçalar, seçim yoksa tümü. Bütün düzenleme yalnız bu gövdelerden
	// kurulan küçük bir alt mesh üzerinde yapılır; diğer gövdeler en sonda aynen eklenir.
	hedef := hedefGovdeler(m, ist.Parcalar, ist.Parca)
	hedefMi := make([]bool, len(m.Parcalar))
	for _, p := range hedef {
		hedefMi[p] = true
	}
	tumu := len(hedef) == len(m.Parcalar)
	secilen := hedef // yön ve yanıt için seçili tüm gövdeler
	var aciklamalar []string
	degisti := false
	// Şekli değiştiren düzenlemeler yalnız kapalı (watertight) gövdelere uygulanır: açık ya da
	// manifold olmayan mesh'te iç/dış ayrımı güvenilmez, kaburgalar yanlış tarafa düşüp modeli bozar
	if ist.Kalinlastir || ist.Takviye {
		var kapali []int
		acik := 0
		for _, p := range hedef {
			if m.Parcalar[p].Kapali {
				kapali = append(kapali, p)
			} else {
				hedefMi[p] = false
				acik++
			}
		}
		if acik > 0 {
			aciklamalar = append(aciklamalar, fmt.Sprintf("%d parça kapalı (watertight) değil; şekli bozmamak için bunlara kalınlaştırma ve kaburga uygulanmadı. Önce mesh'i onarın (ör. dilimleyicide \"Onar\").", acik))
		}
		if len(kapali) == 0 {
			ist.Kalinlastir, ist.Takviye = false, false
		}
		hedef = kapali
	}
	altU, altH := parcaUcgenleri(m, hedef, mesh.Vec3{}, nil, nil, nil)
	var alt *mesh.Mesh
	if ist.Kalinlastir {
		var sec []int
		for i, b := range analiz.InceBolgeler(m, kal, ist.Esik) {
			if len(b.Ucgenler) > 0 && hedefMi[m.ParcaBul(b.Ucgenler[0])] {
				sec = append(sec, i)
			}
		}
		if len(sec) == 0 {
			aciklamalar = append(aciklamalar, "Kalınlaştırılacak ince bölge yok.")
		} else if u, a, n := kalinlastirUygula(m, kal, ist.Esik, ist.Hedef, sec, ist.Koru, true); n > 0 {
			adim("kalınlaştırma üretildi")
			// Sonucu doğrula: düzensiz/açık mesh'lerde normal yönünde öteleme katlanma
			// yaratıp duvarı inceltebilir. İnce alan gerçekten azalmadıysa uygulanmaz.
			au, ah := parcaUcgenleri(m, hedef, mesh.Vec3{}, nil, nil, u)
			aday := mesh.KurEk(au, 0, ah)
			ak, err := analiz.Kalinlik(ctx, aday, mesh.BVHKur(aday), nil)
			adim("kalınlaştırma doğrulandı")
			var once float64
			for _, p := range hedef {
				once += analiz.InceAlan(m, kal, ist.Esik, p)
			}
			if err == nil && analiz.InceAlan(aday, ak.Degerler, ist.Esik, -1) < once*0.97 {
				sonra := analiz.InceAlan(aday, ak.Degerler, ist.Esik, -1)
				altU, altH, alt = au, ah, aday
				aciklamalar = append(aciklamalar, a, fmt.Sprintf("İnce alan %.0f mm² → %.0f mm².", once, sonra))
				degisti = true
			} else {
				aciklamalar = append(aciklamalar, "Kalınlaştırma ince alanı azaltmadı (mesh düzensiz ya da açık; yüzeyler katlanıyor), uygulanmadı. Bu bölgeleri CAD'de kalınlaştırmak gerekir.")
			}
		} else {
			aciklamalar = append(aciklamalar, "Kalınlaştırılacak ince bölge yok.")
		}
	}
	if ist.Takviye {
		if alt == nil {
			alt = mesh.KurEk(altU, 0, altH)
		}
		u, ipucu, a, n := takviyeUygula(alt, mesh.BVHKur(alt), ist.KoseAci, ist.Boyut, nil, -1)
		adim("takviye üretildi")
		if n > 0 {
			altU, altH = u, ipucu
			aciklamalar = append(aciklamalar, a)
			degisti = true
		} else if a != "" {
			aciklamalar = append(aciklamalar, a)
		} else {
			aciklamalar = append(aciklamalar, "Kaburga gerektiren belirgin iç köşe yok (≤ 120° ve en az iki bacak boyu uzunlukta).")
		}
	}
	yeniHedef := secilen
	hedefMd := md
	if degisti {
		// Diğer gövdeler aynen + düzenlenmiş hedef gövdeler → tek kurulum (ipuçlarıyla hızlı)
		var diger []int
		for p := range m.Parcalar {
			if !hedefMi[p] {
				diger = append(diger, p)
			}
		}
		u, h := parcaUcgenleri(m, diger, mesh.Vec3{}, nil, nil, nil)
		off := int32(len(u))
		for _, x := range altH {
			if x >= 0 {
				x += off
			}
			h = append(h, x)
		}
		yeni := mesh.KurEk(append(u, altU...), 0, h)
		adim("model kuruldu")
		yeniHedef = nil
		for _, p := range secilen {
			if q := parcaEsle(m, p, yeni); q >= 0 {
				yeniHedef = append(yeniHedef, q)
			}
		}
		hedefMd = s.ekle(yeniAd(md.ad, "saglam"), md.bicim, yeni)
		hedefMd.devral(md)
		// Şeklin ne kadar değiştiği açıkça söylenir
		var once, sonra float64
		for _, p := range secilen {
			once += m.Parcalar[p].HacimMM3
		}
		for _, p := range yeniHedef {
			sonra += yeni.Parcalar[p].HacimMM3
		}
		if once > 0 {
			aciklamalar = append(aciklamalar, fmt.Sprintf("Şekil değişti: hacim %.1f cm³ → %.1f cm³ (%+.0f%%). Geçme / oturma yüzeylerini kontrol edin; istemezseniz Ctrl+Z.", once/1000, sonra/1000, (sonra/once-1)*100))
		}
	}
	// Yön: tek gövde ya da (birden çoksa) en büyük seçili gövde için; tümü seçiliyse bütün model
	ist.Parca = -1
	_ = tumu
	{
		for _, p := range yeniHedef {
			if ist.Parca < 0 || hedefMd.m.Parcalar[p].HacimMM3 > hedefMd.m.Parcalar[ist.Parca].HacimMM3 {
				ist.Parca = p
			}
		}
	}

	hedefMd.mu.Lock()
	defer hedefMd.mu.Unlock()
	k, err := hedefMd.kalinlikHazirla(ctx)
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	adim("kalınlık")
	// Her gövdeye kendi en iyi yönü (dilimleyicideki otomatik yönlendirme gibi)
	type parcaYon struct {
		Parca int       `json:"parca"`
		Yon   mesh.Vec3 `json:"yon"`
	}
	var en, tum []analiz.YonAday
	var parcaYonlari []parcaYon
	if ist.Yon {
		yukler := yukleriEsle(hedefMd.m, ist.Yukler)
		for _, p := range yeniHedef {
			e, t := analiz.YonOner(hedefMd.m, k.Degerler, analiz.YonGirdi{
				Esik: ist.Esik, KoseAci: ist.KoseAci, Parca: p, Yukler: yukler, BVH: hedefMd.bvh,
			}, 3)
			if len(e) == 0 {
				continue
			}
			parcaYonlari = append(parcaYonlari, parcaYon{p, e[0].Yon})
			if p == ist.Parca {
				en, tum = e, t
			}
		}
		if len(en) > 0 {
			ist.BaskiYonu = en[0].Yon
		}
		if len(parcaYonlari) > 0 {
			aciklamalar = append(aciklamalar, fmt.Sprintf("%d parçanın her birine kendi en iyi baskı yönü seçildi (%d aday).", len(parcaYonlari), len(tum)))
		}
	}
	adim("yön")
	// Önerilen malzemeyle değerlendir (yük varsa en yüksek güvenlik katsayılı uygun malzeme)
	sonra, err := s.degerlendir(ctx, hedefMd, ist.istek)
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	onerilen := ist.Malzeme
	mevcutUygun := false
	for _, x := range sonra.Malzemeler {
		if strings.EqualFold(x.Ad, ist.Malzeme) {
			mevcutUygun = x.Uygun
		}
	}
	if !mevcutUygun && len(sonra.Malzemeler) > 0 {
		onerilen = sonra.Malzemeler[0].Ad
		if !strings.EqualFold(onerilen, ist.Malzeme) {
			ist.Malzeme = onerilen
			if d2, err := s.degerlendir(ctx, hedefMd, ist.istek); err == nil {
				sonra = d2
			}
			neden := "seçili malzeme bu yük/sıcaklıkta yetersiz"
			if !sonra.Malzemeler[0].Uygun {
				neden += "; hiçbir malzeme SF ≥ 2 sağlamıyor, en dayanıklısı seçildi — geometriyi de güçlendirin"
			}
			aciklamalar = append(aciklamalar, "Malzeme önerisi: "+onerilen+" ("+neden+").")
		}
	}
	aciklamalar = append(aciklamalar, fmt.Sprintf("Önerilen ayar: %d duvar, %d üst / %d alt katman, %%%d %s dolgu.",
		sonra.Ayar.DuvarSayisi, sonra.Ayar.UstKatman, sonra.Ayar.AltKatman, sonra.Ayar.Dolgu, sonra.Ayar.DolguDeseni))
	log.Printf("otomatik: %v", time.Since(bas))
	for i := range aciklamalar {
		aciklamalar[i] = analiz.Virgul(aciklamalar[i])
	}

	oz := ozet(hedefMd)
	jsonYaz(w, http.StatusOK, map[string]any{
		"model":        oz,
		"degisti":      degisti,
		"parca":        ist.Parca, // düzenleme parça sırasını değiştirebilir: yeni indeks
		"parcalar":     yeniHedef, // işlenen gövdelerin yeni indeksleri
		"parcaYonlari": parcaYonlari,
		"baskiYonu":    ist.BaskiYonu,
		"yonlar":       en,
		"malzeme":      onerilen,
		"once":         once,
		"sonra":        sonra,
		"aciklamalar":  aciklamalar,
		"sureMs":       time.Since(bas).Milliseconds(),
	})
}

// malzemeAl, malzeme tablosunu döndürür (dosya yoksa varsayılan yazılır).
func (s *sunucu) malzemeAl(w http.ResponseWriter, r *http.Request) {
	t, err := s.malzemeTablosu()
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	jsonYaz(w, http.StatusOK, map[string]any{"tablo": t, "dosya": s.malzemeYolu})
}

// malzemeKaydet, düzenlenen tabloyu doğrulayıp dosyaya yazar.
func (s *sunucu) malzemeKaydet(w http.ResponseWriter, r *http.Request) {
	var t analiz.MalzemeTablosu
	if !jsonOku(w, r, &t) {
		return
	}
	s.malzemeMu.Lock()
	err := analiz.MalzemeYaz(s.malzemeYolu, &t)
	s.malzemeMu.Unlock()
	if err != nil {
		hataYaz(w, http.StatusBadRequest, err.Error())
		return
	}
	jsonYaz(w, http.StatusOK, map[string]any{"tablo": t, "dosya": s.malzemeYolu})
}

// asciiAd, dosya adındaki ASCII dışı karakterleri en yakın karşılığıyla değiştirir.
func asciiAd(s string) string {
	r := strings.NewReplacer("ı", "i", "İ", "I", "ş", "s", "Ş", "S", "ğ", "g", "Ğ", "G", "ü", "u", "Ü", "U", "ö", "o", "Ö", "O", "ç", "c", "Ç", "C")
	s = r.Replace(s)
	b := []byte(s)
	for i, c := range b {
		if c < 32 || c > 126 || c == '"' || c == 92 {
			b[i] = '_'
		}
	}
	return string(b)
}

// parcaInceBolgeleri, parça seçiliyse (p >= 0) o parçadaki ince bölgelerin indekslerini döndürür;
// p < 0 ise nil (tümü). bos: seçili parçada hiç bölge yok.
func parcaInceBolgeleri(m *mesh.Mesh, kal []float32, esik float64, p int) (sec []int, bos bool) {
	if p < 0 || p >= len(m.Parcalar) {
		return nil, false
	}
	for i, b := range analiz.InceBolgeler(m, kal, esik) {
		if len(b.Ucgenler) > 0 && m.ParcaBul(b.Ucgenler[0]) == p {
			sec = append(sec, i)
		}
	}
	return sec, len(sec) == 0
}

// parcaEsle, eski mesh'teki p parçasının yeni mesh'teki karşılığı: sınır kutusu merkezi
// en yakın parça (düzenleme parça sırasını hacme göre değiştirebilir). p < 0 ise -1.
func parcaEsle(eski *mesh.Mesh, p int, yeni *mesh.Mesh) int {
	if p < 0 || p >= len(eski.Parcalar) {
		return -1
	}
	merkez := func(x mesh.Parca) mesh.Vec3 { return x.Min.Add(x.Max).Scale(0.5) }
	c := merkez(eski.Parcalar[p])
	en, enD := -1, math.Inf(1)
	for i, x := range yeni.Parcalar {
		if d := merkez(x).Sub(c).Len(); d < enD {
			en, enD = i, d
		}
	}
	return en
}

// hedefGovdeler, istekteki gövde listesini doğrular; boşsa tek parça, o da yoksa tüm gövdeler.
func hedefGovdeler(m *mesh.Mesh, liste []int, tek int) []int {
	if len(liste) == 0 && tek >= 0 {
		liste = []int{tek}
	}
	gor := make([]bool, len(m.Parcalar))
	var out []int
	for _, p := range liste {
		if p >= 0 && p < len(m.Parcalar) && !gor[p] {
			gor[p] = true
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		for p := range m.Parcalar {
			out = append(out, p)
		}
	}
	sort.Ints(out)
	return out
}
