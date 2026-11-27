package stl

import (
	"archive/zip"
	"encoding/xml"
	"html"
	"strconv"
)

// KaynakParca, bir nesnenin alt parçası (3MF bileşeni): ham üçgen dizisinde [Bas,Son).
type KaynakParca struct {
	Ad       string `json:"ad"`
	Bas, Son int    `json:"-"`
}

// KaynakNesne, dosyadaki bir nesne (3MF yapı öğesi): adı, plakası, ham üçgen aralığı.
type KaynakNesne struct {
	Ad       string        `json:"ad"`
	Plaka    int           `json:"plaka"`
	Bas, Son int           `json:"-"`
	Altlar   []KaynakParca `json:"altlar,omitempty"`
}

// Yapi, dosyanın nesne hiyerarşisi (plaka → nesne → alt parça). STL'de yoktur.
type Yapi struct {
	PlakaSayisi int           `json:"plakaSayisi"`
	Nesneler    []KaynakNesne `json:"nesneler"`
}

// CozYapi, Coz gibidir; 3MF ise nesne hiyerarşisini de döndürür (diğer biçimlerde nil).
func CozYapi(veri []byte) ([]Ucgen, Bicim, *Yapi, error) {
	if len(veri) > 0 && BicimTespit(veri) == TMF {
		u, y, err := tmfCoz(veri)
		if err == nil && len(u) == 0 {
			err = ErrBos
		}
		return u, TMF, y, err
	}
	u, b, err := Coz(veri)
	return u, b, nil, err
}

// tmfAyar, Bambu/Orca/Creality proje ayarlarından okunan adlar ve plaka ataması.
type tmfAyar struct {
	nesneAd map[string]string // nesne id → ad
	parcaAd map[string]string // bileşen (part) id → ad
	plaka   map[string]int    // nesne id → plaka no (1'den)
}

type tmfMeta struct {
	Key   string `xml:"key,attr"`
	Value string `xml:"value,attr"`
}

func metaAl(m []tmfMeta, k string) string {
	for _, x := range m {
		if x.Key == k {
			return x.Value
		}
	}
	return ""
}

// tmfAyarOku, Metadata/model_settings.config dosyasını okur; yoksa boş harita döner.
func tmfAyarOku(girdi map[string]*zip.File) tmfAyar {
	a := tmfAyar{nesneAd: map[string]string{}, parcaAd: map[string]string{}, plaka: map[string]int{}}
	f := girdi["Metadata/model_settings.config"]
	if f == nil {
		return a
	}
	b, err := zipOku(f)
	if err != nil {
		return a
	}
	var cfg struct {
		Nesneler []struct {
			ID       string    `xml:"id,attr"`
			Meta     []tmfMeta `xml:"metadata"`
			Parcalar []struct {
				ID   string    `xml:"id,attr"`
				Meta []tmfMeta `xml:"metadata"`
			} `xml:"part"`
		} `xml:"object"`
		Plakalar []struct {
			Meta     []tmfMeta `xml:"metadata"`
			Ornekler []struct {
				Meta []tmfMeta `xml:"metadata"`
			} `xml:"model_instance"`
		} `xml:"plate"`
	}
	if xml.Unmarshal(b, &cfg) != nil {
		return a
	}
	for _, n := range cfg.Nesneler {
		a.nesneAd[n.ID] = metaAl(n.Meta, "name")
		for _, p := range n.Parcalar {
			a.parcaAd[p.ID] = metaAl(p.Meta, "name")
		}
	}
	for i, p := range cfg.Plakalar {
		no, err := strconv.Atoi(metaAl(p.Meta, "plater_id"))
		if err != nil || no <= 0 {
			no = i + 1
		}
		for _, o := range p.Ornekler {
			a.plaka[metaAl(o.Meta, "object_id")] = no
		}
	}
	return a
}

// xmlKacisCoz, öznitelik değerindeki &amp; gibi varlıkları çözer.
func xmlKacisCoz(s string) string { return html.UnescapeString(s) }
