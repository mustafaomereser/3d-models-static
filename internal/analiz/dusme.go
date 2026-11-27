package analiz

import (
	"math"

	"fdm-analizor/internal/mesh"
)

// Düşme testi: enerji yöntemi ile yaklaşık darbe analizi.
//
// Kabul: parça H yüksekliğinden sert zemine düşer ve ilk çarpan kritik çıkıntı
// (kızak, klips, işaretlenen kırılma noktası) tüm kütlenin kinetik enerjisini
// elastik eğilme/eksenel şekil değiştirme ile karşılar. Zemin ve gövde rijit,
// sönüm yok kabul edildiği için sonuç güvenli taraftadır (gerçek kuvvet biraz daha düşük olur).
//
//   E = m·g·H,  k = 1 / (sin²θ/k_eğilme + cos²θ/k_eksenel),  F = √(2·E·k)
//   σ = F·sinθ·L·c/I + F·cosθ/A,   SF = S_etkin/σ,   H_maks = H·SF²
//
// (k_eğilme = 3EI/L³ konsol uç rijitliği, k_eksenel = EA/L, θ: darbe yönü ile kiriş ekseni arası açı.)

// KutleTahmini, basılan parçanın kütlesi (g).
type KutleTahmini struct {
	BaskiG   float64 `json:"baskiG"`
	EkG      float64 `json:"ekG"`
	ToplamG  float64 `json:"toplamG"`
	KabukMM  float64 `json:"kabukMM"` // duvar kalınlığı varsayımı
	DolguOr  float64 `json:"dolguOran"`
	HacimCM3 float64 `json:"hacimCM3"`
}

// BaskiKutlesi, hacim ve yüzeyden; dış kabuk (duvar) tam dolu, iç kısım dolgu
// oranında kabul ederek kütleyi tahmin eder. yogunluk g/cm³.
func BaskiKutlesi(hacimMM3, alanMM2, kabukMM, dolgu, yogunluk float64) float64 {
	kabukHacim := math.Min(hacimMM3, alanMM2*kabukMM)
	ic := math.Max(0, hacimMM3-kabukHacim)
	return (kabukHacim + ic*dolgu) * yogunluk / 1000
}

// DusmeYon, tek darbe yönü için sonuç.
type DusmeYon struct {
	Yon      string    `json:"yon"`
	Vektor   mesh.Vec3 `json:"vektor"`
	KuvvetN  float64   `json:"kuvvetN"`
	Gerilme  float64   `json:"gerilmeMPa"`
	SF       float64   `json:"sf"`
	HMaksCM  float64   `json:"hMaksCM"`
	Rijitlik float64   `json:"rijitlikNmm"` // N/mm
}

// DusmeNokta, bir kritik nokta için tüm yönlerin sonucu.
type DusmeNokta struct {
	Ad       string     `json:"ad"`
	Yonler   []DusmeYon `json:"yonler"`
	EnKotu   DusmeYon   `json:"enKotu"`
	Uyarilar []string   `json:"uyarilar"`
}

// DusmeSonuc, tüm düşme analizi.
type DusmeSonuc struct {
	Kutle      KutleTahmini `json:"kutle"`
	YukseklikM float64      `json:"yukseklikM"`
	HizMS      float64      `json:"hizMS"`
	EnerjiJ    float64      `json:"enerjiJ"`
	Noktalar   []DusmeNokta `json:"noktalar"`
	Notlar     []string     `json:"notlar"`
}

var dusmeYonleri = []struct {
	ad string
	v  mesh.Vec3
}{
	{"+X", mesh.Vec3{1, 0, 0}}, {"−X", mesh.Vec3{-1, 0, 0}},
	{"+Y", mesh.Vec3{0, 1, 0}}, {"−Y", mesh.Vec3{0, -1, 0}},
	{"+Z", mesh.Vec3{0, 0, 1}}, {"−Z", mesh.Vec3{0, 0, -1}},
}

// Dusme, kökü verilmiş her yük noktası için 6 eksen yönünde darbe analizi yapar.
// baski: katman normali (anizotropi için), H: metre, kutleG: toplam kütle.
func Dusme(m *mesh.Mesh, yukler []Yuk, baski mesh.Vec3, mz Malzeme, H float64, kutle KutleTahmini, temasK float64) DusmeSonuc {
	const g = 9.81
	s := DusmeSonuc{Kutle: kutle, YukseklikM: H}
	s.HizMS = math.Sqrt(2 * g * H)
	kg := kutle.ToplamG / 1000
	s.EnerjiJ = kg * g * H
	E := s.EnerjiJ * 1000 // N·mm
	baski = baski.Norm()

	for _, y := range yukler {
		if y.Kok == nil {
			continue
		}
		n := DusmeNokta{Ad: y.Ad, Uyarilar: []string{}}
		a := y.Uc.Sub(*y.Kok).Norm()
		sinFi := math.Abs(a.Dot(baski))
		S := mz.EtkinDayanim(sinFi)
		for _, d := range dusmeYonleri {
			yy := y
			yy.Yon, yy.Kuvvet = d.v, 1
			k, uy := KirisHesapla(m, yy, mz, sinFi)
			if k == nil {
				n.Uyarilar = append(n.Uyarilar, uy...)
				break
			}
			cosT := math.Abs(d.v.Dot(a))
			sinT := math.Sqrt(math.Max(0, 1-cosT*cosT))
			L := k.UzunlukMM
			var uyum float64 // mm/N
			if k.AtaletMM4 > 0 && sinT > 1e-6 {
				uyum += sinT * sinT * L * L * L / (3 * mz.E * k.AtaletMM4)
			}
			uyum += cosT * cosT * L / (mz.E * k.AlanMM2)
			// Gövde köşesinin ezilmesi + zemin teması seri yay olarak eklenir (0 = rijit)
			if temasK > 0 {
				uyum += 1 / temasK
			}
			kEff := 1 / uyum
			F := math.Sqrt(2 * E * kEff)
			var sig float64
			if k.AtaletMM4 > 0 && k.EgilmeKuvvet > 0 {
				// Birim kuvvet için eğilme gerilmesi k.EgilmeMPa (F=1, dik bileşen sinT)
				sig += F * k.EgilmeMPa
			}
			sig += F * cosT / k.AlanMM2
			r := DusmeYon{Yon: d.ad, Vektor: d.v, KuvvetN: F, Gerilme: sig, Rijitlik: kEff}
			if sig > 0 {
				r.SF = S / sig
				r.HMaksCM = H * r.SF * r.SF * 100
			}
			n.Yonler = append(n.Yonler, r)
			if n.EnKotu.Yon == "" || r.HMaksCM < n.EnKotu.HMaksCM {
				n.EnKotu = r
			}
		}
		for i := range n.Uyarilar {
			n.Uyarilar[i] = Virgul(n.Uyarilar[i])
		}
		s.Noktalar = append(s.Noktalar, n)
	}
	s.Notlar = []string{
		"Enerji yöntemi, sönüm yok; gövde/zemin teması seri yay (temas rijitliği) olarak alınır. Temas rijitliğini artırmak (sert zemin, sert köşe) sonucu kötüleştirir.",
		"İlk çarpan yerin bu çıkıntı olduğu kabul edilir; gövdenin düz yüzüyle düşmede yük paylaşılır ve risk azalır.",
		"Tekrarlanan düşmelerde PLA yorulup daha düşük yükseklikte çatlar; güvenlik payı olarak SF ≥ 2 hedefleyin.",
	}
	return s
}
