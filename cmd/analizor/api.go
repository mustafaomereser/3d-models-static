package main

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fdm-analizor/internal/analiz"
	"fdm-analizor/internal/mesh"
	"fdm-analizor/internal/stl"
	"fdm-analizor/web"
)

const (
	maksYukleme  = 1 << 30 // 1 GB
	maksModel    = 8       // bellekte tutulan en fazla model (düzenleme geçmişi dahil)
	maksKoseKen  = 300000  // yanıtta gönderilecek en fazla köşe kenarı
	maksBolgeSay = 200     // listede gösterilecek en fazla bölge
)

// model, yüklenmiş bir STL ve onun analiz önbelleği.
type model struct {
	id       string
	ad       string
	bicim    stl.Bicim
	m        *mesh.Mesh
	yuklendi time.Time

	mu       sync.Mutex // analizleri sıraya sokar
	bvh      *mesh.BVH
	bvhSure  time.Duration
	kalinlik *analiz.KalinlikSonuc
	ayarlar  map[string]string // dilimleyici ayarları (3MF proje / G-code), yoksa nil
	kaynak   string            // "model" | "gcode"
	proje    map[string]any    // 3MF project_settings.config (türleri korunmuş), yoksa nil
	agac     *agac             // dosyadaki nesne hiyerarşisi (3MF), yoksa nil

	// Bölge önbelleği: sağ tık menüsü tıklanan noktanın bölgesini anında bulsun
	inceEsik     float64
	inceBolgeOnb []analiz.Bolge
	koseAci      float64
	koseBolgeOnb []analiz.KoseBolge
}

// sunucu, yüklenmiş modelleri bellekte tutar.
type sunucu struct {
	mu       sync.Mutex
	modeller map[string]*model
	sira     []string // eklenme sırası (en eskiyi atmak için)

	malzemeYolu string     // düzenlenebilir malzeme JSON dosyası
	malzemeMu   sync.Mutex // dosya okuma/yazma
}

func yeniSunucu(malzemeYolu string) *sunucu {
	return &sunucu{modeller: map[string]*model{}, malzemeYolu: malzemeYolu}
}

func (s *sunucu) yonlendirici() http.Handler {
	mux := http.NewServeMux()
	statik, _ := fs.Sub(web.Dosyalar, ".")
	// Arayüz exe içine gömülü: her açılışta yeniden doğrulansın ki güncelleme sonrası eski JS/CSS kalmasın
	dosya := http.FileServerFS(statik)
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		dosya.ServeHTTP(w, r)
	}))
	mux.HandleFunc("POST /api/model", s.yukle)
	mux.HandleFunc("GET /api/model/{id}", func(w http.ResponseWriter, r *http.Request) {
		if md := s.bul(w, r); md != nil {
			jsonYaz(w, http.StatusOK, ozet(md))
		}
	})
	mux.HandleFunc("GET /api/model/{id}/geometri", s.geometri)
	mux.HandleFunc("GET /api/model/{id}/kalinlik", s.kalinlikAkis)
	mux.HandleFunc("GET /api/model/{id}/kalinlik/veri", s.kalinlikVeri)
	mux.HandleFunc("GET /api/model/{id}/kalinlik/bolgeler", s.inceBolgeler)
	mux.HandleFunc("GET /api/model/{id}/koseler", s.koseler)
	mux.HandleFunc("GET /api/model/{id}/bolge-bul", s.bolgeBul)
	mux.HandleFunc("POST /api/model/{id}/yon-oneri", s.yonOneri)
	mux.HandleFunc("POST /api/model/{id}/yuk-analiz", s.yukAnaliz)
	mux.HandleFunc("POST /api/model/{id}/duzenle", s.duzenle)
	mux.HandleFunc("POST /api/model/{id}/otomatik", s.otomatik)
	mux.HandleFunc("POST /api/model/{id}/nesne", s.nesne)
	mux.HandleFunc("POST /api/model/{id}/nesne-ekle", s.nesneEkle)
	mux.HandleFunc("POST /api/model/{id}/rapor", s.raporUret)
	mux.HandleFunc("GET /api/model/{id}/stl", s.stlIndir)
	mux.HandleFunc("POST /api/model/{id}/stl", s.stlYerlesimli)
	mux.HandleFunc("GET /api/model/{id}/profil", s.profil)
	mux.HandleFunc("POST /api/model/{id}/3mf", s.projeIndir)
	mux.HandleFunc("POST /api/model/{id}/proje-kaydet", s.projeKaydet)
	mux.HandleFunc("POST /api/model/{id}/zayif", s.zayifBul)
	mux.HandleFunc("POST /api/model/{id}/dusme-sim", s.dusmeSim)
	mux.HandleFunc("POST /api/model/{id}/dusme", s.dusme)
	mux.HandleFunc("GET /api/malzemeler", s.malzemeAl)
	mux.HandleFunc("PUT /api/malzemeler", s.malzemeKaydet)
	return mux
}

