package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"path"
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
	d.Ince = analiz.InceBolgeler(m, k.Degerler, ist.Esik)
	d.InceToplam = len(d.Ince)
	d.Kose = analiz.KoseBolgeleri(m, analiz.KeskinIcKoseler(m, ist.KoseAci, md.bvhHazirla()))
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
}

// kalinlastirUygula, ince bölgeleri hedef kalınlığa getirir; yeni üçgenler ve açıklama döner.
func kalinlastirUygula(m *mesh.Mesh, kal []float32, esik, hedef float64, sec []int, koru bool) ([]stl.Ucgen, string, int) {
	bolgeler := analiz.InceBolgeler(m, kal, esik)
	secili := seciliIndeksler(len(bolgeler), sec)
	// Tüm bölgeler seçildiğinde ince duvarın iki yüzü de listededir: her yüz
	// farkın yarısı kadar itilir ki duvar hedefe ulaşsın (iki katına çıkmasın).
	bolen := 1.0
	if len(sec) == 0 && !koru { // korumada dış yüz kıpırdamaz: iç yüz farkın tamamını alır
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
func takviyeUygula(m *mesh.Mesh, b *mesh.BVH, aci, boyut float64, sec []int) ([]stl.Ucgen, string, int) {
	bolgeler := analiz.KoseBolgeleri(m, analiz.KeskinIcKoseler(m, aci, b))
	secili := seciliIndeksler(len(bolgeler), sec)
	var kenarlar []int32
	for _, i := range secili {
		kenarlar = append(kenarlar, bolgeler[i].Kenarlar...)
	}
	if len(kenarlar) == 0 {
		return nil, "", 0
	}
	u := append(m.Corba(nil), mesh.Takviye(m, kenarlar, boyut)...)
	return u, fmt.Sprintf("%d keskin iç köşe bölgesine (%d kenar) %.1f mm bacaklı üçgen takviye kaburgası eklendi.", len(secili), len(kenarlar), boyut), len(secili)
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
	md.mu.Lock()
	var (
		u        []stl.Ucgen
		aciklama string
		ad       string
	)
	switch ist.Islem {
	case "kalinlastir":
		k, err := md.kalinlikHazirla(r.Context())
		if err != nil {
			md.mu.Unlock()
			hataYaz(w, http.StatusInternalServerError, err.Error())
			return
		}
		u, aciklama, _ = kalinlastirUygula(md.m, k.Degerler, ist.Esik, ist.Hedef, ist.Bolgeler, ist.Koru)
		ad = "kalinlastirilmis"
	case "takviye":
		u, aciklama, _ = takviyeUygula(md.m, md.bvhHazirla(), ist.KoseAci, ist.Boyut, ist.Bolgeler)
		ad = "takviyeli"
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
	yeni := s.ekle(yeniAd(md.ad, ad), md.bicim, mesh.Kur(u, 0))
	log.Printf("düzenleme (%s): %s", ist.Islem, aciklama)
	oz := ozet(yeni)
	oz["aciklama"] = analiz.Virgul(aciklama)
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
	bvh := md.bvh
	md.mu.Unlock()

	var aciklamalar []string
	degisti := false
	if ist.Kalinlastir {
		if u, a, n := kalinlastirUygula(m, kal, ist.Esik, ist.Hedef, nil, ist.Koru); n > 0 {
			m = mesh.Kur(u, 0)
			bvh = nil
			aciklamalar = append(aciklamalar, a)
			degisti = true
		} else {
			aciklamalar = append(aciklamalar, "Kalınlaştırılacak ince bölge yok.")
		}
	}
	if ist.Takviye {
		if bvh == nil {
			bvh = mesh.BVHKur(m)
		}
		if u, a, n := takviyeUygula(m, bvh, ist.KoseAci, ist.Boyut, nil); n > 0 {
			m = mesh.Kur(u, 0)
			aciklamalar = append(aciklamalar, a)
			degisti = true
		} else {
			aciklamalar = append(aciklamalar, "Takviye gerektiren keskin iç köşe yok.")
		}
	}
	hedefMd := md
	if degisti {
		hedefMd = s.ekle(yeniAd(md.ad, "saglam"), md.bicim, m)
	}

	hedefMd.mu.Lock()
	defer hedefMd.mu.Unlock()
	k, err := hedefMd.kalinlikHazirla(ctx)
	if err != nil {
		hataYaz(w, http.StatusInternalServerError, err.Error())
		return
	}
	var en, tum []analiz.YonAday
	if ist.Yon {
		en, tum = analiz.YonOner(hedefMd.m, k.Degerler, analiz.YonGirdi{
			Esik: ist.Esik, KoseAci: ist.KoseAci, Parca: ist.Parca,
			Yukler: yukleriEsle(hedefMd.m, ist.Yukler), BVH: hedefMd.bvh,
		}, 3)
		if len(en) > 0 {
			ist.BaskiYonu = en[0].Yon
			aciklamalar = append(aciklamalar, fmt.Sprintf("Baskı yönü %d aday arasından seçildi (skor %.2f).", len(tum), en[0].Skor))
		}
	}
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
		"model":       oz,
		"degisti":     degisti,
		"baskiYonu":   ist.BaskiYonu,
		"yonlar":      en,
		"malzeme":     onerilen,
		"once":        once,
		"sonra":       sonra,
		"aciklamalar": aciklamalar,
		"sureMs":      time.Since(bas).Milliseconds(),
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
