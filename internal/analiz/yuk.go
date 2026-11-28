package analiz

import (
	"math"

	"fdm-analizor/internal/mesh"
)

// Yuk, kullanıcının modelde tanımladığı tek bir kuvvet.
// Uc: kuvvetin uygulandığı nokta (ör. klips ucu). Kok verilirse uç ile kök
// arası konsol kiriş kabul edilir ve kesit mesh'ten ölçülür.
type Yuk struct {
	Ad      string     `json:"ad"`
	Uc      mesh.Vec3  `json:"uc"`
	UcUcgen int32      `json:"ucUcgen"`
	Kok     *mesh.Vec3 `json:"kok,omitempty"`
	Yon     mesh.Vec3  `json:"yon"`    // kuvvet yönü (model koordinatı)
	Kuvvet  float64    `json:"kuvvet"` // N
	Kirik   bool       `json:"kirik"`  // kullanıcının gerçekte kırıldığını bildiği nokta (yön önerisinde baskın ağırlık)
	// Baski, yükün bulunduğu parçanın kendi baskı yönü (parçalar ayrı yönlerde basılabilir); yoksa genel yön
	Baski *mesh.Vec3 `json:"baskiYonu,omitempty"`
}

// KirisSonuc, konsol kiriş yaklaşımıyla hesaplanan değerler.
type KirisSonuc struct {
	UzunlukMM     float64     `json:"uzunlukMM"`
	KalinlikMM    float64     `json:"kalinlikMM"` // yük yönünde kesit boyu
	GenislikMM    float64     `json:"genislikMM"` // yüke dik kesit boyu
	AlanMM2       float64     `json:"alanMM2"`
	AtaletMM4     float64     `json:"ataletMM4"`
	EgilmeKuvvet  float64     `json:"egilmeKuvvetN"`  // eksene dik bileşen
	EksenelKuvvet float64     `json:"eksenelKuvvetN"` // eksen boyunca bileşen (+ çekme)
	MomentNmm     float64     `json:"momentNmm"`
	EgilmeMPa     float64     `json:"egilmeMPa"`
	EksenelMPa    float64     `json:"eksenelMPa"`
	ToplamMPa     float64     `json:"toplamMPa"`
	SehimMM       float64     `json:"sehimMM"`
	IzinSehimMM   float64     `json:"izinSehimMM"` // klips için izin verilen yaklaşık sehim
	Kesit         []mesh.Vec3 `json:"kesit"`       // görselleştirme için kesit sınırı
	KesitMerkez   mesh.Vec3   `json:"kesitMerkez"`
}

// YukSonuc, tek yükün anizotropi ve dayanım değerlendirmesi.
type YukSonuc struct {
	Ad             string      `json:"ad"`
	GerilmeYonu    mesh.Vec3   `json:"gerilmeYonu"`
	KatmanAcisi    float64     `json:"katmanAcisi"` // gerilme yönü ile katman düzlemi arası açı (°)
	KatmanPayi     float64     `json:"katmanPayi"`  // sin²φ: gerilmenin katmanlar arasına düşen payı
	EtkinDayanim   float64     `json:"etkinDayanimMPa"`
	Risk           float64     `json:"risk"` // katman ayrılma riski 0–100
	RiskSeviye     string      `json:"riskSeviye"`
	Guvenlik       float64     `json:"guvenlik"` // güvenlik katsayısı (kiriş varsa)
	GuvenlikSeviye string      `json:"guvenlikSeviye"`
	Kiris          *KirisSonuc `json:"kiris,omitempty"`
	Uyarilar       []string    `json:"uyarilar"`
}

