import * as THREE from 'three';
import { OrbitControls } from 'three/addons/OrbitControls.js';

// === Durum ve DOM Başla ===
const $ = (id) => document.getElementById(id);

const durum = {
  model: null,          // sunucudan gelen özet (id, topo, min, max, parcalar...)
  ucgenSayisi: 0,
  tepeKonum: null,      // Float32Array, indeksli tepe konumları
  pozisyon: null,       // Float32Array, indekssiz (üçgen başına 9) konumlar
  alanlar: null,        // Float32Array, üçgen alanları (mm²)
  normaller: null,      // Float32Array, üçgen normalleri (3 × üçgen)
  ucgenParca: null,     // Uint16/32Array, üçgen → parça indeksi
  kalinlik: null,       // Float32Array, üçgen başına mm (<0 = ölçülemedi / iç yüz)
  analizBilgi: null,
  esik: 1.6,
  aci: 150,
  renkModu: 'kalinlik',
  akis: null,
  seciliIsaret: null,
  baskiYonu: [0, 0, 1], // katman normali (model koordinatında yukarı)
  yonAday: null,        // uygulanmış öneri (rapor için)
  yonOnerileri: [],
  parcaGorunur: [],
  seciliParca: -1,
  yukler: [],           // {ad, uc, kok, yonTip, kuvvet, yuzeyN}
  seciliYuk: -1,
  yukDegerlendirme: null,
  malzeme: 'PETG',
  kullanimIsi: 50,
  secMod: null,         // 'yukUc' | 'yukKok' | 'tabla'
  bekleyenYuk: null,
  seciliInce: -1,
  seciliKose: -1,
  gecmis: [],           // geri al için önceki model özetleri
  duzenlemeler: [],     // uygulanan düzenleme açıklamaları
};
// Durum ve DOM Bitir

// === Sahne Kurulumu Başla ===
const tuval = $('tuval');
const renderer = new THREE.WebGLRenderer({ canvas: tuval, antialias: true, alpha: true });
renderer.setClearColor(0x000000, 0); // arka plan CSS gradyanından gelir
renderer.setPixelRatio(Math.min(window.devicePixelRatio, 2));

const sahne = new THREE.Scene();
const kamera = new THREE.PerspectiveCamera(40, 1, 0.1, 10000);
kamera.up.set(0, 0, 1); // STL'de Z yukarı
kamera.position.set(180, -220, 160);

const kontrol = new OrbitControls(kamera, tuval);
kontrol.enableDamping = true;
kontrol.dampingFactor = 0.12;

sahne.add(new THREE.HemisphereLight(0xdfe8ff, 0x20242a, 1.6));
const isik1 = new THREE.DirectionalLight(0xffffff, 1.6);
isik1.position.set(1, -1.4, 2);
sahne.add(isik1);
const isik2 = new THREE.DirectionalLight(0xffffff, 0.5);
isik2.position.set(-1.5, 1, -0.5);
sahne.add(isik2);

// Model grubu: baskı yönüne göre döndürülür ve tablaya (min z = 0) oturtulur.
// Sunucudan gelen tüm koordinatlar (bölgeler, kenarlar, yükler) bu grubun içine eklenir.
const modelGrup = new THREE.Group();
sahne.add(modelGrup);
const yukGrup = new THREE.Group();
modelGrup.add(yukGrup);

let tabla = null;
let modelMesh = null;
let koseCizgi = null;
const gizliMalzeme = new THREE.MeshBasicMaterial({ visible: false });
// Seçili parça dışındakiler: soluk, yarı saydam
const solukMalzeme = new THREE.MeshStandardMaterial({ color: 0x5b6472, transparent: true, opacity: 0.18, depthWrite: false, side: THREE.DoubleSide });

function tablaKur(boyut) {
  if (tabla) sahne.remove(tabla);
  const adim = boyut > 400 ? 50 : boyut > 120 ? 10 : 5;
  const n = Math.ceil(boyut / adim) * 2;
  tabla = new THREE.GridHelper(n * adim, n, 0x3a4250, 0x232830);
  tabla.rotation.x = Math.PI / 2;
  tabla.visible = $('tablaGoster').checked;
  sahne.add(tabla);
}
tablaKur(200);

function boyutla() {
  const k = tuval.parentElement.getBoundingClientRect();
  renderer.setSize(k.width, k.height, false);
  kamera.aspect = k.width / Math.max(k.height, 1);
  kamera.updateProjectionMatrix();
}
new ResizeObserver(boyutla).observe(tuval.parentElement);
boyutla();

function ciz() {
  kontrol.update();
  renderer.render(sahne, kamera);
  requestAnimationFrame(ciz);
}
requestAnimationFrame(ciz);
// Sahne Kurulumu Bitir

// === Yardımcılar Başla ===
const fmt = (v, b = 2) => Number(v).toLocaleString('tr-TR', { minimumFractionDigits: b, maximumFractionDigits: b });
const tamSayi = (v) => Number(v).toLocaleString('tr-TR');
const kacis = (s) => String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

// bildirim: sol altta yığılan, kendiliğinden kapanan bildirim (en çok 4 tane)
function bildirim(mesaj, tur, sure) {
  const kap = $('bildirimler');
  const d = document.createElement('div');
  d.className = `bildirim ${tur}`;
  d.innerHTML = `<span></span><button title="Kapat">×</button>`;
  d.firstChild.textContent = mesaj;
  const kapat = () => d.remove();
  d.querySelector('button').onclick = kapat;
  kap.prepend(d);
  while (kap.children.length > 4) kap.lastChild.remove();
  setTimeout(kapat, sure);
}
const hataGoster = (mesaj) => bildirim(mesaj, 'hata', 8000);
const bilgiGoster = (mesaj) => bildirim(mesaj, 'bilgi', 6000);

// Durum çubuğu: süren işler sayılır; hepsi bitince "Hazır"
const isler = new Map();
let isNo = 0;
function isBaslat(metin) {
  const id = ++isNo;
  isler.set(id, metin);
  durumCubuguYaz();
  return () => { isler.delete(id); durumCubuguYaz(); };
}
function isGuncelle(metin) {
  const son = [...isler.keys()].pop();
  if (son) { isler.set(son, metin); durumCubuguYaz(); }
}
function durumCubuguYaz() {
  const m = [...isler.values()];
  $('sbDurum').classList.toggle('mesgul', m.length > 0);
  $('sbDurumMetin').textContent = m.length ? m[m.length - 1] + (m.length > 1 ? ` (+${m.length - 1})` : '') : 'Hazır';
}

// Sekme rozeti: sayı 0 ise gizlenir
function rozetYaz(id, sayi, tur = '') {
  const r = $(id);
  r.hidden = !sayi;
  r.textContent = typeof sayi === 'string' ? sayi : sayi > 99 ? '99+' : sayi;
  r.className = `sekme-rozet ${tur}`;
}

function geciktir(fn, ms) {
  let z;
  return (...a) => { clearTimeout(z); z = setTimeout(() => fn(...a), ms); };
}

async function jsonAl(url, govde, yontem) {
  const secenek = govde === undefined ? {} : {
    method: yontem || 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(govde),
  };
  const r = await fetch(url, secenek);
  const j = await r.json().catch(() => ({ hata: r.statusText }));
  if (!r.ok) throw new Error(j.hata || r.statusText);
  return j;
}

const v3 = (a) => new THREE.Vector3(a[0], a[1], a[2]);
const kosegen = (tumu = false) => {
  if (!durum.model) return 100;
  if (tumu) { const [a, b] = [durum.model.min, durum.model.max]; return Math.hypot(b[0] - a[0], b[1] - a[1], b[2] - a[2]); }
  // Parça seçiliyse onun boyutu: ok, işaret ve kamera mesafeleri parçaya göre ölçeklenir
  const sp = durum.model.parcalar?.[durum.seciliParca];
  const [x0, y0, z0] = sp ? sp.min : durum.model.min, [x1, y1, z1] = sp ? sp.max : durum.model.max;
  return Math.hypot(x1 - x0, y1 - y0, z1 - z0);
};

function yonAdi(u) {
  const ad = ['X', 'Y', 'Z'];
  for (let i = 0; i < 3; i++) {
    if (Math.abs(u[i]) > 0.999) return `${u[i] > 0 ? '+' : '−'}${ad[i]}`;
  }
  return `(${u.map((x) => fmt(x, 2)).join('; ')})`;
}

// Sunucu isteklerinde ortak gövde
function ortakIstek() {
  return {
    esik: durum.esik,
    koseAci: durum.aci,
    parca: durum.seciliParca,
    yukler: durum.yukler.map((y) => ({ ad: y.ad, uc: y.uc, kok: y.kok, yon: yukYonu(y), kuvvet: y.kuvvet, kirik: !!y.kirik })),
    baskiYonu: durum.baskiYonu,
    malzeme: durum.malzeme,
    kullanimIsi: durum.kullanimIsi,
  };
}
// Yardımcılar Bitir

// === Dosya Yükleme Başla ===
for (const id of ['dosyaGirdi', 'dosyaGirdi2']) {
  $(id).addEventListener('change', (e) => {
    const f = e.target.files[0];
    if (f) dosyaYukle(f);
    e.target.value = '';
  });
}

let surukleSayac = 0;
window.addEventListener('dragenter', (e) => { e.preventDefault(); surukleSayac++; $('surukle').hidden = false; });
window.addEventListener('dragleave', () => { if (--surukleSayac <= 0) { surukleSayac = 0; $('surukle').hidden = true; } });
window.addEventListener('dragover', (e) => e.preventDefault());
window.addEventListener('drop', (e) => {
  e.preventDefault();
  surukleSayac = 0;
  $('surukle').hidden = true;
  const f = e.dataTransfer.files[0];
  if (f) dosyaYukle(f);
});

function yukGoster(metin, oran) {
  $('yukleniyor').hidden = false;
  $('yukMetin').textContent = metin;
  $('yukCubuk').style.width = oran == null ? '100%' : `${Math.round(oran * 100)}%`;
}

function dosyaYukle(dosya) {
  if (durum.akis) { durum.akis.close(); durum.akis = null; }
  yukGoster(`Gönderiliyor: ${dosya.name}`, 0);
  const bitir = isBaslat(`Açılıyor: ${dosya.name}`);
  const xhr = new XMLHttpRequest();
  xhr.onloadend = bitir;
  xhr.open('POST', `/api/model?ad=${encodeURIComponent(dosya.name)}`);
  xhr.upload.onprogress = (e) => {
    if (e.lengthComputable) yukGoster(`Gönderiliyor: ${dosya.name}`, e.loaded / e.total);
    if (e.loaded === e.total) yukGoster(/\.(gcode|gco)$/i.test(dosya.name) ? 'G-code basılan hacme çevriliyor…' : 'Model çözülüyor, parçalar ayrıştırılıyor…', null);
  };
  xhr.onerror = () => { $('yukleniyor').hidden = true; hataGoster('Sunucuya ulaşılamadı.'); };
  xhr.onload = async () => {
    let j;
    try { j = JSON.parse(xhr.responseText); } catch { j = { hata: xhr.statusText }; }
    if (xhr.status !== 200) { $('yukleniyor').hidden = true; hataGoster(`Yüklenemedi: ${j.hata}`); return; }
    // Yeni dosya: oturum durumunu sıfırla
    durum.gecmis = [];
    durum.duzenlemeler = [];
    durum.yukler = [];
    durum.yukDegerlendirme = null;
    durum.baskiYonu = [0, 0, 1];
    durum.yonAday = null;
    durum.yonOnerileri = [];
    await modelYukle(j);
  };
  xhr.send(dosya);
}

// modelYukle, bir model özetinin geometrisini alıp sahneyi kurar ve analizleri başlatır.
async function modelYukle(ozet) {
  history.replaceState(null, "", `#model=${ozet.id}`);
  try {
    yukGoster('Geometri alınıyor…', null);
    await modelAc(ozet);
  } catch (err) {
    hataGoster(`Model açılamadı: ${err.message}`);
    return;
  } finally {
    $('yukleniyor').hidden = true;
  }
  kalinlikCalistir();
  koseleriGetir();
  yukleriCiz();
  yukListeYaz();
  gecmisYaz();
  yonListeYaz();
}
// Dosya Yükleme Bitir

