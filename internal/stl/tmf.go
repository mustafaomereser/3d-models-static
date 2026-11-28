package stl

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"sync"
)

// Bu dosya 3MF (3D Manufacturing Format) okuyucusunu içerir.
// 3MF, içinde XML model dosyaları bulunan bir ZIP paketidir. Dilimleyicilerin
// (Bambu Studio, Creality Print, PrusaSlicer) proje dosyaları "production"
// uzantısıyla nesneleri ayrı .model dosyalarına koyar ve bileşen (component)
// olarak dönüşüm matrisleriyle çağırır. Hepsi desteklenir.
//
// Hız için encoding/xml yerine doğrudan bayt taraması yapılır: yalnız
// model, object, vertex, triangle, component ve item etiketleri okunur.

// ErrTMF, 3MF paketine özgü hatalar.
var ErrTMF = errors.New("3mf: geçersiz paket")

// matris, 3MF dönüşümü: satır vektörü kuralı, p' = [x y z 1] · M.
// m[0..8] doğrusal kısım (satır satır), m[9..11] öteleme.
type matris [12]float64

var birimMatris = matris{1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0}

func (m *matris) uygula(x, y, z float64) (float64, float64, float64) {
	return x*m[0] + y*m[3] + z*m[6] + m[9],
		x*m[1] + y*m[4] + z*m[7] + m[10],
		x*m[2] + y*m[5] + z*m[8] + m[11]
}

// sonra, önce a sonra b uygulanan dönüşüm (p·A·B).
func (a matris) sonra(b matris) matris {
	var c matris
	for r := 0; r < 4; r++ {
		for k := 0; k < 3; k++ {
			var s float64
			for j := 0; j < 3; j++ {
				s += a[r*3+j] * b[j*3+k]
			}
			if r == 3 {
				s += b[9+k]
			}
			c[r*3+k] = s
		}
	}
	return c
}

func (m *matris) det() float64 {
	return m[0]*(m[4]*m[8]-m[5]*m[7]) - m[1]*(m[3]*m[8]-m[5]*m[6]) + m[2]*(m[3]*m[7]-m[4]*m[6])
}

type tmfBilesen struct {
	yol, id string
	m       matris
}

type tmfNesne struct {
	ad      string    // object name özniteliği (varsa)
	tepe    []float32 // x,y,z ardışık
	ucgen   []int32   // v1,v2,v3 ardışık
	bilesen []tmfBilesen
}

type tmfOge struct {
	id string
	m  matris
}

type tmfDosya struct {
	birim    float64
	nesneler map[string]*tmfNesne
	ogeler   []tmfOge
}

// TMFMi, verinin ZIP (dolayısıyla olası 3MF) olup olmadığı.
func TMFMi(veri []byte) bool { return len(veri) >= 4 && bytes.Equal(veri[:4], []byte("PK\x03\x04")) }