// YukAnaliz, her yük için katman anizotropisi ve (kök verildiyse) konsol kiriş
// gerilmesini hesaplar. baski: katman normali (baskı yönü, birim).
func YukAnaliz(m *mesh.Mesh, yukler []Yuk, baski mesh.Vec3, mz Malzeme) []YukSonuc {
	baski = baski.Norm()
	sonuc := make([]YukSonuc, 0, len(yukler))
	genel := baski
	for _, y := range yukler {
		baski := genel
		if y.Baski != nil && y.Baski.Len() > 1e-9 {
			baski = y.Baski.Norm()
		}
		r := YukSonuc{Ad: y.Ad, Uyarilar: []string{}}
		f := y.Yon.Norm()
		s := f // gerilme yönü
		if y.Kok != nil {
			sf := math.Abs(y.Uc.Sub(*y.Kok).Norm().Dot(baski))
			if k, uy := KirisHesapla(m, y, mz, sf); k != nil {
				r.Kiris = k
				s = y.Uc.Sub(*y.Kok).Norm() // eğilme gerilmesi kiriş ekseni boyuncadır
				r.Uyarilar = append(r.Uyarilar, uy...)
			} else {
				r.Uyarilar = append(r.Uyarilar, uy...)
			}
		}
		r.GerilmeYonu = s
		sinFi := math.Abs(s.Dot(baski))
		r.KatmanAcisi = math.Asin(math.Min(1, sinFi)) * 180 / math.Pi
		r.KatmanPayi = sinFi * sinFi
		r.EtkinDayanim = mz.EtkinDayanim(sinFi)

		if r.Kiris != nil && r.Kiris.ToplamMPa > 0 {
			sig := r.Kiris.ToplamMPa
			r.Guvenlik = r.EtkinDayanim / sig
			// Katmanlar arasına dik düşen normal gerilmenin Z dayanımına oranı
			r.Risk = math.Min(100, 100*sig*r.KatmanPayi/mz.CekmeZ)
			switch {
			case r.Guvenlik < 1:
				r.GuvenlikSeviye = "kırılır"
			case r.Guvenlik < 2:
				r.GuvenlikSeviye = "riskli"
			default:
				r.GuvenlikSeviye = "güvenli"
			}
			if r.Kiris.IzinSehimMM > 0 && r.Kiris.SehimMM > r.Kiris.IzinSehimMM {
				r.Uyarilar = append(r.Uyarilar, "Sehim, malzemenin izin verdiği klips sehimini aşıyor: tekrarlı takıp çıkarmada çatlar.")
			}
		} else {
			// Kiriş yoksa yalnız geometrik pay: kuvvetin katmanları ayırmaya çalışan oranı
			r.Risk = 100 * r.KatmanPayi
			if y.Kok == nil {
				r.Uyarilar = append(r.Uyarilar, "Kök noktası seçilmedi: yalnız yön temelli risk hesaplandı. Gerilme ve güvenlik katsayısı için klipsin kökünü seçin.")
			}
		}
		switch {
		case r.Risk < 30:
			r.RiskSeviye = "düşük"
		case r.Risk < 70:
			r.RiskSeviye = "orta"
		default:
			r.RiskSeviye = "yüksek"
		}
		if r.KatmanPayi > 0.5 {
			r.Uyarilar = append(r.Uyarilar, "Gerilme katmanları ayıracak yönde. Parçayı, bu eleman katman düzlemine paralel olacak şekilde yatırmayı deneyin.")
		}
		for i := range r.Uyarilar {
			r.Uyarilar[i] = Virgul(r.Uyarilar[i])
		}
		sonuc = append(sonuc, r)
	}
	return sonuc
}