// === Model Oluşturma Başla ===
async function modelAc(ozet) {
  const r = await fetch(`/api/model/${ozet.id}/geometri`);
  if (!r.ok) throw new Error('geometri alınamadı (model sunucu belleğinden düşmüş olabilir)');
  const tampon = await r.arrayBuffer();
  const g = new DataView(tampon);
  const nv = g.getUint32(0, true), nt = g.getUint32(4, true);
  const konum = new Float32Array(tampon, 8, nv * 3);
  const indeks = new Uint32Array(tampon, 8 + nv * 12, nt * 3);

  // İndekssiz geometri: her üçgen kendi rengini alır (yüz başına keskin ısı haritası).
  const poz = new Float32Array(nt * 9);
  const alan = new Float32Array(nt);
  const nrm = new Float32Array(nt * 3);
  for (let t = 0; t < nt; t++) {
    const a = indeks[t * 3] * 3, b = indeks[t * 3 + 1] * 3, c = indeks[t * 3 + 2] * 3;
    const o = t * 9;
    poz[o] = konum[a]; poz[o + 1] = konum[a + 1]; poz[o + 2] = konum[a + 2];
    poz[o + 3] = konum[b]; poz[o + 4] = konum[b + 1]; poz[o + 5] = konum[b + 2];
    poz[o + 6] = konum[c]; poz[o + 7] = konum[c + 1]; poz[o + 8] = konum[c + 2];
    const ux = poz[o + 3] - poz[o], uy = poz[o + 4] - poz[o + 1], uz = poz[o + 5] - poz[o + 2];
    const vx = poz[o + 6] - poz[o], vy = poz[o + 7] - poz[o + 1], vz = poz[o + 8] - poz[o + 2];
    const cx = uy * vz - uz * vy, cy = uz * vx - ux * vz, cz = ux * vy - uy * vx;
    const l = Math.hypot(cx, cy, cz);
    alan[t] = 0.5 * l;
    if (l > 0) { nrm[t * 3] = cx / l; nrm[t * 3 + 1] = cy / l; nrm[t * 3 + 2] = cz / l; }
  }
  const geo = new THREE.BufferGeometry();
  geo.setAttribute('position', new THREE.BufferAttribute(poz, 3));
  geo.setAttribute('color', new THREE.BufferAttribute(new Float32Array(nt * 9), 3));
  // Yüz normalleri zaten hesaplandı: computeVertexNormals yerine doğrudan yazılır (milyonlarca üçgende hızlı)
  const nAttr = new Float32Array(nt * 9);
  for (let t = 0; t < nt; t++) {
    const x = nrm[t * 3], y = nrm[t * 3 + 1], z = nrm[t * 3 + 2], o = t * 9;
    nAttr[o] = nAttr[o + 3] = nAttr[o + 6] = x;
    nAttr[o + 1] = nAttr[o + 4] = nAttr[o + 7] = y;
    nAttr[o + 2] = nAttr[o + 5] = nAttr[o + 8] = z;
  }
  geo.setAttribute('normal', new THREE.BufferAttribute(nAttr, 3));
  geo.computeBoundingSphere();

  // Parçalar: her parça ayrı grup; gizlenen parça görünmez malzeme alır
  const parcalar = ozet.parcalar || [];
  const ucgenParca = parcalar.length > 65535 ? new Uint32Array(nt) : new Uint16Array(nt);
  parcalar.forEach((p, i) => {
    geo.addGroup(p.bas * 3, (p.son - p.bas) * 3, i);
    ucgenParca.fill(i, p.bas, p.son);
  });

  modelTemizle();
  durum.model = ozet;
  durum.ucgenSayisi = nt;
  durum.alanlar = alan;
  durum.normaller = nrm;
  durum.pozisyon = poz;
  durum.kalinlik = null;
  durum.tepeKonum = konum;
  durum.ucgenParca = ucgenParca;
  // Tepe → parça (köşe çizgilerini parçaya göre süzmek için)
  const tepeParca = new Uint16Array(nv);
  for (let t = 0; t < nt; t++) {
    const pi = ucgenParca[t];
    tepeParca[indeks[t * 3]] = pi; tepeParca[indeks[t * 3 + 1]] = pi; tepeParca[indeks[t * 3 + 2]] = pi;
  }
  durum.tepeParca = tepeParca;
  durum.parcaGorunur = parcalar.map(() => true);
  durum.seciliParca = -1;
  durum.seciliInce = durum.seciliKose = -1;

  const mat = new THREE.MeshStandardMaterial({
    vertexColors: true, roughness: 0.62, metalness: 0.05, side: THREE.DoubleSide,
    polygonOffset: true, polygonOffsetFactor: 1, polygonOffsetUnits: 1,
    wireframe: $('telKafes').checked,
  });
  modelMesh = new THREE.Mesh(geo, parcalar.length ? parcalar.map(() => mat) : mat);
  modelMesh.userData.anaMalzeme = mat;
  modelGrup.add(modelMesh);

  yonUygula(durum.baskiYonu, false);
  kameraSifirla();
  renkle();
  modelBilgiYaz(ozet);
  document.body.classList.remove('modelsiz');
  $('dosyaAdi').textContent = ozet.ad || 'model.stl';
  $('dosyaBicim').hidden = false;
  $('dosyaBicim').textContent = /\.(gcode|gco)/i.test(ozet.ad || '') ? 'G-code' : ({ ikili: 'STL', ascii: 'STL ASCII', '3mf': '3MF' }[ozet.bicim] || ozet.bicim);
  {
    const [x0, y0, z0] = ozet.min, [x1, y1, z1] = ozet.max;
    $('sbModel').textContent = `${tamSayi(nt)} üçgen · ${fmt(x1 - x0, 1)} × ${fmt(y1 - y0, 1)} × ${fmt(z1 - z0, 1)} · ${fmt(ozet.topo.hacimMM3 / 1000, 1)} cm³`;
  }
  secimDurumYaz();
  for (const id of ['kalinlikDugme', 'yonOner', 'yukEkle', 'kirikIsaretle', 'dusmeHesapla', 'disaAktar', 'otomatikAc']) $(id).disabled = false;
  profilGetir();
  $('geriAl').disabled = durum.gecmis.length === 0;
}

function modelTemizle() {
  for (const n of [modelMesh, koseCizgi, durum.seciliIsaret]) {
    if (!n) continue;
    modelGrup.remove(n);
    n.geometry?.dispose();
  }
  if (modelMesh) modelMesh.userData.anaMalzeme?.dispose();
  koseCizgi?.material?.dispose();
  durum.seciliIsaret?.material?.dispose();
  modelMesh = koseCizgi = durum.seciliIsaret = null;
  $('kalinlikOzet').hidden = true;
  $('lejant').hidden = true;
  $('inceBaslik').hidden = true;
  $('inceListe').innerHTML = '';
  $('koseListe').innerHTML = '';
  $('koseOzet').hidden = true;
  $('yukSonuc').innerHTML = '';
  for (const id of ['kalinlastirSecili', 'kalinlastirTumu', 'takviyeSecili', 'takviyeTumu']) $(id).disabled = true;
}

function kameraSifirla() {
  if (!durum.model) return;
  const boy = kosegen(varsayilanYon());
  modelGrup.updateMatrixWorld(true);
  // yonUygula sahnedeki (seçili parça ya da tüm model) yüksekliği kaydeder; model XY merkezde, tablada
  const h = durum.sahneYukseklik ? durum.sahneYukseklik / 2 : boy / 3;
  kontrol.target.set(0, 0, h);
  kamera.near = boy / 500;
  kamera.far = boy * 50;
  kamera.updateProjectionMatrix();
  kamera.position.set(boy * 0.75, -boy * 1.0, h + boy * 0.7);
  kontrol.update();
}
// Model Oluşturma Bitir

// === Model Bilgi ve Parçalar Başla ===
function modelBilgiYaz(o) {
  const t = o.topo;
  const [x0, y0, z0] = o.min, [x1, y1, z1] = o.max;
  const satirlar = [
    ['Biçim', { ikili: 'İkili STL', ascii: 'ASCII STL', '3mf': '3MF' }[o.bicim] || o.bicim],
    ['Üçgen', tamSayi(t.ucgenSayisi)],
    ['Boyut', `${fmt(x1 - x0, 1)} × ${fmt(y1 - y0, 1)} × ${fmt(z1 - z0, 1)} mm`],
    ['Hacim', `${fmt(t.hacimMM3 / 1000, 2)} cm³`],
    ['Parça / kabuk', `${t.parcaSayisi} / ${t.kabukSayisi}`],
    ['Kapalı (watertight)', t.kapali ? '<span class="rozet iyi">Evet</span>' : '<span class="rozet kotu">Hayır</span>'],
  ];
  if (!t.kapali) {
    satirlar.push(['Açık kenar', tamSayi(t.acikKenar)]);
    satirlar.push(['Manifold dışı kenar', tamSayi(t.manifoldDisiKenar)]);
    satirlar.push(['Yönü tutarsız kenar', tamSayi(t.yonTutarsizKenar)]);
  }
  const dl = $('modelBilgi');
  dl.innerHTML = satirlar.map(([a, b]) => `<dt>${a}</dt><dd>${b}</dd>`).join('');
  dl.hidden = false;
  $('modelBos').hidden = true;

  const u = [];
  if (!t.kapali) u.push('Mesh kapalı değil: açık yüzeylerde kalınlık ölçülemeyebilir (gri). Dilimleyicide de sorun çıkarabilir; onarım önerilir.');
  if (t.tersCevrildi) u.push(['bilgi-not', 'Bazı kabukların normalleri ters bakıyordu; otomatik düzeltildi.']);
  if (t.dejenereUcgen > 0) u.push(['bilgi-not', `${tamSayi(t.dejenereUcgen)} dejenere üçgen atıldı.`]);
  if (t.kabukSayisi > t.parcaSayisi) u.push(['bilgi-not', `${t.kabukSayisi - t.parcaSayisi} iç boşluk / gömülü kabuk ilgili parçaya bağlandı.`]);
  $('modelUyari').innerHTML = u.map((x) => Array.isArray(x) ? `<li class="${x[0]}">${x[1]}</li>` : `<li>${x}</li>`).join('');
  parcaListeYaz();
}

const simge = (ad, sinif = '') => `<svg class="ik ${sinif}"><use href="#i-${ad}"/></svg>`;

function parcaListeYaz() {
  const p = durum.model?.parcalar || [];
  $('parcaBaslik').textContent = p.length ? `${p.length}` : '';
  const ol = $('parcaListe');
  ol.innerHTML = '';
  if (!p.length) { ol.innerHTML = '<li class="agac-bos">Model yok</li>'; return; }
  if (p.length > 1) {
    const tumu = document.createElement('li');
    tumu.className = 'tumu';
    tumu.innerHTML = `${simge('kupler')}<span class="ad">${kacis(durum.model.ad || 'Tüm plaka')}</span><span class="yan">tümü</span>`;
    tumu.classList.toggle('secili', durum.seciliParca < 0);
    tumu.onclick = () => parcaSec(-1);
    tumu.oncontextmenu = (e) => { e.preventDefault(); baglamMenuAc(e.clientX, e.clientY, null); };
    ol.appendChild(tumu);
  }
  p.forEach((x, i) => {
    const li = document.createElement('li');
    li.classList.toggle('secili', durum.seciliParca === i || p.length === 1);
    li.classList.toggle('gizli', !durum.parcaGorunur[i]);
    const [a, b] = [x.min, x.max];
    li.title = `${fmt(b[0] - a[0], 1)} × ${fmt(b[1] - a[1], 1)} × ${fmt(b[2] - a[2], 1)} mm · ${tamSayi(x.ucgenSayisi)} üçgen${x.kabukSayisi > 1 ? ` · ${x.kabukSayisi} kabuk` : ''}`;
    li.innerHTML = `${simge('kup')}<span class="ad">Parça ${x.no}${x.kapali ? '' : ' <span class="rozet orta">açık</span>'}</span>` +
      `<span class="yan">${fmt(x.hacimMM3 / 1000, 1)} cm³</span>` +
      `<button class="goz" title="Göster / gizle (H)">${simge(durum.parcaGorunur[i] ? 'goz' : 'goz-kapali')}</button>`;
    li.querySelector('.goz').onclick = (e) => { e.stopPropagation(); parcaGizle(i, durum.parcaGorunur[i]); };
    li.onclick = () => parcaSec(i);
    li.oncontextmenu = (e) => { e.preventDefault(); if (durum.seciliParca !== i) parcaSec(i); baglamMenuAc(e.clientX, e.clientY, { parca: i }); };
    ol.appendChild(li);
  });
}

function parcaGizle(i, gizle) {
  durum.parcaGorunur[i] = !gizle;
  parcaListeYaz();
  parcaGorunurluk();
}

function yalnizGoster(i) {
  durum.parcaGorunur = durum.parcaGorunur.map((_, j) => j === i);
  parcaListeYaz();
  parcaGorunurluk();
}

function tumunuGoster() {
  durum.parcaGorunur = durum.parcaGorunur.map(() => true);
  parcaListeYaz();
  parcaGorunurluk();
}

function secimDurumYaz() {
  const p = durum.model?.parcalar?.[durum.seciliParca];
  $('sbSecim').textContent = p ? `Seçili: Parça ${p.no} · ${fmt(p.hacimMM3 / 1000, 1)} cm³` : (durum.model?.parcalar?.length > 1 ? 'Seçili: tüm plaka' : '');
}