// tmfCoz, 3MF paketindeki tüm yapı öğelerini (build item) dünya koordinatında
// üçgenlere açar.
func tmfCoz(veri []byte) ([]Ucgen, *Yapi, error) {
	zr, err := zip.NewReader(bytes.NewReader(veri), int64(len(veri)))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrTMF, err)
	}
	girdi := map[string]*zip.File{}
	for _, f := range zr.File {
		girdi[strings.TrimPrefix(f.Name, "/")] = f
	}
	kok := kokModelYolu(girdi)
	if girdi[kok] == nil {
		return nil, nil, fmt.Errorf("%w: kök model (%s) bulunamadı", ErrTMF, kok)
	}

	// Tüm .model dosyalarını paralel oku ve tara
	dosyalar := map[string]*tmfDosya{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var ilkHata error
	for ad, f := range girdi {
		if !strings.HasSuffix(strings.ToLower(ad), ".model") {
			continue
		}
		wg.Add(1)
		go func(ad string, f *zip.File) {
			defer wg.Done()
			d, err := tmfDosyaOku(f)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if ilkHata == nil {
					ilkHata = fmt.Errorf("3mf: %s: %w", ad, err)
				}
				return
			}
			dosyalar[ad] = d
		}(ad, f)
	}
	wg.Wait()
	if ilkHata != nil {
		return nil, nil, ilkHata
	}
	kd := dosyalar[kok]
	olcek := kd.birim

	var out []Ucgen
	var topla func(yol, id string, m matris, derinlik int) error
	topla = func(yol, id string, m matris, derinlik int) error {
		if derinlik > 16 {
			return fmt.Errorf("%w: bileşen derinliği çok fazla (döngü?)", ErrTMF)
		}
		d := dosyalar[yol]
		if d == nil {
			return fmt.Errorf("%w: %s dosyası yok", ErrTMF, yol)
		}
		n := d.nesneler[id]
		if n == nil {
			return fmt.Errorf("%w: %s içinde %s nesnesi yok", ErrTMF, yol, id)
		}
		ters := m.det() < 0 // ayna dönüşümü sarım yönünü çevirir
		nv := int32(len(n.tepe) / 3)
		for i := 0; i+2 < len(n.ucgen); i += 3 {
			var u Ucgen
			for k := 0; k < 3; k++ {
				v := n.ucgen[i+k]
				if v < 0 || v >= nv {
					return fmt.Errorf("%w: geçersiz tepe indeksi %d", ErrTMF, v)
				}
				x, y, z := m.uygula(float64(n.tepe[v*3]), float64(n.tepe[v*3+1]), float64(n.tepe[v*3+2]))
				u.V[k] = [3]float32{float32(x * olcek), float32(y * olcek), float32(z * olcek)}
			}
			if ters {
				u.V[1], u.V[2] = u.V[2], u.V[1]
			}
			out = append(out, u)
		}
		for _, b := range n.bilesen {
			by := yol
			if b.yol != "" {
				by = strings.TrimPrefix(b.yol, "/")
			}
			if err := topla(by, b.id, b.m.sonra(m), derinlik+1); err != nil {
				return err
			}
		}
		return nil
	}
	// Yapı: her yapı öğesi (nesne) ve bileşenleri (alt parçalar) için ham üçgen aralığı
	ayar := tmfAyarOku(girdi)
	yapi := &Yapi{PlakaSayisi: 1}
	for _, o := range kd.ogeler {
		nes := KaynakNesne{Ad: ayar.nesneAd[o.id], Plaka: ayar.plaka[o.id], Bas: len(out)}
		if nes.Plaka > yapi.PlakaSayisi {
			yapi.PlakaSayisi = nes.Plaka
		}
		if nes.Plaka == 0 {
			nes.Plaka = 1
		}
		n := kd.nesneler[o.id]
		if nes.Ad == "" && n != nil {
			nes.Ad = n.ad
		}
		if nes.Ad == "" {
			nes.Ad = "Nesne " + o.id
		}
		if n != nil && len(n.ucgen) == 0 && len(n.bilesen) > 1 {
			// Çok bileşenli nesne: her bileşen ayrı alt parça
			for _, b := range n.bilesen {
				by := kok
				if b.yol != "" {
					by = strings.TrimPrefix(b.yol, "/")
				}
				bas := len(out)
				if err := topla(by, b.id, b.m.sonra(o.m), 1); err != nil {
					return nil, nil, err
				}
				ad := ayar.parcaAd[b.id]
				if ad == "" {
					ad = "Alt parça " + b.id
				}
				nes.Altlar = append(nes.Altlar, KaynakParca{Ad: ad, Bas: bas, Son: len(out)})
			}
			nes.Son = len(out)
			yapi.Nesneler = append(yapi.Nesneler, nes)
			continue
		}
		if err := topla(kok, o.id, o.m, 0); err != nil {
			return nil, nil, err
		}
		nes.Son = len(out)
		yapi.Nesneler = append(yapi.Nesneler, nes)
	}
	if len(kd.ogeler) == 0 {
		return nil, nil, fmt.Errorf("%w: yapı (build) öğesi yok", ErrTMF)
	}
	return out, yapi, nil
}

