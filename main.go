// JuGoBlog — CMS blog Golang untuk junandia.my.id.
// File awal: server HTTP paling dasar. Fitur CMS dibangun bertahap
// mengikuti sprint plan dan board Kanban JuGoBlog.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("APP_PORT")
	if port == "" {
		port = "8080"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", homeHandler)
	mux.HandleFunc("GET /healthz", healthHandler)

	addr := ":" + port
	log.Printf("JuGoBlog jalan di http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

// homeHandler menampilkan halaman depan sementara.
// TODO (Sprint 2): ganti dengan template HTML dan daftar artikel dummy.
// TODO (Sprint 3): ambil artikel dari database staging.
func homeHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!doctype html>
<html lang="id">
<head><meta charset="utf-8"><title>JuGoBlog</title></head>
<body>
<h1>JuGoBlog</h1>
<p>CMS blog Golang sedang dibangun. Ini halaman awalnya.</p>
</body>
</html>`)
}

// healthHandler dipakai untuk cek server hidup (deploy & test).
func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "OK")
}