// --- yardımcılar ---

func jsonYaz(w http.ResponseWriter, kod int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(kod)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("json yazılamadı: %v", err)
	}
}

func hataYaz(w http.ResponseWriter, kod int, mesaj string) {
	jsonYaz(w, kod, map[string]string{"hata": mesaj})
}

func yeniID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *sunucu) bul(w http.ResponseWriter, r *http.Request) *model {
	s.mu.Lock()
	md := s.modeller[r.PathValue("id")]
	s.mu.Unlock()
	if md == nil {
		hataYaz(w, http.StatusNotFound, "model bulunamadı (sunucu yeniden başlatılmış olabilir, dosyayı tekrar yükleyin)")
	}
	return md
}

func sayiParam(r *http.Request, ad string, varsayilan float64) float64 {
	if v, err := strconv.ParseFloat(r.URL.Query().Get(ad), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v
	}
	return varsayilan
}

// --- uç noktalar ---

// yukle, gövdedeki ham STL verisini okur, mesh'i kurar ve özet döndürür.
func (s *sunucu) yukle(w http.ResponseWriter, r *http.Request) {
	bas := time.Now()
	veri, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maksYukleme))
	if err != nil {
		hataYaz(w, http.StatusRequestEntityTooLarge, "dosya okunamadı: "+err.Error())
		return
	}
	ad := r.URL.Query().Get("ad")
	// Uygulamanın kendi proje dosyası: düzenlenmiş geometri + oturum
	if projeDosyasiMi(veri) {
		m, ayarlar, proje, oturum, pad, err := projeAc(veri)
		if err != nil {
			hataYaz(w, http.StatusBadRequest, err.Error())
			return
		}
		if pad == "" {
			pad = strings.TrimSuffix(ad, ".fdmproje")
		}
		md := s.ekle(pad+".fdmproje", stl.Ikili, m)
		md.ayarlar, md.proje, md.kaynak = ayarlar, proje, "model"
		log.Printf("proje açıldı: %q %d üçgen, %d gövde, %v", md.ad, m.Topo.UcgenSayisi, len(m.Parcalar), time.Since(bas))
		oz := ozet(md)
		oz["oturum"] = oturum
		oz["sureMs"] = time.Since(bas).Milliseconds()
		jsonYaz(w, http.StatusOK, oz)
		return
	}
	var (
		ucgenler []stl.Ucgen
		bicim    stl.Bicim
		ayarlar  map[string]string
		yapi     *stl.Yapi
		proje    map[string]any
		kaynak   = "model"
	)
	if gcodeMu(ad, veri) {
		// G-code: basılan hacim yeniden kurulur, dilimleyici ayarları okunur
		cz := sayiParam(r, "cozunurluk", 0.1)
		ucgenler, ayarlar, err = gcodeHacim(veri, cz)
		if err != nil {
			hataYaz(w, http.StatusBadRequest, err.Error())
			return
		}
		bicim, kaynak = stl.Ikili, "gcode"
	} else {
		ucgenler, bicim, yapi, err = stl.CozYapi(veri)
		if err != nil {
			hataYaz(w, http.StatusBadRequest, err.Error())
			return
		}
		if bicim == stl.TMF {
			ayarlar = stl.TMFAyarlar(veri)
			if proje = stl.TMFProjeAyar(veri); proje != nil {
				s.sablonKaydet(proje)
			}
		}
	}
	veri = nil
	cozSure := time.Since(bas)
	m := mesh.Kur(ucgenler, 0)
	ag := agacKur(ucgenler, m, yapi)
	ucgenler = nil
	if len(m.Ucgenler) == 0 {
		hataYaz(w, http.StatusBadRequest, "geçerli üçgen kalmadı")
		return
	}
	md := s.ekle(ad, bicim, m)
	md.ayarlar, md.kaynak, md.agac, md.proje = ayarlar, kaynak, ag, proje

	log.Printf("yüklendi: %q (%s) %d üçgen, %d tepe, kapalı=%v, çözme %v, toplam %v",
		md.ad, bicim, m.Topo.UcgenSayisi, m.Topo.TepeSayisi, m.Topo.Kapali, cozSure, time.Since(bas))
	oz := ozet(md)
	oz["sureMs"] = time.Since(bas).Milliseconds()
	jsonYaz(w, http.StatusOK, oz)
}

