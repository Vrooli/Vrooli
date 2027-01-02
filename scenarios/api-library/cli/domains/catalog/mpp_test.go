package catalog

import (
	"strings"
	"testing"
)

func TestMPPDirectory(t *testing.T) {
	const data = `{"version":1,"services":[{"id":"scraper","serviceUrl":"https://proxy.example","categories":["web"],"endpoints":[{"method":"POST","path":"/scrape","payment":{"method":"tempo","intent":"charge","amount":"2000","decimals":6,"currency":"0x1111111111111111111111111111111111111111"}}]}]}`
	rows, err := searchMPP(strings.NewReader(data), "WEB scrape")
	if err != nil || len(rows) != 1 || rows[0].Price != "0.002000 Tempo token …111111" || rows[0].Host != "proxy.example" {
		t.Fatal(rows, err)
	}
	for _, s := range []string{"https", "/scrape", "proxy.example"} {
		rows, err = searchMPP(strings.NewReader(strings.Replace(data, s, "bad@bad", 1)), "")
		if err != nil || len(rows) != 0 {
			t.Fatal(s, rows, err)
		}
	}
}
