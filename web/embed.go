// Package web, tarayıcı arayüzünün statik dosyalarını binary içine gömer.
package web

import "embed"

// Dosyalar, index.html, stil, betik ve Three.js kütüphanesi.
//
//go:embed index.html app.css app.js vendor/*.js
var Dosyalar embed.FS
