// Local TLS reverse proxy for the SCP admin JWT sandbox.
// Gives the three online execute-api APIs real-looking HTTPS hostnames on this
// machine, so the browser performs genuine cross-origin calls (CORS, preflight and
// gateway 401/403 all come from API Gateway, not from this proxy).
package main

import (
	"crypto/tls"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"
)

func main() {
	if len(os.Args) != 4 {
		log.Fatalf("usage: local-domain-proxy <upstreams.json> <cert.pem> <key.pem>")
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	var upstreams map[string]string
	if err := json.Unmarshal(raw, &upstreams); err != nil {
		log.Fatal(err)
	}

	proxies := map[string]*httputil.ReverseProxy{}
	for host, target := range upstreams {
		u, err := url.Parse(target)
		if err != nil {
			log.Fatal(err)
		}
		p := httputil.NewSingleHostReverseProxy(u)
		original := p.Director
		p.Director = func(r *http.Request) {
			original(r)
			r.Host = u.Host
		}
		p.Transport = &http.Transport{
			TLSClientConfig:   &tls.Config{ServerName: u.Hostname()},
			ForceAttemptHTTP2: true,
		}
		p.ErrorHandler = func(w http.ResponseWriter, r *http.Request, e error) {
			log.Printf("upstream error host=%s path=%s: %v", r.Host, r.URL.Path, e)
			http.Error(w, "bad gateway: "+e.Error(), http.StatusBadGateway)
		}
		proxies[host] = p
		log.Printf("map https://%s -> %s", host, u)
	}

	cert, err := tls.LoadX509KeyPair(os.Args[2], os.Args[3])
	if err != nil {
		log.Fatal(err)
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := proxies[r.Host]
		if !ok {
			http.Error(w, "unknown host "+r.Host, http.StatusNotFound)
			return
		}
		p.ServeHTTP(w, r)
	})

	listenAddr := os.Getenv("LISTEN_ADDR")
	if listenAddr == "" {
		listenAddr = "0.0.0.0:443"
	}

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           handler,
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}},
		ReadHeaderTimeout: 15 * time.Second,
	}
	log.Printf("listening on https://%s", listenAddr)
	log.Fatal(srv.ListenAndServeTLS("", ""))
}
