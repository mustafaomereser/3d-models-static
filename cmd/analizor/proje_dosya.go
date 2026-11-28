package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"fdm-analizor/internal/mesh"
	"fdm-analizor/internal/stl"
)

// Proje dosyası (.fdmproje): uygulamanın kendi oturum dosyası. Düzenlenmiş geometri (kaburga,
// kalınlaştırma, silme, çoğaltma dahil), kaburgaların hangi gövdeye ait olduğu, dilimleyici
// ayarları ve arayüz oturumu (plakalar, yön/konum, roller, işaretler) tek ZIP içinde saklanır.
//
//	proje.json      – sürüm, ad, tarih
//	model.stl       – üçgen çorbası (ikili STL, model koordinatı)
//	ipucu.bin       – her üçgen için bağlı olduğu gövdenin üçgeni (int32 LE, -1 = yok)
//	oturum.json     – arayüz oturumu (istemci yazar, sunucu olduğu gibi saklar)
//	ayarlar.json    – düz dilimleyici ayarları; proje_ayar.json – türleri korunmuş proje ayarı

const projeSurum = 1

type projeMeta struct {
	Surum  int    `json:"surum"`
	Ad     string `json:"ad"`
	Tarih  string `json:"tarih"`
	Kaynak string `json:"kaynak"`
}

// projeKaydet, açık modeli ve istemcinin gönderdiği oturumu .fdmproje olarak indirir.
func (s *sunucu) projeKaydet(w http.ResponseWriter, r *http.Request) {
	md := s.bul(w, r)
	if md == nil {
		return
	}
	oturum, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil || !json.Valid(oturum) {
		hataYaz(w, http.StatusBadRequest, "oturum okunamadı")
		return
	}
	md.mu.Lock()
	corba := md.m.Corba(nil)
	ipucu := ekIpuclari(md.m)
	md.mu.Unlock()

	ad := strings.TrimSuffix(md.ad, ".stl")
	ad = strings.TrimSuffix(strings.TrimSuffix(ad, ".3mf"), ".fdmproje")
	dosyaAd := ad + ".fdmproje"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", asciiAd(dosyaAd), url.PathEscape(dosyaAd)))
	zw := zip.NewWriter(w)
	yaz := func(ad string, b []byte) error {
		f, err := zw.Create(ad)
		if err == nil {
			_, err = f.Write(b)
		}
		return err
	}
	meta, _ := json.MarshalIndent(projeMeta{projeSurum, ad, time.Now().Format(time.RFC3339), md.kaynak}, "", "  ")
	yaz("proje.json", meta)
	yaz("oturum.json", oturum)
	var stlB bytes.Buffer
	stl.IkiliYaz(&stlB, corba, "fdm-analizor proje")
	yaz("model.stl", stlB.Bytes())
	ib := make([]byte, 4*len(ipucu))
	for i, v := range ipucu {
		binary.LittleEndian.PutUint32(ib[4*i:], uint32(v))
	}
	yaz("ipucu.bin", ib)
	if md.ayarlar != nil {
		b, _ := json.Marshal(md.ayarlar)
		yaz("ayarlar.json", b)
	}
	if md.proje != nil {
		b, _ := json.Marshal(md.proje)
		yaz("proje_ayar.json", b)
	}
	if err := zw.Close(); err != nil {
		hataYazGunluk("proje yazılamadı", err)
	}
}

func hataYazGunluk(m string, err error) { fmt.Println(m+":", err) }

// projeDosyasiMi, verinin .fdmproje ZIP'i olup olmadığını söyler.
func projeDosyasiMi(veri []byte) bool {
	if len(veri) < 4 || !bytes.HasPrefix(veri, []byte("PK")) {
		return false
	}
	zr, err := zip.NewReader(bytes.NewReader(veri), int64(len(veri)))
	if err != nil {
		return false
	}
	for _, f := range zr.File {
		if f.Name == "proje.json" {
			return true
		}
	}
	return false
}

// projeAc, .fdmproje içeriğinden modeli kurar; oturum JSON'u istemciye aynen döner.
func projeAc(veri []byte) (m *mesh.Mesh, ayarlar map[string]string, proje map[string]any, oturum json.RawMessage, ad string, err error) {
	zr, err := zip.NewReader(bytes.NewReader(veri), int64(len(veri)))
	if err != nil {
		return
	}
	dosya := map[string][]byte{}
	for _, f := range zr.File {
		rc, e := f.Open()
		if e != nil {
			continue
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		dosya[f.Name] = b
	}
	var meta projeMeta
	json.Unmarshal(dosya["proje.json"], &meta)
	if meta.Surum > projeSurum {
		err = fmt.Errorf("proje dosyası daha yeni bir sürümle kaydedilmiş (%d)", meta.Surum)
		return
	}
	u, _, e := stl.Coz(dosya["model.stl"])
	if e != nil {
		err = fmt.Errorf("proje modeli okunamadı: %v", e)
		return
	}
	var ipucu []int32
	if b := dosya["ipucu.bin"]; len(b) == 4*len(u) {
		ipucu = make([]int32, len(u))
		for i := range ipucu {
			ipucu[i] = int32(binary.LittleEndian.Uint32(b[4*i:]))
		}
	}
	m = mesh.KurEk(u, 0, ipucu)
	if b := dosya["ayarlar.json"]; b != nil {
		json.Unmarshal(b, &ayarlar)
	}
	if b := dosya["proje_ayar.json"]; b != nil {
		json.Unmarshal(b, &proje)
	}
	oturum = dosya["oturum.json"]
	ad = meta.Ad
	return
}
