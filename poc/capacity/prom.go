package main

import (
	"bufio"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// scrape returns Prometheus sample values keyed by "name{labels}".
func scrape(url string) (map[string]float64, error) {
	c := http.Client{Timeout: 10 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out := map[string]float64{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") || !strings.HasPrefix(line, "livekit_") {
			continue
		}
		i := strings.LastIndexByte(line, ' ')
		if i < 0 {
			continue
		}
		v, err := strconv.ParseFloat(line[i+1:], 64)
		if err != nil {
			continue
		}
		out[line[:i]] = v
	}
	return out, sc.Err()
}

// printPromDiff prints per-second rates of packet/byte/loss counters that changed.
func printPromDiff(before, after map[string]float64, secs float64) {
	var keys []string
	for k := range after {
		if strings.Contains(k, "_bucket") || strings.Contains(k, "_sum") && !strings.Contains(k, "packet") {
			continue
		}
		if !strings.Contains(k, "packet") && !strings.Contains(k, "nack") && !strings.Contains(k, "drop") &&
			!strings.Contains(k, "loss") && !strings.Contains(k, "bytes") && !strings.Contains(k, "forward_latency") {
			continue
		}
		if after[k] != before[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	fmt.Println("== livekit prometheus (delta over window, per second)")
	for _, k := range keys {
		fmt.Printf("  %-90s %12.1f/s\n", k, (after[k]-before[k])/secs)
	}
}