// kokModelYolu, _rels/.rels içinden 3D model ilişkisini bulur.
func kokModelYolu(girdi map[string]*zip.File) string {
	if f := girdi["_rels/.rels"]; f != nil {
		if b, err := zipOku(f); err == nil {
			for _, etiket := range etiketler(b, "Relationship") {
				hedef := string(oznitelik(etiket, "Target"))
				if strings.HasSuffix(strings.ToLower(hedef), ".model") && strings.Contains(string(oznitelik(etiket, "Type")), "3dmodel") {
					return strings.TrimPrefix(path.Clean(hedef), "/")
				}
			}
		}
	}
	return "3D/3dmodel.model"
}

func zipOku(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// tmfDosyaOku, tek bir .model dosyasını tarar.
func tmfDosyaOku(f *zip.File) (*tmfDosya, error) {
	b, err := zipOku(f)
	if err != nil {
		return nil, err
	}
	d := &tmfDosya{birim: 1, nesneler: map[string]*tmfNesne{}}
	var cur *tmfNesne
	pos := 0
	for {
		i := bytes.IndexByte(b[pos:], '<')
		if i < 0 {
			break
		}
		bas := pos + i + 1
		j := bytes.IndexByte(b[bas:], '>')
		if j < 0 {
			break
		}
		etiket := b[bas : bas+j]
		pos = bas + j + 1
		ad := etiketAdi(etiket)
		switch ad {
		case "model":
			if u := string(oznitelik(etiket, "unit")); u != "" {
				d.birim = birimOlcek(u)
			}
		case "object":
			id := string(oznitelik(etiket, "id"))
			cur = &tmfNesne{ad: xmlKacisCoz(string(oznitelik(etiket, "name")))}
			d.nesneler[id] = cur
		case "/object":
			cur = nil
		case "vertex":
			if cur == nil {
				continue
			}
			x, e1 := sayi32(oznitelik(etiket, "x"))
			y, e2 := sayi32(oznitelik(etiket, "y"))
			z, e3 := sayi32(oznitelik(etiket, "z"))
			if e1 != nil || e2 != nil || e3 != nil {
				return nil, fmt.Errorf("vertex okunamadı: %q", etiket)
			}
			cur.tepe = append(cur.tepe, x, y, z)
		case "triangle":
			if cur == nil {
				continue
			}
			v1, e1 := strconv.Atoi(string(oznitelik(etiket, "v1")))
			v2, e2 := strconv.Atoi(string(oznitelik(etiket, "v2")))
			v3, e3 := strconv.Atoi(string(oznitelik(etiket, "v3")))
			if e1 != nil || e2 != nil || e3 != nil {
				return nil, fmt.Errorf("triangle okunamadı: %q", etiket)
			}
			cur.ucgen = append(cur.ucgen, int32(v1), int32(v2), int32(v3))
		case "component":
			if cur == nil {
				continue
			}
			m, err := matrisOku(oznitelik(etiket, "transform"))
			if err != nil {
				return nil, err
			}
			yol := oznitelik(etiket, "p:path")
			cur.bilesen = append(cur.bilesen, tmfBilesen{yol: string(yol), id: string(oznitelik(etiket, "objectid")), m: m})
		case "item":
			m, err := matrisOku(oznitelik(etiket, "transform"))
			if err != nil {
				return nil, err
			}
			d.ogeler = append(d.ogeler, tmfOge{id: string(oznitelik(etiket, "objectid")), m: m})
		}
	}
	return d, nil
}

// etiketAdi, "<ad öz=...>" içeriğinden adı döndürür (ad alanı öneki atılır, ör. "p:x" → "x" değil; çekirdek etiketler öneksizdir).
func etiketAdi(e []byte) string {
	n := 0
	for n < len(e) && e[n] != ' ' && e[n] != '\t' && e[n] != '\n' && e[n] != '\r' && e[n] != '/' {
		n++
	}
	if n == 0 && len(e) > 0 && e[0] == '/' {
		// Kapanış etiketi: "/object"
		m := 1
		for m < len(e) && e[m] != ' ' && e[m] != '>' {
			m++
		}
		return string(e[:m])
	}
	return string(e[:n])
}

// oznitelik, etiket içindeki ad="değer" özniteliğinin değerini döndürür.
func oznitelik(e []byte, ad string) []byte {
	anahtar := []byte(ad + "=")
	for off := 0; ; {
		i := bytes.Index(e[off:], anahtar)
		if i < 0 {
			return nil
		}
		i += off
		// Tam ad eşleşmesi: öncesinde boşluk olmalı (ör. "v1" ile "pv1" karışmasın)
		if i > 0 && e[i-1] != ' ' && e[i-1] != '\t' && e[i-1] != '\n' && e[i-1] != '\r' {
			off = i + len(anahtar)
			continue
		}
		k := i + len(anahtar)
		if k >= len(e) {
			return nil
		}
		tirnak := e[k]
		if tirnak != '"' && tirnak != '\'' {
			return nil
		}
		son := bytes.IndexByte(e[k+1:], tirnak)
		if son < 0 {
			return nil
		}
		return e[k+1 : k+1+son]
	}
}

// etiketler, verideki belirli adlı tüm etiketlerin içeriklerini döndürür (küçük dosyalar için).
func etiketler(b []byte, ad string) [][]byte {
	var out [][]byte
	ac := []byte("<" + ad)
	for pos := 0; ; {
		i := bytes.Index(b[pos:], ac)
		if i < 0 {
			return out
		}
		bas := pos + i + 1
		j := bytes.IndexByte(b[bas:], '>')
		if j < 0 {
			return out
		}
		out = append(out, b[bas:bas+j])
		pos = bas + j
	}
}

func sayi32(b []byte) (float32, error) {
	f, err := strconv.ParseFloat(string(bytes.TrimSpace(b)), 64)
	return float32(f), err
}

func matrisOku(b []byte) (matris, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		return birimMatris, nil
	}
	alan := bytes.Fields(b)
	if len(alan) != 12 {
		return birimMatris, fmt.Errorf("dönüşüm 12 sayı olmalı: %q", b)
	}
	var m matris
	for i, a := range alan {
		f, err := strconv.ParseFloat(string(a), 64)
		if err != nil {
			return birimMatris, fmt.Errorf("dönüşüm okunamadı: %q", b)
		}
		m[i] = f
	}
	return m, nil
}

