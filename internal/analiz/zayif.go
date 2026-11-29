package analiz

import (
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"sort"
	"sync"

	"fdm-analizor/internal/mesh"
)

// Zayıf nokta tespiti: gövdeden dışarı uzanan ince çıkıntılar (tırnak, klips, kanatçık).
//
// Her keskin iç köşe bölgesi bir çıkıntının kökü olabilir. Köşede birleşen iki yüzden
// hangisinin ince bir duvara ait olduğu ışınla ölçülür; ince taraf çıkıntıdır, ekseni
// diğer yüzün normalidir (çıkıntı tabandan o yöne uzar). Uzunluk yine ışınla bulunur ve
// çıkıntı konsol kiriş kabul edilip birim yanal kuvvette gerilmesi ve katman yönüne göre
// dayanımı hesaplanır. Risk = kuvvet başına gerilme / etkin dayanım (yaklaşık, FEA değil).

// ZayifAdayMaks, parça başına incelenen en fazla köşe adayı.
var ZayifAdayMaks = 400

// ZayifIz, hata ayıklama için reddedilen adayları bildirir (nil: kapalı).
var ZayifIz func(kod string, p mesh.Vec3, t0, t1, L float64)

func zayifIz(kod string, p mesh.Vec3, t0, t1, L float64) {
	if ZayifIz != nil {
		ZayifIz(kod, p, t0, t1, L)
	}
}

// ZayifNokta, kırılma adayı bir çıkıntı.
type ZayifNokta struct {
	Ad          string    `json:"ad"`
	Parca       int       `json:"parca"`
	Kok         mesh.Vec3 `json:"kok"`
	Uc          mesh.Vec3 `json:"uc"`
	Eksen       mesh.Vec3 `json:"eksen"`
	Yanal       mesh.Vec3 `json:"yanal"` // en zayıf eğilme yönü (ince duvarın normali)
	UzunlukMM   float64   `json:"uzunlukMM"`
	KalinlikMM  float64   `json:"kalinlikMM"`
	KoseAci     float64   `json:"koseAci"`
	KatmanAcisi float64   `json:"katmanAcisi"` // çıkıntı ekseni ile katman düzlemi arası (°); 90 = katmanlara dik (en kötü)
	Risk        float64   `json:"risk"`        // 0–100
	KuvvetN     float64   `json:"kuvvetN"`     // ucuna bu yanal kuvvet gelirse kırılır (yaklaşık)
	Neden       string    `json:"neden"`

	kiris *KirisSonuc // birim kuvvet (1 N) yanal yükte kiriş
}

// ZayifNoktalar, verilen parçalardaki (nil: hepsi) zayıf çıkıntıları riske göre sıralı döndürür.
// baski: parça indeksi → baskı yönü (katman normali).
func ZayifNoktalar(m *mesh.Mesh, b *mesh.BVH, parcalar []int, baski func(int) mesh.Vec3, mz Malzeme, maks int) []ZayifNokta {
	// 150°'ye kadar: kökü yuvarlatılmış / kaburgalı (45° eğimli) çıkıntılar da bulunsun
	kenarlar := KeskinIcKoseler(m, 150, b)
	bolgeler := KoseBolgeleri(m, kenarlar)
	istenen := map[int]bool{}
	for _, p := range parcalar {
		istenen[p] = true
	}
	// Uzunluğa göre en anlamlı adaylar (çok küçük çentikler atlanır)
	sort.SliceStable(bolgeler, func(i, j int) bool { return bolgeler[i].UzunlukMM > bolgeler[j].UzunlukMM })
	type aday struct {
		kb    KoseBolge
		kenar int32
		parca int
	}
	var adaylar []aday
	// Aday sınırı parça başına: gürültülü bir parça (ör. G-code'dan kurulan) diğerlerinin payını yemesin
	parcaSay := map[int]int{}
	for _, kb := range bolgeler {
		if kb.UzunlukMM < 1.5 || len(kb.Kenarlar) == 0 {
			continue
		}
		p := m.ParcaBul(m.Kenarlar[kb.Kenarlar[0]].U[0])
		if (len(istenen) > 0 && !istenen[p]) || parcaSay[p] >= ZayifAdayMaks {
			continue
		}
		// Uzun köşe zincirleri (ör. birden çok tırnağın kökü birbirine bağlı) birkaç noktadan örneklenir
		n := len(kb.Kenarlar)
		orn := min(n, 1+int(kb.UzunlukMM/15))
		for o := 0; o < orn; o++ {
			adaylar = append(adaylar, aday{kb, kb.Kenarlar[(2*o+1)*n/(2*orn)], p})
		}
		parcaSay[p] += orn
	}

	sonuc := make([]*ZayifNokta, len(adaylar))
	var wg sync.WaitGroup
	is := make(chan int)
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range is {
				sonuc[i] = cikintiOlc(m, b, adaylar[i].kb, adaylar[i].kenar, adaylar[i].parca, baski(adaylar[i].parca), mz)
			}
		}()
	}
	for i := range adaylar {
		is <- i
	}
	close(is)
	wg.Wait()

	var out []ZayifNokta
	for _, z := range sonuc {
		if z != nil {
			out = append(out, *z)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Risk > out[j].Risk })
	// Aynı çıkıntının birden fazla köşesi: kökleri yakın olanlardan en riskli kalır
	var tekil []ZayifNokta
	// Birden çok parça taranıyorsa her parçadan en fazla 3: küçük bir parçanın pimleri listeyi doldurmasın
	parcaBasina := maks
	if len(istenen) != 1 {
		parcaBasina = 3
	}
	sayac := map[int]int{}
	for _, z := range out {
		if sayac[z.Parca] >= parcaBasina {
			continue
		}
		yakin := false
		for _, t := range tekil {
			// Aynı çıkıntı: kökler yakın ve eksenler aynı yönde (yan yana dişler ayrı kalır)
			if t.Parca == z.Parca && t.Kok.Sub(z.Kok).Len() < 6 && t.Eksen.Dot(z.Eksen) > 0.8 {
				yakin = true
				break
			}
		}
		if !yakin {
			tekil = append(tekil, z)
			sayac[z.Parca]++
		}
		if len(tekil) >= maks {
			break
		}
	}
	for i := range tekil {
		tekil[i].Ad = fmt.Sprintf("Zayıf nokta %d", i+1)
	}
	return tekil
}