// parcaSec: parçayı seçer (i < 0: tümü). Seçili parça öne çıkar, diğerleri soluklaşır;
// baskı yönü, yön önerisi ve düşme testi seçili parçaya uygulanır.
function parcaSec(i) {
  durum.seciliParca = i;
  parcaListeYaz();
  parcaGorunurluk();
  secimDurumYaz();
  if (durum.koseVeri) koseCiz(durum.koseVeri);
  // Varsayılan yönde sahne yerinde kalır (kamera zıplamaz); döndürülmüşse seçili parça tablaya oturur
  const varsayilan = varsayilanYon();
  yonUygula(durum.baskiYonu, !varsayilan);
  const p = durum.model?.parcalar?.[i];
  if (p) {
    const [a, b] = [p.min, p.max];
    bolgeyeOdaklan({ merkez: [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2], min: a, max: b }, 0x3b9eff, false);
  } else {
    isaretTemizle();
  }
}

const varsayilanYon = () => durum.baskiYonu[2] > 0.9999;

function parcaGorunurluk() {
  if (!modelMesh || !Array.isArray(modelMesh.material)) return;
  const s = durum.seciliParca;
  modelMesh.material = durum.parcaGorunur.map((g, i) => {
    if (!g) return gizliMalzeme;
    if (s >= 0 && i !== s) {
      // Varsayılan yönde bağlam için soluk; parça döndürülmüşse diğerleri havada kalacağı için gizli
      const varsayilan = durum.baskiYonu[2] > 0.9999;
      return varsayilan ? solukMalzeme : gizliMalzeme;
    }
    return modelMesh.userData.anaMalzeme;
  });
}
// Model Bilgi ve Parçalar Bitir

// === Baskı Yönü Başla ===
// yonUygula: katman normali u'yu sahnede +Z'ye çevirir ve modeli tablaya oturtur.
function yonUygula(u, kameraYenile = true) {
  const l = Math.hypot(...u) || 1;
  u = u.map((x) => x / l);
  durum.baskiYonu = u;
  const q = new THREE.Quaternion().setFromUnitVectors(v3(u), new THREE.Vector3(0, 0, 1));
  modelGrup.quaternion.copy(q);
  // Döndürülmüş sınır kutusu: parça seçiliyse yalnız o parça tablaya oturtulur
  const sp = varsayilanYon() ? null : durum.model?.parcalar?.[durum.seciliParca];
  const p = sp ? durum.pozisyon.subarray(sp.bas * 9, sp.son * 9) : durum.tepeKonum;
  if (p) {
    const v = new THREE.Vector3();
    let x0 = Infinity, y0 = Infinity, z0 = Infinity, x1 = -Infinity, y1 = -Infinity, z1 = -Infinity;
    for (let i = 0; i < p.length; i += 3) {
      v.set(p[i], p[i + 1], p[i + 2]).applyQuaternion(q);
      if (v.x < x0) x0 = v.x; if (v.x > x1) x1 = v.x;
      if (v.y < y0) y0 = v.y; if (v.y > y1) y1 = v.y;
      if (v.z < z0) z0 = v.z; if (v.z > z1) z1 = v.z;
    }
    modelGrup.position.set(-(x0 + x1) / 2, -(y0 + y1) / 2, -z0);
    durum.sahneYukseklik = z1 - z0;
    tablaKur(Math.max(x1 - x0, y1 - y0) * 1.4);
  }
  $('yonMetin').textContent = `${yonAdi(u)}${Math.abs(u[2] - 1) < 1e-9 ? ' · varsayılan' : ''}`;
  parcaGorunurluk();
  if (durum.renkModu === 'sarkma') renkle();
  if (kameraYenile) kameraSifirla();
  yukAnaliziniTetikle();
}

$('kartYon').addEventListener('click', (e) => {
  const b = e.target.closest('[data-dondur]');
  if (!b || !durum.model) return;
  // Görünen modeli sahne ekseni etrafında 90° çevir: yeni u = (R·Q)⁻¹·Z
  const eksen = b.dataset.dondur === 'x' ? new THREE.Vector3(1, 0, 0) : new THREE.Vector3(0, 1, 0);
  const r = new THREE.Quaternion().setFromAxisAngle(eksen, Math.PI / 2);
  const q = r.multiply(modelGrup.quaternion.clone());
  const u = new THREE.Vector3(0, 0, 1).applyQuaternion(q.invert());
  durum.yonAday = null;
  yonUygula([u.x, u.y, u.z].map((x) => (Math.abs(x) < 1e-9 ? 0 : x)));
});
$('yonSifirla').addEventListener('click', () => { durum.yonAday = null; yonUygula([0, 0, 1]); });
$('tablayaYatir').addEventListener('click', () => secimBaslat('tabla'));

async function yonOner() {
  if (!durum.model) return;
  sekmeAc('baski');
  const b = $('yonOner');
  b.disabled = true;
  const bitir = isBaslat('Baskı yönü adayları puanlanıyor…');
  try {
    const onceki = durum.baskiYonu.slice();
    const j = await jsonAl(`/api/model/${durum.model.id}/yon-oneri`, ortakIstek());
    durum.yonOnerileri = j.enIyi || [];
    yonListeYaz();
    const en = durum.yonOnerileri[0];
    if (!en) return;
    // En iyi yön doğrudan uygulanır; listeden diğerleri seçilebilir
    const ayni = en.yon[0] * onceki[0] + en.yon[1] * onceki[1] + en.yon[2] * onceki[2] > 0.995;
    durum.yonAday = en;
    yonUygula(en.yon);
    $('yonListe').firstElementChild?.classList.add('secili');
    const kim = durum.seciliParca >= 0 ? `Parça ${durum.seciliParca + 1}` : 'tüm plaka';
    const neden = [];
    if (durum.yukler.some((y) => y.kirik)) neden.push(`kırılma ekseni katmanlara ${en.kirik < 0.05 ? 'paralel: katman ayrılması önlendi' : 'kısmen dik (' + fmt(en.kirik * 100, 0) + '% pay)'}`);
    else if (durum.yukler.length) neden.push(`yük ekseni katmanlara ${en.yuk < 0.05 ? 'paralel (iyi)' : 'kısmen dik'}`);
    if (en.kose > 0.01) neden.push(`iç köşe cezası ${fmt(en.kose, 2)}`);
    neden.push(`destek ${fmt(en.destekAlanMM2, 0)} mm²`, `tabla teması ${fmt(en.tabanAlanMM2, 0)} mm²`);
    bilgiGoster(ayni
      ? `Mevcut yön zaten en iyisi (${kim}, ${j.adaySayisi} aday). ${durum.yukler.length ? '' : 'Kırılan yeri işaretlerseniz öneri ona göre değişir.'}`
      : `${kim} için yeni yön: ${yonAdi(en.yon)} — ${neden.join(', ')}.`);
  } catch (err) {
    hataGoster(`Yön önerisi: ${err.message}`);
  } finally {
    b.disabled = false;
    bitir();
  }
}

$('yonOner').addEventListener('click', yonOner);

function yonListeYaz() {
  const ol = $('yonListe');
  ol.innerHTML = '';
  $('yonBaslik').hidden = !durum.yonOnerileri.length;
  durum.yonOnerileri.forEach((a, i) => {
    const li = document.createElement('li');
    const bil = [];
    if (a.yuk > 0.01) bil.push(`yük ${fmt(a.yuk, 2)}`);
    if (a.kose > 0.01) bil.push(`köşe ${fmt(a.kose, 2)}`);
    if (a.ince > 0.01) bil.push(`ince ${fmt(a.ince, 2)}`);
    bil.push(`destek ${fmt(a.destekAlanMM2, 0)} mm²`);
    li.innerHTML = `<span class="no">${i + 1}</span><span class="ana">${yonAdi(a.yon)} <span class="yan">· ${fmt(a.yukseklikMM, 0)} mm</span></span>` +
      `<span class="yan">skor ${fmt(a.skor, 2)}</span><span></span><span class="yan" style="grid-column: 2 / 4; text-align:left">${bil.join(' · ')}</span>`;
    li.onclick = () => { listeSec(ol, li); durum.yonAday = a; yonUygula(a.yon); };
    ol.appendChild(li);
  });
}
// Baskı Yönü Bitir

// === Isı Haritası Renklendirme Başla ===
// Renk durakları eşiğin katı cinsinden; CSS'teki .lejant-serit ile aynı.
const DURAKLAR = [
  [0, [0x7f, 0x1d, 0x1d]],
  [1, [0xef, 0x44, 0x44]],
  [1, [0xf9, 0x73, 0x16]],
  [1.5, [0xfa, 0xcc, 0x15]],
  [2, [0x22, 0xc5, 0x5e]],
  [4, [0x0e, 0xa5, 0xe9]],
];
const DUZ_RENK = [0xb9, 0xc2, 0xcf];
const GRI = [0x6b, 0x72, 0x80];
const SARKMA = [0xd9, 0x46, 0xef];
const TABAN = [0x3b, 0x82, 0xf6];

function renkBul(v, esik, cikti) {
  if (v < 0) { cikti[0] = GRI[0]; cikti[1] = GRI[1]; cikti[2] = GRI[2]; return; }
  const x = v / esik;
  if (x < 1) {
    const a = DURAKLAR[0][1], b = DURAKLAR[1][1];
    for (let i = 0; i < 3; i++) cikti[i] = a[i] + (b[i] - a[i]) * x;
    return;
  }
  for (let k = 2; k < DURAKLAR.length - 1; k++) {
    const [x0, a] = DURAKLAR[k], [x1, b] = DURAKLAR[k + 1];
    if (x <= x1) {
      const s = (x - x0) / (x1 - x0);
      for (let i = 0; i < 3; i++) cikti[i] = a[i] + (b[i] - a[i]) * s;
      return;
    }
  }
  const son = DURAKLAR[DURAKLAR.length - 1][1];
  cikti[0] = son[0]; cikti[1] = son[1]; cikti[2] = son[2];
}

// Three.js vertex renklerini doğrusal (linear) uzayda bekler; sRGB baytları çevrilir.
const DOGRUSAL = Float32Array.from({ length: 256 }, (_, i) => new THREE.Color().setRGB(i / 255, 0, 0, THREE.SRGBColorSpace).r);
const dogrusal = (x) => DOGRUSAL[Math.max(0, Math.min(255, Math.round(x)))];

function renkle() {
  if (!modelMesh) return;
  const renk = modelMesh.geometry.attributes.color;
  const d = renk.array;
  const k = durum.kalinlik;
  const tmp = [0, 0, 0];
  const mod = durum.renkModu === 'kalinlik' && !k ? 'duz' : durum.renkModu;

  // Sarkma modu: n·u < -cos(45°) destek ister; tabla üstündekiler mavi
  let u, hmin, esikCos, tol;
  if (mod === 'sarkma') {
    u = durum.baskiYonu;
    hmin = Infinity;
    const p = durum.tepeKonum;
    for (let i = 0; i < p.length; i += 3) hmin = Math.min(hmin, p[i] * u[0] + p[i + 1] * u[1] + p[i + 2] * u[2]);
    esikCos = Math.cos(Math.PI / 4);
    tol = Math.max(0.05, kosegen() * 1e-4);
  }
  const n = durum.normaller, P = durum.pozisyon;
  for (let t = 0; t < durum.ucgenSayisi; t++) {
    let c = DUZ_RENK;
    if (mod === 'kalinlik') { renkBul(k[t], durum.esik, tmp); c = tmp; }
    else if (mod === 'sarkma') {
      const nd = n[t * 3] * u[0] + n[t * 3 + 1] * u[1] + n[t * 3 + 2] * u[2];
      if (nd < -esikCos) {
        const o = t * 9;
        const h = ((P[o] + P[o + 3] + P[o + 6]) * u[0] + (P[o + 1] + P[o + 4] + P[o + 7]) * u[1] + (P[o + 2] + P[o + 5] + P[o + 8]) * u[2]) / 3;
        c = nd < -0.999 && h - hmin < tol ? TABAN : SARKMA;
      }
    }
    const o = t * 9, r = dogrusal(c[0]), g = dogrusal(c[1]), b = dogrusal(c[2]);
    d[o] = d[o + 3] = d[o + 6] = r;
    d[o + 1] = d[o + 4] = d[o + 7] = g;
    d[o + 2] = d[o + 5] = d[o + 8] = b;
  }
  renk.needsUpdate = true;
  if (k) kalinlikOzetYaz();
}

function lejantYaz() {
  const e = durum.esik;
  const etiketler = [[0, '0'], [25, fmt(e, 1)], [37.5, fmt(e * 1.5, 1)], [50, fmt(e * 2, 1)], [100, `≥${fmt(e * 4, 1)} mm`]];
  $('lejantEtiket').innerHTML = etiketler.map(([p, m]) => `<span style="left:${p}%">${m}</span>`).join('');
  $('lejant').hidden = durum.renkModu !== 'kalinlik';
}
// Isı Haritası Renklendirme Bitir

// === Kalınlık Analizi Başla ===
$('kalinlikDugme').addEventListener('click', kalinlikCalistir);