// birimOlcek, 3MF birimini mm'ye çeviren çarpan.
func birimOlcek(u string) float64 {
	switch strings.ToLower(u) {
	case "micron":
		return 0.001
	case "centimeter":
		return 10
	case "inch":
		return 25.4
	case "foot":
		return 304.8
	case "meter":
		return 1000
	}
	return 1 // millimeter (varsayılan)
}

// TMFAyarlar, dilimleyici proje dosyasındaki (Bambu/Orca/Creality)
// Metadata/project_settings.config ayarlarını düz anahtar→değer olarak döndürür.
// Dizi değerlerde (ekstrüder başına) ilk eleman alınır. Ayar yoksa nil.
func TMFAyarlar(veri []byte) map[string]string {
	zr, err := zip.NewReader(bytes.NewReader(veri), int64(len(veri)))
	if err != nil {
		return nil
	}
	for _, f := range zr.File {
		if !strings.EqualFold(strings.TrimPrefix(f.Name, "/"), "Metadata/project_settings.config") {
			continue
		}
		b, err := zipOku(f)
		if err != nil {
			return nil
		}
		var ham map[string]any
		if json.Unmarshal(b, &ham) != nil {
			return nil
		}
		out := make(map[string]string, len(ham))
		for k, v := range ham {
			switch x := v.(type) {
			case string:
				out[k] = x
			case []any:
				if len(x) > 0 {
					out[k] = fmt.Sprint(x[0])
				}
				// Nokta listeleri (tabla alanı) bütün hâlinde gerekir: "0x0,220x0,220x220,0x220"
				if k == "printable_area" || k == "bed_exclude_area" {
					p := make([]string, len(x))
					for i := range x {
						p[i] = fmt.Sprint(x[i])
					}
					out[k] = strings.Join(p, ",")
				}
			case float64, bool:
				out[k] = fmt.Sprint(x)
			}
		}
		return out
	}
	return nil
}