// geometri, indeksli mesh'i ikili olarak gönderir:
// uint32 tepeSayisi, uint32 ucgenSayisi, float32[3*tepe] konumlar, uint32[3*ucgen] indeksler.
func (s *sunucu) geometri(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	m := md.m
	nv, nt := len(m.Tepeler), len(m.Ucgenler)
	buf := make([]byte, 8+nv*12+nt*12)
	binary.LittleEndian.PutUint32(buf[0:], uint32(nv))
	binary.LittleEndian.PutUint32(buf[4:], uint32(nt))
	o := 8
	for _, p := range m.Tepeler {
		for k := 0; k < 3; k++ {
			binary.LittleEndian.PutUint32(buf[o:], math.Float32bits(float32(p[k])))
			o += 4
		}
	}
	for _, u := range m.Ucgenler {
		for k := 0; k < 3; k++ {
			binary.LittleEndian.PutUint32(buf[o:], uint32(u[k]))
			o += 4
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(buf)))
	_, _ = w.Write(buf)
}

// kalinlikAkis, kalınlık analizini çalıştırır ve ilerlemeyi Server-Sent Events
// ile bildirir. Sonuç önbelleğe alınır; ikinci çağrı anında "bitti" döner.
func (s *sunucu) kalinlikAkis(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		hataYaz(w, http.StatusInternalServerError, "akış desteklenmiyor")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	olay := func(ad string, v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ad, b)
		fl.Flush()
	}

	md.mu.Lock()
	defer md.mu.Unlock()

	// Kalınlık önceki sürümden taşındıysa BVH de beklenmez (gerektiğinde kurulur)
	if md.kalinlik == nil && md.bvh == nil {
		olay("ilerleme", map[string]any{"asama": "BVH kuruluyor", "oran": 0})
		bas := time.Now()
		md.bvh = mesh.BVHKur(md.m)
		md.bvhSure = time.Since(bas)
	}
	if md.kalinlik == nil {
		var sayac atomic.Int64
		toplam := float64(len(md.m.Ucgenler))
		bitti := make(chan struct{})
		var sonuc *analiz.KalinlikSonuc
		var hata error
		go func() {
			sonuc, hata = analiz.Kalinlik(r.Context(), md.m, md.bvh, &sayac)
			close(bitti)
		}()
		tik := time.NewTicker(100 * time.Millisecond)
	dongu:
		for {
			select {
			case <-bitti:
				break dongu
			case <-tik.C:
				olay("ilerleme", map[string]any{"asama": "Işın izleniyor", "oran": float64(sayac.Load()) / toplam})
			}
		}
		tik.Stop()
		if hata != nil {
			if !errors.Is(hata, r.Context().Err()) {
				olay("hata", map[string]string{"mesaj": hata.Error()})
			}
			return
		}
		md.kalinlik = sonuc
		log.Printf("kalınlık: %d üçgen, BVH %v, ışın %v", len(md.m.Ucgenler), md.bvhSure, sonuc.Sure)
	}
	k := md.kalinlik
	olay("bitti", map[string]any{
		"bvhMs":      md.bvhSure.Milliseconds(),
		"isinMs":     k.Sure.Milliseconds(),
		"minMM":      k.MinMM,
		"ortalamaMM": k.OrtalamaMM,
		"olcmeyen":   k.Olcmeyen,
	})
}

