package stl

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Bu dosya dilimleyici proje 3MF'i (Bambu Studio / Orca / Creality Print biçimi) yazar:
// plakalar, plakadaki konumlarıyla nesneler ve Metadata/project_settings.config içindeki
// dilimleyici ayarları. Dosya açıldığında nesneler aynı plakalarda, aynı yön ve konumda durur.

// TMFNesne, indeksli bir gövde: tepe koordinatları tabla koordinatındadır (mm, plaka sol ön köşe 0,0).
type TMFNesne struct {
	Ad       string
	Tepeler  [][3]float32
	Ucgenler [][3]int32
	Hacimler []TMFHacim // aynı nesnedeki ayar kutuları (modifier) ve çıkarılan hacimler
}

// TMFHacim, nesneye bağlı ek hacim: "modifier_part" (içindeki bölge Ayar ile basılır) ya da
// "negative_part" (dilimleyici bu hacmi gövdeden çıkarır). Tepeler tabla koordinatında.
type TMFHacim struct {
	Tur      string
	Ad       string
	Tepeler  [][3]float32
	Ucgenler [][3]int32
	Ayar     map[string]string
}

// KutuHacim, eksen hizalı kutuyu (iceDonuk: normaller içe) indeksli üçgenlere çevirir;
// ic != nil ise içinde ters yönlü ikinci kutu olan kabuk (dışı kapalı, ortası boş) üretir.
func KutuHacim(mn, mx [3]float32, ic *[2][3]float32) ([][3]float32, [][3]int32) {
	var t [][3]float32
	var u [][3]int32
	ekle := func(a, b [3]float32, ters bool) {
		o := int32(len(t))
		for i := 0; i < 8; i++ {
			s := [2][3]float32{a, b}
			t = append(t, [3]float32{s[i&1][0], s[(i>>1)&1][1], s[(i>>2)&1][2]})
		}
		for _, y := range [6][4]int32{{0, 2, 3, 1}, {4, 5, 7, 6}, {0, 1, 5, 4}, {2, 6, 7, 3}, {0, 4, 6, 2}, {1, 3, 7, 5}} {
			t1 := [3]int32{o + y[0], o + y[1], o + y[2]}
			t2 := [3]int32{o + y[0], o + y[2], o + y[3]}
			if ters {
				t1[1], t1[2] = t1[2], t1[1]
				t2[1], t2[2] = t2[2], t2[1]
			}
			u = append(u, t1, t2)
		}
	}
	ekle(mn, mx, false)
	if ic != nil {
		ekle(ic[0], ic[1], true)
	}
	return t, u
}

// TMFProje, yazılacak proje: plakalar (1'den başlayarak) ve ayarlar.
type TMFProje struct {
	Plakalar  [][]TMFNesne
	TablaW    float64        // plaka genişliği (plakalar dilimleyicideki gibi yan yana dizilir)
	TablaD    float64        // plaka derinliği
	Ayarlar   map[string]any // project_settings.config (nil: yazılmaz, dilimleyicinin seçili profili kullanılır)
	NesneAyar map[string]string
	Uygulama  string // Application metadata, ör. "Creality_Print V7.3.3.6461 Release"
}

// TMFProjeAyar, 3MF içindeki project_settings.config'i türleri koruyarak (dizi/metin) döndürür.
func TMFProjeAyar(veri []byte) map[string]any {
	zr, err := zip.NewReader(bytes.NewReader(veri), int64(len(veri)))
	if err != nil {
		return nil
	}
	var ham map[string]any
	uyg := ""
	for _, f := range zr.File {
		ad := strings.TrimPrefix(f.Name, "/")
		switch {
		case strings.EqualFold(ad, "Metadata/project_settings.config"):
			b, err := zipOku(f)
			if err != nil || json.Unmarshal(b, &ham) != nil {
				return nil
			}
		case strings.EqualFold(ad, "3D/3dmodel.model"):
			// Kaynak dilimleyicinin adı: dosya aynı uygulamada "kendi projesi" olarak açılsın
			r, err := f.Open()
			if err != nil {
				continue
			}
			bas := make([]byte, 4096)
			n, _ := io.ReadFull(r, bas)
			r.Close()
			bas = bas[:n]
			if i := bytes.Index(bas, []byte(`name="Application">`)); i >= 0 {
				bas = bas[i+len(`name="Application">`):]
				if j := bytes.IndexByte(bas, '<'); j >= 0 {
					uyg = html.UnescapeString(string(bas[:j]))
				}
			}
		}
	}
	if ham != nil && uyg != "" {
		ham["__uygulama"] = uyg
	}
	return ham
}

