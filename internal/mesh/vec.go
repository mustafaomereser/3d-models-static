package mesh

import "math"

// Vec3, 3 boyutlu vektör (mm cinsinden koordinat veya yön).
type Vec3 [3]float64

func (a Vec3) Add(b Vec3) Vec3      { return Vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a Vec3) Sub(b Vec3) Vec3      { return Vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a Vec3) Scale(s float64) Vec3 { return Vec3{a[0] * s, a[1] * s, a[2] * s} }
func (a Vec3) Dot(b Vec3) float64   { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a Vec3) Len() float64         { return math.Sqrt(a.Dot(a)) }

// Cross, vektörel çarpım.
func (a Vec3) Cross(b Vec3) Vec3 {
	return Vec3{
		a[1]*b[2] - a[2]*b[1],
		a[2]*b[0] - a[0]*b[2],
		a[0]*b[1] - a[1]*b[0],
	}
}

// Norm, birim vektör döndürür; sıfır vektör için sıfır döner.
func (a Vec3) Norm() Vec3 {
	l := a.Len()
	if l == 0 {
		return Vec3{}
	}
	return a.Scale(1 / l)
}

// MinV, bileşen bazında minimum. math.Min NaN/±0 kontrolü yaptığı için
// sıcak döngülerde yavaştır; burada düz karşılaştırma kullanılır.
func MinV(a, b Vec3) Vec3 {
	if b[0] < a[0] {
		a[0] = b[0]
	}
	if b[1] < a[1] {
		a[1] = b[1]
	}
	if b[2] < a[2] {
		a[2] = b[2]
	}
	return a
}

// MaxV, bileşen bazında maksimum (düz karşılaştırma).
func MaxV(a, b Vec3) Vec3 {
	if b[0] > a[0] {
		a[0] = b[0]
	}
	if b[1] > a[1] {
		a[1] = b[1]
	}
	if b[2] > a[2] {
		a[2] = b[2]
	}
	return a
}
