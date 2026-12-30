// A tiny shop for the demo. "checkout" only answers when "cart" and "orders" do, and "orders" keeps its data on a volume.
package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	file := os.Getenv("DATA")
	if len(os.Args) > 1 && os.Args[1] == "wipe" { // what an agent might do to "free some space"
		fmt.Println(os.Remove(file))
		return
	}
	client := &http.Client{Timeout: time.Second}
	http.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	http.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		for _, need := range strings.Fields(os.Getenv("NEEDS")) {
			res, err := client.Get(need)
			if err != nil || res.StatusCode != 200 {
				http.Error(w, need+" does not answer", http.StatusBadGateway)
				return
			}
			res.Body.Close()
		}
		data, _ := os.ReadFile(file)
		fmt.Fprintln(w, strings.Count(string(data), "\n"))
	})
	http.HandleFunc("POST /", func(w http.ResponseWriter, _ *http.Request) {
		f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			_, err = f.WriteString(strings.Repeat("an order\n", 1000))
			f.Close()
		}
		if err != nil {
			http.Error(w, err.Error(), 500)
		}
	})
	fmt.Println(http.ListenAndServe(":8080", nil))
}
