// Package web is Collie's browser UI: plain HTML, CSS and JS with no build
// step, embedded into the binary.
package web

import "embed"

// rawFS holds the embedded web sources before virtual /app.js, /app.css, and
// /share-card.js assembly. Modular sources in web/js/*.js, web/css/*.css, and
// web/share-card/*.js are concatenated deterministically in memory by FS (see
// bundle.go) with zero build toolchain.
//
//go:embed *.html *.css *.js *.svg *.png *.webmanifest vendor avatars css js share-card
var rawFS embed.FS

// FS holds the files served at /, including the assembled /app.js, /app.css,
// and /share-card.js bundles built in memory from web/js/*.js, web/css/*.css,
// and web/share-card/*.js.
var FS = newBundleFS(rawFS)