// kalinlikVeri, üçgen başına kalınlığı float32 dizisi olarak gönderir.
func (s *sunucu) kalinlikVeri(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	md.mu.Lock()
	k := md.kalinlik
	md.mu.Unlock()
	if k == nil {
		hataYaz(w, http.StatusConflict, "önce kalınlık analizini çalıştırın")
		return
	}
	buf := make([]byte, 4*len(k.Degerler))
	for i, v := range k.Degerler {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(buf)
}

// inceBolgeler, eşik altında kalan bağlı bölgeleri listeler.
func (s *sunucu) inceBolgeler(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	md.mu.Lock()
	k := md.kalinlik
	md.mu.Unlock()
	if k == nil {
		hataYaz(w, http.StatusConflict, "önce kalınlık analizini çalıştırın")
		return
	}
	esik := sayiParam(r, "esik", 1.6)
	b := md.inceBolgeleri(esik)
	var toplamAlan float64
	for _, x := range b {
		toplamAlan += x.AlanMM2
	}
	toplam := len(b)
	if len(b) > maksBolgeSay {
		b = b[:maksBolgeSay]
	}
	jsonYaz(w, http.StatusOK, map[string]any{
		"esik":       esik,
		"toplam":     toplam,
		"toplamAlan": toplamAlan,
		"bolgeler":   b,
	})
}

// koseler, keskin iç köşe kenarlarını ve bölgelerini döndürür.
func (s *sunucu) koseler(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	aci := sayiParam(r, "aci", 150)
	bas := time.Now()
	md.mu.Lock()
	bvh := md.bvhHazirla()
	md.mu.Unlock()
	k := analiz.KeskinIcKoseler(md.m, aci, bvh)
	bolgeler := analiz.KoseBolgeleri(md.m, k)
	md.mu.Lock()
	md.koseAci, md.koseBolgeOnb = aci, bolgeler
	md.mu.Unlock()
	toplamBolge := len(bolgeler)
	if len(bolgeler) > maksBolgeSay {
		bolgeler = bolgeler[:maksBolgeSay]
	}
	kesildi := false
	if len(k) > maksKoseKen {
		k, kesildi = k[:maksKoseKen], true
	}
	kenarlar := make([]int32, 0, 2*len(k))
	acilar := make([]float32, 0, len(k))
	var uzunluk float64
	for _, kk := range k {
		e := md.m.Kenarlar[kk.Kenar]
		kenarlar = append(kenarlar, e.A, e.B)
		acilar = append(acilar, float32(kk.Aci))
		uzunluk += md.m.Tepeler[e.B].Sub(md.m.Tepeler[e.A]).Len()
	}
	jsonYaz(w, http.StatusOK, map[string]any{
		"aci":         aci,
		"kenarlar":    kenarlar,
		"acilar":      acilar,
		"uzunlukMM":   uzunluk,
		"kesildi":     kesildi,
		"toplamBolge": toplamBolge,
		"bolgeler":    bolgeler,
		"sureMs":      time.Since(bas).Milliseconds(),
	})
}