// plakaKolon, Bambu/Orca'nın plaka ızgarasındaki sütun sayısı (≈ √n).
func plakaKolon(n int) int {
	v := math.Sqrt(float64(n))
	r := math.Round(v)
	if v > r {
		return int(r) + 1
	}
	return max(1, int(r))
}

// TMFProjeYaz, projeyi w'ye ZIP olarak yazar.
func TMFProjeYaz(w io.Writer, p *TMFProje) error {
	zw := zip.NewWriter(w)
	zw.RegisterCompressor(zip.Deflate, func(o io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(o, flate.BestSpeed)
	})
	simdi := time.Now()
	dosya := func(ad string) (io.Writer, error) {
		return zw.CreateHeader(&zip.FileHeader{Name: ad, Method: zip.Deflate, Modified: simdi})
	}
	yaz := func(ad, icerik string) error {
		f, err := dosya(ad)
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, icerik)
		return err
	}
	uyg := p.Uygulama
	if uyg == "" {
		uyg = "BambuStudio-01.09.00.70"
	}
	tarih := simdi.Format("2006-01-02")

	if err := yaz("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
 <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
 <Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/>
 <Default Extension="png" ContentType="image/png"/>
 <Default Extension="gcode" ContentType="text/x.gcode"/>
</Types>
`); err != nil {
		return err
	}
	if err := yaz("_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
 <Relationship Target="/3D/3dmodel.model" Id="rel-1" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/>
</Relationships>
`); err != nil {
		return err
	}

	// Plaka konumları: sütun = i % kolon, satır = i / kolon; aralık plaka ölçüsünün 1/5'i
	kolon := plakaKolon(len(p.Plakalar))
	type hacimOge struct {
		id int
		h  TMFHacim
	}
	type oge struct {
		nesneID, parcaID int
		ad               string
		plaka            int
		tx, ty, tz       float64
		dosya            string
		hacimler         []hacimOge
	}
	var ogeler []oge
	id := 0
	for pi, pl := range p.Plakalar {
		ox := float64(pi%kolon) * p.TablaW * 1.2
		oy := -float64(pi/kolon) * p.TablaD * 1.2
		for _, n := range pl {
			if len(n.Ucgenler) == 0 {
				continue
			}
			// Nesne yerel koordinatı: XY merkez, Z tabanı 0; konum build öğesinin dönüşümünde
			mn := [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
			mx := [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
			for _, v := range n.Tepeler {
				for k := 0; k < 3; k++ {
					mn[k] = min(mn[k], v[k])
					mx[k] = max(mx[k], v[k])
				}
			}
			cx, cy, cz := (mn[0]+mx[0])/2, (mn[1]+mx[1])/2, mn[2]
			id++
			o := oge{parcaID: id, ad: n.Ad, plaka: pi + 1,
				tx: ox + float64(cx), ty: oy + float64(cy), tz: float64(cz),
				dosya: fmt.Sprintf("3D/Objects/object_%d.model", id)}
			for _, h := range n.Hacimler {
				id++
				o.hacimler = append(o.hacimler, hacimOge{id, h})
			}
			id++
			o.nesneID = id
			f, err := dosya(o.dosya)
			if err != nil {
				return err
			}
			mer := [3]float32{cx, cy, cz}
			bw := bufio.NewWriterSize(f, 1<<20)
			fmt.Fprint(bw, `<?xml version="1.0" encoding="UTF-8"?>
<model unit="millimeter" xml:lang="en-US" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02" xmlns:BambuStudio="http://schemas.bambulab.com/package/2021" xmlns:p="http://schemas.microsoft.com/3dmanufacturing/production/2015/06" requiredextensions="p">
 <metadata name="BambuStudio:3mfVersion">1</metadata>
 <resources>
`)
			meshYaz(bw, o.parcaID, n.Tepeler, n.Ucgenler, mer)
			for _, h := range o.hacimler {
				meshYaz(bw, h.id, h.h.Tepeler, h.h.Ucgenler, mer)
			}
			bw.WriteString(" </resources>\n <build/>\n</model>\n")
			if err := bw.Flush(); err != nil {
				return err
			}
			ogeler = append(ogeler, o)
		}
	}
	if len(ogeler) == 0 {
		return fmt.Errorf("3mf: yazılacak nesne yok")
	}

	// Ana model: bileşenler ve tabladaki konumları
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<model unit="millimeter" xml:lang="en-US" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02" xmlns:BambuStudio="http://schemas.bambulab.com/package/2021" xmlns:p="http://schemas.microsoft.com/3dmanufacturing/production/2015/06" requiredextensions="p">
`)
	fmt.Fprintf(&b, " <metadata name=\"Application\">%s</metadata>\n <metadata name=\"BambuStudio:3mfVersion\">1</metadata>\n", html.EscapeString(uyg))
	fmt.Fprintf(&b, " <metadata name=\"CreationDate\">%s</metadata>\n <metadata name=\"ModificationDate\">%s</metadata>\n <resources>\n", tarih, tarih)
	for _, o := range ogeler {
		fmt.Fprintf(&b, "  <object id=\"%d\" p:UUID=\"%s\" type=\"model\">\n   <components>\n", o.nesneID, uuid(o.nesneID, 1))
		bilesen := func(pid int) {
			fmt.Fprintf(&b, "    <component p:path=\"/%s\" objectid=\"%d\" p:UUID=\"%s\" transform=\"1 0 0 0 1 0 0 0 1 0 0 0\"/>\n", o.dosya, pid, uuid(pid, 2))
		}
		bilesen(o.parcaID)
		for _, h := range o.hacimler {
			bilesen(h.id)
		}
		b.WriteString("   </components>\n  </object>\n")
	}
	fmt.Fprintf(&b, " </resources>\n <build p:UUID=\"%s\">\n", uuid(0, 3))
	for _, o := range ogeler {
		fmt.Fprintf(&b, "  <item objectid=\"%d\" p:UUID=\"%s\" transform=\"1 0 0 0 1 0 0 0 1 %s %s %s\" printable=\"1\"/>\n",
			o.nesneID, uuid(o.nesneID, 4), sayi(o.tx), sayi(o.ty), sayi(o.tz))
	}
	b.WriteString(" </build>\n</model>\n")
	if err := yaz("3D/3dmodel.model", b.String()); err != nil {
		return err
	}
	b.Reset()
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
`)
	for i, o := range ogeler {
		fmt.Fprintf(&b, " <Relationship Target=\"/%s\" Id=\"rel-%d\" Type=\"http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel\"/>\n", o.dosya, i+1)
	}
	b.WriteString("</Relationships>\n")
	if err := yaz("3D/_rels/3dmodel.model.rels", b.String()); err != nil {
		return err
	}

	// Nesne ve plaka bilgisi (+ ayar dosyası yoksa nesne başına işlem ayarları)
	b.Reset()
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<config>\n")
	anahtarlar := make([]string, 0, len(p.NesneAyar))
	for k := range p.NesneAyar {
		anahtarlar = append(anahtarlar, k)
	}
	sort.Strings(anahtarlar)
	for _, o := range ogeler {
		ad := html.EscapeString(o.ad)
		fmt.Fprintf(&b, "  <object id=\"%d\">\n    <metadata key=\"name\" value=\"%s\"/>\n    <metadata key=\"extruder\" value=\"1\"/>\n", o.nesneID, ad)
		for _, k := range anahtarlar {
			fmt.Fprintf(&b, "    <metadata key=\"%s\" value=\"%s\"/>\n", html.EscapeString(k), html.EscapeString(p.NesneAyar[k]))
		}
		fmt.Fprintf(&b, "    <part id=\"%d\" subtype=\"normal_part\">\n      <metadata key=\"name\" value=\"%s\"/>\n      <metadata key=\"matrix\" value=\"1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1\"/>\n    </part>\n", o.parcaID, ad)
		for _, h := range o.hacimler {
			fmt.Fprintf(&b, "    <part id=\"%d\" subtype=\"%s\">\n      <metadata key=\"name\" value=\"%s\"/>\n      <metadata key=\"matrix\" value=\"1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1\"/>\n", h.id, h.h.Tur, html.EscapeString(h.h.Ad))
			ks := make([]string, 0, len(h.h.Ayar))
			for k := range h.h.Ayar {
				ks = append(ks, k)
			}
			sort.Strings(ks)
			for _, k := range ks {
				fmt.Fprintf(&b, "      <metadata key=\"%s\" value=\"%s\"/>\n", html.EscapeString(k), html.EscapeString(h.h.Ayar[k]))
			}
			b.WriteString("    </part>\n")
		}
		b.WriteString("  </object>\n")
	}
	for pi := range p.Plakalar {
		fmt.Fprintf(&b, "  <plate>\n    <metadata key=\"plater_id\" value=\"%d\"/>\n    <metadata key=\"plater_name\" value=\"\"/>\n    <metadata key=\"locked\" value=\"false\"/>\n", pi+1)
		for _, o := range ogeler {
			if o.plaka == pi+1 {
				fmt.Fprintf(&b, "    <model_instance>\n      <metadata key=\"object_id\" value=\"%d\"/>\n      <metadata key=\"instance_id\" value=\"0\"/>\n    </model_instance>\n", o.nesneID)
			}
		}
		b.WriteString("  </plate>\n")
	}
	b.WriteString("  <assemble>\n")
	for _, o := range ogeler {
		fmt.Fprintf(&b, "   <assemble_item object_id=\"%d\" instance_id=\"0\" transform=\"1 0 0 0 1 0 0 0 1 %s %s %s\" offset=\"0 0 0\" />\n", o.nesneID, sayi(o.tx), sayi(o.ty), sayi(o.tz))
	}
	b.WriteString("  </assemble>\n</config>\n")
	if err := yaz("Metadata/model_settings.config", b.String()); err != nil {
		return err
	}

	if p.Ayarlar != nil {
		j, err := json.MarshalIndent(p.Ayarlar, "", "    ")
		if err != nil {
			return err
		}
		if err := yaz("Metadata/project_settings.config", string(j)); err != nil {
			return err
		}
	}
	return zw.Close()
}