function kalinlikCalistir() {
  if (!durum.model) return;
  if (durum.akis) durum.akis.close();
  const id = durum.model.id;
  $('kalinlikDugme').disabled = true;
  $('kalinlikIlerleme').hidden = false;
  $('kalinlikCubuk').style.width = '0%';
  $('kalinlikMetin').textContent = 'Başlatılıyor…';
  const bas = performance.now();
  $('ozetKalinlik').textContent = 'ölçülüyor…';
  kalinlikCalistir.bitir?.();
  const isBitir = isBaslat('Duvar kalınlığı ölçülüyor…');
  kalinlikCalistir.bitir = isBitir;

  const es = new EventSource(`/api/model/${id}/kalinlik`);
  durum.akis = es;
  let bitti = false;
  es.addEventListener('ilerleme', (e) => {
    const v = JSON.parse(e.data);
    $('kalinlikCubuk').style.width = `${Math.round(v.oran * 100)}%`;
    $('kalinlikMetin').textContent = `${v.asama} · %${Math.round(v.oran * 100)}`;
    isGuncelle(`Duvar kalınlığı: ${v.asama} %${Math.round(v.oran * 100)}`);
  });
  es.addEventListener('bitti', async (e) => {
    bitti = true;
    isBitir();
    es.close();
    durum.akis = null;
    const v = JSON.parse(e.data);
    if (durum.model?.id !== id) return;
    try {
      const r = await fetch(`/api/model/${id}/kalinlik/veri`);
      if (!r.ok) throw new Error('veri alınamadı');
      durum.kalinlik = new Float32Array(await r.arrayBuffer());
      durum.analizBilgi = v;
      $('kalinlikIlerleme').hidden = true;
      $('kalinlikMetin').textContent = '';
      $('kalinlikDugme').title = `Son ölçüm: BVH ${v.bvhMs} ms + ışın ${v.isinMs} ms · toplam ${Math.round(performance.now() - bas)} ms`;
      lejantYaz();
      renkle();
      inceBolgeleriGetir();
      yukAnaliziniTetikle();
    } catch (err) {
      hataGoster(`Kalınlık verisi alınamadı: ${err.message}`);
    } finally {
      $('kalinlikDugme').disabled = false;
    }
  });
  es.addEventListener('hata', (e) => {
    bitti = true;
    isBitir();
    $('ozetKalinlik').textContent = 'hata';
    es.close();
    durum.akis = null;
    $('kalinlikDugme').disabled = false;
    hataGoster(`Analiz hatası: ${JSON.parse(e.data).mesaj}`);
  });
  es.onerror = () => {
    if (bitti) return;
    isBitir();
    es.close();
    durum.akis = null;
    $('kalinlikDugme').disabled = false;
    $('kalinlikMetin').textContent = 'Bağlantı kesildi.';
  };
}

function kalinlikOzetYaz() {
  const k = durum.kalinlik, a = durum.alanlar, e = durum.esik;
  let toplam = 0, ince = 0, olcmeyen = 0;
  for (let t = 0; t < k.length; t++) {
    if (k[t] === -2) continue; // iç yüz (gömülü / çakışan gövde)
    toplam += a[t];
    if (k[t] < 0) olcmeyen++;
    else if (k[t] < e) ince += a[t];
  }
  const v = durum.analizBilgi || {};
  const oran = toplam > 0 ? (ince / toplam) * 100 : 0;
  durum.inceOran = oran;
  analizRozeti();
  const satirlar = [
    ['En ince', `${fmt(v.minMM ?? 0)} mm`],
    ['Ortalama (alan ağırlıklı)', `${fmt(v.ortalamaMM ?? 0)} mm`],
    [`< ${fmt(e, 1)} mm alan`, `<span class="${oran > 0 ? 'kirmizi-metin' : ''}">${fmt(ince / 100, 2)} cm² (%${fmt(oran, 1)})</span>`],
    ['Ölçülemeyen üçgen', tamSayi(olcmeyen)],
  ];
  const dl = $('kalinlikOzet');
  dl.innerHTML = satirlar.map(([x, y]) => `<dt>${x}</dt><dd>${y}</dd>`).join('');
  dl.hidden = false;
  $('ozetKalinlik').innerHTML = oran > 0.05
    ? `<span class="kirmizi-metin">%${fmt(oran, 1)} ince</span> · min ${fmt(v.minMM ?? 0)} mm`
    : `<span class="iyi-metin">yeterli</span> · min ${fmt(v.minMM ?? 0)} mm`;
}