// isinMesafe, p'den d yönünde malzemeden çıkılan ilk yüze uzaklık (yoksa +Inf).
func isinMesafe(b *mesh.BVH, p, d mesh.Vec3, maks float64) float64 {
	h := b.EnYakin(p, d, 1e-4, maks, -1, true)
	if h.Ucgen < 0 {
		return math.Inf(1)
	}
	return h.T
}

// cikintiOlc, tek köşe bölgesinin bir çıkıntı kökü olup olmadığını ölçer.
func cikintiOlc(m *mesh.Mesh, b *mesh.BVH, kb KoseBolge, en int32, parca int, baski mesh.Vec3, mz Malzeme) *ZayifNokta {
	k := m.Kenarlar[en]
	var t0, t1, L_ float64
	_ = L_
	p := m.Tepeler[k.A].Add(m.Tepeler[k.B]).Scale(0.5)
	n0, n1 := m.Normaller[k.U[0]], m.Normaller[k.U[1]]

	// Yüz i, öbür yüzün normali yönünde uzanır. Kalınlık: yüzün 1 mm içinden içeri ışın.
	kalin := func(nYuz, nDiger mesh.Vec3) float64 {
		q := p.Add(nDiger.Scale(1.0)).Sub(nYuz.Scale(0.02))
		return isinMesafe(b, q, nYuz.Scale(-1), 40)
	}
	t0, t1 = kalin(n0, n1), kalin(n1, n0)
	// İnce taraf çıkıntıdır. İki taraf da ince ve benzerse (ör. ince tabandan yükselen diş)
	// iki yorum da denenir, daha zayıf (gerçekçi) olan kalır.
	tek := func(nIn, nTab mesh.Vec3, t float64) *ZayifNokta {
		if math.IsInf(t, 1) || t < 0.3 || t > 8 {
			zayifIz("sonsuz-ince", p, t0, t1, L_)
			return nil
		}
		return cikintiYorum(m, b, kb, k, p, nIn, nTab, t, parca, baski, mz)
	}
	if !math.IsInf(t0, 1) && !math.IsInf(t1, 1) && math.Max(t0, t1) < 1.3*math.Min(t0, t1) {
		a, c := tek(n0, n1, t0), tek(n1, n0, t1)
		if a == nil || (c != nil && c.KuvvetN < a.KuvvetN) {
			return c
		}
		return a
	}
	if t1 < t0 {
		return tek(n1, n0, t1)
	}
	return tek(n0, n1, t0)
}

