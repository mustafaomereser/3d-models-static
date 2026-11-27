package analiz

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
)

// Malzeme, FDM baskı malzemesinin mekanik özellikleri.
type Malzeme struct {
	Ad       string  `json:"ad"`
	CekmeXY  float64 `json:"cekmeXY_MPa"`    // katman düzleminde çekme dayanımı
	CekmeZ   float64 `json:"cekmeZ_MPa"`     // katmanlar arası çekme dayanımı
	E        float64 `json:"elastisite_MPa"` // elastisite modülü
	UzamaXY  float64 `json:"uzamaXY_yuzde"`  // kopma uzaması (%)
	UzamaZ   float64 `json:"uzamaZ_yuzde"`
	IsiC     float64 `json:"isiDayanimi_C"` // yaklaşık ısıl şekil değiştirme sıcaklığı
	Yogunluk float64 `json:"yogunluk_gcm3"`
	Zorluk   int     `json:"baskiZorlugu"` // 1 kolay – 5 zor (kabin, kurutma, özel nozul)
	Not      string  `json:"not"`
}

// MalzemeTablosu, JSON dosyasının kök yapısı.
type MalzemeTablosu struct {
	Aciklama   string    `json:"aciklama"`
	Malzemeler []Malzeme `json:"malzemeler"`
}

//go:embed malzemeler.json
var varsayilanMalzemeler []byte

// VarsayilanMalzemeler, gömülü varsayılan tabloyu döndürür.
func VarsayilanMalzemeler() []byte { return varsayilanMalzemeler }

// MalzemeOku, dosyadan tabloyu okur; dosya yoksa varsayılanı oraya yazar.
func MalzemeOku(yol string) (*MalzemeTablosu, error) {
	veri, err := os.ReadFile(yol)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(yol, varsayilanMalzemeler, 0o644); err != nil {
			return nil, err
		}
		veri = varsayilanMalzemeler
	} else if err != nil {
		return nil, err
	}
	return MalzemeCoz(veri)
}

// MalzemeCoz, JSON veriyi çözüp doğrular.
func MalzemeCoz(veri []byte) (*MalzemeTablosu, error) {
	var t MalzemeTablosu
	if err := json.Unmarshal(veri, &t); err != nil {
		return nil, fmt.Errorf("malzeme JSON hatalı: %w", err)
	}
	if len(t.Malzemeler) == 0 {
		return nil, errors.New("malzeme listesi boş")
	}
	for _, m := range t.Malzemeler {
		if strings.TrimSpace(m.Ad) == "" || m.CekmeXY <= 0 || m.CekmeZ <= 0 || m.E <= 0 {
			return nil, fmt.Errorf("%q: ad, çekme dayanımları ve elastisite pozitif olmalı", m.Ad)
		}
	}
	return &t, nil
}

// MalzemeYaz, tabloyu doğrulayıp dosyaya yazar.
func MalzemeYaz(yol string, t *MalzemeTablosu) error {
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if _, err := MalzemeCoz(b); err != nil {
		return err
	}
	return os.WriteFile(yol, b, 0o644)
}

// Bul, ada göre malzeme (büyük/küçük harf duyarsız).
func (t *MalzemeTablosu) Bul(ad string) (Malzeme, bool) {
	for _, m := range t.Malzemeler {
		if strings.EqualFold(m.Ad, ad) {
			return m, true
		}
	}
	return Malzeme{}, false
}

// EtkinDayanim, gerilme yönü ile katman düzlemi arasındaki açıya (sinFi = |s·u|)
// göre Tsai–Hill tipi yaklaşık dayanım. sinFi=0 → XY dayanımı, 1 → Z dayanımı.
// Katmanlar arası kayma dayanımı ≈ Z dayanımı kabul edilir.
func (m Malzeme) EtkinDayanim(sinFi float64) float64 {
	s := math.Min(1, math.Abs(sinFi))
	c2 := 1 - s*s
	s2 := s * s
	X, Z := m.CekmeXY, m.CekmeZ
	ters := c2*c2/(X*X) + s2*s2/(Z*Z) + c2*s2*(1/(Z*Z)-1/(X*X))
	return 1 / math.Sqrt(ters)
}

// EtkinUzama, açıya göre doğrusal ara değerlenmiş kopma uzaması (%).
func (m Malzeme) EtkinUzama(sinFi float64) float64 {
	s2 := sinFi * sinFi
	return m.UzamaXY*(1-s2) + m.UzamaZ*s2
}