const inceBolgeleriGetir = geciktir(async () => {
  if (!durum.model || !durum.kalinlik) return;
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/kalinlik/bolgeler?esik=${durum.esik}`);
    $('inceBaslik').hidden = false;
    $('inceBaslik').textContent = `İnce bölgeler · ${tamSayi(j.toplam)}`;
    durum.inceBolgeler = j.bolgeler || [];
    durum.inceToplam = j.toplam;
    analizRozeti();
    durum.seciliInce = -1;
    $('kalinlastirSecili').disabled = true;
    $('kalinlastirTumu').disabled = !j.toplam;
    const ol = $('inceListe');
    if (!j.bolgeler?.length) {
      ol.innerHTML = `<li class="bos">${fmt(durum.esik, 1)} mm altında bölge yok.</li>`;
      return;
    }
    ol.innerHTML = '';
    j.bolgeler.forEach((b, i) => {
      const li = document.createElement('li');
      li.innerHTML = `<span class="no">${i + 1}</span><span class="ana">min ${fmt(b.minMM)} mm</span><span class="yan">${fmt(b.alanMM2, 1)} mm²</span>`;
      li.onclick = () => inceSec(i);
      ol.appendChild(li);
    });
  } catch (err) {
    hataGoster(err.message);
  }
}, 250);

function inceSec(i, odaklan = true) {
  const b = durum.inceBolgeler?.[i];
  if (!b) return;
  const ol = $('inceListe');
  if (ol.children[i]) { listeSec(ol, ol.children[i]); ol.children[i].scrollIntoView({ block: 'nearest' }); }
  durum.seciliInce = i;
  $('kalinlastirSecili').disabled = false;
  if (odaklan) bolgeyeOdaklan(b, 0xef4444);
}

function analizRozeti() {
  // Sayı yerine anlam: yüzeyin %1'inden fazlası inceyse kırmızı, yalnız köşe varsa sarı
  const o = durum.inceOran || 0;
  rozetYaz('rozetAnaliz', o > 1 ? '!' : durum.koseToplam ? '!' : '', o > 1 ? '' : 'uyari');
}
// Kalınlık Analizi Bitir

// === Eşik Kontrolleri Başla ===
function esikAyarla(v) {
  v = Math.max(0.1, Math.min(50, Number(v) || 1.6));
  durum.esik = v;
  $('esikAralik').value = v;
  $('esikSayi').value = v;
  $('hedefKalinlik').value = v;
  if (durum.kalinlik) { lejantYaz(); renkle(); inceBolgeleriGetir(); }
  yukAnaliziniTetikle();
}
$('esikAralik').addEventListener('input', (e) => esikAyarla(e.target.value));
$('esikSayi').addEventListener('change', (e) => esikAyarla(e.target.value));

function aciAyarla(v) {
  v = Math.max(1, Math.min(179, Number(v) || 150));
  durum.aci = v;
  $('aciAralik').value = v;
  $('aciSayi').value = v;
  koseleriGetir();
}
$('aciAralik').addEventListener('input', (e) => aciAyarla(e.target.value));
$('aciSayi').addEventListener('change', (e) => aciAyarla(e.target.value));
// Eşik Kontrolleri Bitir

// === Keskin İç Köşeler Başla ===
const koseleriGetir = geciktir(async () => {
  if (!durum.model) return;
  const id = durum.model.id;
  try {
    const j = await jsonAl(`/api/model/${id}/koseler?aci=${durum.aci}`);
    if (durum.model?.id !== id) return;
    koseCiz(j);
    const dl = $('koseOzet');
    dl.innerHTML = [
      ['Kenar', tamSayi(j.acilar.length) + (j.kesildi ? '+' : '')],
      ['Toplam uzunluk', `${fmt(j.uzunlukMM, 1)} mm`],
      ['Bölge', tamSayi(j.toplamBolge)],
    ].map(([a, b]) => `<dt>${a}</dt><dd>${b}</dd>`).join('');
    dl.hidden = false;
    durum.koseToplam = j.toplamBolge;
    analizRozeti();
    $('ozetKose').textContent = j.toplamBolge ? `${tamSayi(j.toplamBolge)} bölge · ${fmt(j.uzunlukMM, 0)} mm` : 'yok';
    durum.seciliKose = -1;
    $('takviyeSecili').disabled = true;
    $('takviyeTumu').disabled = !j.toplamBolge;
    const ol = $('koseListe');
    if (!j.bolgeler?.length) {
      ol.innerHTML = `<li class="bos">${durum.aci}° ve altında iç köşe yok.</li>`;
      return;
    }
    ol.innerHTML = '';
    j.bolgeler.forEach((b, i) => {
      const li = document.createElement('li');
      li.innerHTML = `<span class="no">${i + 1}</span><span class="ana">${fmt(b.minAci, 0)}°</span><span class="yan">${fmt(b.uzunlukMM, 1)} mm · ${b.kenarSayisi} kenar</span>`;
      li.onclick = () => koseSec(i);
      ol.appendChild(li);
    });
  } catch (err) {
    hataGoster(`İç köşe analizi: ${err.message}`);
  }
}, 200);

function koseSec(i, odaklan = true) {
  const b = durum.koseVeri?.bolgeler?.[i];
  if (!b) return;
  const ol = $('koseListe');
  if (ol.children[i]) { listeSec(ol, ol.children[i]); ol.children[i].scrollIntoView({ block: 'nearest' }); }
  durum.seciliKose = i;
  $('takviyeSecili').disabled = false;
  if (odaklan) bolgeyeOdaklan(b, 0xf97316);
}

function koseCiz(j) {
  if (koseCizgi) {
    modelGrup.remove(koseCizgi);
    koseCizgi.geometry.dispose();
    koseCizgi.material.dispose();
    koseCizgi = null;
  }
  durum.koseVeri = j;
  const n = j.acilar.length;
  if (!n) return;
  const p = durum.tepeKonum;
  // Parça seçiliyse yalnız onun köşeleri çizilir (soluk parçalar dikkat dağıtmasın)
  const sec = durum.seciliParca, tp = durum.tepeParca;
  const poz = new Float32Array(n * 6);
  const renk = new Float32Array(n * 6);
  const keskin = new THREE.Color(0xff2d55), yumusak = new THREE.Color(0xffb020), c = new THREE.Color();
  let m = 0;
  for (let i = 0; i < n; i++) {
    const va = j.kenarlar[i * 2], vb = j.kenarlar[i * 2 + 1];
    if (sec >= 0 && tp && tp[va] !== sec) continue;
    const a = va * 3, b = vb * 3;
    poz.set([p[a], p[a + 1], p[a + 2], p[b], p[b + 1], p[b + 2]], m * 6);
    const s = Math.max(0, Math.min(1, (j.acilar[i] - 90) / Math.max(1, durum.aci - 90)));
    c.copy(keskin).lerp(yumusak, s);
    renk.set([c.r, c.g, c.b, c.r, c.g, c.b], m * 6);
    m++;
  }
  if (!m) return;
  const geo = new THREE.BufferGeometry();
  geo.setAttribute('position', new THREE.BufferAttribute(poz.subarray(0, m * 6), 3));
  geo.setAttribute('color', new THREE.BufferAttribute(renk.subarray(0, m * 6), 3));
  koseCizgi = new THREE.LineSegments(geo, new THREE.LineBasicMaterial({ vertexColors: true }));
  koseCizgi.visible = $('koseGoster').checked;
  koseCizgi.renderOrder = 2;
  modelGrup.add(koseCizgi);
}
// Keskin İç Köşeler Bitir

// === Bölgeye Odaklanma Başla ===
function listeSec(ol, li) {
  for (const x of ol.children) x.classList.remove('secili');
  li.classList.add('secili');
}

function isaretTemizle() {
  if (!durum.seciliIsaret) return;
  modelGrup.remove(durum.seciliIsaret);
  durum.seciliIsaret.geometry.dispose();
  durum.seciliIsaret.material.dispose();
  durum.seciliIsaret = null;
}

// bolgeyeOdaklan: bölgenin etrafına ince bir sınır kutusu çizer ve kamerayı oraya yaklaştırır.
function bolgeyeOdaklan(b, renk, tasi = true) {
  isaretTemizle();
  const pay = Math.max(kosegen() * 0.006, 0.3);
  const kutu = new THREE.Box3(v3(b.min).subScalar(pay), v3(b.max).addScalar(pay));
  const isaret = new THREE.Box3Helper(kutu, renk);
  isaret.material.depthTest = false;
  isaret.material.transparent = true;
  isaret.material.opacity = 0.9;
  isaret.renderOrder = 3;
  modelGrup.add(isaret);
  durum.seciliIsaret = isaret;
  if (!tasi) return;

  // Kamerayı bölgeye yaklaştır (bakış yönünü koru)
  const boyut = kutu.getSize(new THREE.Vector3()).length();
  modelGrup.updateMatrixWorld(true);
  const hedef = modelGrup.localToWorld(v3(b.merkez));
  const yon = kamera.position.clone().sub(kontrol.target).normalize();
  const mesafe = Math.max(boyut * 2.2, kosegen() * 0.12);
  kontrol.target.copy(hedef);
  kamera.position.copy(hedef).addScaledVector(yon, mesafe);
}
// Bölgeye Odaklanma Bitir

// === Seçim Modları ve Tıklama Başla ===
const isinci = new THREE.Raycaster();
let basmaKonum = null;

function secimBaslat(mod) {
  if (!durum.model) return;
  durum.secMod = mod;
  const metin = {
    tabla: 'Tablaya oturacak yüzeye tıklayın',
    yukUc: 'Yükün uygulandığı noktaya (ör. klips ucu) tıklayın',
    yukKok: 'Çıkıntının köküne (gövdeye bağlandığı yer) tıklayın — kiriş hesabı için',
    kirikKok: '1/2 — Çatlağın / kırılma hattının olduğu yere tıklayın',
    kirikUc: '2/2 — Kopan parçanın ucuna (yükün geldiği uca) tıklayın',
  }[mod];
  $('secimMetin').textContent = metin;
  $('secimAtla').hidden = mod !== 'yukKok';
  $('secimCubugu').hidden = false;
  $('tablayaYatir').classList.toggle('aktif', mod === 'tabla');
  tuval.style.cursor = 'crosshair';
}

function secimBitir() {
  durum.secMod = null;
  $('secimCubugu').hidden = true;
  $('tablayaYatir').classList.remove('aktif');
  tuval.style.cursor = '';
}

$('secimIptal').addEventListener('click', () => { durum.bekleyenYuk = null; secimBitir(); yukleriCiz(); });
$('secimAtla').addEventListener('click', () => {
  if (durum.bekleyenYuk) yukTamamla(durum.bekleyenYuk);
  secimBitir();
});
window.addEventListener('keydown', (e) => {
  if (e.key !== 'Escape') return;
  menuKapat();
  if (durum.secMod) { durum.bekleyenYuk = null; secimBitir(); yukleriCiz(); }
  for (const p of ['otomatikPencere', 'malzemePencere']) $(p).hidden = true;
});

function modelIsin(e) {
  const r = tuval.getBoundingClientRect();
  const fare = new THREE.Vector2(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1);
  isinci.setFromCamera(fare, kamera);
  // Gizli parçalara isabetleri atla
  return isinci.intersectObject(modelMesh, false).find((h) => durum.parcaGorunur[durum.ucgenParca[h.faceIndex]] !== false);
}

// isabetBilgi: ışın isabetinden üçgen, model koordinatında nokta, normal ve parça
function isabetBilgi(isabet) {
  const t = isabet.faceIndex;
  modelGrup.updateMatrixWorld(true);
  const y = modelGrup.worldToLocal(isabet.point.clone());
  return {
    t,
    nokta: [y.x, y.y, y.z],
    n: [durum.normaller[t * 3], durum.normaller[t * 3 + 1], durum.normaller[t * 3 + 2]],
    parca: durum.ucgenParca[t],
  };
}

// secimUygula: seçim modundaki bir tıklamayı (ya da bağlam menüsünden gelen noktayı) işler
function secimUygula(mod, b) {
  const { nokta, n } = b;
  if (mod === 'tabla') {
    secimBitir();
    durum.yonAday = null;
    yonUygula(n.map((x) => -x));
    return;
  }
  if (mod === 'yukUc') {
    sekmeAc('dayanim');
    durum.bekleyenYuk = { ad: `Yük ${durum.yukler.filter((y) => !y.kirik).length + 1}`, uc: nokta, kok: null, yonTip: 'bastir', kuvvet: 10, yuzeyN: n };
    yukleriCiz();
    secimBaslat('yukKok');
    return;
  }
  if (mod === 'yukKok') {
    if (durum.bekleyenYuk) {
      durum.bekleyenYuk.kok = nokta;
      yukTamamla(durum.bekleyenYuk);
    }
    secimBitir();
    return;
  }
  // Kırılma noktası: önce çatlak (kök), sonra kopan ucun yeri. Kırılma, en önemli
  // yük olarak eklenir: yön önerisi kiriş eksenini katmanlara paralel getirmeye çalışır.
  if (mod === 'kirikKok') {
    sekmeAc('dayanim');
    const sayi = durum.yukler.filter((y) => y.kirik).length + 1;
    durum.bekleyenYuk = { ad: `Kırılma ${sayi}`, kirik: true, kok: nokta, uc: null, yonTip: 'bastir', kuvvet: 30, yuzeyN: n };
    if (durum.model.parcalar?.length > 1 && durum.seciliParca !== b.parca) parcaSec(b.parca);
    secimBaslat('kirikUc');
    return;
  }
  if (mod === 'kirikUc') {
    if (durum.bekleyenYuk) {
      durum.bekleyenYuk.uc = nokta;
      durum.bekleyenYuk.yuzeyN = n;
      yukTamamla(durum.bekleyenYuk);
      bilgiGoster('Kırılma noktası eklendi. Yön önerisi ve düşme testi artık bu noktaya göre çalışır.');
    }
    secimBitir();
  }
}

tuval.addEventListener('pointerdown', (e) => { basmaKonum = [e.clientX, e.clientY]; menuKapat(); });
tuval.addEventListener('contextmenu', (e) => e.preventDefault());
tuval.addEventListener('pointerup', (e) => {
  if (!basmaKonum) return;
  const surukleme = Math.hypot(e.clientX - basmaKonum[0], e.clientY - basmaKonum[1]);
  basmaKonum = null;
  const kutu = $('ipucuKutu');
  if (surukleme > 4) return;

  // Sağ tık (sürüklemeden): tıklanan noktaya özel bağlam menüsü
  if (e.button === 2) {
    kutu.hidden = true;
    if (durum.secMod) { durum.bekleyenYuk = null; secimBitir(); yukleriCiz(); return; }
    const isabet = modelMesh ? modelIsin(e) : null;
    baglamMenuAc(e.clientX, e.clientY, isabet ? isabetBilgi(isabet) : null);
    return;
  }
  if (e.button !== 0 || !modelMesh) return;
  const isabet = modelIsin(e);
  if (!isabet) { kutu.hidden = true; return; }
  const b = isabetBilgi(isabet);
  if (durum.secMod) { secimUygula(durum.secMod, b); return; }

  // Normal mod: tıklanan parçayı seç ve değeri oku
  if (durum.model?.parcalar?.length > 1 && durum.seciliParca !== b.parca) parcaSec(b.parca);
  const r = tuval.getBoundingClientRect();
  let metin = `Parça ${b.parca + 1}`;
  if (durum.kalinlik) {
    const v = durum.kalinlik[b.t];
    metin += ' · ' + (v === -2 ? 'iç yüz (gömülü)' : v < 0 ? 'kalınlık ölçülemedi' : `duvar <b class="${v < durum.esik ? 'kirmizi-metin' : ''}">${fmt(v)} mm</b>`);
  }
  kutu.innerHTML = metin;
  kutu.style.left = `${e.clientX - r.left}px`;
  kutu.style.top = `${e.clientY - r.top}px`;
  kutu.hidden = false;
});
tuval.addEventListener('wheel', () => menuKapat(), { passive: true });
kontrol.addEventListener('start', () => { $('ipucuKutu').hidden = true; });
// Seçim Modları ve Tıklama Bitir

// === Bağlam Menüsü Başla ===
const isaretBolge = (r, renk) => bolgeyeOdaklan(r, renk, false);

function parcaOdaklan(i) {
  const p = durum.model?.parcalar?.[i];
  if (!p) { kameraSifirla(); return; }
  const [a, c] = [p.min, p.max];
  bolgeyeOdaklan({ merkez: [(a[0] + c[0]) / 2, (a[1] + c[1]) / 2, (a[2] + c[2]) / 2], min: a, max: c }, 0x3b9eff);
}

// baglamMenuAc: b = isabet bilgisi (nokta, normal, üçgen, parça), {parca} (ağaçtan) ya da null (boşluk)
async function baglamMenuAc(x, y, b) {
  const o = [];
  if (!durum.model) {
    o.push({ ad: 'Model aç…', simge: 'ac', kisayol: 'Ctrl+O', eylem: () => $('dosyaGirdi').click() });
    menuGoster($('baglamMenu'), x, y, o);
    return;
  }
  const parcalar = durum.model.parcalar || [];
  const cok = parcalar.length > 1;
  const pi = b?.parca ?? -1;
  const p = parcalar[pi];
  const nokta = b?.nokta;
  const parcayaGec = () => { if (cok && p && durum.seciliParca !== pi) parcaSec(pi); };

  // Başlık: neye tıklandı, o noktadaki değer
  let alt = '';
  if (b?.t != null) {
    const v = durum.kalinlik?.[b.t];
    alt = v == null ? 'kalınlık ölçülüyor…' : v === -2 ? 'iç yüz (gömülü gövde)' : v < 0 ? 'kalınlık ölçülemedi'
      : `duvar ${fmt(v)} mm${v < durum.esik ? ' · eşiğin altında' : ''}`;
  } else if (p) alt = `${fmt(p.hacimMM3 / 1000, 1)} cm³ · ${tamSayi(p.ucgenSayisi)} üçgen`;
  else alt = cok ? `${parcalar.length} parça` : '';
  o.push({ baslik: p ? `Parça ${p.no}` : (durum.model.ad || 'Model'), alt });

  if (p && cok) {
    o.push(durum.seciliParca === pi
      ? { ad: 'Seçimi kaldır', simge: 'kupler', eylem: () => parcaSec(-1) }
      : { ad: 'Parçayı seç', simge: 'kup', eylem: () => parcaSec(pi) });
    o.push({ ad: 'Yalnız bunu göster', simge: 'yalniz', eylem: () => yalnizGoster(pi) });
    o.push({ ad: 'Gizle', simge: 'goz-kapali', kisayol: 'H', eylem: () => parcaGizle(pi, true) });
  }
  if (p) o.push({ ad: 'Odaklan', simge: 'hedef', kisayol: 'F', eylem: () => parcaOdaklan(pi) });
  if (durum.parcaGorunur.some((g) => !g)) o.push({ ad: 'Tümünü göster', simge: 'goz', kisayol: 'Alt+H', eylem: tumunuGoster });

  o.push('-', { grup: 'Baskı' });
  if (nokta) o.push({ ad: 'Bu yüzeyi tablaya yatır', simge: 'tabla', eylem: () => { parcayaGec(); secimUygula('tabla', b); } });
  o.push({ ad: p && cok ? 'Bu parça için yön öner' : 'Otomatik yön öner', simge: 'pusula', eylem: () => { parcayaGec(); yonOner(); } });

  o.push('-', { grup: 'Dayanım' });
  if (nokta) {
    o.push({ ad: 'Burası kırıldı', alt: 'Sonra kopan parçanın ucuna tıklayın', simge: 'catlak', tehlike: true, eylem: () => secimUygula('kirikKok', b) });
    o.push({ ad: 'Buraya yük uygula', alt: 'Sonra çıkıntının köküne tıklayın', simge: 'kuvvet', eylem: () => { parcayaGec(); secimUygula('yukUc', b); } });
  }
  o.push({ ad: 'Düşme testini çalıştır', simge: 'dusme', eylem: () => { parcayaGec(); sekmeAc('dayanim'); dusmeHesapla(); } });

  // Tıklanan noktanın ince bölgesi ve yakındaki iç köşe (sunucu önbelleğinden, kısaltılmış listede olmasa da)
  let ince = -1, kose = -1, inceB = null, koseB = null;
  if (nokta) {
    try {
      const q = new URLSearchParams({ ucgen: b.t, x: nokta[0], y: nokta[1], z: nokta[2], esik: durum.esik, aci: durum.aci });
      const j = await jsonAl(`/api/model/${durum.model.id}/bolge-bul?${q}`);
      if (j.ince) { ince = j.ince.indeks; inceB = j.ince.bolge; }
      if (j.kose) { kose = j.kose.indeks; koseB = j.kose.bolge; }
    } catch { /* menü bölgesiz açılır */ }
  }
  if (ince >= 0 || kose >= 0) {
    o.push('-', { grup: 'Düzenle' });
    if (ince >= 0) {
      const r = inceB;
      o.push({
        ad: `Bu bölgeyi ${fmt(hedefKalinlik(), 1)} mm'ye kalınlaştır`, alt: `İnce bölge ${ince + 1} · en ince ${fmt(r.minMM)} mm · ${fmt(r.alanMM2, 0)} mm²`, simge: 'kalin',
        eylem: () => { inceSec(ince, false); isaretBolge(r, 0xef4444); sekmeAc('duzenle'); duzenle({ islem: 'kalinlastir', esik: durum.esik, hedef: hedefKalinlik(), bolgeler: [ince], koru: $('disKoru').checked }); },
      });
    }
    if (kose >= 0) {
      const r = koseB;
      o.push({
        ad: 'Bu köşeye takviye kaburgası ekle', alt: `İç köşe ${kose + 1} · ${fmt(r.minAci, 0)}° · ${fmt(r.uzunlukMM, 1)} mm`, simge: 'kaburga',
        eylem: () => { koseSec(kose, false); isaretBolge(r, 0xf97316); sekmeAc('duzenle'); duzenle({ islem: 'takviye', koseAci: durum.aci, boyut: takviyeBoyut(), bolgeler: [kose] }); },
      });
    }
  }
  o.push('-', { ad: 'Kamerayı sıfırla', simge: 'kamera', kisayol: 'Home', eylem: kameraSifirla });
  menuGoster($('baglamMenu'), x, y, o);
}