// cikintiYorum, köşede nIn normalli ince duvarın nTab yönünde uzanan bir çıkıntı olduğu
// varsayımıyla uzunluğu, kesiti ve kopma kuvvetini ölçer.
func cikintiYorum(m *mesh.Mesh, b *mesh.BVH, kb KoseBolge, k mesh.Kenar, p, nIn, nTab mesh.Vec3, t float64, parca int, baski mesh.Vec3, mz Malzeme) *ZayifNokta {
	var t0, t1, L_ float64
	// Eksen ince duvarın düzleminde olmalı: kök kaburgalıysa (eğimli yüz) normalin duvara dik
	// bileşeni atılır, kalan yön çıkıntının uzandığı yöndür
	eksen := nTab.Sub(nIn.Scale(nTab.Dot(nIn)))
	if eksen.Len() < 0.3 {
		zayifIz("eksen-yok", p, t0, t1, L_)
		return nil
	}
	eksen = eksen.Norm()
	// Kök: ince duvarın orta düzlemi; uç: eksen boyunca duvarın bittiği yer
	kok := p.Sub(nIn.Scale(t / 2))
	L := isinMesafe(b, kok.Add(eksen.Scale(0.3)), eksen, 120)
	L_ = L
	if math.IsInf(L, 1) {
		zayifIz("uc-yok", p, t0, t1, L_)
		return nil
	}
	L += 0.3
	// Yazı kabartması, çentik gibi kısa yükseltiler çıkıntı sayılmaz
	if L < 3 || L < 1.2*t {
		zayifIz("kisa", p, t0, t1, L_)
		return nil
	}
	uc := kok.Add(eksen.Scale(L))
	sinFi := math.Abs(eksen.Dot(baski.Norm()))
	ks, _ := KirisHesapla(m, Yuk{Uc: uc, UcUcgen: k.U[0], Kok: &kok, Yon: nIn, Kuvvet: 1}, mz, sinFi)
	if ks == nil || ks.ToplamMPa <= 0 {
		zayifIz("kiris-yok", p, t0, t1, L_)
		return nil
	}
	S := mz.EtkinDayanim(sinFi)
	Fkir := S / ks.ToplamMPa // ucuna bu yanal kuvvet gelince kırılır (N)
	// Risk: 0 N → 100, 200 N → ~20; katmanlara dik eksen ve keskin köşe artırır
	risk := 100 * 40 / (40 + Fkir)
	if kb.MinAci <= 95 {
		risk *= 1.1
	}
	risk = math.Min(100, risk)
	katman := math.Asin(math.Min(1, sinFi)) * 180 / math.Pi
	neden := fmt.Sprintf("%.1f mm kalınlıkta, %.0f mm uzunlukta çıkıntı", t, L)
	if katman > 45 {
		neden += fmt.Sprintf("; katman çizgileri çıkıntıyı enine kesiyor (%.0f°): kökten katman ayrılmasıyla kopar", katman)
	} else {
		neden += "; katmanlar çıkıntı boyunca (iyi yön)"
	}
	if kb.MinAci <= 95 {
		neden += "; kökte keskin iç köşe (çatlak başlangıcı)"
	}
	return &ZayifNokta{Parca: parca, Kok: kok, Uc: uc, Eksen: eksen, Yanal: nIn, UzunlukMM: L, KalinlikMM: t,
		KoseAci: kb.MinAci, KatmanAcisi: katman, Risk: risk, KuvvetN: Fkir, Neden: Virgul(neden), kiris: ks}
}

// --- Monte Carlo düşme simülasyonu ---

// DusmeOrnek, animasyon için tek bir düşüş: gövdenin dönüşü (birim kuaterniyon x,y,z,w),
// ilk temas noktası (parça koordinatında) ve kırılan zayıf noktalar.
type DusmeOrnek struct {
	Q       [4]float64 `json:"q"`
	Temas   mesh.Vec3  `json:"temas"`
	Kirilan []int      `json:"kirilan"`
}

// DusmeMalzemeSonuc, bir malzeme için N düşüşteki kırılma oranları.
type DusmeMalzemeSonuc struct {
	Ad        string    `json:"ad"`
	Oran      float64   `json:"oran"`      // en az bir zayıf nokta kırıldı (0–1)
	NoktaOran []float64 `json:"noktaOran"` // her zayıf nokta için
	Kademe    []float64 `json:"kademe"`    // DusmeKademeleri yüksekliklerindeki kırılma oranı
	GuvenliCM float64   `json:"guvenliCM"` // kırılma oranının %0,5'in altında kaldığı en büyük yükseklik
}

// DusmeKademeleri, karşılaştırma tablosundaki yükseklikler (m).
var DusmeKademeleri = []float64{0.3, 0.6, 1, 1.5}

