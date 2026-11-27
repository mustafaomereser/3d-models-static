package stl

import (
	"archive/zip"
	"bytes"
	"math"
	"testing"
)

// tmfPaket, verilen dosyalardan bellekte bir 3MF (ZIP) paketi üretir.
func tmfPaket(t *testing.T, dosyalar map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for ad, icerik := range dosyalar {
		w, err := zw.Create(ad)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(icerik))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Tek üçgenlik nesne, ayrı dosyada; kök model onu bileşenle 2 kez çağırır
// (biri ötelenmiş, biri aynalı) ve yapı öğesi tümünü 10 mm yukarı taşır.
const tmfOrnekNesne = `<?xml version="1.0"?>
<model unit="millimeter" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
 <resources>
  <object id="1" type="model">
   <mesh>
    <vertices>
     <vertex x="0" y="0" z="0"/>
     <vertex x="1" y="0" z="0" />
     <vertex x='0' y='1' z='0'/>
    </vertices>
    <triangles><triangle v1="0" v2="1" v3="2"/></triangles>
   </mesh>
  </object>
 </resources>
</model>`

const tmfOrnekKok = `<?xml version="1.0"?>
<model unit="inch" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02" xmlns:p="http://schemas.microsoft.com/3dmanufacturing/production/2015/06">
 <resources>
  <object id="5" type="model">
   <components>
    <component p:path="/3D/Objects/o.model" objectid="1" transform="1 0 0 0 1 0 0 0 1 5 0 0"/>
    <component p:path="/3D/Objects/o.model" objectid="1" transform="-1 0 0 0 1 0 0 0 1 0 0 0"/>
   </components>
  </object>
 </resources>
 <build><item objectid="5" transform="1 0 0 0 1 0 0 0 1 0 0 10"/></build>
</model>`

const tmfRels = `<?xml version="1.0"?><Relationships><Relationship Target="/3D/3dmodel.model" Id="r0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/></Relationships>`

func TestTMFBilesenVeDonusum(t *testing.T) {
	veri := tmfPaket(t, map[string]string{
		"_rels/.rels":        tmfRels,
		"3D/3dmodel.model":   tmfOrnekKok,
		"3D/Objects/o.model": tmfOrnekNesne,
	})
	u, b, err := Coz(veri)
	if err != nil {
		t.Fatal(err)
	}
	if b != TMF || len(u) != 2 {
		t.Fatalf("biçim %v, üçgen %d", b, len(u))
	}
	inc := float32(25.4)
	// İlk üçgen: x+5, z+10 (inç → mm)
	if u[0].V[1] != [3]float32{6 * inc, 0, 10 * inc} {
		t.Fatalf("ötelenmiş tepe: %v", u[0].V[1])
	}
	// Aynalı üçgen: sarım ters çevrilmiş olmalı (normal yine +z)
	a, bb, c := u[1].V[0], u[1].V[1], u[1].V[2]
	nz := (bb[0]-a[0])*(c[1]-a[1]) - (bb[1]-a[1])*(c[0]-a[0])
	if nz <= 0 {
		t.Fatalf("aynalı üçgenin sarımı düzeltilmemiş: %v", u[1].V)
	}
	if math.Abs(float64(u[1].V[0][2]-10*inc)) > 1e-3 {
		t.Fatalf("z: %v", u[1].V[0])
	}
}

func TestTMFBozuk(t *testing.T) {
	veri := tmfPaket(t, map[string]string{"3D/3dmodel.model": `<model><build><item objectid="9"/></build></model>`})
	if _, _, err := Coz(veri); err == nil {
		t.Fatal("olmayan nesne için hata bekleniyordu")
	}
}

func TestMatrisBirlesim(t *testing.T) {
	a := matris{0, 1, 0, -1, 0, 0, 0, 0, 1, 1, 0, 0} // Z etrafında 90°, sonra x+1
	b := matris{1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 5}  // z+5
	c := a.sonra(b)
	x, y, z := c.uygula(1, 0, 0)
	x2, y2, z2 := a.uygula(1, 0, 0)
	x2, y2, z2 = b.uygula(x2, y2, z2)
	if x != x2 || y != y2 || z != z2 {
		t.Fatalf("birleşim %v,%v,%v != %v,%v,%v", x, y, z, x2, y2, z2)
	}
}
