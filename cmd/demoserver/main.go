package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"strings"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8800", "listen address")
	flag.Parse()
	issuerURL := strings.TrimRight(os.Getenv("ISSUER_API_URL"), "/")
	protectedURL := strings.TrimRight(os.Getenv("PROTECTED_API_URL"), "/")
	if issuerURL == "" || protectedURL == "" {
		log.Fatal("ISSUER_API_URL and PROTECTED_API_URL are required")
	}
	configuration, _ := json.Marshal(map[string]string{
		"tokenEndpoint": issuerURL + "/token", "apiUrl": protectedURL,
	})
	indexHTML, err := os.ReadFile("demo/index.html")
	if err != nil {
		log.Fatal(err)
	}
	appHTML, err := os.ReadFile("demo/app.html")
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/index.html", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/index.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexHTML)
	})
	mux.HandleFunc("/app.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(appHTML)
	})
	mux.HandleFunc("/config.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		_, _ = w.Write([]byte("window.SANDBOX = " + string(configuration) + ";\n"))
	})
	log.Printf("Local demo: http://%s/index.html", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