// menuGoster: öğe listesinden menüyü kurar; imlecin sağ altına açar, ekrana sığmazsa çevirir
function menuGoster(el, x, y, ogeler) {
  el.innerHTML = '';
  for (const g of ogeler) {
    if (g === '-') { if (el.lastChild && !el.lastChild.classList.contains('menu-ayrac')) el.insertAdjacentHTML('beforeend', '<div class="menu-ayrac"></div>'); continue; }
    if (g.baslik != null) { el.insertAdjacentHTML('beforeend', `<div class="menu-baslik"><b>${kacis(g.baslik)}</b>${g.alt ? `<span>${kacis(g.alt)}</span>` : ''}</div><div class="menu-ayrac"></div>`); continue; }
    if (g.grup) { el.insertAdjacentHTML('beforeend', `<div class="menu-grup">${kacis(g.grup)}</div>`); continue; }
    const d = document.createElement('button');
    d.setAttribute('role', 'menuitem');
    if (g.tehlike) d.className = 'tehlike';
    d.disabled = !!g.devre;
    d.innerHTML = `${simge(g.simge || 'kup')}<span>${kacis(g.ad)}${g.alt ? `<small>${kacis(g.alt)}</small>` : ''}</span>${g.kisayol ? `<kbd>${g.kisayol}</kbd>` : ''}`;
    d.onclick = () => { menuKapat(); g.eylem(); };
    el.appendChild(d);
  }
  el.hidden = false;
  const w = el.offsetWidth, h = el.offsetHeight;
  const sx = x + 4 + w > innerWidth - 8 ? Math.max(8, x - w - 4) : x + 4;
  const sy = Math.max(8, Math.min(y, innerHeight - h - 8));
  el.style.left = `${sx}px`;
  el.style.top = `${sy}px`;
}

function menuKapat() {
  $('baglamMenu').hidden = true;
  $('disaAktarMenu').hidden = true;
}

document.addEventListener('pointerdown', (e) => { if (!e.target.closest('.menu, #disaAktar')) menuKapat(); });
window.addEventListener('blur', menuKapat);
window.addEventListener('resize', menuKapat);
// Menüde ok tuşlarıyla gezinme
document.addEventListener('keydown', (e) => {
  const m = [$('baglamMenu'), $('disaAktarMenu')].find((x) => !x.hidden);
  if (!m || !['ArrowDown', 'ArrowUp'].includes(e.key)) return;
  e.preventDefault();
  const d = [...m.querySelectorAll('button:not(:disabled)')];
  const i = d.indexOf(document.activeElement);
  d[(i + (e.key === 'ArrowDown' ? 1 : -1) + d.length) % d.length]?.focus();
});
// Uygulama içinde tarayıcının kendi sağ tık menüsü çıkmasın (metin girdileri hariç)
document.addEventListener('contextmenu', (e) => { if (!e.target.closest('input, textarea')) e.preventDefault(); });
// Bağlam Menüsü Bitir

// === Yükler Başla ===
const YON_SECENEK = [
  ['bastir', 'Yüzeye bastır (−normal)'],
  ['cek', 'Yüzeyden çek (+normal)'],
  ['+x', 'Model +X'], ['-x', 'Model −X'],
  ['+y', 'Model +Y'], ['-y', 'Model −Y'],
  ['+z', 'Model +Z'], ['-z', 'Model −Z'],
];

function yukYonu(y) {
  switch (y.yonTip) {
    case 'bastir': return y.yuzeyN.map((x) => -x);
    case 'cek': return y.yuzeyN.slice();
    default: {
      const i = { x: 0, y: 1, z: 2 }[y.yonTip[1]];
      const v = [0, 0, 0];
      v[i] = y.yonTip[0] === '+' ? 1 : -1;
      return v;
    }
  }
}

$('yukEkle').addEventListener('click', () => secimBaslat('yukUc'));

function yukTamamla(y) {
  durum.yukler.push(y);
  durum.bekleyenYuk = null;
  durum.seciliYuk = durum.yukler.length - 1;
  yukleriCiz();
  yukListeYaz();
  yukAnaliziniTetikle();
}

function yukListeYaz() {
  const kap = $('yukListe');
  kap.innerHTML = '';
  durum.yukler.forEach((y, i) => {
    const d = document.createElement('div');
    d.className = 'yuk' + (i === durum.seciliYuk ? ' secili' : '') + (y.kirik ? ' kirik' : '');
    const uz = y.kok ? Math.hypot(y.uc[0] - y.kok[0], y.uc[1] - y.kok[1], y.uc[2] - y.kok[2]) : 0;
    d.innerHTML =
      `<div class="yuk-ust"><input value="${kacis(y.ad)}" aria-label="Yük adı"><button class="dugme kucuk tehlike" title="Sil">Sil</button></div>` +
      `<div class="yuk-alt"><select aria-label="Kuvvet yönü">${YON_SECENEK.map(([k, a]) => `<option value="${k}" ${k === y.yonTip ? 'selected' : ''}>${a}</option>`).join('')}</select>` +
      `<div class="sayi-girdi"><input type="number" min="0.1" step="1" value="${y.kuvvet}" aria-label="Kuvvet"><span>N</span></div></div>` +
      `<div class="yuk-not">${y.kok ? `Konsol kiriş: uç → kök ${fmt(uz, 1)} mm` : 'Kök yok: yalnız yön temelli risk'}</div>`;
    const ad = d.querySelector('.yuk-ust input');
    const sil = d.querySelector('.yuk-ust button');
    const sec = d.querySelector('select');
    const kuv = d.querySelector('input[type=number]');
    ad.onchange = () => { y.ad = ad.value || `Yük ${i + 1}`; yukAnaliziniTetikle(); };
    sil.onclick = () => { durum.yukler.splice(i, 1); durum.seciliYuk = -1; yukleriCiz(); yukListeYaz(); yukAnaliziniTetikle(); };
    sec.onchange = () => { y.yonTip = sec.value; yukleriCiz(); yukAnaliziniTetikle(); };
    kuv.onchange = () => { y.kuvvet = Math.max(0.1, Number(kuv.value) || 1); yukAnaliziniTetikle(); };
    d.onclick = (e) => {
      if (e.target.closest('input,select,button')) return;
      durum.seciliYuk = i;
      yukListeYaz();
      bolgeyeOdaklan({ merkez: y.uc, min: y.uc, max: y.uc }, 0x4f8cff);
    };
    kap.appendChild(d);
  });
}

// yukleriCiz: her yük için ok, kök işareti, kiriş ekseni ve (varsa) ölçülen kesit
function yukleriCiz() {
  for (const c of [...yukGrup.children]) {
    yukGrup.remove(c);
    c.traverse((x) => { x.geometry?.dispose(); x.material?.dispose?.(); });
  }
  const L = kosegen() * 0.14;
  const liste = (durum.bekleyenYuk ? [...durum.yukler, durum.bekleyenYuk] : durum.yukler).filter((y) => y.uc);
  const sonuclar = durum.yukDegerlendirme?.sonuclar || [];
  liste.forEach((y, i) => {
    const yon = v3(yukYonu(y)).normalize();
    const uc = v3(y.uc);
    // Ok, uç noktasına doğru gelir (kuvvetin etki ettiği yer)
    const ok = new THREE.ArrowHelper(yon, uc.clone().addScaledVector(yon, -L), L, y.kirik ? 0xef4444 : 0x4f8cff, L * 0.28, L * 0.14);
    ok.line.material.depthTest = false;
    ok.cone.material.depthTest = false;
    ok.traverse((x) => { x.renderOrder = 5; });
    yukGrup.add(ok);
    const nokta = new THREE.Mesh(new THREE.SphereGeometry(L * 0.05, 12, 8), new THREE.MeshBasicMaterial({ color: y.kirik ? 0xef4444 : 0x4f8cff, depthTest: false }));
    nokta.position.copy(uc);
    nokta.renderOrder = 5;
    yukGrup.add(nokta);
    if (y.kok) {
      const kok = new THREE.Mesh(new THREE.SphereGeometry(L * 0.05, 12, 8), new THREE.MeshBasicMaterial({ color: 0x22d3ee, depthTest: false }));
      kok.position.copy(v3(y.kok));
      kok.renderOrder = 5;
      yukGrup.add(kok);
      const eksen = new THREE.Line(new THREE.BufferGeometry().setFromPoints([uc, v3(y.kok)]),
        new THREE.LineDashedMaterial({ color: 0x22d3ee, dashSize: L * 0.06, gapSize: L * 0.04, depthTest: false }));
      eksen.computeLineDistances();
      eksen.renderOrder = 5;
      yukGrup.add(eksen);
    }
    const kesit = sonuclar[i]?.kiris?.kesit;
    if (kesit?.length > 2) {
      const cizgi = new THREE.LineLoop(new THREE.BufferGeometry().setFromPoints(kesit.map(v3)),
        new THREE.LineBasicMaterial({ color: 0x22d3ee, depthTest: false }));
      cizgi.renderOrder = 5;
      yukGrup.add(cizgi);
    }
  });
}
// Yükler Bitir

// === Dayanım Analizi Başla ===
const yukAnaliziniTetikle = geciktir(async () => {
  if (!durum.model || !durum.kalinlik) return;
  const id = durum.model.id;
  try {
    const d = await jsonAl(`/api/model/${id}/yuk-analiz`, ortakIstek());
    if (durum.model?.id !== id) return;
    durum.yukDegerlendirme = d;
    dayanimYaz(d);
    yukleriCiz();
  } catch (err) {
    hataGoster(`Dayanım analizi: ${err.message}`);
  }
}, 300);

const rozet = (seviye, metin) => {
  const s = { 'kırılır': 'kotu', 'yüksek': 'kotu', 'riskli': 'orta', 'orta': 'orta' }[seviye] || 'iyi';
  return `<span class="rozet ${s}">${metin}</span>`;
};

function dayanimYaz(d) {
  let h = '';
  for (const r of d.sonuclar || []) {
    const k = r.kiris;
    h += `<div class="sonuc-kart"><h4>${kacis(r.ad)} ${k ? rozet(r.guvenlikSeviye, `SF ${fmt(r.guvenlik, 2)} · ${r.guvenlikSeviye}`) : ''}</h4><dl class="bilgi">` +
      `<dt>Gerilme – katman açısı</dt><dd>${fmt(r.katmanAcisi, 0)}°</dd>` +
      `<dt>Katman ayrılma riski</dt><dd>${rozet(r.riskSeviye, `${fmt(r.risk, 0)} · ${r.riskSeviye}`)}</dd>` +
      `<dt>Etkin dayanım</dt><dd>${fmt(r.etkinDayanimMPa, 1)} MPa</dd>`;
    if (k) {
      h += `<dt>Kesit (yük yönü × genişlik)</dt><dd>${fmt(k.kalinlikMM, 2)} × ${fmt(k.genislikMM, 2)} mm</dd>` +
        `<dt>Konsol boyu</dt><dd>${fmt(k.uzunlukMM, 1)} mm</dd>` +
        `<dt>Eğilme / toplam gerilme</dt><dd>${fmt(k.egilmeMPa, 1)} / ${fmt(k.toplamMPa, 1)} MPa</dd>` +
        `<dt>Sehim (izin ≈)</dt><dd>${fmt(k.sehimMM, 2)} (${fmt(k.izinSehimMM, 2)}) mm</dd>`;
    }
    h += '</dl>';
    if (r.uyarilar?.length) h += `<ul>${r.uyarilar.map((u) => `<li>${kacis(u)}</li>`).join('')}</ul>`;
    h += '</div>';
  }
  const a = d.ayar;
  if (a) {
    h += `<div class="sonuc-kart"><h4>Önerilen dilimleyici ayarı</h4><dl class="bilgi">` +
      `<dt>Duvar (çevre)</dt><dd>${a.duvarSayisi}</dd><dt>Üst / alt katman</dt><dd>${a.ustKatman} / ${a.altKatman}</dd>` +
      `<dt>Dolgu</dt><dd>%${a.dolguYuzde} ${a.dolguDeseni}</dd><dt>Katman yüksekliği</dt><dd>${fmt(a.katmanYuksekligiMM, 2)} mm</dd></dl>` +
      `<ul>${a.gerekce.map((g) => `<li>${kacis(g)}</li>`).join('')}</ul></div>`;
  }
  if (d.malzemeler?.length) {
    h += `<div class="sonuc-kart"><h4>Malzeme karşılaştırması</h4><table class="mini-tablo"><tr><th>Malzeme</th><th class="s">En kötü SF</th><th class="s">Isı</th><th></th></tr>` +
      d.malzemeler.map((m) => `<tr class="${m.uygun ? '' : 'uygunsuz'}"><td>${kacis(m.ad)}</td><td class="s">${m.enKotuSF > 0 ? fmt(m.enKotuSF, 2) : '—'}</td><td class="s">${fmt(m.isiC, 0)}°C</td><td>${m.uygun ? rozet('', 'uygun') : ''}</td></tr>`).join('') +
      '</table></div>';
  }
  $('yukSonuc').innerHTML = h;
  // Bölüm özeti ve sekme rozeti: güvenlik katsayısı 1'in altındaki yükler
  const sf = (d.sonuclar || []).filter((r) => r.kiris).map((r) => r.guvenlik);
  const zayif = sf.filter((x) => x < 1).length;
  rozetYaz('rozetDayanim', zayif);
  $('ozetYuk').innerHTML = !durum.yukler.length ? '' : sf.length
    ? `en düşük SF <span class="${zayif ? 'kirmizi-metin' : 'iyi-metin'}">${fmt(Math.min(...sf), 2)}</span>`
    : `${durum.yukler.length} nokta`;
}