// meshYaz, tek bir <object> mesh bloğunu yazar (merkez çıkarılarak).
func meshYaz(bw *bufio.Writer, id int, tepeler [][3]float32, ucgenler [][3]int32, mer [3]float32) {
	fmt.Fprintf(bw, "  <object id=\"%d\" p:UUID=\"%s\" type=\"model\">\n   <mesh>\n    <vertices>\n", id, uuid(id, 5))
	tmp := make([]byte, 0, 96)
	for _, v := range tepeler {
		tmp = append(tmp[:0], `     <vertex x="`...)
		tmp = strconv.AppendFloat(tmp, float64(v[0]-mer[0]), 'g', 9, 32)
		tmp = append(tmp, `" y="`...)
		tmp = strconv.AppendFloat(tmp, float64(v[1]-mer[1]), 'g', 9, 32)
		tmp = append(tmp, `" z="`...)
		tmp = strconv.AppendFloat(tmp, float64(v[2]-mer[2]), 'g', 9, 32)
		tmp = append(tmp, "\"/>\n"...)
		bw.Write(tmp)
	}
	bw.WriteString("    </vertices>\n    <triangles>\n")
	for _, u := range ucgenler {
		tmp = append(tmp[:0], `     <triangle v1="`...)
		tmp = strconv.AppendInt(tmp, int64(u[0]), 10)
		tmp = append(tmp, `" v2="`...)
		tmp = strconv.AppendInt(tmp, int64(u[1]), 10)
		tmp = append(tmp, `" v3="`...)
		tmp = strconv.AppendInt(tmp, int64(u[2]), 10)
		tmp = append(tmp, "\"/>\n"...)
		bw.Write(tmp)
	}
	bw.WriteString("    </triangles>\n   </mesh>\n  </object>\n")
}

func sayi(f float64) string { return strconv.FormatFloat(f, 'f', 4, 64) }

// uuid, belirlenimci (deterministik) bir UUID metni üretir.
func uuid(id, tur int) string {
	return fmt.Sprintf("%08x-%04x-4000-8000-%012x", id, tur, id*16+tur)
}
