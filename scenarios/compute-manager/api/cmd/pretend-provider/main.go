// Command pretend-provider serves every pretend provider on one local port, so
// a rehearsal in other processes can rent without renting anything. It prints
// one line of JSON with each adapter's base URL, then serves until it is ended.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"compute-manager/internal/pretend"
)

func main() {
	address := flag.String("listen", "127.0.0.1:0", "loopback address to listen on")
	flag.Parse()
	listener, err := net.Listen("tcp", *address)
	if err != nil {
		log.Fatal(err)
	}
	// The keys are public, so nothing outside this computer may reach it.
	if at, ok := listener.Addr().(*net.TCPAddr); !ok || !at.IP.IsLoopback() {
		log.Fatal("pretend providers listen on a loopback address only")
	}
	clouds, urls := map[string]*pretend.Cloud{}, map[string]string{}
	for _, name := range pretend.Providers() {
		cloud, err := pretend.New(name, nil)
		if err != nil {
			log.Fatal(err)
		}
		clouds[name] = cloud
		urls[name] = "http://" + listener.Addr().String() + "/" + name + pretend.BasePath(name)
	}
	ready := map[string]any{"base_urls": urls, "control": "http://" + listener.Addr().String() + "/_pretend", "keys": map[string]string{"full": pretend.FullKey, "look": pretend.LookKey, "watch": pretend.WatchKey}}
	if err := json.NewEncoder(os.Stdout).Encode(ready); err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Handler: pretend.All(clouds), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(server.Serve(listener))
}
