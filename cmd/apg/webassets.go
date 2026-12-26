package main

import (
	"embed"
	"net/http"
)

//go:embed webassets/*
var webFiles embed.FS

func serveWebAsset(w http.ResponseWriter, name, mime string) {
	b, err := webFiles.ReadFile("webassets/" + name)
	if err != nil {
		http.Error(w, "asset unavailable", 500)
		return
	}
	w.Header().Set("Content-Type", mime)
	_, _ = w.Write(b)
}