const malzemeOzetYaz = () => { $('ozetMalzeme').textContent = `${durum.malzeme} · ${durum.kullanimIsi} °C`; };
$('kullanimIsi').addEventListener('change', (e) => { durum.kullanimIsi = Number(e.target.value) || 0; malzemeOzetYaz(); yukAnaliziniTetikle(); });
$('malzemeSec').addEventListener('change', (e) => { durum.malzeme = e.target.value; malzemeOzetYaz(); yukAnaliziniTetikle(); });
// Dayanım Analizi Bitir

// === Malzeme Tablosu Düzenleyici Başla ===
const MZ_ALANLAR = [
  ['ad', 'Ad', 'metin'], ['cekmeXY_MPa', 'Çekme XY (MPa)'], ['cekmeZ_MPa', 'Çekme Z (MPa)'], ['elastisite_MPa', 'E (MPa)'],
  ['uzamaXY_yuzde', 'Uzama XY %'], ['uzamaZ_yuzde', 'Uzama Z %'], ['isiDayanimi_C', 'Isı °C'], ['yogunluk_gcm3', 'g/cm³'],
  ['baskiZorlugu', 'Zorluk 1-5'], ['not', 'Not', 'metin'],
];
let mzTablo = null;

async function malzemeleriYukle() {
  try {
    const j = await jsonAl('/api/malzemeler');
    mzTablo = j.tablo;
    $('mzDosya').textContent = `Dosya: ${j.dosya} — metin editörüyle de düzenlenebilir.`;
    if (!mzTablo.malzemeler.some((m) => m.ad === durum.malzeme)) durum.malzeme = mzTablo.malzemeler[0].ad;
    $('malzemeSec').innerHTML = mzTablo.malzemeler.map((m) => `<option>${kacis(m.ad)}</option>`).join('');
    $('malzemeSec').value = durum.malzeme;
    malzemeOzetYaz();
  } catch (err) {
    hataGoster(`Malzeme tablosu: ${err.message}`);
  }
}
malzemeleriYukle();

function mzTabloYaz() {
  $('mzTablo').innerHTML = `<tr>${MZ_ALANLAR.map(([, b]) => `<th>${b}</th>`).join('')}<th></th></tr>` +
    mzTablo.malzemeler.map((m, i) => `<tr>${MZ_ALANLAR.map(([k, , tip]) =>
      `<td class="${k === 'not' ? 'not' : k === 'ad' ? 'ad' : ''}"><input data-i="${i}" data-k="${k}" ${tip ? '' : 'type="number" step="any"'} value="${kacis(m[k] ?? '')}"></td>`).join('')}` +
      `<td><button class="dugme kucuk tehlike" data-sil="${i}">Sil</button></td></tr>`).join('');
}
$('malzemeDuzenle').addEventListener('click', async () => {
  await malzemeleriYukle();
  if (mzTablo) { mzTabloYaz(); $('malzemePencere').hidden = false; }
});
$('mzTablo').addEventListener('input', (e) => {
  const x = e.target;
  if (!x.dataset.k) return;
  const tip = MZ_ALANLAR.find(([k]) => k === x.dataset.k)[2];
  mzTablo.malzemeler[+x.dataset.i][x.dataset.k] = tip ? x.value : Number(x.value);
});
$('mzTablo').addEventListener('click', (e) => {
  const b = e.target.closest('[data-sil]');
  if (!b) return;
  mzTablo.malzemeler.splice(+b.dataset.sil, 1);
  mzTabloYaz();
});
$('mzSatirEkle').addEventListener('click', () => {
  mzTablo.malzemeler.push({ ad: 'Yeni', cekmeXY_MPa: 40, cekmeZ_MPa: 20, elastisite_MPa: 2000, uzamaXY_yuzde: 5, uzamaZ_yuzde: 2, isiDayanimi_C: 60, yogunluk_gcm3: 1.2, baskiZorlugu: 2, not: '' });
  mzTabloYaz();
});
$('mzKapat').addEventListener('click', () => { $('malzemePencere').hidden = true; });
$('mzKaydet').addEventListener('click', async () => {
  try {
    await jsonAl('/api/malzemeler', mzTablo, 'PUT');
    $('malzemePencere').hidden = true;
    await malzemeleriYukle();
    bilgiGoster('Malzeme tablosu kaydedildi.');
    yukAnaliziniTetikle();
  } catch (err) {
    hataGoster(`Kaydedilemedi: ${err.message}`);
  }
});
// Malzeme Tablosu Düzenleyici Bitir

// === Düzenleme ve Geçmiş Başla ===
async function duzenle(govde) {
  if (!durum.model) return;
  yukGoster('Düzenleme uygulanıyor…', null);
  const bitir = isBaslat('Düzenleme uygulanıyor…');
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/duzenle`, govde);
    durum.gecmis.push(durum.model);
    durum.duzenlemeler.push(j.aciklama);
    await modelYukle(j);
    bilgiGoster(j.aciklama);
  } catch (err) {
    $('yukleniyor').hidden = true;
    hataGoster(`Düzenleme: ${err.message}`);
  } finally {
    bitir();
  }
}

const hedefKalinlik = () => Number($('hedefKalinlik').value) || durum.esik;
const takviyeBoyut = () => Number($('takviyeBoyut').value) || 2.5;
$('kalinlastirSecili').addEventListener('click', () => duzenle({ islem: 'kalinlastir', esik: durum.esik, hedef: hedefKalinlik(), bolgeler: [durum.seciliInce], koru: $('disKoru').checked }));
$('kalinlastirTumu').addEventListener('click', () => duzenle({ islem: 'kalinlastir', esik: durum.esik, hedef: hedefKalinlik(), bolgeler: [], koru: $('disKoru').checked }));
$('takviyeSecili').addEventListener('click', () => duzenle({ islem: 'takviye', koseAci: durum.aci, boyut: takviyeBoyut(), bolgeler: [durum.seciliKose] }));
$('takviyeTumu').addEventListener('click', () => duzenle({ islem: 'takviye', koseAci: durum.aci, boyut: takviyeBoyut(), bolgeler: [] }));

$('geriAl').addEventListener('click', async () => {
  const onceki = durum.gecmis.pop();
  if (!onceki) return;
  durum.duzenlemeler.pop();
  await modelYukle(onceki);
});

function gecmisYaz() {
  $('gecmisBaslik').hidden = durum.duzenlemeler.length > 0;
  $('ozetGecmis').textContent = durum.duzenlemeler.length ? `${durum.duzenlemeler.length} adım` : '';
  $('gecmisListe').innerHTML = durum.duzenlemeler.map((d) => `<li>${kacis(d)}</li>`).join('');
  $('geriAl').disabled = durum.gecmis.length === 0;
}
// Düzenleme ve Geçmiş Bitir

// === Otomatik En Sağlam Başla ===
$('otomatikAc').addEventListener('click', () => {
  $('otoHedef').value = durum.esik;
  $('otoSecenek').hidden = false;
  $('otoSonuc').hidden = true;
  $('otoSonuc').innerHTML = '';
  $('otoUygula').hidden = false;
  $('otoUygula').disabled = false;
  $('otomatikPencere').hidden = false;
});
$('otoKapat').addEventListener('click', () => { $('otomatikPencere').hidden = true; });

$('otoUygula').addEventListener('click', async () => {
  if (!durum.model) return;
  const govde = {
    ...ortakIstek(),
    kalinlastir: $('otoKalinlastir').checked,
    koru: $('otoKoru').checked,
    takviye: $('otoTakviye').checked,
    yon: $('otoYon').checked,
    hedef: Number($('otoHedef').value) || durum.esik,
    boyut: Number($('otoBoyut').value) || 2.5,
  };
  $('otoUygula').disabled = true;
  $('otoSecenek').hidden = true;
  const sonuc = $('otoSonuc');
  sonuc.hidden = false;
  sonuc.innerHTML = '<div class="yukleniyor-satir"><div class="donen"></div>Kalınlaştırma, takviye, yön taraması ve malzeme karşılaştırması yapılıyor…</div>';
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/otomatik`, govde);
    if (j.degisti) {
      durum.gecmis.push(durum.model);
      durum.duzenlemeler.push('Otomatik: ' + j.aciklamalar.filter((a) => /eklendi|getirildi/.test(a)).join(' '));
    }
    durum.yonOnerileri = j.yonlar || [];
    durum.yonAday = durum.yonOnerileri[0] || null;
    durum.baskiYonu = j.baskiYonu;
    if (j.malzeme) { durum.malzeme = j.malzeme; $('malzemeSec').value = j.malzeme; }
    if (j.degisti) await modelYukle(j.model);
    else { yonUygula(j.baskiYonu); yonListeYaz(); }
    sonuc.innerHTML = otoSonucYaz(j);
    $('otoUygula').hidden = true;
  } catch (err) {
    sonuc.innerHTML = `<p class="kirmizi-metin">Hata: ${kacis(err.message)}</p>`;
    $('otoUygula').disabled = false;
    $('otoSecenek').hidden = false;
  }
});

function otoSonucYaz(j) {
  const o = j.once, s = j.sonra;
  const satir = (ad, a, b, iyiAz, bicim) => {
    const ia = a == null ? '—' : bicim(a), ib = b == null ? '—' : bicim(b);
    const iyi = a != null && b != null && (iyiAz ? b < a : b > a);
    return `<tr><td>${ad}</td><td class="s">${ia}</td><td class="s ${iyi ? 'iyi-metin' : ''}">${ib}</td></tr>`;
  };
  const sf = (d) => (d.enKotuSF > 0 ? d.enKotuSF : null);
  return `<table class="karsilastir"><tr><th></th><th class="s">Önce</th><th class="s">Sonra</th></tr>` +
    satir('En ince duvar', o.kalinlik.MinMM, s.kalinlik.MinMM, false, (v) => `${fmt(v)} mm`) +
    satir(`İnce alan (&lt; ${fmt(durum.esik, 1)} mm)`, o.kalinlik.InceAlan, s.kalinlik.InceAlan, true, (v) => `${fmt(v, 0)} mm²`) +
    satir('Keskin iç köşe bölgesi', o.koseToplam, s.koseToplam, true, (v) => tamSayi(v)) +
    satir('En kötü güvenlik katsayısı', sf(o), sf(s), false, (v) => fmt(v, 2)) +
    satir('En yüksek katman riski', o.enYuksekRisk, s.enYuksekRisk, true, (v) => fmt(v, 0)) +
    `<tr><td>Malzeme</td><td class="s">${kacis(o.malzeme.ad)}</td><td class="s">${kacis(s.malzeme.ad)}</td></tr>` +
    `<tr><td>Baskı yönü</td><td></td><td class="s">${yonAdi(j.baskiYonu)}</td></tr></table>` +
    `<ul class="gecmis" style="margin-top:12px">${j.aciklamalar.map((a) => `<li>${kacis(a)}</li>`).join('')}</ul>` +
    `<p class="ipucu">${j.sureMs} ms · Yaklaşık tahmindir; kritik parçayı deneme baskısıyla doğrulayın.</p>`;
}
// Otomatik En Sağlam Bitir