// DusmeSim, simülasyon sonucu.
type DusmeSim struct {
	Sayi       int                 `json:"sayi"`
	KutleG     float64             `json:"kutleG"`
	Malzemeler []DusmeMalzemeSonuc `json:"malzemeler"`
	Ornekler   []DusmeOrnek        `json:"ornekler"` // seçili malzeme için
	Notlar     []string            `json:"notlar"`
}

// tokluk: kırılmadan önce plastik şekil değiştirmeyle emilen ek enerji payı. Gevrek malzeme
// (kopma uzaması ≈ akma uzaması) ~1, tok malzeme (PETG, ABS) daha büyük. Darbe enerjisi
// gerilmenin karesiyle orantılı olduğu için güvenlik katsayısı √ ile çarpılır.
func tokluk(mz Malzeme, sinFi float64) float64 {
	S := mz.EtkinDayanim(sinFi)
	ey := S / mz.E * 100
	eb := mz.EtkinUzama(sinFi)
	return math.Sqrt(1 + 0.3*math.Max(0, eb/ey-1))
}

// DusmeSimule, parçayı rastgele N açıyla H yüksekliğinden sert zemine düşürür. Her düşüşte
// ilk temas noktası en alttaki tepedir. Temas bir çıkıntının üstündeyse çıkıntı darbeyi
// doğrudan karşılar (enerji yöntemi, konsol + temas yayı); değilse gövdenin yavaşlaması
// çıkıntıya atalet yükü bindirir. Kırılma: gerilme > etkin dayanım × tokluk.
func DusmeSimule(m *mesh.Mesh, parca int, noktalar []ZayifNokta, baski mesh.Vec3, malzemeler []Malzeme, secili string,
	H, kutleG, temasK float64, N int, kutle func(Malzeme) float64) DusmeSim {
	const g = 9.81
	if temasK <= 0 {
		temasK = 2000
	}
	p := m.Parcalar[parca]
	// Tepeler: alt örnekleme (en fazla 30 bin) yeterli
	var tepe []mesh.Vec3
	gor := map[int32]bool{}
	for t := p.Bas; t < p.Son; t++ {
		for _, v := range m.Ucgenler[t] {
			if !gor[v] {
				gor[v] = true
				tepe = append(tepe, m.Tepeler[v])
			}
		}
	}
	rng := rand.New(rand.NewSource(1))
	if len(tepe) > 30000 {
		rng.Shuffle(len(tepe), func(i, j int) { tepe[i], tepe[j] = tepe[j], tepe[i] })
		tepe = tepe[:30000]
	}
	// Rastgele yönler (eşit dağılımlı kuaterniyon); her malzemede aynı yönler
	type dusus struct {
		q     [4]float64
		asagi mesh.Vec3 // parça koordinatında dünya "aşağı" yönü
		temas mesh.Vec3
		etkin float64 // etkin kütle oranı m_eff/m
	}
	// Ağırlık merkezi ve dönme yarıçapı (köşeden çarpmada gövde döner, etkin kütle azalır)
	var com mesh.Vec3
	for _, v := range tepe {
		com = com.Add(v)
	}
	com = com.Scale(1 / float64(len(tepe)))
	var r2 float64
	for _, v := range tepe {
		d := v.Sub(com)
		r2 += d.Dot(d)
	}
	k2 := 0.4 * r2 / float64(len(tepe))
	dususler := make([]dusus, N)
	for i := range dususler {
		u1, u2, u3 := rng.Float64(), rng.Float64(), rng.Float64()
		q := [4]float64{math.Sqrt(1-u1) * math.Sin(2*math.Pi*u2), math.Sqrt(1-u1) * math.Cos(2*math.Pi*u2),
			math.Sqrt(u1) * math.Sin(2*math.Pi*u3), math.Sqrt(u1) * math.Cos(2*math.Pi*u3)}
		// Dünya -Z'yi parça koordinatına çevir: R^T·(0,0,-1)
		x, y, z, w := q[0], q[1], q[2], q[3]
		r2 := mesh.Vec3{2 * (x*z - w*y), 2 * (y*z + w*x), 1 - 2*(x*x+y*y)} // R'nin 3. satırı
		asagi := r2.Scale(-1)
		en, enD := mesh.Vec3{}, math.Inf(-1)
		for _, v := range tepe {
			if d := v.Dot(asagi); d > enD {
				en, enD = v, d
			}
		}
		rp := en.Sub(com).Cross(asagi).Len()
		dususler[i] = dusus{q, asagi, en, 1 / (1 + rp*rp/k2)}
	}

	baski = baski.Norm()
	kirildi := func(mz Malzeme, z ZayifNokta, d dusus, Hm float64) bool {
		E := kutle(mz) / 1000 * g * Hm * 1000 * d.etkin // N·mm (dönmeye giden enerji hariç)
		sinFi := math.Abs(z.Eksen.Dot(baski))
		S := mz.EtkinDayanim(sinFi) * tokluk(mz, sinFi)
		k := z.kiris
		// Darbe yönü (parça koordinatında): zemin parçayı yukarı iter
		yukari := d.asagi.Scale(-1)
		cosT := math.Abs(yukari.Dot(z.Eksen))
		sinT := math.Sqrt(math.Max(0, 1-cosT*cosT))
		// Temas çıkıntının üstünde mi? (kök–uç doğrusuna uzaklık)
		ab := z.Uc.Sub(z.Kok)
		s := math.Max(0, math.Min(1, d.temas.Sub(z.Kok).Dot(ab)/ab.Dot(ab)))
		uzak := d.temas.Sub(z.Kok.Add(ab.Scale(s))).Len()
		if uzak < z.KalinlikMM+2 && s > 0.3 {
			L := z.UzunlukMM
			uyum := 1 / temasK
			if k.AtaletMM4 > 0 {
				uyum += sinT * sinT * L * L * L / (3 * mz.E * k.AtaletMM4)
			}
			uyum += cosT * cosT * L / (mz.E * k.AlanMM2)
			F := math.Sqrt(2 * E / uyum)
			sig := F*sinT*k.EgilmeMPa + F*cosT/k.AlanMM2
			return sig > S
		}
		// Atalet yükü: gövde temas yayıyla durur, ivme a = F/M; çıkıntının kütlesi ucunda yarı yarıya
		M := kutle(mz) / 1000 * d.etkin
		F := math.Sqrt(2 * E * temasK)                    // N
		a := F / M                                        // m/s²
		mc := k.AlanMM2 * z.UzunlukMM * mz.Yogunluk / 1e6 // kg
		Fc := mc * a * 0.5
		sig := Fc*sinT*k.EgilmeMPa + Fc*cosT/k.AlanMM2
		return sig > S
	}

	sim := DusmeSim{Sayi: N, KutleG: kutleG}
	for _, mz := range malzemeler {
		r := DusmeMalzemeSonuc{Ad: mz.Ad, NoktaOran: make([]float64, len(noktalar))}
		herhangi := 0
		for _, d := range dususler {
			var kir []int
			for zi, z := range noktalar {
				if kirildi(mz, z, d, H) {
					kir = append(kir, zi)
					r.NoktaOran[zi]++
				}
			}
			if len(kir) > 0 {
				herhangi++
			}
			if mz.Ad == secili && len(sim.Ornekler) < 12 {
				sim.Ornekler = append(sim.Ornekler, DusmeOrnek{Q: d.q, Temas: d.temas, Kirilan: kir})
			}
		}
		r.Oran = float64(herhangi) / float64(N)
		for i := range r.NoktaOran {
			r.NoktaOran[i] /= float64(N)
		}
		// Güvenli yükseklik: ikili arama (oran < %5)
		oran := func(Hm float64) float64 {
			c := 0
			for _, d := range dususler {
				for _, z := range noktalar {
					if kirildi(mz, z, d, Hm) {
						c++
						break
					}
				}
			}
			return float64(c) / float64(N)
		}
		lo, hi := 0.0, 5.0
		if oran(hi) < 0.005 {
			lo = hi
		} else {
			for it := 0; it < 14; it++ {
				mid := (lo + hi) / 2
				if oran(mid) < 0.005 {
					lo = mid
				} else {
					hi = mid
				}
			}
		}
		r.GuvenliCM = lo * 100
		for _, hk := range DusmeKademeleri {
			r.Kademe = append(r.Kademe, oran(hk))
		}
		sim.Malzemeler = append(sim.Malzemeler, r)
	}
	sort.SliceStable(sim.Malzemeler, func(i, j int) bool { return sim.Malzemeler[i].Oran < sim.Malzemeler[j].Oran })
	sim.Notlar = []string{
		fmt.Sprintf("%d rastgele açıyla düşüş; ilk temas en alttaki nokta. Gövde ve zemin rijit yay, sönüm yok: sonuç güvenli taraftadır.", N),
		"Tokluk (kopma uzaması) hesaba katılır: PETG/ABS gibi esneyen malzemeler darbede PLA'dan daha çok enerji emer.",
		"Sayılar karşılaştırma içindir (malzeme, yön, yükseklik); tek bir düşüşün sonucunu kesin söylemez.",
	}
	return sim
}