// KirisHesapla, uç ve kök noktaları arasındaki çıkıntıyı konsol kiriş kabul eder.
// Kesit, kökten uca doğru %3 içeride, kiriş eksenine dik düzlemle mesh
// dilimlenerek ölçülür (yalnız uç noktasının ait olduğu parça).
func KirisHesapla(m *mesh.Mesh, y Yuk, mz Malzeme, sinFi float64) (*KirisSonuc, []string) {
	var uyari []string
	eksen := y.Uc.Sub(*y.Kok)
	L := eksen.Len()
	if L < 0.5 {
		return nil, []string{"Uç ile kök çok yakın (< 0.5 mm); kiriş hesabı yapılamadı."}
	}
	a := eksen.Scale(1 / L)
	off := 0.03 * L
	kesitNokta := y.Kok.Add(a.Scale(off))
	Lef := L - off

	parca := -1
	if y.UcUcgen >= 0 && int(y.UcUcgen) < len(m.Ucgenler) {
		parca = m.ParcaBul(y.UcUcgen)
	}
	var filtre func(int) bool
	if parca >= 0 {
		p := m.Parcalar[parca]
		filtre = func(t int) bool { return int32(t) >= p.Bas && int32(t) < p.Son }
	}
	donguler := m.Kes(kesitNokta, a, filtre)

	// Eksen noktasını içeren dış döngüyü (ve içindeki delikleri) seç
	var disler, delikler []mesh.Dongu
	for _, d := range donguler {
		if !d.Kapali {
			continue
		}
		if mesh.DonguAlani(d, a) > 0 {
			disler = append(disler, d)
		} else {
			delikler = append(delikler, d)
		}
	}
	if len(disler) == 0 {
		return nil, []string{"Kök kesitinde kapalı kesit bulunamadı (mesh açık olabilir veya kök noktası parçanın dışında)."}
	}
	sec, enIyi := -1, math.Inf(1)
	for i, d := range disler {
		if mesh.NoktaDonguIcinde(kesitNokta, d, a) {
			sec = i
			break
		}
		if md := mesh.DonguMesafe(kesitNokta, d); md < enIyi {
			sec, enIyi = i, md
		}
	}
	secilen := []mesh.Dongu{disler[sec]}
	for _, h := range delikler {
		if len(h.Noktalar) > 0 && mesh.NoktaDonguIcinde(h.Noktalar[0], disler[sec], a) {
			secilen = append(secilen, h)
		}
	}
	ko := mesh.KesitHesapla(secilen, a)
	if ko.Alan <= 0 {
		return nil, []string{"Kesit alanı hesaplanamadı."}
	}

	f := y.Yon.Norm()
	Fax := y.Kuvvet * f.Dot(a)
	fDik := f.Sub(a.Scale(f.Dot(a)))
	Fb := y.Kuvvet * fDik.Len()
	k := &KirisSonuc{
		UzunlukMM:     Lef,
		AlanMM2:       ko.Alan,
		EgilmeKuvvet:  Fb,
		EksenelKuvvet: Fax,
		Kesit:         disler[sec].Noktalar,
		KesitMerkez:   ko.Merkez,
	}
	if Fb > 1e-9 {
		I, c, h, b := ko.Atalet(fDik.Norm())
		k.AtaletMM4, k.KalinlikMM, k.GenislikMM = I, h, b
		k.MomentNmm = Fb * Lef
		if I > 0 {
			k.EgilmeMPa = k.MomentNmm * c / I
			k.SehimMM = Fb * Lef * Lef * Lef / (3 * mz.E * I)
		}
	} else {
		e1, _ := mesh.DuzlemTabani(a)
		_, _, h, b := ko.Atalet(e1)
		k.KalinlikMM, k.GenislikMM = h, b
	}
	k.EksenelMPa = Fax / ko.Alan
	k.ToplamMPa = k.EgilmeMPa + math.Abs(k.EksenelMPa)
	// Klips (dikdörtgen konsol) izin verilen sehim: δ = (2/3)·ε·L²/h,
	// ε = katman açısına göre kopma uzamasının yarısı (tekrarlı kullanım payı)
	eps := mz.EtkinUzama(sinFi) / 100 * 0.5
	if k.KalinlikMM > 0 {
		k.IzinSehimMM = (2.0 / 3.0) * eps * Lef * Lef / k.KalinlikMM
	}
	if Lef < 3*k.KalinlikMM {
		uyari = append(uyari, "Uzunluk/kalınlık oranı düşük (< 3): kiriş yaklaşımı kaba kalır, kayma etkisi baskın olabilir.")
	}
	return k, uyari
}

// EnYakinUcgen, p noktasına ağırlık merkezi en yakın üçgeni bulur.
// Düzenleme sonrası üçgen indeksleri değiştiği için yükler noktayla eşlenir.
func EnYakinUcgen(m *mesh.Mesh, p mesh.Vec3) int32 {
	en, enD := int32(-1), math.Inf(1)
	for t := range m.Ucgenler {
		if d := m.Merkez(t).Sub(p); d.Dot(d) < enD {
			en, enD = int32(t), d.Dot(d)
		}
	}
	return en
}