// === Rapor ve İndirme Başla ===
$('disaAktar').addEventListener('click', () => {
  const m = $('disaAktarMenu');
  const ac = m.hidden;
  menuKapat();
  m.hidden = !ac;
});
$('stlIndir').addEventListener('click', () => { menuKapat(); stlIndir(true); });
$('stlIndirHam').addEventListener('click', () => { menuKapat(); stlIndir(false); });

function stlIndir(yonlu) {
  if (!durum.model) return;
  const yon = yonlu ? `?yon=${durum.baskiYonu.join(',')}` : '';
  const a = document.createElement('a');
  a.href = `/api/model/${durum.model.id}/stl${yon}`;
  a.download = '';
  document.body.appendChild(a);
  a.click();
  a.remove();
}

function ekranGoruntusu() {
  try {
    renderer.render(sahne, kamera);
    return tuval.toDataURL('image/jpeg', 0.85);
  } catch {
    return '';
  }
}

$('raporIndir').addEventListener('click', async () => {
  if (!durum.model) return;
  menuKapat();
  const b = $('raporIndir');
  b.disabled = true;
  const bitir = isBaslat('Rapor hazırlanıyor…');
  try {
    const govde = {
      ...ortakIstek(),
      gorsel: ekranGoruntusu(),
      yonAday: durum.yonAday,
      alternatifler: durum.yonOnerileri,
      duzenlemeler: durum.duzenlemeler,
    };
    const r = await fetch(`/api/model/${durum.model.id}/rapor`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(govde),
    });
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).hata || r.statusText);
    const url = URL.createObjectURL(new Blob([await r.text()], { type: 'text/html' }));
    const a = document.createElement('a');
    a.href = url;
    a.download = `${(durum.model.ad || 'model').replace(/\.stl$/i, '')}_rapor.html`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 10000);
    bilgiGoster('Rapor indirildi. Açıp "PDF olarak kaydet" ile PDF alabilirsiniz.');
  } catch (err) {
    hataGoster(`Rapor: ${err.message}`);
  } finally {
    b.disabled = false;
    bitir();
  }
});
// Rapor ve İndirme Bitir

// === Görünüm Ayarları Başla ===
$('renkModu').addEventListener('click', (e) => {
  const b = e.target.closest('button');
  if (!b) return;
  for (const x of $('renkModu').children) x.classList.toggle('secili', x === b);
  durum.renkModu = b.dataset.mod;
  $('lejant').hidden = durum.renkModu !== 'kalinlik' || !durum.kalinlik;
  renkle();
});
$('koseGoster').addEventListener('change', (e) => { if (koseCizgi) koseCizgi.visible = e.target.checked; });
$('telKafes').addEventListener('change', (e) => { if (modelMesh) modelMesh.userData.anaMalzeme.wireframe = e.target.checked; });
$('tablaGoster').addEventListener('change', (e) => { if (tabla) tabla.visible = e.target.checked; });
$('kameraSifirla').addEventListener('click', kameraSifirla);

// kameraGorunum: hazır bakış açıları (sahne +Z yukarı, -Y ön)
function kameraGorunum(ad) {
  if (!durum.model) return;
  if (ad === 'izo') { kameraSifirla(); return; }
  const boy = kosegen(varsayilanYon());
  const h = durum.sahneYukseklik ? durum.sahneYukseklik / 2 : boy / 3;
  const m = boy * 1.5;
  kontrol.target.set(0, 0, h);
  const p = { ust: [0, -m * 0.001, h + m], on: [0, -m, h], sag: [m, 0, h] }[ad];
  kamera.position.set(...p);
  kontrol.update();
}
$('kameraGorunum').addEventListener('click', (e) => {
  const b = e.target.closest('[data-gorunum]');
  if (b) kameraGorunum(b.dataset.gorunum);
});
// Görünüm Ayarları Bitir

// === Denetçi Sekmeleri Başla ===
function sekmeAc(ad) {
  for (const b of $('sekmeler').children) b.classList.toggle('secili', b.dataset.sekme === ad);
  for (const s of document.querySelectorAll('.sekme-icerik')) s.hidden = s.dataset.sekme !== ad;
}
$('sekmeler').addEventListener('click', (e) => {
  const b = e.target.closest('[data-sekme]');
  if (b) sekmeAc(b.dataset.sekme);
});
// Denetçi Sekmeleri Bitir

// === Klavye Kısayolları Başla ===
window.addEventListener('keydown', (e) => {
  if (e.target.closest?.('input, select, textarea')) return;
  const k = e.key.toLowerCase();
  if (e.ctrlKey && k === 'o') { e.preventDefault(); $('dosyaGirdi').click(); return; }
  if (e.ctrlKey && k === 'z') { e.preventDefault(); if (!$('geriAl').disabled) $('geriAl').click(); return; }
  if (e.ctrlKey || e.metaKey || !durum.model) return;
  if (k === 'f') parcaOdaklan(durum.seciliParca);
  else if (k === 'h' && e.altKey) { e.preventDefault(); tumunuGoster(); }
  else if (k === 'h' && durum.seciliParca >= 0) parcaGizle(durum.seciliParca, true);
  else if (e.key === 'Home' || k === '0') kameraSifirla();
  else if (['1', '2', '3'].includes(k)) $('renkModu').children[+k - 1].click();
});
// Klavye Kısayolları Bitir

// === Kırılma İşaretleme Başla ===
$('kirikIsaretle').addEventListener('click', () => secimBaslat('kirikKok'));
// Kırılma İşaretleme Bitir

// === Düşme Testi Başla ===
$('temasZemin').addEventListener('change', (e) => {
  const v = Number(e.target.value);
  $('temasOzel').hidden = v !== 0;
  if (v) $('temasK').value = v;
});

async function dusmeHesapla() {
  if (!durum.model) return;
  const b = $('dusmeHesapla');
  b.disabled = true;
  const bitir = isBaslat('Düşme simüle ediliyor…');
  try {
    const d = await jsonAl(`/api/model/${durum.model.id}/dusme`, {
      ...ortakIstek(),
      yukseklikM: (Number($('dusmeYukseklik').value) || 100) / 100,
      ekKutleG: Number($('ekKutle').value) || 0,
      temasK: Number($('temasK').value) || 2000,
    });
    dusmeYaz(d);
    $('dusmeSonuc').scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  } catch (err) {
    hataGoster(`Düşme testi: ${err.message}`);
  } finally {
    b.disabled = false;
    bitir();
  }
}
$('dusmeHesapla').addEventListener('click', dusmeHesapla);

function dusmeYaz(d) {
  const k = d.kutle;
  // Özet: en zayıf noktanın dayanabileceği en fazla yükseklik
  const enKotu = (d.noktalar || []).map((n) => n.enKotu).sort((a, b) => a.hMaksCM - b.hMaksCM)[0];
  let h = '';
  if (enKotu) {
    const H = d.yukseklikM * 100, kirilir = enKotu.sf < 1;
    $('ozetDusme').innerHTML = `<span class="${kirilir ? 'kirmizi-metin' : 'iyi-metin'}">${kirilir ? 'kırılır' : 'dayanır'}</span> · maks ${fmt(enKotu.hMaksCM, 0)} cm`;
    h += `<div class="sonuc-kart"><h4>${fmt(H, 0)} cm düşme ${rozet(kirilir ? 'kırılır' : enKotu.sf < 2 ? 'riskli' : '', kirilir ? 'kırılır' : enKotu.sf < 2 ? 'sınırda' : 'dayanır')}</h4>` +
      `<p>En zayıf nokta en fazla <span class="buyuk-sayi">${fmt(enKotu.hMaksCM, 0)} cm</span> yükseklikten düşmeye dayanır (en kötü yön: ${kacis(enKotu.yon)}).</p></div>`;
  } else $('ozetDusme').textContent = `${fmt(k.toplamG, 0)} g`;
  h += `<div class="sonuc-kart"><h4>Kütle ve darbe</h4><dl class="bilgi">` +
    `<dt>Baskı kütlesi (tahmini)</dt><dd>${fmt(k.baskiG, 0)} g</dd>` +
    `<dt>Ek kütle</dt><dd>${fmt(k.ekG, 0)} g</dd>` +
    `<dt>Toplam</dt><dd><b>${fmt(k.toplamG, 0)} g</b></dd>` +
    `<dt>Varsayım</dt><dd>${fmt(k.kabukMM, 2)} mm duvar, %${fmt(k.dolguOran * 100, 0)} dolgu</dd>` +
    `<dt>Çarpma hızı</dt><dd>${fmt(d.hizMS, 2)} m/s</dd>` +
    `<dt>Enerji</dt><dd>${fmt(d.enerjiJ, 2)} J</dd></dl></div>`;
  for (const n of d.noktalar || []) {
    const e = n.enKotu;
    const sev = e.sf < 1 ? 'kırılır' : e.sf < 2 ? 'riskli' : 'güvenli';
    h += `<div class="sonuc-kart"><h4>${kacis(n.ad)} ${rozet(sev, `${fmt(d.yukseklikM * 100, 0)} cm: SF ${fmt(e.sf, 2)}`)}</h4>` +
      `<p class="ipucu">En kötü düşme yönü <b>${e.yon}</b>: bu çıkıntı en fazla <span class="buyuk-sayi">${fmt(e.hMaksCM, 0)} cm</span> yükseklikten düşmeye dayanır.</p>` +
      `<table class="mini-tablo"><tr><th>Yön</th><th class="s">Kuvvet</th><th class="s">Gerilme</th><th class="s">SF</th><th class="s">Maks. H</th></tr>` +
      n.yonler.map((y) => `<tr class="${y.sf < 1 ? 'zayif' : ''}"><td>${y.yon}</td><td class="s">${fmt(y.kuvvetN, 0)} N</td><td class="s">${fmt(y.gerilmeMPa, 1)} MPa</td><td class="s">${fmt(y.sf, 2)}</td><td class="s">${fmt(y.hMaksCM, 0)} cm</td></tr>`).join('') +
      `</table>${n.uyarilar?.length ? `<ul>${n.uyarilar.map((u) => `<li>${kacis(u)}</li>`).join('')}</ul>` : ''}</div>`;
  }
  h += `<div class="sonuc-kart"><ul>${(d.notlar || []).map((x) => `<li>${kacis(x)}</li>`).join('')}</ul></div>`;
  $('dusmeSonuc').innerHTML = h;
}
// Düşme Testi Bitir

// === Profil Denetimi Başla ===
async function profilGetir() {
  if (!durum.model) return;
  try {
    const j = await jsonAl(`/api/model/${durum.model.id}/profil`);
    $('kartProfil').hidden = !j.var;
    if (!j.var) { rozetYaz('rozetBaski', 0); return; }
    const o = j.ozet || {};
    $('profilKaynak').textContent = `${j.kaynak === 'gcode' ? 'G-code' : '3MF projesi'}: ${o.print_settings_id || ''} · ${o.filament_settings_id || o.filament_type || ''}`;
    const sira = { kritik: 0, uyari: 1, bilgi: 2 };
    const bul = (j.bulgular || []).sort((a, b) => sira[a.seviye] - sira[b.seviye]);
    const kritik = bul.filter((x) => x.seviye === 'kritik').length, uyari = bul.filter((x) => x.seviye === 'uyari').length;
    rozetYaz('rozetBaski', kritik || uyari, kritik ? '' : 'uyari');
    $('ozetProfil').innerHTML = kritik ? `<span class="kirmizi-metin">${kritik} kritik</span>${uyari ? ` · ${uyari} uyarı` : ''}` : uyari ? `${uyari} uyarı` : '<span class="iyi-metin">sorun yok</span>';
    if (kritik) bilgiGoster(`Dilimleyici profilinde ${kritik} kritik sorun bulundu (Baskı sekmesi).`);
    $('profilSonuc').innerHTML = bul.length
      ? bul.map((x) => `<div class="bulgu ${x.seviye}"><h4><span>${kacis(x.baslik)}</span><span class="deger">${kacis(x.deger)}</span></h4>` +
        `<p>${kacis(x.aciklama)}</p><p class="oneri">→ ${kacis(x.oneri)}</p></div>`).join('')
      : '<p class="ipucu">Belirgin bir profil sorunu bulunmadı.</p>';
  } catch {
    $('kartProfil').hidden = true;
    rozetYaz('rozetBaski', 0);
  }
}
// Profil Denetimi Bitir

// === Adresten Model Açma Başla ===
// #model=<id>: sunucuda zaten yüklü modeli açar (pencere yenilemesi ve test için)
async function adrestenAc() {
  const m = location.hash.match(/model=([0-9a-f]+)/);
  if (!m) return;
  try {
    await modelYukle(await jsonAl(`/api/model/${m[1]}`));
  } catch (err) {
    hataGoster(`Model açılamadı: ${err.message}`);
  }
}
adrestenAc();
// Adresten Model Açma Bitir
